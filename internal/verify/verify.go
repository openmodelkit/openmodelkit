// Package verify implements spec §3: integrity (every file matches its hash) and authenticity
// (every file matches what its publisher shows at its url).
package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// Status of one file.
type Status string

const (
	OK         Status = "ok"
	Missing    Status = "missing"
	Mismatch   Status = "mismatch"
	NotChecked Status = "not checked"
	// NotFound: the source answered that it no longer has the file (404, 410). The kit's own
	// hashes still hold; what is lost is the confirmation from the publisher (spec §3).
	NotFound Status = "not found at its source"
)

// FileResult is the outcome for one file.
type FileResult struct {
	File   string `json:"file"`
	Status Status `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Integrity hashes every file (from the hash cache when the file has not changed, unless full).
func Integrity(s *store.Store, kit *manifest.Kit, files []manifest.File, full bool,
	progress func(f manifest.File) store.Progress) []FileResult {

	out := make([]FileResult, 0, len(files))
	for _, f := range files {
		path := kit.Path(f.File)
		st, err := os.Lstat(path)
		switch {
		case err != nil:
			out = append(out, FileResult{f.File, Missing, ""})
			continue
		case st.Mode()&os.ModeSymlink != 0:
			out = append(out, FileResult{f.File, Mismatch, "is a symbolic link (spec §1)"})
			continue
		case st.Size() != f.Size:
			out = append(out, FileResult{f.File, Mismatch, fmt.Sprintf("size %d, the manifest says %d", st.Size(), f.Size)})
			continue
		}
		var p store.Progress
		if progress != nil {
			p = progress(f)
		}
		sum, _, err := s.HashFile(path, !full, p)
		if err != nil {
			out = append(out, FileResult{f.File, Missing, err.Error()})
			continue
		}
		if sum != f.SHA256 {
			out = append(out, FileResult{f.File, Mismatch, "SHA-256 " + sum})
			continue
		}
		out = append(out, FileResult{f.File, OK, ""})
	}
	return out
}

// downloadLimit is the largest file authenticity will download to hash, when its publisher shows
// no hash: engine assets and small model files, never weights.
const downloadLimit = 512 << 20

// Authenticity checks each file against its url.
func Authenticity(ctx context.Context, s *store.Store, files []manifest.File) []FileResult {
	cache := s.LoadAuthentic()
	defer cache.Save()

	out := make([]FileResult, 0, len(files))
	for _, f := range files {
		if f.URL == "" {
			out = append(out, FileResult{f.File, NotChecked, "no url in the manifest"})
			continue
		}
		if cache.Entries[f.SHA256] == f.URL {
			out = append(out, FileResult{f.File, OK, "confirmed earlier"})
			continue
		}
		published, how, err := publishedHash(ctx, f)
		if err == nil && published == "" && f.Size <= downloadLimit {
			published, err = fetch.HashURL(ctx, f.URL, f.Size)
			how = "downloaded and hashed"
		}
		switch {
		case errors.Is(err, errNotPublished):
			out = append(out, FileResult{f.File, NotFound, err.Error()})
		case err != nil:
			out = append(out, FileResult{f.File, NotChecked, err.Error()})
		case published == "":
			out = append(out, FileResult{f.File, NotChecked, "the source shows no hash and the file is too large to download"})
		case published != f.SHA256:
			out = append(out, FileResult{f.File, Mismatch, fmt.Sprintf("%s says %s", how, published)})
		default:
			cache.Entries[f.SHA256] = f.URL
			out = append(out, FileResult{f.File, OK, how})
		}
	}
	return out
}

// errNotPublished: the publisher answered, and does not have the file. Unlike a network failure or
// a rate limit, this is a finding: the manifest names a source the file did not come from.
var errNotPublished = fetch.ErrNotFound

func missingAt(code int) bool { return code == http.StatusNotFound || code == http.StatusGone }

var (
	hfResolve  = regexp.MustCompile(`^https://huggingface\.co/(.+?)/resolve/([^/]+)/(.+)$`)
	ghDownload = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/releases/download/([^/]+)/([^/]+)$`)
	pypiFile   = regexp.MustCompile(`^https://files\.pythonhosted\.org/packages/.+/([^/]+\.whl)$`)
)

// publishedHash asks the publisher for the file's SHA-256. "" with no error means the publisher
// shows none.
func publishedHash(ctx context.Context, f manifest.File) (string, string, error) {
	switch {
	case hfResolve.MatchString(f.URL):
		h, err := hfHash(ctx, f.URL)
		return h, "Hugging Face", err
	case ghDownload.MatchString(f.URL):
		m := ghDownload.FindStringSubmatch(f.URL)
		tag, _ := url.PathUnescape(m[3])
		name, _ := url.PathUnescape(m[4])
		h, err := githubDigest(ctx, m[1], m[2], tag, name)
		return h, "the GitHub release", err
	case pypiFile.MatchString(f.URL):
		name, _ := url.PathUnescape(pypiFile.FindStringSubmatch(f.URL)[1])
		h, err := pypiDigest(ctx, name)
		return h, "PyPI", err
	}
	// Any other host may publish the hash beside the file, as <url>.sha256 (spec §3).
	body, found, err := fetch.FetchSmall(ctx, f.URL+".sha256")
	if err != nil || !found {
		return "", "", nil // no sidecar: the file itself is downloaded and hashed
	}
	fields := strings.Fields(string(body))
	if len(fields) == 0 || !isHex64(fields[0]) {
		return "", "", fmt.Errorf("%s.sha256 does not start with a SHA-256", f.URL)
	}
	return strings.ToLower(fields[0]), "the publisher's .sha256 file", nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range strings.ToLower(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// hfHash reads X-Linked-Etag: the SHA-256 Hugging Face keeps for every large (LFS/Xet) file.
func hfHash(ctx context.Context, u string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", fetch.UserAgent)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		if missingAt(resp.StatusCode) {
			return "", fmt.Errorf("Hugging Face has no such file (HTTP %d): %w", resp.StatusCode, errNotPublished)
		}
		return "", fmt.Errorf("Hugging Face: HTTP %d", resp.StatusCode)
	}
	tag := strings.Trim(resp.Header.Get("X-Linked-Etag"), `"`)
	if len(tag) == 64 {
		return tag, nil
	}
	return "", nil // a small file kept in git: hashed by download
}

var (
	ghMu    sync.Mutex
	ghCache = map[string]map[string]string{}
)

func githubDigest(ctx context.Context, owner, repo, tag, name string) (string, error) {
	key := owner + "/" + repo + "@" + tag
	ghMu.Lock()
	assets, ok := ghCache[key]
	ghMu.Unlock()
	if !ok {
		u := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", owner, repo, url.PathEscape(tag))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", fetch.UserAgent)
		if t := os.Getenv("GITHUB_TOKEN"); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
		resp, err := fetch.Client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			if missingAt(resp.StatusCode) {
				return "", fmt.Errorf("GitHub has no release %s: %w", key, errNotPublished)
			}
			return "", fmt.Errorf("GitHub API: HTTP %d for %s", resp.StatusCode, key)
		}
		var rel struct {
			Assets []struct {
				Name   string `json:"name"`
				Digest string `json:"digest"`
			} `json:"assets"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
			return "", err
		}
		assets = map[string]string{}
		for _, a := range rel.Assets {
			assets[a.Name] = strings.TrimPrefix(a.Digest, "sha256:")
		}
		ghMu.Lock()
		ghCache[key] = assets
		ghMu.Unlock()
	}
	d, ok := assets[name]
	if !ok {
		return "", fmt.Errorf("the release %s has no asset %s: %w", key, name, errNotPublished)
	}
	return d, nil
}

// pypiDigest asks PyPI's JSON API for the wheel's published SHA-256.
func pypiDigest(ctx context.Context, wheel string) (string, error) {
	parts := strings.Split(strings.TrimSuffix(wheel, ".whl"), "-")
	if len(parts) < 5 {
		return "", fmt.Errorf("%s is not a wheel file name", wheel)
	}
	project, version := parts[0], parts[1]
	u := fmt.Sprintf("https://pypi.org/pypi/%s/%s/json", url.PathEscape(project), url.PathEscape(version))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", fetch.UserAgent)
	resp, err := fetch.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if missingAt(resp.StatusCode) {
			return "", fmt.Errorf("PyPI has no %s %s: %w", project, version, errNotPublished)
		}
		return "", fmt.Errorf("PyPI: HTTP %d for %s %s", resp.StatusCode, project, version)
	}
	var data struct {
		URLs []struct {
			Filename string            `json:"filename"`
			Digests  map[string]string `json:"digests"`
		} `json:"urls"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}
	for _, f := range data.URLs {
		if f.Filename == wheel {
			return f.Digests["sha256"], nil
		}
	}
	return "", fmt.Errorf("PyPI lists no file %s: %w", wheel, errNotPublished)
}
