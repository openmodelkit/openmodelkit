package verify

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

// CodeFree checks that every model file is data (spec §2.2), judged by its content. A file passes
// when its content is a known data format (GGUF, safetensors, a NumPy array of numbers, ONNX,
// text), or when it is raw tensor data under a data extension (.bin of OpenVINO, weights of Core
// ML) and carries no sign of code. Everything else is refused: Python pickles of any protocol,
// zip archives (PyTorch's format) even with bytes in front, executables and libraries, scripts.
func CodeFree(kit *manifest.Kit) error {
	for _, f := range kit.Manifest.Model.Files {
		why, err := codeIn(kit.Path(f.File))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if why != "" {
			return fmt.Errorf("model file %s %s (§2.2)", f.File, why)
		}
	}
	return nil
}

// Extensions of raw tensor data, accepted when nothing in the content looks like code.
var rawData = map[string]bool{
	".bin": true, ".data": true, ".onnx_data": true, ".weight": true, ".weights": true,
	".model": true, ".tiktoken": true, ".mlmodel": true, ".pb": true, ".mil": true,
	".experts": true, ".pack": true,
}

func codeIn(p string) (string, error) {
	fh, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil {
		return "", err
	}
	size := st.Size()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(fh, head)
	head = head[:n]
	tailLen := int64(64 << 10)
	if tailLen > size {
		tailLen = size
	}
	tail := make([]byte, tailLen)
	if _, err := fh.ReadAt(tail, size-tailLen); err != nil && err != io.EOF {
		return "", err
	}

	if why := codeSign(head, tail); why != "" {
		return "is " + why + ": loading it can run code, so a kit may not carry it", nil
	}
	switch {
	case bytes.HasPrefix(head, []byte("GGUF")):
		return "", nil
	case isSafetensors(head, size):
		return "", nil
	case bytes.HasPrefix(head, []byte("\x93NUMPY")):
		return "", nil // codeSign refused arrays of objects
	case strings.EqualFold(path.Ext(p), ".onnx") && len(head) > 0 && head[0] == 0x08:
		return "", nil // a protobuf ModelProto starts with field 1, ir_version
	case isText(head) && wholeText(fh, size):
		if looksLikeOldPickle(head, tail) {
			return "looks like a Python pickle (protocol 0): a kit may not carry it", nil
		}
		return "", nil
	case rawData[strings.ToLower(path.Ext(p))]:
		if looksLikeOldPickle(head, tail) {
			return "looks like a Python pickle (protocol 0 or 1): a kit may not carry it", nil
		}
		return "", nil
	}
	return "is in a format omk does not recognize as model data; kits carry GGUF, safetensors, ONNX, " +
		"Core ML, OpenVINO, NumPy or text files", nil
}

// codeSign names a sign of code in a file, or returns "".
func codeSign(head, tail []byte) string {
	switch {
	case len(head) >= 2 && head[0] == 0x80 && head[1] >= 2 && head[1] <= 5:
		return "a Python pickle"
	case bytes.HasPrefix(head, []byte("PK\x03\x04")), bytes.Contains(tail, []byte("PK\x05\x06")), bytes.Contains(tail, []byte("PK\x06\x06")):
		return "a zip archive (the format of PyTorch checkpoints, which hold pickles)"
	case bytes.HasPrefix(head, []byte("\x7fELF")):
		return "a Linux executable or library"
	case bytes.HasPrefix(head, []byte{0xfe, 0xed, 0xfa, 0xce}), bytes.HasPrefix(head, []byte{0xfe, 0xed, 0xfa, 0xcf}),
		bytes.HasPrefix(head, []byte{0xce, 0xfa, 0xed, 0xfe}), bytes.HasPrefix(head, []byte{0xcf, 0xfa, 0xed, 0xfe}),
		bytes.HasPrefix(head, []byte{0xca, 0xfe, 0xba, 0xbe}):
		return "a macOS executable or library"
	case bytes.HasPrefix(head, []byte("MZ")):
		return "a Windows executable or library"
	case bytes.HasPrefix(head, []byte("#!")):
		return "a script"
	case bytes.HasPrefix(head, []byte("\x93NUMPY")) && npyObject(head):
		return "a NumPy array of Python objects"
	}
	return ""
}

// npyObject reads the dtype of a .npy header: object arrays ('O', '|O', 'object') need pickle.
func npyObject(head []byte) bool {
	i := bytes.Index(head, []byte("descr"))
	if i < 0 {
		return true // no readable dtype: refuse rather than guess
	}
	rest := head[i+len("descr"):]
	c := bytes.IndexByte(rest, ':')
	if c < 0 {
		return true
	}
	rest = rest[c+1:]
	j := bytes.IndexAny(rest, `'"`)
	if j < 0 {
		return true
	}
	rest = rest[j+1:]
	k := bytes.IndexAny(rest, `'"`)
	if k < 0 {
		return true
	}
	d := strings.TrimLeft(string(rest[:k]), "|<>=")
	return d == "O" || strings.HasPrefix(d, "O") || d == "object"
}

func isSafetensors(head []byte, size int64) bool {
	if len(head) < 9 {
		return false
	}
	n := binary.LittleEndian.Uint64(head[:8])
	return n > 0 && int64(n) < size && head[8] == '{'
}

// wholeText reads the whole file: a text file is text all the way through, not only at the start.
// Text model files (configurations, tokenizers, licenses) are small; past 64 MiB a file is not
// treated as text.
func wholeText(f *os.File, size int64) bool {
	if size > 64<<20 {
		return false
	}
	raw := make([]byte, size)
	if _, err := f.ReadAt(raw, 0); err != nil && err != io.EOF {
		return false
	}
	return bytes.IndexByte(raw, 0) < 0 && utf8.Valid(raw)
}

func isText(head []byte) bool {
	if len(head) == 0 {
		return true
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	// A cut at the end of the buffer may split a character.
	for len(head) > 0 && !utf8.Valid(head) {
		head = head[:len(head)-1]
	}
	return len(head) > 0
}

// looksLikeOldPickle: protocols 0 and 1 have no header, but a pickle always ends with STOP ('.'),
// and it calls code through GLOBAL ("c<module>\n<name>\n") or builds objects from a MARK ('(').
var pickleGlobal = regexp.MustCompile(`(^|[\n(])c[A-Za-z_][\w.]*\n[A-Za-z_]\w*\n`)

func looksLikeOldPickle(head, tail []byte) bool {
	if len(head) == 0 || len(tail) == 0 || tail[len(tail)-1] != '.' {
		return false
	}
	if pickleGlobal.Match(head) || pickleGlobal.Match(tail) {
		return true
	}
	if head[0] == '(' && len(head) > 1 && bytes.IndexByte([]byte("dlit"), head[1]) >= 0 {
		return true
	}
	// Protocol 1 is binary: EMPTY_DICT, EMPTY_LIST, MARK, then BINPUT and friends.
	return bytes.IndexByte([]byte("}]("), head[0]) >= 0 && len(head) > 1 && bytes.IndexByte([]byte("q(XUK"), head[1]) >= 0
}
