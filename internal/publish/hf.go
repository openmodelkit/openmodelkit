// Package publish puts a kit where people can get it: on Hugging Face, through its API, or into a
// folder laid out the way any other host serves kits (spec §7.1).
package publish

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// The calls below are the ones the official Hugging Face client (huggingface_hub) makes: create a
// repository, ask which files go through large file storage (preupload), upload those through the
// LFS batch protocol, have files that already exist in another repository duplicated server-side,
// commit everything in one go (NDJSON), and tag the version.

// HF talks to the Hugging Face Hub with a user's token.
type HF struct {
	Endpoint string // https://huggingface.co
	Token    string
	Client   *http.Client
}

// HFToken finds the token the way Hugging Face's own tools do: HF_TOKEN, then the file `hf auth
// login` writes (HF_TOKEN_PATH, else $HF_HOME/token, else ~/.cache/huggingface/token).
func HFToken() string {
	if t := strings.TrimSpace(os.Getenv("HF_TOKEN")); t != "" {
		return t
	}
	path := os.Getenv("HF_TOKEN_PATH")
	if path == "" {
		home := os.Getenv("HF_HOME")
		if home == "" {
			if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
				home = filepath.Join(xdg, "huggingface")
			} else if h, err := os.UserHomeDir(); err == nil {
				home = filepath.Join(h, ".cache", "huggingface")
			}
		}
		path = filepath.Join(home, "token")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// NewHF returns a client for huggingface.co, or for HF_ENDPOINT when set.
func NewHF(token string) *HF {
	endpoint := strings.TrimRight(os.Getenv("HF_ENDPOINT"), "/")
	if endpoint == "" {
		endpoint = "https://huggingface.co"
	}
	return &HF{Endpoint: endpoint, Token: token, Client: fetch.Client}
}

// APIError is an answer of the Hub that is not a success.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "Hugging Face refused the token (401): log in with `hf auth login` or set HF_TOKEN to a token with write access"
	case http.StatusForbidden:
		return "Hugging Face refused (403): the token cannot write to this organization or repository" + detail(e.Message)
	}
	return fmt.Sprintf("Hugging Face answered %d%s", e.Status, detail(e.Message))
}

func detail(m string) string {
	if m == "" {
		return ""
	}
	return ": " + m
}

func (h *HF) do(ctx context.Context, method, u string, body io.Reader, contentType string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", fetch.UserAgent)
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if strings.Contains(contentType, "git-lfs") {
		req.Header.Set("Accept", "application/vnd.git-lfs+json")
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Error
		if msg == "" && len(data) < 300 {
			msg = strings.TrimSpace(string(data))
		}
		return &APIError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("unexpected answer from %s: %w", u, err)
		}
	}
	return nil
}

func (h *HF) postJSON(ctx context.Context, u string, in, out any, contentType string) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if contentType == "" {
		contentType = "application/json"
	}
	return h.do(ctx, http.MethodPost, u, bytes.NewReader(b), contentType, out)
}

func (h *HF) api(repo, rest string) string {
	return h.Endpoint + "/api/models/" + repo + rest
}

// CreateRepo creates a model repository, public unless private; one that already exists is not
// an error, and keeps its visibility.
func (h *HF) CreateRepo(ctx context.Context, org, name string, private bool) error {
	visibility := "public"
	if private {
		visibility = "private"
	}
	err := h.postJSON(ctx, h.Endpoint+"/api/repos/create",
		map[string]any{"name": name, "organization": org, "type": "model", "visibility": visibility}, nil, "")
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		return nil
	}
	return err
}

// Tags lists the repository's tags.
func (h *HF) Tags(ctx context.Context, repo string) ([]string, error) {
	var refs struct {
		Tags []struct {
			Name string `json:"name"`
		} `json:"tags"`
	}
	if err := h.do(ctx, http.MethodGet, h.api(repo, "/refs"), nil, "", &refs); err != nil {
		return nil, err
	}
	var out []string
	for _, t := range refs.Tags {
		out = append(out, t.Name)
	}
	return out, nil
}

// Tag tags a revision.
func (h *HF) Tag(ctx context.Context, repo, revision, tag, message string) error {
	return h.postJSON(ctx, h.api(repo, "/tag/"+url.PathEscape(revision)),
		map[string]any{"tag": tag, "message": message}, nil, "")
}

// RemoteFile is what the Hub says about a file of a repository.
type RemoteFile struct {
	Path    string `json:"path"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	XetHash string `json:"xetHash"`
	LFS     *struct {
		SHA256 string `json:"oid"`
		Size   int64  `json:"size"`
	} `json:"lfs"`
}

// SHA256 is the file's SHA-256 when the Hub knows it (files in large file storage).
func (f RemoteFile) SHA256() string {
	if f.LFS != nil {
		return f.LFS.SHA256
	}
	return ""
}

// PathsInfo describes the given files of a repository at a revision; files it lacks are left out.
func (h *HF) PathsInfo(ctx context.Context, repo, revision string, paths []string) (map[string]RemoteFile, error) {
	form := url.Values{"expand": {"true"}}
	for _, p := range paths {
		form.Add("paths", p)
	}
	var list []RemoteFile
	err := h.do(ctx, http.MethodPost, h.api(repo, "/paths-info/"+url.PathEscape(revision)),
		strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", &list)
	if err != nil {
		return nil, err
	}
	out := map[string]RemoteFile{}
	for _, f := range list {
		if f.Type == "file" {
			out[f.Path] = f
		}
	}
	return out, nil
}

// Files lists every file of a repository at a revision.
func (h *HF) Files(ctx context.Context, repo, revision string) ([]string, error) {
	next := h.api(repo, "/tree/"+url.PathEscape(revision)+"?recursive=true")
	var out []string
	for next != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", fetch.UserAgent)
		if h.Token != "" {
			req.Header.Set("Authorization", "Bearer "+h.Token)
		}
		resp, err := h.Client.Do(req)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil, nil // a new, empty repository has no main branch yet
		}
		if resp.StatusCode >= 300 {
			return nil, &APIError{Status: resp.StatusCode}
		}
		var page []RemoteFile
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, err
		}
		for _, f := range page {
			if f.Type == "file" {
				out = append(out, f.Path)
			}
		}
		next = nextLink(resp.Header.Get("Link"))
	}
	return out, nil
}

func nextLink(h string) string {
	for _, part := range strings.Split(h, ",") {
		if strings.Contains(part, `rel="next"`) {
			s := strings.TrimSpace(part)
			if i, j := strings.Index(s, "<"), strings.Index(s, ">"); i >= 0 && j > i {
				return s[i+1 : j]
			}
		}
	}
	return ""
}

// Duplicate asks the source repository to copy files into the target repository's storage, by
// their hashes, with nothing passing through this machine. A commit then names them.
func (h *HF) Duplicate(ctx context.Context, source, target string, files []RemoteFile) error {
	type entry struct {
		XetHash  string `json:"xetHash"`
		SHA256   string `json:"sha256"`
		Filename string `json:"filename"`
	}
	var list []entry
	for _, f := range files {
		if f.XetHash == "" || f.SHA256() == "" {
			return fmt.Errorf("%s in %s cannot be copied server-side (no Xet hash)", f.Path, source)
		}
		list = append(list, entry{f.XetHash, f.SHA256(), f.Path})
	}
	var out struct {
		Failed []struct {
			SHA256 string `json:"sha256"`
			Error  string `json:"error"`
		} `json:"failed"`
	}
	err := h.postJSON(ctx, h.api(source, "/lfs-files/duplicate"),
		map[string]any{"target": map[string]string{"type": "model", "name": target}, "files": list}, &out, "")
	if err != nil {
		return err
	}
	if len(out.Failed) > 0 {
		var msgs []string
		for _, f := range out.Failed {
			msgs = append(msgs, f.SHA256[:12]+": "+f.Error)
		}
		return fmt.Errorf("copying from %s failed for %s", source, strings.Join(msgs, "; "))
	}
	return nil
}

// UploadModes asks which files go into the commit itself ("regular") and which through large
// file storage ("lfs"). sample is the first 512 bytes of each file.
func (h *HF) UploadModes(ctx context.Context, repo string, files []LocalFile) (map[string]string, error) {
	type item struct {
		Path   string `json:"path"`
		Sample string `json:"sample"`
		Size   int64  `json:"size"`
	}
	var items []item
	for _, f := range files {
		sample, err := readSample(f.Disk)
		if err != nil {
			return nil, err
		}
		items = append(items, item{f.Path, base64.StdEncoding.EncodeToString(sample), f.Size})
	}
	var out struct {
		Files []struct {
			Path       string `json:"path"`
			UploadMode string `json:"uploadMode"`
		} `json:"files"`
	}
	if err := h.postJSON(ctx, h.api(repo, "/preupload/main"), map[string]any{"files": items}, &out, ""); err != nil {
		return nil, err
	}
	modes := map[string]string{}
	for _, f := range out.Files {
		modes[f.Path] = f.UploadMode
	}
	return modes, nil
}

func readSample(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

// LocalFile is a file of the kit on this machine, as it will appear in the repository.
type LocalFile struct {
	Path   string // in the repository
	Disk   string // on this machine
	SHA256 string
	Size   int64
}

type lfsAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}

type lfsObject struct {
	OID     string `json:"oid"`
	Size    int64  `json:"size"`
	Actions *struct {
		Upload *lfsAction `json:"upload"`
		Verify *lfsAction `json:"verify"`
	} `json:"actions"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// UploadLFS uploads files through the LFS batch protocol. A file the repository's storage already
// holds gets no upload action and is skipped.
func (h *HF) UploadLFS(ctx context.Context, repo string, files []LocalFile, progress func(LocalFile) store.Progress) error {
	if len(files) == 0 {
		return nil
	}
	type obj struct {
		OID  string `json:"oid"`
		Size int64  `json:"size"`
	}
	var objs []obj
	byOID := map[string]LocalFile{}
	for _, f := range files {
		objs = append(objs, obj{f.SHA256, f.Size})
		byOID[f.SHA256] = f
	}
	var batch struct {
		Objects []lfsObject `json:"objects"`
	}
	err := h.postJSON(ctx, h.Endpoint+"/"+repo+".git/info/lfs/objects/batch", map[string]any{
		"operation": "upload", "transfers": []string{"basic", "multipart"},
		"objects": objs, "hash_algo": "sha256", "ref": map[string]string{"name": "main"},
	}, &batch, "application/vnd.git-lfs+json")
	if err != nil {
		return err
	}
	for _, o := range batch.Objects {
		f := byOID[o.OID]
		if o.Error != nil {
			return fmt.Errorf("%s: %s", f.Path, o.Error.Message)
		}
		if o.Actions == nil || o.Actions.Upload == nil {
			continue // already in the repository's storage
		}
		var p store.Progress
		if progress != nil {
			p = progress(f)
		}
		if err := h.uploadOne(ctx, f, o.Actions.Upload, p); err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
		if v := o.Actions.Verify; v != nil {
			if err := h.postJSON(ctx, v.Href, map[string]any{"oid": f.SHA256, "size": f.Size}, nil, "application/vnd.git-lfs+json"); err != nil {
				return fmt.Errorf("%s: verifying the upload: %w", f.Path, err)
			}
		}
	}
	return nil
}

func (h *HF) uploadOne(ctx context.Context, f LocalFile, up *lfsAction, progress store.Progress) error {
	chunk := 0
	if c, ok := up.Header["chunk_size"]; ok {
		n, err := strconv.Atoi(c)
		if err != nil || n <= 0 {
			return fmt.Errorf("the Hub gave an invalid chunk size %q", c)
		}
		chunk = n
	}
	file, err := os.Open(f.Disk)
	if err != nil {
		return err
	}
	defer file.Close()

	if chunk == 0 {
		return h.put(ctx, up.Href, &counting{r: file, total: f.Size, progress: progress}, f.Size, nil)
	}

	// Multipart: the header holds one presigned url per part, keyed by part number.
	// Part numbers may come zero-padded ("00001"), so each url is kept with its number as sent.
	urls := map[int]string{}
	var nums []int
	for k, v := range up.Header {
		if n, err := strconv.Atoi(k); err == nil && n > 0 {
			urls[n] = v
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	if want := int((f.Size + int64(chunk) - 1) / int64(chunk)); len(nums) != want {
		return fmt.Errorf("the Hub gave %d part urls for %d parts", len(nums), want)
	}
	type part struct {
		PartNumber int    `json:"partNumber"`
		ETag       string `json:"etag"`
	}
	var parts []part
	var done int64
	for i, n := range nums {
		offset := int64(i) * int64(chunk)
		size := min(int64(chunk), f.Size-offset)
		section := io.NewSectionReader(file, offset, size)
		var etag string
		err := h.put(ctx, urls[n], &counting{r: section, base: done, total: f.Size, progress: progress}, size, &etag)
		if err != nil {
			return fmt.Errorf("part %d: %w", n, err)
		}
		if etag == "" {
			return fmt.Errorf("part %d: the storage returned no etag", n)
		}
		parts = append(parts, part{i + 1, etag})
		done += size
	}
	return h.postJSON(ctx, up.Href, map[string]any{"oid": f.SHA256, "parts": parts}, nil, "application/vnd.git-lfs+json")
}

// put uploads a body to a presigned url, retrying a failed attempt a few times when the body can
// be read again from the start.
func (h *HF) put(ctx context.Context, u string, body *counting, size int64, etag *string) error {
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			seeker, ok := body.r.(io.Seeker)
			if !ok {
				break
			}
			if _, err := seeker.Seek(0, io.SeekStart); err != nil {
				break
			}
			body.done = 0
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 2 * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, body)
		if err != nil {
			return err
		}
		req.ContentLength = size
		resp, err := h.Client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			last = err
			continue
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			last = &APIError{Status: resp.StatusCode}
			if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return last
			}
			continue
		}
		if etag != nil {
			*etag = resp.Header.Get("ETag")
		}
		return nil
	}
	return last
}

// counting reports upload progress as the body is read.
type counting struct {
	r        io.Reader
	base     int64
	done     int64
	total    int64
	progress store.Progress
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if c.progress != nil {
		c.progress(c.base+c.done, c.total)
	}
	return n, err
}

// Operation is one line of a commit.
type Operation struct {
	Path    string
	Content []byte // a regular file, sent in the commit
	SHA256  string // a file in large file storage, named by its hash
	Size    int64
	Delete  bool
}

// Commit writes the operations to main as one commit and returns the commit's id.
func (h *HF) Commit(ctx context.Context, repo, summary string, ops []Operation) (string, error) {
	var b bytes.Buffer
	w := bufio.NewWriter(&b)
	line := func(key string, value any) {
		j, _ := json.Marshal(map[string]any{"key": key, "value": value})
		w.Write(j)
		w.WriteByte('\n')
	}
	line("header", map[string]string{"summary": summary, "description": ""})
	for _, op := range ops {
		switch {
		case op.Delete:
			line("deletedFile", map[string]string{"path": op.Path})
		case op.SHA256 != "":
			line("lfsFile", map[string]any{"path": op.Path, "algo": "sha256", "oid": op.SHA256, "size": op.Size})
		default:
			line("file", map[string]string{"path": op.Path, "encoding": "base64",
				"content": base64.StdEncoding.EncodeToString(op.Content)})
		}
	}
	w.Flush()
	var out struct {
		CommitOID string `json:"commitOid"`
	}
	if err := h.do(ctx, http.MethodPost, h.api(repo, "/commit/main"), &b, "application/x-ndjson", &out); err != nil {
		return "", err
	}
	return out.CommitOID, nil
}
