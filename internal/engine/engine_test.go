package engine

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

func testKit(t *testing.T) *manifest.Kit {
	t.Helper()
	kit, err := manifest.Load("../manifest/testdata")
	if err != nil {
		t.Fatal(err)
	}
	return kit
}

func TestCommandExpandsAndDropsGroups(t *testing.T) {
	kit := testKit(t)
	v := Values(kit, &Prepared{Dir: "/e"}, 8080)
	argv, err := Command(kit, "macos-arm64-metal", v)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(argv, " ")
	want := "/e/llama-b1/llama-server -m " + kit.Path("model/test.gguf") + " --port 8080 --temp 1 --lazy-mode auto"
	if runtime.GOOS == "windows" {
		return // paths differ; the logic is the same
	}
	if got != want {
		t.Errorf("command\n got %s\nwant %s", got, want)
	}
	if strings.Contains(got, "--mmproj") {
		t.Error("the mmproj group should be dropped: the kit has no projector")
	}
}

func TestPlatformCommandOverride(t *testing.T) {
	kit := testKit(t)
	argv, err := Command(kit, "windows-x64-cuda12", Values(kit, &Prepared{Dir: "/e"}, 1))
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != "/e/llama-server" {
		t.Errorf("platform command not used: %s", argv[0])
	}
}

func TestUnknownPlaceholderIsAnError(t *testing.T) {
	kit := testKit(t)
	kit.Manifest.Engine.Launch.Args = append(kit.Manifest.Engine.Launch.Args, "{nonsense}")
	if _, err := Command(kit, "macos-arm64-metal", Values(kit, &Prepared{Dir: "/e"}, 1)); err == nil {
		t.Error("unknown placeholder accepted")
	}
}

func TestMissingValueOutsideGroupIsAnError(t *testing.T) {
	kit := testKit(t)
	kit.Manifest.Engine.Launch.Args = append(kit.Manifest.Engine.Launch.Args, "{mmproj}")
	if _, err := Command(kit, "macos-arm64-metal", Values(kit, &Prepared{Dir: "/e"}, 1)); err == nil {
		t.Error("a bare argument without a value must fail, only groups are dropped")
	}
}

func writeTarGz(t *testing.T, path string, entries []tar.Header, bodies map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		h := h
		body := bodies[h.Name]
		h.Size = int64(len(body))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	f.Close()
}

func TestUnpackTarKeepsModesAndLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTarGz(t, arc, []tar.Header{
		{Name: "pkg/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "pkg/server", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "pkg/libx.1.dylib", Typeflag: tar.TypeReg, Mode: 0o644},
		{Name: "pkg/libx.dylib", Typeflag: tar.TypeSymlink, Linkname: "libx.1.dylib"},
	}, map[string]string{"pkg/server": "#!", "pkg/libx.1.dylib": "lib"})
	out := filepath.Join(dir, "out")
	if err := Unpack(arc, out); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(out, "pkg/server"))
	if err != nil || st.Mode()&0o100 == 0 {
		t.Errorf("executable bit lost: %v %v", st, err)
	}
	if target, err := os.Readlink(filepath.Join(out, "pkg/libx.dylib")); err != nil || target != "libx.1.dylib" {
		t.Errorf("symlink not recreated: %q %v", target, err)
	}
}

func TestUnpackRefusesEscapes(t *testing.T) {
	cases := map[string][]tar.Header{
		"dotdot":            {{Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o644}},
		"absolute":          {{Name: "/tmp/evil", Typeflag: tar.TypeReg, Mode: 0o644}},
		"link outside":      {{Name: "x", Typeflag: tar.TypeSymlink, Linkname: "../../etc/passwd"}},
		"link absolute":     {{Name: "x", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
		"link drive root":   {{Name: "x", Typeflag: tar.TypeSymlink, Linkname: `\Windows\win.ini`}},
		"link drive letter": {{Name: "x", Typeflag: tar.TypeSymlink, Linkname: "C:/Windows/win.ini"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc := filepath.Join(dir, "a.tar.gz")
			writeTarGz(t, arc, entries, nil)
			if err := Unpack(arc, filepath.Join(dir, "out")); err == nil {
				t.Error("escape accepted")
			}
		})
	}
}

func TestUnpackZipRefusesEscapes(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.zip")
	f, _ := os.Create(arc)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../evil.txt")
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	if err := Unpack(arc, filepath.Join(dir, "out")); err == nil {
		t.Error("zip escape accepted")
	}
}
