package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigKeepsUnknownKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", home)
	path, _ := ConfigPath()
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"store":"/a","theme":"dark"}`), 0o644)
	c, err := LoadConfig()
	if err != nil || c.Store != "/a" {
		t.Fatalf("load: %v %q", err, c.Store)
	}
	c.Store = "/b"
	if err := SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"theme": "dark"`) || !strings.Contains(string(raw), `"/b"`) {
		t.Errorf("saved: %s", raw)
	}
}
