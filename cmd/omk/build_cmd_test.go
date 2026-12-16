package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildRemembersTheNameWhenItStopsEarly(t *testing.T) {
	t.Setenv("OMK_HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "kit")
	for _, f := range []string{"model/m.gguf", "engine/macos-arm64-metal/example-engine-1.0.tar.gz"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmdBuild(context.Background(), []string{dir, "-t", "acme/m-OMK"}); err == nil {
		t.Fatal("a first manifest full of TODOs must stop the build")
	}
	if got := savedDestinations(dir); len(got) != 1 || got[0] != "acme/m-OMK" {
		t.Errorf("saved %v: -t must be remembered even when the build stops before the end", got)
	}
}
