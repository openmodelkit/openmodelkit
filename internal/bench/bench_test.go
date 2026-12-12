package bench

import (
	"bytes"
	"os"
	"strings"
	"testing"

	openmodelkit "github.com/openmodelkit/openmodelkit"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

func kit(t *testing.T) *manifest.Manifest {
	k, err := manifest.Load("../manifest/testdata")
	if err != nil {
		t.Fatal(err)
	}
	return k.Manifest
}

func TestPromptsAreEmbedded(t *testing.T) {
	ps := Prompts()
	if len(ps) != 3 || ps[0].Name != "short" || ps[2].Name != "long" {
		t.Fatal("wrong prompt order")
	}
	if len(openmodelkit.PromptLong) < 50000 || !strings.Contains(openmodelkit.PromptMedium, "Darwin") {
		t.Error("prompts not embedded")
	}
}

func TestRequestFields(t *testing.T) {
	f := RequestFields(kit(t), "")
	if f["reasoning_effort"] != "low" || f["top_k"] == nil {
		t.Errorf("default level or sampling missing: %v", f)
	}
	if RequestFields(kit(t), "none")["reasoning_effort"] != "none" {
		t.Error("explicit level not applied")
	}
}

func TestFingerprintStable(t *testing.T) {
	m := kit(t)
	a := Fingerprint(m, "macos-arm64-metal")
	m.Model.Files[0], m.Model.Files[1] = m.Model.Files[1], m.Model.Files[0]
	if b := Fingerprint(m, "macos-arm64-metal"); a != b {
		t.Error("fingerprint depends on file order")
	}
	if a == Fingerprint(m, "windows-x64-cuda12") {
		t.Error("fingerprint ignores the platform's assets")
	}
	raw, _ := os.ReadFile("../manifest/testdata/omk.yaml")
	changed, err := manifest.Parse(bytes.Replace(raw, []byte("context: 16384"), []byte("context: 32768"), 1))
	if err != nil || !bytes.Contains(raw, []byte("context: 16384")) {
		t.Fatalf("fixture: %v", err)
	}
	if Fingerprint(changed, "macos-arm64-metal") == a {
		t.Error("changing the recipe kept the fingerprint")
	}
	same, _ := manifest.Parse(raw)
	if Fingerprint(same, "macos-arm64-metal") != a {
		t.Error("the same manifest gave another fingerprint")
	}
	m.Model.Files[0].SHA256 = strings.Repeat("9", 64)
	if a == Fingerprint(m, "macos-arm64-metal") {
		t.Error("fingerprint ignores a changed file")
	}
}

func TestAcceptance(t *testing.T) {
	m := kit(t)
	good := manifest.Result{
		Platform: "macos-arm64-metal", Machine: "Apple M2 Pro, 32 GB", Engine: "b1", TestedBy: "Tester",
		Fingerprint: Fingerprint(m, "macos-arm64-metal"),
		Results: manifest.ResultSet{
			Short: manifest.PromptResult{Generated: 512}, Medium: manifest.PromptResult{Generated: 512}, Long: manifest.PromptResult{Generated: 512},
		},
	}
	if err := Acceptance(m, good); err != nil {
		t.Fatalf("good result rejected: %v", err)
	}
	bad := good
	bad.TestedBy = ""
	if Acceptance(m, bad) == nil {
		t.Error("nameless result accepted")
	}
	bad = good
	bad.Fingerprint = strings.Repeat("0", 64)
	if Acceptance(m, bad) == nil {
		t.Error("wrong fingerprint accepted")
	}
	bad = good
	bad.Results.Long.Generated = 50
	if Acceptance(m, bad) == nil {
		t.Error("too few generated tokens accepted")
	}
	m.TestedOn = append(m.TestedOn, good)
	if Acceptance(m, good) == nil {
		t.Error("duplicate machine accepted")
	}
}

func TestDegenerate(t *testing.T) {
	if Degenerate(strings.Repeat("!", 2000)) == "" {
		t.Error("a loop of one character passed")
	}
	if Degenerate(strings.Repeat("the cat sat on the mat. ", 200)) == "" {
		t.Error("a repeated sentence passed")
	}
	prose := "Natural selection acts only by taking advantage of slight successive variations; she can never take a great and sudden leap, but must advance by short and sure, though slow steps. " +
		"This principle explains why so many structures are intermediate, why the record of the rocks is broken, and why species seem fixed over the span of a human life, although they change. " +
		"Each of these points will be taken up in turn, with the facts that support it and the difficulties that remain."
	if why := Degenerate(prose); why != "" {
		t.Errorf("prose refused: %s", why)
	}
}

// The conformance vectors published with the specification must match what omk computes.
func TestConformanceVectors(t *testing.T) {
	dir := "../../spec/conformance/fingerprint"
	raw, err := os.ReadFile(dir + "/omk.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"macos-arm64-metal", "windows-x64-cuda12"} {
		c, lines := FingerprintInput(m, p)
		wantC, _ := os.ReadFile(dir + "/" + p + "/canonical.json")
		wantL, _ := os.ReadFile(dir + "/" + p + "/lines.txt")
		wantF, _ := os.ReadFile(dir + "/" + p + "/fingerprint.txt")
		if c != string(wantC) || lines != string(wantL) || Fingerprint(m, p)+"\n" != string(wantF) {
			t.Errorf("%s: omk no longer matches the published conformance vector", p)
		}
	}
}
