package kitbuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

func write(t *testing.T, dir, rel string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScaffoldLlamaCpp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My-Model-Q4_K_M")
	for _, f := range []string{
		"model/My-Model-Q4_K_M-00001-of-00002.gguf",
		"model/My-Model-Q4_K_M-00002-of-00002.gguf",
		"model/mmproj-BF16.gguf",
		"model/LICENSE",
		"model/.DS_Store",
		"engine/macos-arm64-metal/llama-b12977-bin-macos-arm64.tar.gz",
	} {
		write(t, dir, f)
	}
	raw, err := Scaffold(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(raw)
	if err != nil {
		t.Fatalf("scaffold is not valid YAML: %v\n%s", err, raw)
	}
	if m.Name != "My-Model-Q4_K_M" {
		t.Errorf("name = %q", m.Name)
	}
	roles := map[string]string{}
	for _, f := range m.Model.Files {
		roles[f.File] = f.Role
	}
	want := map[string]string{
		"model/My-Model-Q4_K_M-00001-of-00002.gguf": "weights",
		"model/My-Model-Q4_K_M-00002-of-00002.gguf": "weights-part",
		"model/mmproj-BF16.gguf":                    "mmproj",
		"model/LICENSE":                             "license",
	}
	if len(roles) != len(want) {
		t.Errorf("files = %v, want %v (hidden files left out)", roles, want)
	}
	for f, r := range want {
		if roles[f] != r {
			t.Errorf("%s: role %q, want %q", f, roles[f], r)
		}
	}
	if m.Engine.Name != "llama.cpp" || m.Engine.Tested != "b12977" {
		t.Errorf("engine = %s %s", m.Engine.Name, m.Engine.Tested)
	}
	if got := m.Engine.Launch.Command; len(got) != 1 || got[0] != "{engine}/llama-b12977/llama-server" {
		t.Errorf("command = %v", got)
	}
	if a := m.Engine.Platforms["macos-arm64-metal"].Assets[0]; a.URL != "https://github.com/ggml-org/llama.cpp/releases/download/b12977/llama-b12977-bin-macos-arm64.tar.gz" {
		t.Errorf("an official llama.cpp build gets its url: %q", a.URL)
	}
	if m.Credits["engine"] != "ggml-org" {
		t.Errorf("credits.engine = %q", m.Credits["engine"])
	}
	if len(Todos(raw)) != 4 {
		t.Errorf("TODO lines: %v", Todos(raw))
	}
	if !strings.Contains(string(raw), TODO) {
		t.Error("what only the author knows must be left as TODO")
	}
}

func TestScaffoldLeavesTheWeightsToTheAuthor(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kit")
	for _, f := range []string{
		"model/a-table.gguf",
		"model/main-00001-of-00002.gguf",
		"model/main-00002-of-00002.gguf",
		"engine/macos-arm64-metal/example-engine-1.0.tar.gz",
	} {
		write(t, dir, f)
	}
	raw, err := Scaffold(dir)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(raw)
	if err != nil {
		t.Fatalf("scaffold is not valid YAML: %v\n%s", err, raw)
	}
	want := map[string]string{
		"model/a-table.gguf":             TODO,
		"model/main-00001-of-00002.gguf": TODO,
		"model/main-00002-of-00002.gguf": "weights-part",
	}
	for _, f := range m.Model.Files {
		if f.Role != want[f.File] {
			t.Errorf("%s: role %q, want %q (two files could be the main one: the author says which)", f.File, f.Role, want[f.File])
		}
	}
}

func TestScaffoldNeedsFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Scaffold(dir); err == nil {
		t.Error("a folder with no model/ must be refused")
	}
	write(t, dir, "model/m.gguf")
	if _, err := Scaffold(dir); err == nil {
		t.Error("a folder with no engine/<platform>/ must be refused")
	}
}

func kit() *manifest.Manifest {
	return &manifest.Manifest{
		Name: "My-Model-Q4_K_M",
		Model: manifest.Model{
			Repo: "acme/My-Model", License: "apache-2.0", Type: []string{"text"},
			Quantization: &manifest.Quantization{By: "Quant Co", Repo: "quantco/My-Model-GGUF", Variant: "Q4_K_M",
				Revision: "0123456789012345678901234567890123456789"},
			Files: []manifest.File{
				{File: "model/m.gguf", Role: "weights", Size: 4_000_000_000,
					URL: "https://huggingface.co/quantco/My-Model-GGUF/resolve/0123456789012345678901234567890123456789/m.gguf"},
				{File: "model/mmproj.gguf", Role: "mmproj", Size: 900_000_000},
				{File: "model/LICENSE", Role: "license", Size: 10_000},
			},
		},
		Engine: manifest.Engine{
			Name: "llama.cpp", Kind: manifest.KindBinary, Tested: "b12977",
			Release: "https://github.com/ggml-org/llama.cpp/releases/tag/b12977",
			Platforms: map[string]manifest.Platform{
				"macos-arm64-metal": {Assets: []manifest.File{{File: "engine/macos-arm64-metal/a.tar.gz", Size: 100_000_000}}},
			},
		},
		Requires: map[string]manifest.Requirement{"macos-arm64-metal": {MemoryGB: 16, OS: "14"}},
		Recipe:   manifest.Recipe{Context: 16384, Sampling: map[string]any{"temperature": 0.7}},
		Credits:  map[string]string{"model": "Acme", "quantization": "Quant Co", "engine": "ggml-org", "kit": "Jo"},
	}
}

func TestCheck(t *testing.T) {
	if f := Check(kit()); len(f.Problems) > 0 || len(f.Warnings) > 0 {
		t.Errorf("a complete kit: %+v", f)
	}

	m := kit()
	m.Model.Files = m.Model.Files[:2]
	if f := Check(m); len(f.Problems) != 0 || len(f.Warnings) != 1 {
		t.Errorf("apache-2.0 with no license file is a warning for the publisher: %+v", f)
	}
	m.Model.License = "other"
	if f := Check(m); len(f.Problems) != 0 || len(f.Warnings) != 1 {
		t.Errorf("an unknown license with no file is the author's call: %+v", f)
	}

	m = kit()
	delete(m.Credits, "kit")
	if f := Check(m); len(f.Problems) != 1 {
		t.Errorf("missing credits.kit: %+v", f)
	}

	m = kit()
	m.Model.Files[0].URL = "https://huggingface.co/quantco/My-Model-GGUF/resolve/main/m.gguf"
	if f := Check(m); len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], `"main"`) {
		t.Errorf("a url on main must be flagged: %+v", f)
	}
}

func TestCard(t *testing.T) {
	m := kit()
	m.Model.Capabilities = []string{"vision", "tools"}
	card := Card(m, "acme/My-Model-Q4_K_M-OMK")
	if !strings.Contains(card, "| Capabilities | vision, tools |") {
		t.Errorf("capabilities missing:\n%s", card)
	}
	for _, want := range []string{
		"Runs on: Apple Silicon · 16 GB+ · macOS 14+",
		"omk run acme/My-Model-Q4_K_M-OMK",
		"It downloads the kit (5.0 GB)",
		"Q4_K_M by Quant Co, 4.0 GB, plus the 900.0 MB vision projector",
		"at revision `012345678901`",
		"- **Quantization**: Quant Co",
		"| License | [apache-2.0](model/LICENSE) (model)",
	} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
	if strings.Contains(Card(m, ""), "omk run") {
		t.Error("no run name, no command")
	}
}

func TestWriteCardKeepsTheAuthorsText(t *testing.T) {
	m := kit()
	first, ok, err := WriteCard("", m, "acme/x-OMK", false)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, want := range []string{"license: apache-2.0", "base_model: quantco/My-Model-GGUF", "- omk", "- gguf", "- llama.cpp"} {
		if !strings.Contains(first, want) {
			t.Errorf("metadata lacks %q:\n%s", want, first)
		}
	}

	// The author adds a tag and a line of their own; a new build keeps both.
	edited := strings.Replace(first, "tags:\n", "tags:\n  - mine\n", 1) + "\nCreated using My Model by Acme.\n"
	m.Recipe.Context = 32768
	second, ok, err := WriteCard(edited, m, "acme/x-OMK", false)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	for _, want := range []string{"- mine", "Created using My Model by Acme.", "context 32768"} {
		if !strings.Contains(second, want) {
			t.Errorf("rewritten card lacks %q:\n%s", want, second)
		}
	}
	if strings.Count(second, cardStart) != 1 || strings.Count(second, "\n  - omk\n") != 1 {
		t.Errorf("generated part or tag duplicated:\n%s", second)
	}

	// A README written by hand is never overwritten unless asked.
	hand := "# My notes\n"
	if out, ok, _ := WriteCard(hand, m, "", false); ok || out != hand {
		t.Error("a hand-written README must be left alone")
	}
	if out, ok, _ := WriteCard(hand, m, "", true); !ok || strings.Contains(out, "My notes") {
		t.Error("--card replaces it")
	}
}

func TestAttribution(t *testing.T) {
	m := kit()
	m.Model.Files = append(m.Model.Files, manifest.File{File: "model/NOTICE", Role: "notice"})
	if f := Check(m); len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], "credits.attribution") {
		t.Errorf("a notice file with no attribution: %+v", f)
	}
	m.Credits["attribution"] = "Created using My Model by Acme."
	if f := Check(m); len(f.Warnings) != 0 {
		t.Errorf("attribution given: %+v", f)
	}
	card := Card(m, "")
	i, j := strings.Index(card, "## Credits"), strings.Index(card, "Created using My Model by Acme.")
	if i < 0 || j < i {
		t.Errorf("the attribution belongs under Credits:\n%s", card)
	}

	m = kit()
	m.Model.License = "llama3.1"
	if f := Check(m); len(f.Warnings) != 1 || !strings.Contains(f.Warnings[0], "Built with Llama") {
		t.Errorf("llama with no attribution: %+v", f)
	}
}

func TestCardLicenseOther(t *testing.T) {
	m := kit()
	m.Model.License = "lfm1.0"
	out, _, err := WriteCard("", m, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "license: other\n") || !strings.Contains(out, "license_name: lfm1.0\n") {
		t.Errorf("a license the Hub does not know is other plus its name:\n%s", out)
	}
}
