package kitbuild

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

// The generated part of a model card sits between these lines; whatever the author writes outside
// them is kept when the card is written again.
const (
	cardStart = "<!-- omk:start -->"
	cardEnd   = "<!-- omk:end -->"
)

// Tag is the tag every kit carries on hosts whose pages have tags (spec §7).
const Tag = "omk"

const installLine = "curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh"

// Card writes the model card's generated part from the manifest: only what the manifest says and
// what was measured. runName is the name people run the kit by; empty leaves the commands out.
func Card(m *manifest.Manifest, runName string) string {
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w("%s", cardStart)
	if line := RunsOn(m); line != "" {
		w("Runs on: %s", line)
		w("")
	}
	w("# %s", m.Name)
	w("")
	w("An [Open Model Kit](https://github.com/openmodelkit/openmodelkit): %s, with the exact engine it was tested on (%s, official release, unmodified), the recipe to run it, and the measurements.",
		whatModel(m), engineLabel(m))
	if runName != "" {
		w("")
		w("```bash")
		w("%s", installLine)
		w("omk run %s", runName)
		w("```")
		w("")
		w("It downloads the kit (%s) the first time, then opens a chat in the terminal.", ui.Bytes(downloadSize(m)))
	}

	w("")
	w("## What is inside")
	w("")
	w("| Part | |")
	w("|---|---|")
	w("| Weights | %s |", weightsLine(m))
	engine := engineLabel(m)
	if m.Engine.Release != "" {
		engine += fmt.Sprintf(", [official release](%s)", m.Engine.Release)
	}
	if len(m.Model.Capabilities) > 0 {
		w("| Capabilities | %s |", strings.Join(m.Model.Capabilities, ", "))
	}
	w("| Engine | %s |", engine)
	w("| Recipe | %s |", recipeLine(m))
	inside := "inside its release archive"
	if m.Engine.Kind == manifest.KindPython {
		inside = "inside its release files"
	}
	license := m.Model.License
	if f, ok := m.FileByRole("license"); ok {
		license = fmt.Sprintf("[%s](%s)", m.Model.License, f.File)
	}
	w("| License | %s (model); the engine's license is %s |", license, inside)

	if len(m.TestedOn) > 0 {
		w("")
		w("## Tested on")
		w("")
		w("| Machine | Engine | Prompt 130 / 4K / 14K tokens (tok/s) | Generation (tok/s) | Peak memory | Date |")
		w("|---|---|---|---|---|---|")
		for _, t := range m.TestedOn {
			r := t.Results
			mem := fmt.Sprintf("%s GB", num(t.PeakMemoryGB))
			if t.PeakVRAMGB > 0 {
				mem += fmt.Sprintf(" (GPU %s GB)", num(t.PeakVRAMGB))
			}
			w("| %s | `%s` | %s / %s / %s | %s / %s / %s | %s | %s |", t.Machine, t.Engine,
				num(r.Short.PromptTPS), num(r.Medium.PromptTPS), num(r.Long.PromptTPS),
				num(r.Short.GenerationTPS), num(r.Medium.GenerationTPS), num(r.Long.GenerationTPS),
				mem, t.Date)
		}
		w("")
		w("Measured with `omk test`, the standard procedure of the spec: three prompts, the engine restarted for each, 512 output tokens.")
	}

	w("")
	w("## Credits")
	w("")
	if a := strings.TrimSpace(m.Credits["attribution"]); a != "" {
		w("%s", a)
		w("")
	}
	for _, k := range []string{"model", "quantization", "engine", "kit"} {
		if v := m.Credits[k]; v != "" {
			w("- **%s**: %s", strings.ToUpper(k[:1])+k[1:], v)
		}
	}
	w("%s", cardEnd)
	return b.String()
}

// WriteCard returns the README with its generated part replaced and its metadata updated. A
// README with no generated part is one the author wrote alone: it is returned unchanged, with
// ok false, so it is never overwritten without being asked.
func WriteCard(existing string, m *manifest.Manifest, runName string, replace bool) (string, bool, error) {
	front, body := splitFront(existing)
	start := strings.Index(body, cardStart)
	end := strings.Index(body, cardEnd)
	card := Card(m, runName)
	switch {
	case existing == "" || replace:
		body = card
	case start >= 0 && end > start:
		body = body[:start] + card + strings.TrimPrefix(body[end+len(cardEnd):], "\n")
	default:
		return existing, false, nil
	}
	if replace {
		front = ""
	}
	meta, err := frontMatter(front, m)
	if err != nil {
		return "", false, err
	}
	return "---\n" + meta + "---\n\n" + body, true, nil
}

// splitFront separates a README's YAML metadata block from its text.
func splitFront(s string) (front, body string) {
	if !strings.HasPrefix(s, "---\n") {
		return "", s
	}
	rest := s[4:]
	i := strings.Index(rest, "\n---\n")
	if i < 0 {
		return "", s
	}
	return rest[:i+1], strings.TrimLeft(rest[i+5:], "\n")
}

// frontMatter keeps the author's metadata and sets what the kit decides: its license, its base
// model, and the tags that find it (the kit's own, and its weights' format and engine).
func frontMatter(front string, m *manifest.Manifest) (string, error) {
	var meta yaml.MapSlice
	if strings.TrimSpace(front) != "" {
		if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
			return "", fmt.Errorf("README.md: its metadata block is not valid YAML: %w", err)
		}
	}
	set := func(key string, value any) {
		for i := range meta {
			if meta[i].Key == key {
				meta[i].Value = value
				return
			}
		}
		meta = append(meta, yaml.MapItem{Key: key, Value: value})
	}
	if m.Model.License != "" {
		license, name := hostLicense(m.Model.License)
		set("license", license)
		if name != "" {
			set("license_name", name)
		}
	}
	if base := baseModel(m); base != "" {
		set("base_model", base)
	}
	var tags []string
	for _, item := range meta {
		if item.Key == "tags" {
			if list, ok := item.Value.([]any); ok {
				for _, t := range list {
					tags = append(tags, fmt.Sprint(t))
				}
			}
		}
	}
	tags = union(tags, kitTags(m)...)
	set("tags", tags)

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out, yaml.IndentSequence(true))
	if err := enc.Encode(meta); err != nil {
		return "", err
	}
	return out.String(), nil
}

func kitTags(m *manifest.Manifest) []string {
	tags := []string{Tag}
	for _, f := range m.Model.Files {
		switch {
		case strings.HasSuffix(f.File, ".gguf"):
			tags = union(tags, "gguf")
		case strings.HasSuffix(f.File, ".safetensors"):
			tags = union(tags, "safetensors")
		}
	}
	name := strings.ToLower(m.Engine.Name)
	for _, e := range []string{"llama.cpp", "mlx", "vllm", "sglang", "stable-diffusion.cpp", "whisper.cpp"} {
		if strings.HasPrefix(name, e) {
			tags = union(tags, e)
		}
	}
	return tags
}

func union(list []string, more ...string) []string {
	seen := map[string]bool{}
	for _, t := range list {
		seen[t] = true
	}
	for _, t := range more {
		if !seen[t] {
			list = append(list, t)
			seen[t] = true
		}
	}
	return list
}

func baseModel(m *manifest.Manifest) string {
	if q := m.Model.Quantization; q != nil && q.Repo != "" {
		return q.Repo
	}
	return m.Model.Repo
}

// RunsOn is the card's first line (spec §2.5): each platform with its declared minimum.
func RunsOn(m *manifest.Manifest) string {
	var parts []string
	for _, p := range m.PlatformNames() {
		bits := []string{platformLabel(p)}
		if r, ok := m.Requires[p]; ok {
			if r.MemoryGB > 0 {
				bits = append(bits, num(r.MemoryGB)+" GB+")
			}
			if r.VRAMGB > 0 {
				bits = append(bits, num(r.VRAMGB)+" GB GPU memory+")
			}
			if r.OS != "" {
				switch {
				case strings.HasPrefix(p, "macos-"):
					bits = append(bits, "macOS "+r.OS+"+")
				case strings.HasPrefix(p, "windows-"):
					bits = append(bits, "Windows "+r.OS+"+")
				}
			}
			if r.Driver != "" {
				bits = append(bits, r.Driver)
			}
		}
		parts = append(parts, strings.Join(bits, " · "))
	}
	return strings.Join(parts, "; ")
}

var backendNames = map[string]string{
	"cuda12": "CUDA 12", "cuda13": "CUDA 13", "vulkan": "Vulkan", "rocm": "ROCm", "sycl": "SYCL",
	"cpu": "CPU",
}

func platformLabel(p string) string {
	parts := strings.SplitN(p, "-", 3)
	if len(parts) != 3 {
		return p
	}
	osName, arch, backend := parts[0], parts[1], parts[2]
	if osName == "macos" && arch == "arm64" {
		return "Apple Silicon"
	}
	label := map[string]string{"macos": "macOS", "linux": "Linux", "windows": "Windows"}[osName]
	if label == "" {
		return p
	}
	label += " " + arch
	if b, ok := backendNames[backend]; ok {
		label += " with " + b
	}
	return label
}

func whatModel(m *manifest.Manifest) string {
	s := "**" + m.Model.Repo + "**"
	if q := m.Model.Quantization; q != nil && q.By != "" {
		s += ", quantized by " + q.By
		if q.Variant != "" {
			s += " (" + q.Variant + ")"
		}
	}
	return s
}

func engineLabel(m *manifest.Manifest) string {
	return fmt.Sprintf("%s `%s`", m.Engine.Name, m.Engine.Tested)
}

func weightsLine(m *manifest.Manifest) string {
	var weights int64
	var extras []string
	for _, f := range m.Model.Files {
		switch f.Role {
		case "weights", "weights-part", "":
			weights += f.Size
		case "mmproj":
			extras = append(extras, "the "+ui.Bytes(f.Size)+" vision projector")
		case "draft":
			extras = append(extras, "the "+ui.Bytes(f.Size)+" draft model")
		}
	}
	var s string
	if q := m.Model.Quantization; q != nil && q.Variant != "" {
		s = q.Variant
		if q.By != "" {
			s += " by " + q.By
		}
		s += ", "
	}
	s += ui.Bytes(weights)
	if len(extras) > 0 {
		s += ", plus " + strings.Join(extras, " and ")
	}
	repo, rev := m.Model.Repo, ""
	if q := m.Model.Quantization; q != nil && q.Repo != "" {
		repo, rev = q.Repo, q.Revision
	}
	if repo != "" {
		link := "https://huggingface.co/" + repo
		if rev != "" {
			link += "/tree/" + rev
		}
		s += fmt.Sprintf(", from [%s](%s)", repo, link)
		if rev != "" {
			short := rev
			if len(short) > 12 {
				short = short[:12]
			}
			s += " at revision `" + short + "`"
		}
	}
	return s
}

func recipeLine(m *manifest.Manifest) string {
	r := m.Recipe
	parts := []string{fmt.Sprintf("context %d", r.Context)}
	keys := make([]string, 0, len(r.Sampling))
	for k := range r.Sampling {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %v", k, r.Sampling[k]))
	}
	s := strings.Join(parts, ", ")
	if r.Reasoning != nil && len(r.Reasoning.Levels) > 0 {
		levels := make([]string, 0, len(r.Reasoning.Levels))
		for l := range r.Reasoning.Levels {
			levels = append(levels, l)
		}
		sort.Strings(levels)
		s += fmt.Sprintf("; reasoning %s (default %s)", strings.Join(levels, ", "), r.Reasoning.Default)
	}
	if len(r.Args) > 0 {
		s += "; arguments `" + strings.Join(r.Args, " ") + "`"
	}
	return s
}

// downloadSize is what a user downloads the first time: the model files and the largest
// platform's engine assets.
func downloadSize(m *manifest.Manifest) int64 {
	var model, engine int64
	for _, f := range m.Model.Files {
		model += f.Size
	}
	for _, p := range m.PlatformNames() {
		var n int64
		for _, a := range m.Engine.Platforms[p].Assets {
			n += a.Size
		}
		if n > engine {
			engine = n
		}
	}
	return model + engine
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Licenses Hugging Face knows by identifier. Any other license is written as "other" with its own
// name, as the Hub asks; the identifier the kit gives is kept as that name.
var hubLicenses = map[string]bool{
	"apache-2.0": true, "mit": true, "afl-3.0": true, "artistic-2.0": true, "bsl-1.0": true,
	"bsd": true, "bsd-2-clause": true, "bsd-3-clause": true, "bsd-3-clause-clear": true,
	"cc0-1.0": true, "cc-by-2.0": true, "cc-by-2.5": true, "cc-by-3.0": true, "cc-by-4.0": true,
	"cc-by-sa-3.0": true, "cc-by-sa-4.0": true, "cc-by-nc-2.0": true, "cc-by-nc-3.0": true,
	"cc-by-nc-4.0": true, "cc-by-nc-sa-4.0": true, "cc-by-nc-nd-4.0": true, "cc-by-nd-4.0": true,
	"openrail": true, "openrail++": true, "creativeml-openrail-m": true, "bigscience-openrail-m": true,
	"bigscience-bloom-rail-1.0": true, "bigcode-openrail-m": true, "gpl": true, "gpl-2.0": true,
	"gpl-3.0": true, "lgpl": true, "lgpl-2.1": true, "lgpl-3.0": true, "agpl-3.0": true,
	"mpl-2.0": true, "epl-2.0": true, "unlicense": true, "wtfpl": true, "isc": true, "zlib": true,
	"llama2": true, "llama3": true, "llama3.1": true, "llama3.2": true, "llama3.3": true,
	"llama4": true, "gemma": true, "other": true,
}

func hostLicense(id string) (license, name string) {
	if hubLicenses[strings.ToLower(id)] {
		return id, ""
	}
	return "other", id
}
