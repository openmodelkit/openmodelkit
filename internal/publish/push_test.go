package publish

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// fakeHub answers the calls push makes, the way the Hub does, and records them.
type fakeHub struct {
	t        *testing.T
	mu       sync.Mutex
	srv      *httptest.Server
	tags     []string
	source   map[string]RemoteFile // files of the source repository, by path
	created  map[string]any
	dupes    []string // sha256 of files copied server-side
	uploaded map[string][]byte
	commit   []map[string]any
	tagged   string
}

func newFakeHub(t *testing.T) *fakeHub {
	f := &fakeHub{t: t, source: map[string]RemoteFile{}, uploaded: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

const target = "acme/my-kit-OMK"
const sourceRepo = "quantco/my-model-GGUF"

func (f *fakeHub) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/api/models/"+target+"/refs":
		if f.tags == nil {
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		var tags []map[string]string
		for _, t := range f.tags {
			tags = append(tags, map[string]string{"name": t})
		}
		json.NewEncoder(w).Encode(map[string]any{"tags": tags})
	case strings.HasPrefix(p, "/api/models/"+sourceRepo+"/paths-info/"):
		r.ParseForm()
		var out []RemoteFile
		for _, path := range r.Form["paths"] {
			if rf, ok := f.source[path]; ok {
				out = append(out, rf)
			}
		}
		json.NewEncoder(w).Encode(out)
	case p == "/api/models/"+target+"/paths-info/main", p == "/api/models/"+target+"/tree/main":
		http.Error(w, `{"error":"not found"}`, 404)
	case p == "/api/repos/create":
		json.NewDecoder(r.Body).Decode(&f.created)
		w.Write([]byte(`{}`))
	case p == "/api/models/"+sourceRepo+"/lfs-files/duplicate":
		var in struct {
			Target struct{ Name string } `json:"target"`
			Files  []struct {
				SHA256 string `json:"sha256"`
			} `json:"files"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Target.Name != target {
			f.t.Errorf("duplicate into %q", in.Target.Name)
		}
		for _, x := range in.Files {
			f.dupes = append(f.dupes, x.SHA256)
		}
		w.Write([]byte(`{"failed":[]}`))
	case p == "/api/models/"+target+"/preupload/main":
		var in struct {
			Files []struct{ Path string } `json:"files"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		var out []map[string]string
		for _, x := range in.Files {
			mode := "regular"
			if strings.HasSuffix(x.Path, ".gguf") || strings.HasSuffix(x.Path, ".tar.gz") {
				mode = "lfs"
			}
			out = append(out, map[string]string{"path": x.Path, "uploadMode": mode})
		}
		json.NewEncoder(w).Encode(map[string]any{"files": out})
	case p == "/"+target+".git/info/lfs/objects/batch":
		if r.Header.Get("Accept") != "application/vnd.git-lfs+json" {
			f.t.Error("LFS batch without its Accept header")
		}
		var in struct {
			Objects []struct {
				OID  string `json:"oid"`
				Size int64  `json:"size"`
			} `json:"objects"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		var objs []map[string]any
		for _, o := range in.Objects {
			upload := map[string]any{"href": f.srv.URL + "/upload/" + o.OID}
			if o.Size > 8 { // multipart, 8-byte parts
				header := map[string]string{"chunk_size": "8"}
				for i := 1; i <= int((o.Size+7)/8); i++ {
					// The Hub pads part numbers with zeros.
					header[fmt.Sprintf("%05d", i)] = fmt.Sprintf("%s/part/%s/%d", f.srv.URL, o.OID, i)
				}
				upload["header"] = header
			}
			objs = append(objs, map[string]any{"oid": o.OID, "size": o.Size, "actions": map[string]any{"upload": upload}})
		}
		json.NewEncoder(w).Encode(map[string]any{"objects": objs})
	case strings.HasPrefix(p, "/upload/") && r.Method == http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		f.uploaded[strings.TrimPrefix(p, "/upload/")] = b
	case strings.HasPrefix(p, "/part/"):
		parts := strings.Split(strings.TrimPrefix(p, "/part/"), "/")
		b, _ := io.ReadAll(r.Body)
		f.uploaded[parts[0]] = append(f.uploaded[parts[0]], b...)
		w.Header().Set("ETag", `"etag-`+parts[1]+`"`)
	case strings.HasPrefix(p, "/upload/") && r.Method == http.MethodPost:
		var in struct {
			Parts []struct {
				PartNumber int    `json:"partNumber"`
				ETag       string `json:"etag"`
			} `json:"parts"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		if len(in.Parts) == 0 || in.Parts[0].PartNumber != 1 {
			f.t.Errorf("multipart completion: %+v", in)
		}
	case p == "/api/models/"+target+"/commit/main":
		if r.Header.Get("Content-Type") != "application/x-ndjson" {
			f.t.Error("commit is not NDJSON")
		}
		sc := bufio.NewScanner(r.Body)
		for sc.Scan() {
			var line map[string]any
			json.Unmarshal(sc.Bytes(), &line)
			f.commit = append(f.commit, line)
		}
		w.Write([]byte(`{"commitOid":"c0ffee0000000000000000000000000000000000"}`))
	case strings.HasPrefix(p, "/api/models/"+target+"/tag/"):
		var in struct{ Tag string }
		json.NewDecoder(r.Body).Decode(&in)
		f.tagged = strings.TrimPrefix(p, "/api/models/"+target+"/tag/") + " " + in.Tag
	default:
		f.t.Errorf("unexpected call %s %s", r.Method, p)
		http.Error(w, "unexpected", 500)
	}
}

func sum(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// testKit writes a kit whose weights come from sourceRepo and whose engine and license are local.
func testKit(t *testing.T) *manifest.Kit {
	dir := t.TempDir()
	files := map[string][]byte{
		"model/w.gguf":        []byte("GGUF weights here"),
		"model/LICENSE":       []byte("license text"),
		"engine/p/eng.tar.gz": []byte("an engine archive, longer than eight bytes"),
		manifest.FileName:     nil,
		"README.md":           []byte("# card\n"),
		".omk/destinations":   []byte(target + "\n"),
	}
	for name, b := range files {
		if b == nil {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, b, 0o644)
	}
	w, lic, eng := files["model/w.gguf"], files["model/LICENSE"], files["engine/p/eng.tar.gz"]
	m := &manifest.Manifest{
		Name: "my-kit", Version: "2",
		Model: manifest.Model{Files: []manifest.File{
			{File: "model/w.gguf", Role: "weights", SHA256: sum(w), Size: int64(len(w)),
				URL: "https://huggingface.co/" + sourceRepo + "/resolve/0123456789012345678901234567890123456789/w.gguf"},
			{File: "model/LICENSE", Role: "license", SHA256: sum(lic), Size: int64(len(lic)),
				URL: "https://huggingface.co/" + sourceRepo + "/resolve/0123456789012345678901234567890123456789/LICENSE"},
		}},
		Engine: manifest.Engine{Platforms: map[string]manifest.Platform{
			"p": {Assets: []manifest.File{{File: "engine/p/eng.tar.gz", SHA256: sum(eng), Size: int64(len(eng)),
				URL: "https://github.com/x/y/releases/download/1/eng.tar.gz"}}},
		}},
	}
	os.WriteFile(filepath.Join(dir, manifest.FileName), []byte("omk: \"0.1\"\n"), 0o644)
	return &manifest.Kit{Dir: dir, Manifest: m}
}

type noEvents struct{}

func (noEvents) Step(string, ...any)            {}
func (noEvents) Progress(string) store.Progress { return nil }
func (noEvents) Done()                          {}

func TestPushHF(t *testing.T) {
	hub := newFakeHub(t)
	kit := testKit(t)
	w := kit.Manifest.Model.Files[0]
	// The source holds the weights in large file storage, and the license as a small text file.
	hub.source["w.gguf"] = RemoteFile{Path: "w.gguf", Type: "file", Size: w.Size, XetHash: "xet123",
		LFS: &struct {
			SHA256 string `json:"oid"`
			Size   int64  `json:"size"`
		}{w.SHA256, w.Size}}
	hub.source["LICENSE"] = RemoteFile{Path: "LICENSE", Type: "file", Size: 12}

	h := &HF{Endpoint: hub.srv.URL, Token: "t", Client: hub.srv.Client()}
	r, _ := ref.Parse(target)
	plan, err := PlanHF(context.Background(), h, kit, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	how := map[string]string{}
	for _, s := range plan.Steps {
		how[s.File.File] = s.How
	}
	want := map[string]string{"model/w.gguf": Copy, "model/LICENSE": Upload, "engine/p/eng.tar.gz": Upload}
	for f, h := range want {
		if how[f] != h {
			t.Errorf("%s: %s, want %s", f, how[f], h)
		}
	}
	if plan.Tag != "v2" {
		t.Errorf("tag %s", plan.Tag)
	}

	commit, err := PushHF(context.Background(), h, kit, plan, "acme", "my-kit-OMK", true, noEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if hub.created["visibility"] != "private" || hub.created["organization"] != "acme" {
		t.Errorf("created %v", hub.created)
	}
	if len(hub.dupes) != 1 || hub.dupes[0] != w.SHA256 {
		t.Errorf("weights copied server-side: %v", hub.dupes)
	}
	eng := kit.Manifest.Engine.Platforms["p"].Assets[0]
	if got := string(hub.uploaded[eng.SHA256]); got != "an engine archive, longer than eight bytes" {
		t.Errorf("engine uploaded in parts as %q", got)
	}
	if _, ok := hub.uploaded[w.SHA256]; ok {
		t.Error("the weights must not be uploaded")
	}

	byPath := map[string]map[string]any{}
	for _, l := range hub.commit[1:] {
		v := l["value"].(map[string]any)
		byPath[v["path"].(string)] = l
	}
	if hub.commit[0]["key"] != "header" {
		t.Error("the commit starts with its header")
	}
	for path, key := range map[string]string{"model/w.gguf": "lfsFile", "engine/p/eng.tar.gz": "lfsFile",
		"model/LICENSE": "file", "omk.yaml": "file", "README.md": "file"} {
		if byPath[path] == nil || byPath[path]["key"] != key {
			t.Errorf("%s in the commit: %v", path, byPath[path])
		}
	}
	if _, ok := byPath[".omk/destinations"]; ok {
		t.Error(".omk is never published")
	}
	content, _ := base64.StdEncoding.DecodeString(byPath["model/LICENSE"]["value"].(map[string]any)["content"].(string))
	if string(content) != "license text" {
		t.Errorf("license content %q", content)
	}
	if commit == "" || hub.tagged != commit+" v2" {
		t.Errorf("tagged %q, commit %q", hub.tagged, commit)
	}
}

func TestPushRefusesAPublishedVersion(t *testing.T) {
	hub := newFakeHub(t)
	hub.tags = []string{"v1", "v2"}
	h := &HF{Endpoint: hub.srv.URL, Client: hub.srv.Client()}
	r, _ := ref.Parse(target)
	_, err := PlanHF(context.Background(), h, testKit(t), r, Options{})
	if err == nil || !strings.Contains(err.Error(), "raise version") {
		t.Errorf("err = %v", err)
	}
}

func TestReferenceLeavesLinkedFilesOut(t *testing.T) {
	hub := newFakeHub(t)
	h := &HF{Endpoint: hub.srv.URL, Client: hub.srv.Client()}
	r, _ := ref.Parse(target)
	plan, err := PlanHF(context.Background(), h, testKit(t), r, Options{Reference: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range plan.Steps {
		if s.How != Reference {
			t.Errorf("%s: %s", s.File.File, s.How)
		}
	}
	if plan.Bytes() != 0 {
		t.Errorf("sends %d bytes", plan.Bytes())
	}
}

func TestWriteOut(t *testing.T) {
	kit := testKit(t)
	out := t.TempDir()
	r, _ := ref.Parse("example.org/acme/my-kit-OMK")
	folder, err := WriteOut(kit, out, r, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"v2", "latest"} {
		for _, f := range []string{"omk.yaml", "README.md", "model/w.gguf", "engine/p/eng.tar.gz"} {
			if _, err := os.Stat(filepath.Join(out, "acme", "my-kit-OMK", v, filepath.FromSlash(f))); err != nil {
				t.Errorf("%s/%s: %v", v, f, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(folder, ".omk")); err == nil {
		t.Error(".omk is never published")
	}
	if _, err := WriteOut(kit, out, r, false); err == nil {
		t.Error("a published version folder must never be written again")
	}
}

func TestHFSource(t *testing.T) {
	repo, rev, path, ok := hfSource("https://huggingface.co/org/repo/resolve/abc/sub/dir/f%20x.gguf")
	if !ok || repo != "org/repo" || rev != "abc" || path != "sub/dir/f x.gguf" {
		t.Errorf("%v %q %q %q", ok, repo, rev, path)
	}
	if _, _, _, ok := hfSource("https://github.com/org/repo/releases/download/1/x"); ok {
		t.Error("not a Hugging Face file")
	}
}
