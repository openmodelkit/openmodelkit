// Package manifest reads, validates and edits omk.yaml, the manifest of an Open Model Kit.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	openmodelkit "github.com/openmodelkit/openmodelkit"
)

// FileName is the name of the manifest at the root of every kit.
const FileName = "omk.yaml"

// SpecVersion is the version of the specification this code implements.
const SpecVersion = "0.1"

// MinTextContext is the smallest recipe.context a text model may declare (spec §2.6).
const MinTextContext = 16384

// Manifest is the content of omk.yaml.
type Manifest struct {
	// raw is the manifest as written, for what must be read exactly as the author wrote it (the
	// fingerprint, spec §5.3).
	raw []byte

	OMK      string                 `yaml:"omk" json:"omk"`
	Name     string                 `yaml:"name" json:"name"`
	Version  string                 `yaml:"version,omitempty" json:"version,omitempty"`
	Model    Model                  `yaml:"model" json:"model"`
	Engine   Engine                 `yaml:"engine" json:"engine"`
	Requires map[string]Requirement `yaml:"requires,omitempty" json:"requires,omitempty"`
	Recipe   Recipe                 `yaml:"recipe" json:"recipe"`
	TestedOn []Result               `yaml:"tested_on,omitempty" json:"tested_on,omitempty"`
	Credits  map[string]string      `yaml:"credits,omitempty" json:"credits,omitempty"`
}

// Model describes the weights and where they come from.
type Model struct {
	Repo         string            `yaml:"repo" json:"repo"`
	License      string            `yaml:"license" json:"license"`
	Type         []string          `yaml:"type" json:"type"`
	Capabilities []string          `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
	Openness     string            `yaml:"openness,omitempty" json:"openness,omitempty"`
	Quantization *Quantization     `yaml:"quantization,omitempty" json:"quantization,omitempty"`
	Sources      map[string]string `yaml:"sources,omitempty" json:"sources,omitempty"`
	Load         string            `yaml:"load,omitempty" json:"load,omitempty"`
	Files        []File            `yaml:"files" json:"files"`
}

// Quantization names who quantized the weights and exactly which files were used.
type Quantization struct {
	By       string `yaml:"by,omitempty" json:"by,omitempty"`
	Repo     string `yaml:"repo,omitempty" json:"repo,omitempty"`
	Variant  string `yaml:"variant,omitempty" json:"variant,omitempty"`
	Revision string `yaml:"revision,omitempty" json:"revision,omitempty"`
}

// File is one file of the kit: a model file or an engine asset.
type File struct {
	File   string `yaml:"file" json:"file"`
	Role   string `yaml:"role,omitempty" json:"role,omitempty"`
	URL    string `yaml:"url,omitempty" json:"url,omitempty"`
	SHA256 string `yaml:"sha256" json:"sha256"`
	Size   int64  `yaml:"size" json:"size"`
}

// Engine kinds (spec §2.3).
const (
	KindBinary = "binary"
	KindPython = "python"
)

// Engine describes the engine, its release assets per platform and how to start it.
type Engine struct {
	Name       string              `yaml:"name" json:"name"`
	Kind       string              `yaml:"kind" json:"kind"`
	Release    string              `yaml:"release,omitempty" json:"release,omitempty"`
	Compatible string              `yaml:"compatible,omitempty" json:"compatible,omitempty"`
	Tested     string              `yaml:"tested" json:"tested"`
	Platforms  map[string]Platform `yaml:"platforms" json:"platforms"`
	Launch     Launch              `yaml:"launch" json:"launch"`
}

// Platform holds the engine's release assets for one platform, and what differs in its launch.
type Platform struct {
	Assets []File `yaml:"assets" json:"assets"`
	// Command replaces launch.command on this platform (archives lay files out differently).
	Command []string `yaml:"command,omitempty" json:"command,omitempty"`
	// Env adds environment variables on this platform.
	Env map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
}

// Launch says how to start the engine (spec §2.3).
type Launch struct {
	Command []string          `yaml:"command" json:"command"`
	Args    []any             `yaml:"args,omitempty" json:"args,omitempty"`
	Env     map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Ready   Ready             `yaml:"ready" json:"ready"`
	API     string            `yaml:"api" json:"api"`
	UI      string            `yaml:"ui,omitempty" json:"ui,omitempty"`
	Model   string            `yaml:"model,omitempty" json:"model,omitempty"`
}

// Ready says how to know the engine is ready.
type Ready struct {
	HTTP string `yaml:"http" json:"http"`
}

// Requirement is the declared minimum for one platform.
type Requirement struct {
	MemoryGB float64 `yaml:"memory_gb,omitempty" json:"memory_gb,omitempty"`
	VRAMGB   float64 `yaml:"vram_gb,omitempty" json:"vram_gb,omitempty"`
	OS       string  `yaml:"os,omitempty" json:"os,omitempty"`
	Driver   string  `yaml:"driver,omitempty" json:"driver,omitempty"`
}

// Recipe is what the engine is started and called with.
type Recipe struct {
	Context   int            `yaml:"context" json:"context"`
	Args      []string       `yaml:"args,omitempty" json:"args,omitempty"`
	Sampling  map[string]any `yaml:"sampling,omitempty" json:"sampling,omitempty"`
	Reasoning *Reasoning     `yaml:"reasoning,omitempty" json:"reasoning,omitempty"`
}

// Reasoning lists the reasoning levels and the request fields that select each one.
type Reasoning struct {
	Default string                    `yaml:"default" json:"default"`
	Levels  map[string]map[string]any `yaml:"levels" json:"levels"`
}

// Result is one tested_on line (spec §5.3).
type Result struct {
	Platform     string    `yaml:"platform" json:"platform"`
	Machine      string    `yaml:"machine" json:"machine"`
	OS           string    `yaml:"os,omitempty" json:"os,omitempty"`
	Engine       string    `yaml:"engine" json:"engine"`
	Context      int       `yaml:"context" json:"context"`
	Results      ResultSet `yaml:"results" json:"results"`
	PeakMemoryGB float64   `yaml:"peak_memory_gb" json:"peak_memory_gb"`
	PeakVRAMGB   float64   `yaml:"peak_vram_gb,omitempty" json:"peak_vram_gb,omitempty"`
	Date         string    `yaml:"date" json:"date"`
	TestedBy     string    `yaml:"tested_by" json:"tested_by"`
	Fingerprint  string    `yaml:"fingerprint" json:"fingerprint"`
}

// ResultSet holds the three prompt results, in the order they are run.
type ResultSet struct {
	Short  PromptResult `yaml:"short" json:"short"`
	Medium PromptResult `yaml:"medium" json:"medium"`
	Long   PromptResult `yaml:"long" json:"long"`
}

// PromptResult is the measurement of one standard prompt.
type PromptResult struct {
	PromptTokens  int     `yaml:"prompt_tokens" json:"prompt_tokens"`
	PromptTPS     float64 `yaml:"prompt_tps" json:"prompt_tps"`
	Generated     int     `yaml:"generated" json:"generated"`
	GenerationTPS float64 `yaml:"generation_tps" json:"generation_tps"`
}

// Kit is a manifest together with the folder it lives in.
type Kit struct {
	Dir      string
	Manifest *Manifest
	Raw      []byte
}

// Load reads the kit in dir and validates its manifest. dir may also point at omk.yaml itself.
func Load(dir string) (*Kit, error) {
	kit, err := LoadUnchecked(dir)
	if err != nil {
		return nil, err
	}

	if err := Validate(kit.Raw, kit.Manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(kit.Dir, FileName), err)
	}

	return kit, nil
}

// LoadUnchecked reads the manifest without validating it, for tools that fill it in (omk hash).
func LoadUnchecked(dir string) (*Kit, error) {
	if filepath.Base(dir) == FileName {
		dir = filepath.Dir(dir)
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(filepath.Join(abs, FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no %s in %s: not a kit", FileName, abs)
		}
		return nil, err
	}

	m, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(abs, FileName), err)
	}

	return &Kit{Dir: abs, Manifest: m, Raw: raw}, nil
}

// Parse decodes a manifest without validating it.
func Parse(raw []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("not valid YAML: %w", err)
	}
	m.raw = raw
	return &m, nil
}

// Written returns the parts of the manifest at these keys, as written: plain maps, lists and
// values, with no field added or dropped. A missing key gives nil.
func (m *Manifest) Written(keys ...string) any {
	var doc any
	if err := yaml.Unmarshal(m.raw, &doc); err != nil {
		return nil
	}
	for _, k := range keys {
		obj, ok := doc.(map[string]any)
		if !ok {
			return nil
		}
		doc = obj[k]
	}
	return doc
}

var schemaOnce = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(openmodelkit.Schema))
	if err != nil {
		return nil, err
	}
	const url = "https://openmodelkit.org/schema/omk-0.1.schema.json"
	c := jsonschema.NewCompiler()
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url)
})

func schema() (*jsonschema.Schema, error) { return schemaOnce() }

// Validate checks the raw manifest against the schema, then the rules the schema cannot express.
func Validate(raw []byte, m *Manifest) error {
	if m.OMK != SpecVersion {
		if m.OMK == "" {
			return fmt.Errorf("no omk field: this is not an Open Model Kit manifest")
		}
		return fmt.Errorf("this kit uses Open Model Kit specification %s, and this omk reads %s: update omk to use it", m.OMK, SpecVersion)
	}
	asJSON, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return fmt.Errorf("not valid YAML: %w", err)
	}

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(asJSON))
	if err != nil {
		return err
	}

	s, err := schema()
	if err != nil {
		return fmt.Errorf("schema: %w", err)
	}

	if err := s.Validate(instance); err != nil {
		return fmt.Errorf("does not match the schema:\n%s", schemaError(err))
	}

	return check(m)
}

func schemaError(err error) string {
	var v *jsonschema.ValidationError
	if errors.As(err, &v) {
		printer := message.NewPrinter(language.English)
		var lines []string
		var walk func(e *jsonschema.ValidationError, loc []string)
		walk = func(e *jsonschema.ValidationError, loc []string) {
			// propertyNames errors carry a wrong instance location (jsonschema v6.0.3 reuses the
			// slice): name the offending key instead.
			if pn, ok := e.ErrorKind.(*kind.PropertyNames); ok {
				for _, c := range leaves(e) {
					lines = append(lines, fmt.Sprintf("  key %q: %s", pn.Property, c.ErrorKind.LocalizedString(printer)))
				}
				return
			}
			if len(e.InstanceLocation) >= len(loc) {
				loc = append([]string(nil), e.InstanceLocation...)
			}
			if len(e.Causes) == 0 {
				lines = append(lines, fmt.Sprintf("  /%s: %s", strings.Join(loc, "/"), e.ErrorKind.LocalizedString(printer)))
				return
			}
			for _, c := range e.Causes {
				walk(c, loc)
			}
		}
		walk(v, nil)
		sort.Strings(lines)
		return strings.Join(dedupe(lines), "\n")
	}
	return "  " + err.Error()
}

func dedupe(in []string) []string {
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// check enforces the rules of the spec that the JSON Schema cannot express.
func check(m *Manifest) error {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	problems = append(problems, checkSafety(m)...)

	weights := 0
	for _, f := range m.Model.Files {
		if f.Role == "weights" {
			weights++
		}
	}
	if weights != 1 {
		add("model.files must have exactly one file with role weights (has %d)", weights)
	}

	if contains(m.Model.Type, "text") && m.Recipe.Context < MinTextContext {
		add("recipe.context is %d: a text model needs at least %d (spec §2.6)", m.Recipe.Context, MinTextContext)
	}

	if r := m.Recipe.Reasoning; r != nil {
		if _, ok := r.Levels[r.Default]; !ok {
			add("recipe.reasoning.default %q is not one of recipe.reasoning.levels", r.Default)
		}
	}

	seen := map[string]bool{}
	for _, f := range m.AllFiles() {
		if seen[f.File] {
			add("file %s is listed twice", f.File)
		}
		seen[f.File] = true
	}

	for name, p := range m.Engine.Platforms {
		if m.Engine.Kind == KindPython {
			pythons := 0
			for _, a := range p.Assets {
				if a.Role == "python" {
					pythons++
				} else if !strings.HasSuffix(a.File, ".whl") {
					add("engine.platforms.%s: %s is neither the python interpreter nor a wheel", name, a.File)
				}
			}
			if pythons != 1 {
				add("engine.platforms.%s needs exactly one asset with role python (has %d)", name, pythons)
			}
		} else {
			for _, a := range p.Assets {
				if !IsArchive(a.File) {
					add("engine.platforms.%s: %s is not a supported archive (.tar.gz, .tgz, .tar, .zip)", name, a.File)
				}
			}
		}
	}

	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	return nil
}

// IsArchive says whether a binary engine asset is in a format omk unpacks.
func IsArchive(name string) bool {
	n := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tgz", ".tar", ".zip"} {
		if strings.HasSuffix(n, ext) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// AllFiles lists every model file and every engine asset of every platform.
func (m *Manifest) AllFiles() []File {
	files := append([]File{}, m.Model.Files...)
	for _, name := range m.PlatformNames() {
		files = append(files, m.Engine.Platforms[name].Assets...)
	}
	return files
}

// FilesFor lists the model files and the engine assets of one platform: what running it needs.
func (m *Manifest) FilesFor(platform string) []File {
	files := append([]File{}, m.Model.Files...)
	return append(files, m.Engine.Platforms[platform].Assets...)
}

// PlatformNames returns the kit's platforms, sorted.
func (m *Manifest) PlatformNames() []string {
	names := make([]string, 0, len(m.Engine.Platforms))
	for n := range m.Engine.Platforms {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// FileByRole returns the first model file with that role.
func (m *Manifest) FileByRole(role string) (File, bool) {
	for _, f := range m.Model.Files {
		if f.Role == role {
			return f, true
		}
	}
	return File{}, false
}

// Path returns the absolute path of a kit file.
func (k *Kit) Path(rel string) string {
	return filepath.Join(k.Dir, filepath.FromSlash(rel))
}

func leaves(v *jsonschema.ValidationError) []*jsonschema.ValidationError {
	if len(v.Causes) == 0 {
		return []*jsonschema.ValidationError{v}
	}
	var out []*jsonschema.ValidationError
	for _, c := range v.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}
