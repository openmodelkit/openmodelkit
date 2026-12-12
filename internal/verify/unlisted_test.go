package verify

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

func TestUnlistedIgnoresGitButNotExtraFiles(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.gguf lfs"), 0o644)
	os.MkdirAll(filepath.Join(dir, "model"), 0o755)
	os.WriteFile(filepath.Join(dir, "model", "w.gguf"), []byte("GGUF"), 0o644)
	kit := &manifest.Kit{Dir: dir, Manifest: &manifest.Manifest{Model: manifest.Model{Files: []manifest.File{{File: "model/w.gguf"}}}}}
	if err := Unlisted(kit); err != nil {
		t.Fatalf("a git checkout was refused: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "model", ".gitattributes"), []byte("x"), 0o644)
	if Unlisted(kit) == nil {
		t.Error("a git file inside model/ was accepted")
	}
}
