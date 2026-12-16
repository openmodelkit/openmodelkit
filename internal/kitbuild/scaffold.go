// Package kitbuild prepares a kit folder for publishing: a first manifest when there is none, the
// checks a publisher must pass, and the model card written from the manifest.
package kitbuild

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

// TODO marks a value the author must fill in; the schema refuses it, so a manifest that still
// holds one cannot be published.
const TODO = "TODO"

// Todos returns the lines of a manifest that still hold TODO, numbered, for the author to fill in.
func Todos(raw []byte) []string {
	var out []string
	for i, l := range strings.Split(string(raw), "\n") {
		if strings.Contains(l, TODO) {
			out = append(out, fmt.Sprintf("line %d: %s", i+1, strings.TrimSpace(l)))
		}
	}
	return out
}

var (
	splitPart = regexp.MustCompile(`-(\d{5})-of-\d{5}\.[a-z]+$`)
	// llama.cpp names its release archives llama-<tag>-bin-<platform>.<ext>.
	llamaAsset = regexp.MustCompile(`^llama-(.+)-bin-[a-z0-9-]+\.(tar\.gz|tgz|zip)$`)
	// ggml-org's own builds are tagged b<number>; forks tag theirs otherwise.
	ggmlTag = regexp.MustCompile(`^b\d+$`)
)

const ggmlReleases = "https://github.com/ggml-org/llama.cpp/releases"

// Scaffold writes the first manifest of a kit from the files already in its folder: model files
// under model/, engine assets under engine/<platform>/. What the files say is filled in; what only
// the author knows is left as TODO. It returns the manifest's text.
func Scaffold(dir string) ([]byte, error) {
	model, err := listFiles(filepath.Join(dir, "model"))
	if err != nil {
		return nil, fmt.Errorf("a kit keeps its model files in model/: %w", err)
	}
	if len(model) == 0 {
		return nil, fmt.Errorf("model/ is empty: put the model files there first")
	}
	platforms, err := listPlatforms(filepath.Join(dir, "engine"))
	if err != nil {
		return nil, fmt.Errorf("a kit keeps its engine's release assets in engine/<platform>/: %w", err)
	}
	if len(platforms) == 0 {
		return nil, fmt.Errorf("engine/ holds no platform folder: put the engine's release assets in engine/<platform>/ (for example engine/macos-arm64-metal/)")
	}

	name := filepath.Base(dir)
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w("omk: %q", manifest.SpecVersion)
	w("name: %s", name)
	w(`version: "1"`)
	w("")
	w("model:")
	w("  repo: %s  # the original model, as org/name on its host", TODO)
	w("  license: %s  # the license identifier, as the model's host writes it (apache-2.0, mit, ...)", TODO)
	w("  type: [text]")
	w("  openness: open-weights")
	folder := false
	for _, f := range model {
		if strings.HasSuffix(f, ".safetensors") {
			folder = true
		}
	}
	if folder {
		w("  load: folder")
	}
	w("  files:")
	roles := modelRoles(model, folder)
	for _, f := range model {
		w("    - file: model/%s", f)
		if roles[f] == TODO {
			w("      role: %s  # weights for the model's main file; the others: weights-part, draft, other ...", TODO)
		} else {
			w("      role: %s", roles[f])
		}
		w(`      sha256: ""`)
		w("      size: 0")
	}

	w("")
	w("engine:")
	engineName, tag := TODO, TODO
	kind := manifest.KindBinary
	for _, p := range platforms {
		for _, a := range p.assets {
			if m := llamaAsset.FindStringSubmatch(a); m != nil {
				engineName, tag = "llama.cpp", m[1]
			}
			if strings.HasSuffix(a, ".whl") {
				kind = manifest.KindPython
			}
		}
	}
	official := engineName == "llama.cpp" && ggmlTag.MatchString(tag)
	w("  name: %s", engineName)
	w("  kind: %s", kind)
	if official {
		w("  release: %s/tag/%s", ggmlReleases, tag)
	}
	w("  tested: %q", tag)
	w("  platforms:")
	for _, p := range platforms {
		w("    %s:", p.name)
		w("      assets:")
		for _, a := range p.assets {
			w("        - file: engine/%s/%s", p.name, a)
			if kind == manifest.KindPython {
				if strings.HasSuffix(a, ".whl") {
					w("          role: wheel")
				} else {
					w("          role: python")
				}
			}
			if official {
				w("          url: %s/download/%s/%s", ggmlReleases, tag, a)
			} else {
				w("          url: %s  # where the engine's authors published this file", TODO)
			}
			w(`          sha256: ""`)
			w("          size: 0")
		}
	}
	w("  launch:")
	if engineName == "llama.cpp" {
		w("    command: [\"{engine}/llama-%s/llama-server\"]", tag)
		w("    args:")
		w(`      - ["-m", "{weights}"]`)
		w(`      - ["--mmproj", "{mmproj}"]`)
		w(`      - ["--host", "127.0.0.1", "--port", "{port}"]`)
		w(`      - ["-c", "{context}"]`)
		w(`      - ["-np", "1"]`)
		w(`      - "{recipe.args}"`)
		w("    ready: {http: /health}")
		w("    api: /v1")
		w("    ui: /")
	} else {
		w("    command: [%s]  # the engine's server program, see spec §2.3", TODO)
		w("    ready: {http: /health}")
		w("    api: /v1")
	}

	w("")
	w("recipe:")
	w("  context: %d", manifest.MinTextContext)

	w("")
	w("credits:")
	w("  model: %s  # who made the model", TODO)
	if official {
		w("  engine: ggml-org")
	} else {
		w("  engine: %s  # who made the engine", TODO)
	}
	w("  kit: %s  # you", TODO)
	return []byte(b.String()), nil
}

// modelRoles guesses each model file's role from its name. Only what the names settle is filled in:
// the later shards of a split file are weights-part, and a single main tensor file is the weights.
// When several files could be the main one, which is the weights is the author's to say, so each
// is left as TODO rather than guessed.
func modelRoles(files []string, folder bool) map[string]string {
	roles := map[string]string{}
	var main []string
	for _, f := range files {
		base := strings.ToLower(path.Base(f))
		switch {
		case strings.HasPrefix(base, "license"):
			roles[f] = "license"
		case strings.HasPrefix(base, "notice"):
			roles[f] = "notice"
		case strings.Contains(base, "mmproj"):
			roles[f] = "mmproj"
		case strings.Contains(base, "tokenizer") || base == "vocab.json" || base == "merges.txt":
			roles[f] = "tokenizer"
		case strings.HasSuffix(base, ".json") && folder:
			roles[f] = "config"
		case strings.HasSuffix(base, ".gguf") || strings.HasSuffix(base, ".safetensors"):
			if m := splitPart.FindStringSubmatch(base); m != nil && m[1] != "00001" {
				roles[f] = "weights-part"
			} else {
				main = append(main, f)
			}
		default:
			roles[f] = "other"
		}
	}
	for _, f := range main {
		if len(main) == 1 {
			roles[f] = "weights"
		} else {
			roles[f] = TODO
		}
	}
	return roles
}

type platformDir struct {
	name   string
	assets []string
}

func listPlatforms(dir string) ([]platformDir, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []platformDir
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		files, err := listFiles(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		if len(files) > 0 {
			out = append(out, platformDir{e.Name(), files})
		}
	}
	return out, nil
}

// listFiles returns the files under dir, relative to it, sorted, skipping hidden and system files.
func listFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && p != dir {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(out)
	return out, err
}
