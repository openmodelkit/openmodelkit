package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSealKeepsEnginesFromAddingFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not honour read-only folders; sealing does nothing there")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	root := t.TempDir()
	s := &Store{Root: root}
	kit := filepath.Join(root, "kits", "example.org", "acme", "my-kit")
	model := filepath.Join(kit, "model")
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	weights := filepath.Join(model, "m.gguf")
	if err := os.WriteFile(weights, []byte("GGUF"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Seal(kit); err != nil {
		t.Fatal(err)
	}
	// What an engine's cache beside its weights would do.
	if err := os.WriteFile(filepath.Join(model, "m.gguf.ok"), []byte("{}"), 0o644); err == nil {
		t.Error("a file could be added to a sealed kit")
	}
	if err := os.WriteFile(filepath.Join(kit, "cache.json"), []byte("{}"), 0o644); err == nil {
		t.Error("a file could be added to a sealed kit's root")
	}
	// The kit's own files stay readable, and their permissions untouched (they are shared links).
	if b, err := os.ReadFile(weights); err != nil || string(b) != "GGUF" {
		t.Errorf("weights unreadable after sealing: %v", err)
	}
	if st, _ := os.Stat(weights); st.Mode().Perm() != 0o644 {
		t.Errorf("file permissions changed to %v", st.Mode().Perm())
	}

	// omk's own edits go through EditKit, which seals again.
	if err := s.EditKit(kit, func() error {
		return os.WriteFile(filepath.Join(kit, "omk.yaml"), []byte("omk: \"0.1\"\n"), 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kit, "later.txt"), nil, 0o644); err == nil {
		t.Error("EditKit left the kit unsealed")
	}

	if err := RemoveKit(kit); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kit); !os.IsNotExist(err) {
		t.Error("a sealed kit could not be removed")
	}
}

func TestEditKitLeavesAuthorFoldersAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sealing does nothing on Windows")
	}
	s := &Store{Root: t.TempDir()}
	author := t.TempDir()
	if err := s.EditKit(author, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(author, "notes.txt"), nil, 0o644); err != nil {
		t.Errorf("an author's folder was sealed: %v", err)
	}
	for _, dir := range []string{author, s.Root, filepath.Join(s.Root, "kits")} {
		if s.InStore(dir) {
			t.Errorf("%s taken for a kit of the store", dir)
		}
	}
	if !s.InStore(filepath.Join(s.Root, "kits", "local", "k")) {
		t.Error("a kit of the store not recognized")
	}
}
