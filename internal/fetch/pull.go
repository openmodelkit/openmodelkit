package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// Source is where a kit is pulled from.
type Source interface {
	// Manifest returns the raw omk.yaml.
	Manifest(ctx context.Context) ([]byte, error)
	// URL returns where a kit file can be downloaded, "" for a local source.
	URL(file string) string
	// Local returns the path of a kit file for a local source, "" otherwise.
	Local(file string) string
	String() string
}

// ParseSource reads a kit reference ([host/]org/kit[:version], spec §7), an http(s) URL of a kit
// folder, or a local folder. For each it also returns where the kit goes in the store.
func ParseSource(s string) (Source, string, error) {
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		base := strings.TrimSuffix(strings.TrimSuffix(s, "/"+manifest.FileName), "/")
		u, err := url.Parse(base)
		if err != nil || u.Host == "" {
			return nil, "", fmt.Errorf("%q is not a valid URL", s)
		}
		// The URL's path becomes folders in the store: each part must be a plain name.
		var parts []string
		for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
			if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `\:`) {
				return nil, "", fmt.Errorf("%q: the URL path must be plain folder names, without '.' or '..'", s)
			}
			parts = append(parts, strings.ToLower(seg))
		}
		dir := filepath.Join(append([]string{"url", strings.ReplaceAll(strings.ToLower(u.Hostname()), ":", "_") + portSuffix(u)}, parts...)...)
		return &httpSource{base: base}, dir, nil
	case ref.Looks(s):
		if _, err := os.Stat(s); err == nil {
			break // a folder that happens to look like org/kit: the folder wins
		}
		r, err := ref.Parse(s)
		if err != nil {
			return nil, "", err
		}
		if r.Host == ref.DefaultHost {
			return &hfSource{repo: r.Org + "/" + r.Kit, rev: r.Revision(), ref: r}, r.StorePath(), nil
		}
		return &httpSource{base: r.BaseURL(), ref: &r}, r.StorePath(), nil
	}
	dir := s
	if filepath.Base(dir) == manifest.FileName {
		dir = filepath.Dir(dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(filepath.Join(abs, manifest.FileName)); err != nil {
		return nil, "", fmt.Errorf("%s: not a kit name (org/kit), a URL, or a folder with %s", s, manifest.FileName)
	}
	return &localSource{dir: abs}, "", nil
}

type hfSource struct {
	repo, rev string
	ref       ref.Ref
}

func (h *hfSource) String() string { return h.ref.Short() }
func (h *hfSource) URL(file string) string {
	parts := strings.Split(file, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return fmt.Sprintf("https://huggingface.co/%s/resolve/%s/%s", h.repo, url.PathEscape(h.rev), strings.Join(parts, "/"))
}
func (h *hfSource) Local(string) string { return "" }
func (h *hfSource) Manifest(ctx context.Context) ([]byte, error) {
	return get(ctx, h.URL(manifest.FileName))
}

type httpSource struct {
	base string
	ref  *ref.Ref
}

func (h *httpSource) String() string {
	if h.ref != nil {
		return h.ref.Short()
	}
	return h.base
}
func (h *httpSource) URL(file string) string { return h.base + "/" + escapePath(file) }

// escapePath percent-encodes a kit path one segment at a time (spec §7.1).
func escapePath(file string) string {
	parts := strings.Split(file, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
func (h *httpSource) Local(string) string { return "" }
func (h *httpSource) Manifest(ctx context.Context) ([]byte, error) {
	return get(ctx, h.URL(manifest.FileName))
}

type localSource struct{ dir string }

func (l *localSource) String() string    { return l.dir }
func (l *localSource) URL(string) string { return "" }
func (l *localSource) Local(file string) string {
	return filepath.Join(l.dir, filepath.FromSlash(file))
}
func (l *localSource) Manifest(context.Context) ([]byte, error) {
	return os.ReadFile(filepath.Join(l.dir, manifest.FileName))
}

func get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// PullEvents reports progress.
type PullEvents interface {
	File(f manifest.File, state string) // "have", "found", "copy", "download"
	Progress(f manifest.File) store.Progress
}

// Pull fetches the given files of a kit (only those the store lacks) and lays the kit out in
// <store>/kits/<storePath>. A file is taken, in order, from the store, from another tool's cache
// (spec §8.4), from the source, or from the file's own url. It returns the kit folder.
func Pull(ctx context.Context, s *store.Store, src Source, storePath string, raw []byte, files []manifest.File, ev PullEvents) (string, error) {
	m, err := manifest.Parse(raw)
	if err != nil {
		return "", err
	}
	if err := manifest.Validate(raw, m); err != nil {
		return "", fmt.Errorf("%s: %w", src, err)
	}
	if storePath == "" {
		storePath = filepath.Join("local", strings.ToLower(m.Name))
	}
	kitsDir, err := s.Dir("kits")
	if err != nil {
		return "", err
	}
	kitDir := filepath.Join(kitsDir, storePath)

	// A kit already here is sealed (store.Seal): open it for this pull, which seals it again.
	if err := store.Unseal(kitDir); err != nil {
		return "", err
	}
	// The manifest goes in first, under a name of its own, so a client cleaning the store meanwhile
	// sees which blobs this pull is bringing in and keeps them (spec §8.3).
	if err := os.MkdirAll(kitDir, 0o755); err != nil {
		return "", err
	}
	pending := filepath.Join(kitDir, PendingName)
	if err := os.WriteFile(pending, raw, 0o644); err != nil {
		return "", err
	}

	for _, f := range files {
		elsewhere := ""
		if !s.HasBlob(f.SHA256) {
			elsewhere = Elsewhere(f.SHA256, f.Size)
		}
		switch {
		case s.HasBlob(f.SHA256):
			ev.File(f, "have")
		case elsewhere != "":
			ev.File(f, "found")
			if err := Adopt(s, elsewhere, f.SHA256, true, ev.Progress(f)); err != nil {
				return "", err
			}
		case src.Local(f.File) != "":
			ev.File(f, "copy")
			if err := Adopt(s, src.Local(f.File), f.SHA256, false, ev.Progress(f)); err != nil {
				return "", fmt.Errorf("%s: %w", f.File, err)
			}
		default:
			ev.File(f, "download")
			err := ToBlob(ctx, s, src.URL(f.File), f.SHA256, f.Size, ev.Progress(f))
			// A source that does not serve a file (a kit published as its manifest only) falls back
			// to where the file was originally published; the hash decides either way.
			if err != nil && errors.Is(err, errPermanent) && f.URL != "" {
				err = ToBlob(ctx, s, f.URL, f.SHA256, f.Size, ev.Progress(f))
			}
			if err != nil {
				return "", err
			}
		}
		dst := filepath.Join(kitDir, filepath.FromSlash(f.File))
		if err := LinkOrCopy(s.BlobPath(f.SHA256), dst); err != nil {
			return "", err
		}
		// Every blob was verified on its way in: remember it, so the first run does not hash it again.
		s.RecordHash(s.BlobPath(f.SHA256), f.SHA256)
		s.RecordHash(dst, f.SHA256)
	}
	_ = s.Save()

	// The model card is not listed in the manifest; fetch it when the source has one.
	if local := src.Local("README.md"); local != "" {
		if b, err := os.ReadFile(local); err == nil {
			_ = os.WriteFile(filepath.Join(kitDir, "README.md"), b, 0o644)
		}
	} else if b, err := get(ctx, src.URL("README.md")); err == nil {
		_ = os.WriteFile(filepath.Join(kitDir, "README.md"), b, 0o644)
	}

	if err := manifest.WriteFile(kitDir, raw); err != nil {
		return "", err
	}
	_ = os.Remove(pending)
	removeOrphans(kitDir, m)
	if err := store.Seal(kitDir); err != nil {
		return "", err
	}
	return kitDir, nil
}

// PendingName is the manifest of a kit whose pull has not finished.
const PendingName = ".omk-pending.yaml"

// removeOrphans deletes files left in the kit folder by an earlier version of the kit: the folder
// holds exactly the files the manifest lists (spec §1, §8.2).
func removeOrphans(kitDir string, m *manifest.Manifest) {
	keep := map[string]bool{manifest.FileName: true, "README.md": true}
	for _, f := range m.AllFiles() {
		keep[f.File] = true
	}
	var dirs []string
	_ = filepath.WalkDir(kitDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(kitDir, p)
		if d.IsDir() {
			if rel != "." {
				dirs = append(dirs, p)
			}
			return nil
		}
		if !keep[filepath.ToSlash(rel)] {
			_ = os.Remove(p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // only empty ones go
	}
}

func portSuffix(u *url.URL) string {
	if p := u.Port(); p != "" {
		return "_" + p
	}
	return ""
}
