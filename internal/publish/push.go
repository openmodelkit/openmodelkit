package publish

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// How a file reaches the published kit.
const (
	Copy      = "copied server-side"
	Upload    = "uploaded"
	Reference = "linked to its url"
	Unchanged = "already there"
)

// Step is what push does with one file.
type Step struct {
	File   manifest.File
	How    string
	Source string // for Copy: the repository it is copied from
	remote RemoteFile
}

// Plan is everything a push to Hugging Face will do, worked out before anything is written.
type Plan struct {
	Repo    string // org/kit
	Tag     string // v<version>
	Steps   []Step
	Deletes []string // files of the previous version the new one no longer has
}

// Bytes is how much this machine sends.
func (p *Plan) Bytes() int64 {
	var n int64
	for _, s := range p.Steps {
		if s.How == Upload {
			n += s.File.Size
		}
	}
	return n
}

// Options change how files reach the kit.
type Options struct {
	// Reference publishes files that have a url only as that link (manifest-only publishing,
	// spec §7.1): the kit is lighter, and stops working if the source goes away.
	Reference bool
	// UploadAll sends every file from this machine, never copying server-side.
	UploadAll bool
	// Private creates the repository private, to look at the kit before anyone else can.
	Private bool
}

// hfResolve reads https://huggingface.co/<org>/<repo>/resolve/<revision>/<path>.
var hfResolve = regexp.MustCompile(`^/([^/]+/[^/]+)/resolve/([^/]+)/(.+)$`)

func hfSource(raw string) (repo, revision, path string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "huggingface.co" {
		return "", "", "", false
	}
	m := hfResolve.FindStringSubmatch(u.Path)
	if m == nil {
		return "", "", "", false
	}
	p, err := url.PathUnescape(m[3])
	if err != nil {
		return "", "", "", false
	}
	rev, _ := url.PathUnescape(m[2])
	return m[1], rev, p, true
}

// Version tag of a kit on a host (spec §7.2).
func Version(m *manifest.Manifest) string {
	v := strings.TrimPrefix(m.Version, "v")
	if v == "" {
		v = "1"
	}
	return "v" + v
}

// PlanHF works out a push of the kit to Hugging Face: it refuses a version that is already
// published, and decides for each file whether it is copied server-side, uploaded or linked.
func PlanHF(ctx context.Context, h *HF, kit *manifest.Kit, target ref.Ref, opt Options) (*Plan, error) {
	m := kit.Manifest
	p := &Plan{Repo: target.Org + "/" + target.Kit, Tag: Version(m)}

	tags, err := h.Tags(ctx, p.Repo)
	if err != nil {
		if api, ok := err.(*APIError); !ok || api.Status != 404 {
			return nil, err
		}
	}
	for _, t := range tags {
		if strings.EqualFold(t, p.Tag) {
			return nil, fmt.Errorf("version %s is already published at %s, and a published version never changes (spec §7.1): raise version in omk.yaml", strings.TrimPrefix(p.Tag, "v"), p.Repo)
		}
	}

	// Files that have a url on Hugging Face: ask their source what it holds, once per revision.
	type src struct{ repo, rev string }
	wanted := map[src][]string{}
	for _, f := range m.AllFiles() {
		if repo, rev, path, ok := hfSource(f.URL); ok && !opt.UploadAll {
			wanted[src{repo, rev}] = append(wanted[src{repo, rev}], path)
		}
	}
	known := map[string]RemoteFile{} // by url
	sources := map[string]string{}
	for s, paths := range wanted {
		info, err := h.PathsInfo(ctx, s.repo, s.rev, paths)
		if err != nil {
			return nil, fmt.Errorf("asking %s what it holds: %w", s.repo, err)
		}
		for path, rf := range info {
			u := "https://huggingface.co/" + s.repo + "/resolve/" + s.rev + "/" + path
			known[u] = rf
			sources[u] = s.repo
		}
	}

	// Files the kit's repository already holds, from a previous version, stay where they are.
	var paths []string
	for _, f := range m.AllFiles() {
		paths = append(paths, f.File)
	}
	here, err := h.PathsInfo(ctx, p.Repo, "main", paths)
	if err != nil {
		if api, ok := err.(*APIError); !ok || api.Status != 404 {
			return nil, err
		}
	}

	for _, f := range m.AllFiles() {
		step := Step{File: f, How: Upload}
		if rf, ok := here[f.File]; ok && rf.SHA256() == f.SHA256 && f.SHA256 != "" {
			step.How = Unchanged
		} else if repo, rev, path, ok := hfSource(f.URL); ok && !opt.UploadAll {
			u := "https://huggingface.co/" + repo + "/resolve/" + rev + "/" + path
			// Only files in large file storage, with a Xet hash, can be copied; the others (small
			// text files) are uploaded, which costs nothing.
			if rf, found := known[u]; found && rf.SHA256() == f.SHA256 && rf.XetHash != "" {
				step.How, step.Source, step.remote = Copy, sources[u], rf
			}
		}
		if opt.Reference && f.URL != "" {
			step.How = Reference
		}
		p.Steps = append(p.Steps, step)
	}

	// What the previous version holds that this one does not is removed from main; the previous
	// version stays whole under its own tag.
	existing, err := h.Files(ctx, p.Repo, "main")
	if err != nil {
		if api, ok := err.(*APIError); !ok || api.Status != 404 {
			return nil, err
		}
	}
	keep := map[string]bool{manifest.FileName: true, "README.md": true, ".gitattributes": true}
	for _, s := range p.Steps {
		if s.How != Reference {
			keep[s.File.File] = true
		}
	}
	for _, f := range existing {
		if !keep[f] {
			p.Deletes = append(p.Deletes, f)
		}
	}
	sort.Strings(p.Deletes)
	return p, nil
}

// Events reports what push is doing.
type Events interface {
	Step(format string, args ...any)
	Progress(label string) store.Progress
	Done()
}

// PushHF carries out a plan: creates the repository, copies and uploads the files, commits them
// with the manifest and the model card, and tags the version. It returns the commit.
func PushHF(ctx context.Context, h *HF, kit *manifest.Kit, p *Plan, org, name string, private bool, ev Events) (string, error) {
	ev.Step("creating %s", p.Repo)
	if err := h.CreateRepo(ctx, org, name, private); err != nil {
		return "", err
	}

	// Server-side copies, grouped by source repository.
	bySource := map[string][]RemoteFile{}
	for _, s := range p.Steps {
		if s.How == Copy {
			bySource[s.Source] = append(bySource[s.Source], s.remote)
		}
	}
	for source, files := range bySource {
		ev.Step("copying %d file(s) from %s, server-side", len(files), source)
		if err := h.Duplicate(ctx, source, p.Repo, files); err != nil {
			return "", err
		}
	}

	// The files this machine sends: every Upload step, the manifest and the model card.
	var local []LocalFile
	for _, s := range p.Steps {
		if s.How == Upload {
			local = append(local, LocalFile{s.File.File, kit.Path(s.File.File), s.File.SHA256, s.File.Size})
		}
	}
	extras := []string{manifest.FileName}
	if _, err := os.Stat(kit.Path("README.md")); err == nil {
		extras = append(extras, "README.md")
	}
	content := map[string][]byte{}
	for _, name := range extras {
		b, err := os.ReadFile(kit.Path(name))
		if err != nil {
			return "", err
		}
		content[name] = b
		local = append(local, LocalFile{Path: name, Disk: kit.Path(name), Size: int64(len(b))})
	}

	modes, err := h.UploadModes(ctx, p.Repo, local)
	if err != nil {
		return "", err
	}
	var lfs []LocalFile
	var ops []Operation
	for _, f := range local {
		if modes[f.Path] == "lfs" {
			if f.SHA256 == "" {
				return "", fmt.Errorf("%s must go to large file storage, and has no hash", f.Path)
			}
			lfs = append(lfs, f)
			ops = append(ops, Operation{Path: f.Path, SHA256: f.SHA256, Size: f.Size})
			continue
		}
		b, ok := content[f.Path]
		if !ok {
			if b, err = os.ReadFile(f.Disk); err != nil {
				return "", err
			}
		}
		ops = append(ops, Operation{Path: f.Path, Content: b})
	}
	if len(lfs) > 0 {
		ev.Step("uploading %d file(s)", len(lfs))
		err := h.UploadLFS(ctx, p.Repo, lfs, func(f LocalFile) store.Progress { return ev.Progress("uploading " + filepath.Base(f.Path)) })
		ev.Done()
		if err != nil {
			return "", err
		}
	}
	for _, s := range p.Steps {
		if s.How == Copy || s.How == Unchanged {
			ops = append(ops, Operation{Path: s.File.File, SHA256: s.File.SHA256, Size: s.File.Size})
		}
	}
	for _, d := range p.Deletes {
		ops = append(ops, Operation{Path: d, Delete: true})
	}

	ev.Step("committing %s %s", kit.Manifest.Name, p.Tag)
	commit, err := h.Commit(ctx, p.Repo, fmt.Sprintf("%s %s", kit.Manifest.Name, p.Tag), ops)
	if err != nil {
		return "", err
	}
	ev.Step("tagging %s", p.Tag)
	if err := h.Tag(ctx, p.Repo, commit, p.Tag, kit.Manifest.Name+" "+p.Tag); err != nil {
		return commit, fmt.Errorf("committed %s, but tagging it %s failed: %w", commit, p.Tag, err)
	}
	return commit, nil
}

// WriteOut lays the kit out under dir the way a host serves it (spec §7.1):
// <dir>/<org>/<kit>/v<N>/ and <dir>/<org>/<kit>/latest/, every file a copy. A version folder that
// already exists is refused, since a published version never changes.
func WriteOut(kit *manifest.Kit, dir string, target ref.Ref, reference bool) (string, error) {
	base := filepath.Join(dir, target.Org, target.Kit)
	version := filepath.Join(base, Version(kit.Manifest))
	if _, err := os.Stat(version); err == nil {
		return "", fmt.Errorf("%s already exists, and a published version never changes (spec §7.1): raise version in omk.yaml", version)
	}
	files := []string{manifest.FileName}
	if _, err := os.Stat(kit.Path("README.md")); err == nil {
		files = append(files, "README.md")
	}
	for _, f := range kit.Manifest.AllFiles() {
		if reference && f.URL != "" {
			continue
		}
		files = append(files, f.File)
	}
	latest := filepath.Join(base, "latest")
	if err := os.RemoveAll(latest); err != nil {
		return "", err
	}
	for _, folder := range []string{version, latest} {
		for _, f := range files {
			if err := fetch.CloneOrCopy(kit.Path(f), filepath.Join(folder, filepath.FromSlash(f))); err != nil {
				return "", err
			}
		}
	}
	return version, nil
}
