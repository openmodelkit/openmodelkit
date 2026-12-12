package bench

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	openmodelkit "github.com/openmodelkit/openmodelkit"
	"github.com/openmodelkit/openmodelkit/internal/engine"
	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// MaxTokens is the output length of every test prompt (spec §5.1).
const MaxTokens = 512

// MinGenerated is the fewest generated tokens for a prompt result to be valid (spec §5.2).
const MinGenerated = 128

// Prompt is one of the three standard prompts.
type Prompt struct {
	Name string
	Text string
}

// Prompts returns the standard prompts in the order they run.
func Prompts() []Prompt {
	return []Prompt{
		{"short", openmodelkit.PromptShort},
		{"medium", openmodelkit.PromptMedium},
		{"long", openmodelkit.PromptLong},
	}
}

// Events reports progress to the user interface.
type Events interface {
	Step(format string, args ...any)
	PromptDone(name string, r manifest.PromptResult, m *Measure)
}

// Run executes the procedure and returns a tested_on line without tested_by.
func Run(ctx context.Context, s *store.Store, kit *manifest.Kit, platform string, info *machine.Info,
	prepared *engine.Prepared, ev Events, echo io.Writer) (*manifest.Result, error) {

	m := kit.Manifest
	extra := RequestFields(m, "")
	var results [3]manifest.PromptResult
	var peakRAM, peakVRAM int64

	for i, p := range Prompts() {
		ev.Step("%s prompt: starting the engine", p.Name)
		run, err := engine.Start(ctx, s, kit, platform, prepared, engine.Options{Echo: echo})
		if err != nil {
			return nil, err
		}
		result, measure, err := measureOne(ctx, run, m, p, extra, ev)
		run.Stop()
		ram, vram := run.Group.Peak()
		if ram > peakRAM {
			peakRAM = ram
		}
		if vram > peakVRAM {
			peakVRAM = vram
		}
		if err != nil {
			return nil, fmt.Errorf("%s prompt: %w (engine log: %s)", p.Name, err, run.LogPath)
		}
		ev.PromptDone(p.Name, result, measure)
		results[i] = result
	}

	r := &manifest.Result{
		Platform:     platform,
		Machine:      info.Description(),
		OS:           info.OSName,
		Engine:       m.Engine.Tested,
		Context:      m.Recipe.Context,
		Results:      manifest.ResultSet{Short: results[0], Medium: results[1], Long: results[2]},
		PeakMemoryGB: round(float64(peakRAM)/machine.GiB, 1),
		Date:         time.Now().Format("2006-01-02"),
		Fingerprint:  Fingerprint(m, platform),
	}
	if peakVRAM > 0 {
		r.PeakVRAMGB = round(float64(peakVRAM)/machine.GiB, 1)
	}
	return r, nil
}

func measureOne(ctx context.Context, run *engine.Running, m *manifest.Manifest, p Prompt, extra map[string]any,
	ev Events) (manifest.PromptResult, *Measure, error) {

	req := Request{Model: m.Engine.Launch.Model, Extra: extra}
	ev.Step("%s prompt: warm-up", p.Name)
	if err := Warmup(ctx, run.API, req); err != nil {
		return manifest.PromptResult{}, nil, err
	}

	ev.Step("%s prompt: measuring", p.Name)
	req.Prompt, req.MaxTokens = p.Text, MaxTokens
	meas, err := Stream(ctx, run.API, req)
	if err != nil {
		return manifest.PromptResult{}, nil, err
	}
	if !meas.FromUsage || meas.PromptTokens == 0 {
		return manifest.PromptResult{}, meas, fmt.Errorf("the engine did not report token usage, so prompt speed cannot be measured")
	}
	if meas.GeneratedTokens < MinGenerated {
		return manifest.PromptResult{}, meas, fmt.Errorf("only %d tokens generated, at least %d are needed for a valid result",
			meas.GeneratedTokens, MinGenerated)
	}
	if meas.Generation <= 0 {
		return manifest.PromptResult{}, meas, fmt.Errorf("generation time could not be measured")
	}
	if why := Degenerate(meas.Text); why != "" {
		return manifest.PromptResult{}, meas, fmt.Errorf("the answer to the %s prompt %s: the recipe or the chat template is probably wrong, so the result is not valid", p.Name, why)
	}
	return manifest.PromptResult{
		PromptTokens:  meas.PromptTokens,
		PromptTPS:     round(float64(meas.PromptTokens)/meas.TimeToFirstToken.Seconds(), 1),
		Generated:     meas.GeneratedTokens,
		GenerationTPS: round(float64(meas.GeneratedTokens-1)/meas.Generation.Seconds(), 1),
	}, meas, nil
}

// RequestFields returns what the recipe adds to every request: its sampling, and the fields that
// select a reasoning level ("" = the default level).
func RequestFields(m *manifest.Manifest, level string) map[string]any {
	out := map[string]any{}
	for k, v := range m.Recipe.Sampling {
		out[k] = v
	}
	if r := m.Recipe.Reasoning; r != nil {
		if level == "" {
			level = r.Default
		}
		for k, v := range r.Levels[level] {
			out[k] = v
		}
	}
	return out
}

// Fingerprint is spec §5.3: the SHA-256 of the lines "<sha256>  <file>" of the model files and the
// platform's engine assets, sorted by file, followed by the line "recipe  <sha256>", the hash of
// how the engine is run: recipe, engine.launch, and the platform's command and env, as written in
// the manifest, as canonical JSON (RFC 8785). Lines are joined with "\n", with no newline at the
// end. Changing a file or the way the kit is run makes earlier results no longer match.
func Fingerprint(m *manifest.Manifest, platform string) string {
	files := m.FilesFor(platform)
	sort.Slice(files, func(i, j int) bool { return files[i].File < files[j].File })
	lines := make([]string, 0, len(files)+1)
	for _, f := range files {
		lines = append(lines, f.SHA256+"  "+f.File)
	}
	how := map[string]any{
		"recipe":  m.Written("recipe"),
		"launch":  m.Written("engine", "launch"),
		"command": m.Written("engine", "platforms", platform, "command"),
		"env":     m.Written("engine", "platforms", platform, "env"),
	}
	lines = append(lines, "recipe  "+canonicalHash(how))
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// canonicalHash hashes v as canonical JSON (RFC 8785): object keys sorted, no spaces, and no HTML
// escaping of < > & (Go's default). The values a manifest holds are strings, integers, decimals,
// booleans, lists and objects, which Go then writes as RFC 8785 does.
func canonicalHash(v any) string {
	sum := sha256.Sum256(canonicalJSON(v))
	return hex.EncodeToString(sum[:])
}

func canonicalJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(normalize(v))
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// FingerprintInput returns what Fingerprint hashes, for conformance vectors: the canonical JSON of
// how the kit is run, and the lines whose SHA-256 is the fingerprint.
func FingerprintInput(m *manifest.Manifest, platform string) (canonical string, lines string) {
	files := m.FilesFor(platform)
	sort.Slice(files, func(i, j int) bool { return files[i].File < files[j].File })
	var out []string
	for _, f := range files {
		out = append(out, f.SHA256+"  "+f.File)
	}
	how := map[string]any{
		"recipe":  m.Written("recipe"),
		"launch":  m.Written("engine", "launch"),
		"command": m.Written("engine", "platforms", platform, "command"),
		"env":     m.Written("engine", "platforms", platform, "env"),
	}
	c := canonicalJSON(how)
	out = append(out, "recipe  "+canonicalHash(how))
	return string(c), strings.Join(out, "\n")
}

// normalize turns YAML maps with non-string keys into string-keyed maps, so they encode as JSON.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalize(e)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[fmt.Sprint(k)] = normalize(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalize(e)
		}
		return out
	}
	return v
}

// Degenerate says how an answer is broken, or "": a model that repeats itself (a wrong template or
// sampling often loops on a few characters) or writes no readable text. Speed measured on such an
// answer says nothing about the kit (spec §5.2). Normal prose compresses about three times; a loop
// compresses far more.
func Degenerate(text string) string {
	t := strings.TrimSpace(text)
	if len(t) < 200 {
		return "" // too short to judge; MinGenerated already asks for enough tokens
	}
	if !utf8.ValidString(t) {
		return "is not valid text"
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(t))
	_ = zw.Close()
	if ratio := float64(len(t)) / float64(buf.Len()); ratio > 12 {
		return fmt.Sprintf("repeats itself (it compresses %.0f times; prose compresses about 3)", ratio)
	}
	return ""
}

func round(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

// Acceptance applies the automatic rules of spec §5.4 to a proposed result.
func Acceptance(m *manifest.Manifest, r manifest.Result) error {
	if r.TestedBy == "" {
		return fmt.Errorf("the result has no tested_by name")
	}
	if _, ok := m.Engine.Platforms[r.Platform]; !ok {
		return fmt.Errorf("the kit has no platform %s", r.Platform)
	}
	if r.Fingerprint != Fingerprint(m, r.Platform) {
		return fmt.Errorf("the fingerprint does not match the kit's files")
	}
	for _, p := range []manifest.PromptResult{r.Results.Short, r.Results.Medium, r.Results.Long} {
		if p.Generated < MinGenerated {
			return fmt.Errorf("a prompt generated fewer than %d tokens", MinGenerated)
		}
	}
	for _, t := range m.TestedOn {
		if t.Platform == r.Platform && t.Machine == r.Machine && t.Engine == r.Engine {
			return fmt.Errorf("this platform and machine are already listed with engine %s", r.Engine)
		}
	}
	return nil
}
