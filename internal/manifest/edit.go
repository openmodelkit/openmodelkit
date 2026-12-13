package manifest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Editing keeps the author's comments and layout: the file is parsed into a YAML syntax tree, only
// the nodes that change are replaced, and the tree is written back.

func parseTree(raw []byte) (*ast.File, error) {
	return parser.ParseBytes(raw, parser.ParseComments)
}

func replace(tree *ast.File, path string, value any) error {
	p, err := yaml.PathString(path)
	if err != nil {
		return err
	}
	text, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return p.ReplaceWithReader(tree, bytes.NewReader(text))
}

// SetFileEntry rewrites one entry of model.files or of a platform's assets with the given values.
// path is the YAML path of the entry, for example "$.model.files[2]".
func SetFileEntry(raw []byte, path string, f File) ([]byte, error) {
	tree, err := parseTree(raw)
	if err != nil {
		return nil, err
	}

	entry := yaml.MapSlice{{Key: "file", Value: f.File}}
	if f.Role != "" {
		entry = append(entry, yaml.MapItem{Key: "role", Value: f.Role})
	}
	if f.URL != "" {
		entry = append(entry, yaml.MapItem{Key: "url", Value: f.URL})
	}
	entry = append(entry,
		yaml.MapItem{Key: "sha256", Value: f.SHA256},
		yaml.MapItem{Key: "size", Value: f.Size},
	)

	if err := replace(tree, path, entry); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return []byte(tree.String() + "\n"), nil
}

// AppendResult adds a tested_on line, creating the list if the manifest has none.
func AppendResult(raw []byte, r Result) ([]byte, error) {
	item, err := resultYAML(r)
	if err != nil {
		return nil, err
	}

	m, err := Parse(raw)
	if err != nil {
		return nil, err
	}

	if len(m.TestedOn) == 0 {
		// No list yet (or an empty one): write the key with its first item. A bare "tested_on:" or
		// "tested_on: []" line is removed first so the key is not duplicated.
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		kept := lines[:0]
		for _, l := range lines {
			t := strings.TrimSpace(l)
			if !strings.HasPrefix(l, " ") && (t == "tested_on:" || t == "tested_on: []") {
				continue
			}
			kept = append(kept, l)
		}
		block := "tested_on:\n" + indent(item, "  - ", "    ")
		return []byte(strings.Join(kept, "\n") + "\n\n" + block), nil
	}

	tree, err := parseTree(raw)
	if err != nil {
		return nil, err
	}
	p, err := yaml.PathString("$.tested_on")
	if err != nil {
		return nil, err
	}
	seq := "- " + strings.ReplaceAll(strings.TrimRight(item, "\n"), "\n", "\n  ") + "\n"
	if err := p.MergeFromReader(tree, strings.NewReader(seq)); err != nil {
		return nil, err
	}
	return []byte(tree.String() + "\n"), nil
}

func resultYAML(r Result) (string, error) {
	out, err := yaml.MarshalWithOptions(r, yaml.Flow(false))
	if err != nil {
		return "", err
	}
	// Each prompt result on one line, as in the spec's example.
	var b strings.Builder
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		name := strings.TrimSpace(strings.TrimSuffix(l, ":"))
		if (name == "short" || name == "medium" || name == "long") && strings.HasSuffix(l, ":") {
			var fields []string
			for i+1 < len(lines) && strings.HasPrefix(lines[i+1], strings.Repeat(" ", leading(l)+2)) {
				i++
				fields = append(fields, strings.TrimSpace(lines[i]))
			}
			fmt.Fprintf(&b, "%s { %s }\n", l, strings.Join(fields, ", "))
			continue
		}
		b.WriteString(l + "\n")
	}
	return b.String(), nil
}

func leading(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func indent(text, first, rest string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, l := range lines {
		if i == 0 {
			lines[i] = first + l
		} else {
			lines[i] = rest + l
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// WriteFile writes the manifest of a kit atomically (temporary file, then rename).
func WriteFile(dir string, raw []byte) error {
	path := filepath.Join(dir, FileName)
	f, err := os.CreateTemp(dir, FileName+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	_ = os.Chmod(f.Name(), 0o644)
	return os.Rename(f.Name(), path)
}

// DropResults removes the tested_on lines keep refuses, and returns the manifest and how many
// were removed. The kept lines are written back in their order.
func DropResults(raw []byte, keep func(Result) bool) ([]byte, int, error) {
	m, err := Parse(raw)
	if err != nil {
		return nil, 0, err
	}
	var kept []Result
	for _, r := range m.TestedOn {
		if keep(r) {
			kept = append(kept, r)
		}
	}
	dropped := len(m.TestedOn) - len(kept)
	if dropped == 0 {
		return raw, 0, nil
	}

	// tested_on is a top-level key: its block runs to the next line that starts a top-level key.
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	var out []string
	in := false
	for _, l := range lines {
		top := l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "-")
		if top {
			in = strings.HasPrefix(l, "tested_on:")
			if in {
				continue
			}
		}
		if !in {
			out = append(out, l)
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	result := []byte(strings.Join(out, "\n") + "\n")
	for _, r := range kept {
		if result, err = AppendResult(result, r); err != nil {
			return nil, 0, err
		}
	}
	return result, dropped, nil
}
