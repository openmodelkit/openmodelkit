package verify

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCodeIn(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o644)
		return p
	}
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("archive/weights") // no telling extension
	w.Write([]byte{0x80, 2})
	zw.Close()

	bad := map[string]string{
		"pickle renamed .gguf":    write("model.gguf", []byte{0x80, 4, 0x95, 1, 2}),
		"pickle protocol 0":       write("pytorch_model.bin", []byte("(dp0\nS'a'\np1\nI1\ns.")),
		"torch zip":               write("t.bin", zbuf.Bytes()),
		"zip with bytes in front": write("p.bin", append([]byte("XXXX"), zbuf.Bytes()...)),
		"object npy":              write("a.npy", []byte("\x93NUMPY\x01\x00v\x00{'descr': '<O', 'fortran_order': False}")),
		"object npy spelled":      write("c.npy", []byte("\x93NUMPY\x01\x00v\x00{'descr': 'object', 'fortran_order': False}")),
		"elf as .bin":             write("payload.bin", []byte("\x7fELF\x02\x01\x01")),
		"mach-o":                  write("lib.bin", []byte{0xcf, 0xfa, 0xed, 0xfe, 7, 0}),
		"pe":                      write("x.weights", []byte("MZ\x90\x00")),
		"script":                  write("run.txt", []byte("#!/bin/sh\necho")),
		"text then binary":        write("notes.txt", append(bytes.Repeat([]byte("a"), 2000), 0x80, 4, 0, 0x95)),
		"unknown binary":          write("blob.xyz", []byte{1, 2, 3, 0, 9}),
	}
	for what, p := range bad {
		if why, _ := codeIn(p); why == "" {
			t.Errorf("%s accepted", what)
		}
	}
	good := map[string]string{
		"gguf":           write("m.gguf", []byte("GGUF\x03\x00\x00\x00")),
		"safetensors":    write("m.safetensors", append([]byte{8, 0, 0, 0, 0, 0, 0, 0}, []byte(`{"a":{}}        `)...)),
		"openvino":       write("openvino_model.bin", []byte{0x12, 0x34, 0x00, 0x00, 0x7f}),
		"float npy":      write("b.npy", []byte("\x93NUMPY\x01\x00v\x00{'descr': '<f4', 'fortran_order': False}")),
		"onnx":           write("m.onnx", []byte{0x08, 0x07, 0x12, 0x00}),
		"json":           write("config.json", []byte(`{"a": 1}`)),
		"license":        write("LICENSE", []byte("Apache License\n")),
		"sentencepiece":  write("tokenizer.model", []byte{0x0a, 0x0b, 0x00, 0x01}),
		"strata experts": write("trunk40.gguf.experts", []byte{0x00, 0x7f, 0x12, 0x00}),
		"dflash2 pack":   write("dflash2-q4_0-sel4.pack", []byte("DF2P\x01\x00\x00\x00\xf4\x1f\x00\x00cfg hidden 2048\n")),
	}
	for what, p := range good {
		if why, _ := codeIn(p); why != "" {
			t.Errorf("%s refused: %s", what, why)
		}
	}
}
