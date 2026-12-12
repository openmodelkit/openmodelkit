//go:build !windows

package engine

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type entry struct {
	name, link, body string
}

func writeChainTar(t *testing.T, path string, entries []entry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644}
		if e.link != "" {
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		} else {
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.link == "" {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	f.Close()
}

// Two assets unpacked into the same folder: the first plants a chain of links that each look
// inside on paper, the second writes through them. Nothing may land outside the folder.
func TestSymlinkChainCannotEscape(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "store", "engines", "k")
	os.MkdirAll(dest, 0o755)
	a1 := filepath.Join(root, "a1.tar.gz")
	a2 := filepath.Join(root, "a2.tar.gz")
	writeChainTar(t, a1, []entry{{name: "d/up", link: ".."}, {name: "d/up/x/y/out", link: "../../../.."}})
	writeChainTar(t, a2, []entry{{name: "x/y/out/PWNED", body: "x"}})

	err1 := Unpack(a1, dest)
	err2 := Unpack(a2, dest)
	if err1 == nil && err2 == nil {
		t.Error("the chain was accepted")
	}
	matches, _ := filepath.Glob(filepath.Join(root, "**", "PWNED"))
	more, _ := filepath.Glob(filepath.Join(root, "PWNED"))
	more2, _ := filepath.Glob(filepath.Join(root, "store", "PWNED"))
	if len(matches)+len(more)+len(more2) > 0 {
		t.Errorf("a file was written outside the folder: %v %v %v", matches, more, more2)
	}
}
