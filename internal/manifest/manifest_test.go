package manifest

import (
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/omk.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFixtureIsValid(t *testing.T) {
	raw := fixture(t)
	m, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(raw, m); err != nil {
		t.Fatalf("valid fixture rejected: %v", err)
	}
	if got := len(m.AllFiles()); got != 4 {
		t.Errorf("AllFiles = %d, want 4", got)
	}
	if got := len(m.FilesFor("macos-arm64-metal")); got != 3 {
		t.Errorf("FilesFor = %d, want 3", got)
	}
}

func TestInvalidManifests(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"newer spec version", `omk: "0.1"`, `omk: "0.2"`, "update omk"},
		{"bad hash", "sha256: 1111111111111111111111111111111111111111111111111111111111111111", "sha256: nothex", "/model/files/0/sha256"},
		{"path escapes the kit", "file: model/test.gguf", "file: model/../../etc/passwd", "/model/files/0/file"},
		{"absolute path", "file: model/test.gguf", "file: /etc/passwd", "/model/files/0/file"},
		{"unknown platform shape", "macos-arm64-metal:\n      assets", "mac:\n      assets", `key "mac"`},
		{"short context for text", "context: 16384", "context: 8192", "at least 16384"},
		{"default level missing", "default: low", "default: high", "not one of"},
		{"no weights", "role: weights", "role: other", "weights"},
		{"bad engine kind", "kind: binary", "kind: docker", "/engine/kind"},
		{"unsupported archive", "llama-b1-bin-macos-arm64.tar.gz", "llama-b1-bin-macos-arm64.tar.xz", "not a supported archive"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw := []byte(strings.Replace(string(fixture(t)), c.from, c.to, 1))
			m, err := Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			err = Validate(raw, m)
			if err == nil {
				t.Fatal("accepted an invalid manifest")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not mention %q", err, c.want)
			}
		})
	}
}

func TestPythonKindRules(t *testing.T) {
	raw := strings.Replace(string(fixture(t)), "kind: binary", "kind: python", 1)
	m, _ := Parse([]byte(raw))
	err := Validate([]byte(raw), m)
	if err == nil || !strings.Contains(err.Error(), "role python") {
		t.Fatalf("python kit without an interpreter accepted: %v", err)
	}
}

func TestSetFileEntryKeepsComments(t *testing.T) {
	raw := fixture(t)
	f := File{File: "model/test.gguf", Role: "weights", URL: "https://example.org/x", SHA256: strings.Repeat("a", 64), Size: 99}
	out, err := SetFileEntry(raw, "$.model.files[0]", f)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "# A valid kit used by the tests.") {
		t.Error("comment lost")
	}
	m, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Model.Files[0]; got.SHA256 != f.SHA256 || got.Size != 99 || got.URL != f.URL {
		t.Errorf("entry not rewritten: %+v", got)
	}
	if m.Model.Files[1].SHA256 != strings.Repeat("2", 64) {
		t.Error("the other entry changed")
	}
	if err := Validate(out, m); err != nil {
		t.Errorf("rewritten manifest invalid: %v", err)
	}
}

func TestSetFileEntryPlatformKeyWithDashes(t *testing.T) {
	f := File{File: "engine/macos-arm64-metal/llama-b1-bin-macos-arm64.tar.gz", SHA256: strings.Repeat("b", 64), Size: 1}
	out, err := SetFileEntry(fixture(t), "$.engine.platforms.'macos-arm64-metal'.assets[0]", f)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := Parse(out)
	if m.Engine.Platforms["macos-arm64-metal"].Assets[0].SHA256 != f.SHA256 {
		t.Error("asset not rewritten")
	}
}

func sampleResult(machine string) Result {
	return Result{
		Platform: "macos-arm64-metal", Machine: machine, OS: "macOS 26.2", Engine: "b1", Context: 16384,
		Results: ResultSet{
			Short:  PromptResult{PromptTokens: 130, PromptTPS: 100, Generated: 512, GenerationTPS: 20},
			Medium: PromptResult{PromptTokens: 4100, PromptTPS: 300, Generated: 512, GenerationTPS: 19},
			Long:   PromptResult{PromptTokens: 14200, PromptTPS: 250, Generated: 512, GenerationTPS: 17},
		},
		PeakMemoryGB: 9.5, Date: "2026-12-12", TestedBy: "Tester", Fingerprint: strings.Repeat("c", 64),
	}
}

func TestAppendResultCreatesAndExtendsList(t *testing.T) {
	raw := fixture(t)
	once, err := AppendResult(raw, sampleResult("Apple M2 Pro, 32 GB"))
	if err != nil {
		t.Fatal(err)
	}
	twice, err := AppendResult(once, sampleResult("Apple M4, 16 GB"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(twice)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(twice, m); err != nil {
		t.Fatalf("manifest with results invalid: %v\n%s", err, twice)
	}
	if len(m.TestedOn) != 2 || m.TestedOn[1].Machine != "Apple M4, 16 GB" {
		t.Fatalf("tested_on = %+v", m.TestedOn)
	}
	if m.TestedOn[0].Results.Long.PromptTokens != 14200 {
		t.Error("prompt results lost")
	}
	if !strings.Contains(string(twice), "# A valid kit used by the tests.") {
		t.Error("comment lost")
	}
	if strings.Count(string(twice), "tested_on:") != 1 {
		t.Error("tested_on key duplicated")
	}
}

func TestAppendResultReplacesEmptyList(t *testing.T) {
	raw := append(fixture(t), []byte("\ntested_on: []\n")...)
	out, err := AppendResult(raw, sampleResult("Apple M2 Pro, 32 GB"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(m.TestedOn) != 1 {
		t.Fatalf("tested_on = %d lines", len(m.TestedOn))
	}
}

func TestDropResults(t *testing.T) {
	raw := []byte(`omk: "0.1"
name: k
# a comment the author keeps
recipe:
  context: 16384

tested_on:
  - platform: a
    machine: M1
    engine: b1
    context: 16384
    results:
      short: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
      medium: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
      long: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
    peak_memory_gb: 1
    date: "2026-12-12"
    tested_by: Jo
    fingerprint: "old"
  - platform: b
    machine: M2
    engine: b1
    context: 16384
    results:
      short: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
      medium: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
      long: { prompt_tokens: 1, prompt_tps: 1, generated: 200, generation_tps: 1 }
    peak_memory_gb: 1
    date: "2026-12-12"
    tested_by: Jo
    fingerprint: "new"

credits:
  kit: Jo
`)
	out, n, err := DropResults(raw, func(r Result) bool { return r.Fingerprint == "new" })
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("dropped %d", n)
	}
	m, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.TestedOn) != 1 || m.TestedOn[0].Machine != "M2" {
		t.Errorf("kept %+v", m.TestedOn)
	}
	if m.Credits["kit"] != "Jo" || !strings.Contains(string(out), "# a comment the author keeps") {
		t.Errorf("the rest of the manifest must stay:\n%s", out)
	}

	same, n, _ := DropResults(raw, func(Result) bool { return true })
	if n != 0 || string(same) != string(raw) {
		t.Error("nothing to drop leaves the manifest untouched")
	}
}
