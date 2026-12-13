package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/publish"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
	"github.com/openmodelkit/openmodelkit/internal/verify"
)

// Where a kit folder remembers the names it was pushed to, like a git remote. The folder is the
// author's own state: it is not part of the kit and is never published (spec §1).
const destinationsFile = ".omk/destinations"

func savedDestinations(dir string) []string {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(destinationsFile)))
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// saveDestination puts name first among the saved destinations: the latest name given is the one
// the model card shows.
func saveDestination(dir, name string) error {
	list := []string{name}
	for _, d := range savedDestinations(dir) {
		if !strings.EqualFold(d, name) {
			list = append(list, d)
		}
	}
	path := filepath.Join(dir, filepath.FromSlash(destinationsFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(list, "\n")+"\n"), 0o644)
}

func cmdPush(ctx context.Context, args []string) error {
	var reference, uploadAll, dryRun, private bool
	var out string
	_, pos, err := flags("push", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&reference, "reference", false, "publish files that have a url only as that link (lighter; the kit breaks if the source goes away)")
		fs.BoolVar(&uploadAll, "upload-all", false, "upload every file from this machine instead of copying it server-side")
		fs.StringVar(&out, "out", "", "write the kit into this folder the way any host serves it, instead of uploading")
		fs.BoolVar(&dryRun, "dry-run", false, "show what would be done, and do nothing")
		fs.BoolVar(&private, "private", false, "create the Hugging Face repository private, to check the kit before it is public")
	})
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("which kit? omk push <folder> [org/kit]")
	}
	dir, err := filepath.Abs(pos[0])
	if err != nil {
		return err
	}
	names := pos[1:]
	saved := len(names) == 0
	if saved {
		names = savedDestinations(dir)
		if len(names) == 0 {
			return fmt.Errorf("where to? Give a name the first time, like omk push %s your-org/%s-OMK", pos[0], filepath.Base(dir))
		}
	}
	var targets []ref.Ref
	for _, n := range names {
		r, err := ref.Parse(n)
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if r.Version != "" {
			return fmt.Errorf("%s: the version comes from omk.yaml, not from the name", n)
		}
		if out == "" && r.Host != "huggingface.co" {
			return fmt.Errorf("omk uploads directly only to Hugging Face. For %s, write the kit with --out <folder> and upload that folder with your own tool", r.Host)
		}
		targets = append(targets, r)
	}

	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Save()
	u := newUI(false)
	kit, err := manifest.Load(dir)
	if err != nil {
		return err
	}
	if err := publishable(u, s, kit); err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToUpper(targets[0].Kit), "-OMK") {
		u.Warn("kit names usually end in -OMK, so people see a ready-to-run kit (spec §7)")
	}

	if out != "" {
		for _, t := range targets {
			if dryRun {
				u.Println("Would write %s into %s", t.Org+"/"+t.Kit, out)
				continue
			}
			folder, err := publish.WriteOut(kit, out, t, reference)
			if err != nil {
				return err
			}
			u.Println("%s Written to %s. Upload %s to %s as it is.", u.Green("✓"), folder, filepath.Join(out, t.Org), t.Host)
			if err := saveDestination(dir, t.String()); err != nil {
				return err
			}
		}
		return nil
	}

	token := publish.HFToken()
	if token == "" {
		return fmt.Errorf("no Hugging Face token: log in with `hf auth login`, or set HF_TOKEN to a token with write access")
	}
	h := publish.NewHF(token)
	for _, t := range targets {
		plan, err := publish.PlanHF(ctx, h, kit, t, publish.Options{Reference: reference, UploadAll: uploadAll})
		if err != nil {
			return err
		}
		showPlan(u, plan)
		if dryRun {
			continue
		}
		commit, err := publish.PushHF(ctx, h, kit, plan, t.Org, t.Kit, private, pushEvents{u})
		if err != nil {
			return err
		}
		if err := saveDestination(dir, t.Org+"/"+t.Kit); err != nil {
			return err
		}
		u.Println("")
		u.Println("%s https://huggingface.co/%s, %s (commit %s)", u.Green("Published."), plan.Repo, plan.Tag, commit[:min(12, len(commit))])
		u.Println("Anyone can run it with: omk run %s", plan.Repo)
	}
	return nil
}

// publishable runs the checks a kit must pass before it leaves this machine: what build checks,
// apart from the test and the card, which build owns.
func publishable(u *ui.UI, s *store.Store, kit *manifest.Kit) error {
	if err := verify.Unlisted(kit); err != nil {
		return err
	}
	if err := verify.CodeFree(kit); err != nil {
		return err
	}
	bad := 0
	for _, r := range verify.Integrity(s, kit, kit.Manifest.AllFiles(), false, nil) {
		if r.Status != verify.OK {
			u.Println("%s %s %s %s", u.Red("✗"), r.File, r.Status, r.Detail)
			bad++
		}
	}
	if bad > 0 {
		return errors.New("some files do not match the manifest: run omk build again")
	}
	if contains(kit.Manifest.Model.Type, "text") && !hasMatchingResult(kit.Manifest) {
		return errors.New("no test result matches these files: run omk build first")
	}
	return nil
}

func showPlan(u *ui.UI, p *publish.Plan) {
	u.Println("%s %s", u.Bold(p.Repo), p.Tag)
	for _, st := range p.Steps {
		how := st.How
		if st.How == publish.Copy {
			how += " from " + st.Source
		}
		u.Println("  %-60s %9s  %s", st.File.File, ui.Bytes(st.File.Size), u.Dim(how))
	}
	for _, d := range p.Deletes {
		u.Println("  %-60s %9s  %s", d, "", u.Dim("removed (kept in the previous version's tag)"))
	}
	u.Println("This machine sends %s, plus the manifest and the model card.", ui.Bytes(p.Bytes()))
}

type pushEvents struct{ u *ui.UI }

func (e pushEvents) Step(format string, args ...any)      { e.u.Step(format, args...) }
func (e pushEvents) Progress(label string) store.Progress { return e.u.Progress(label) }
func (e pushEvents) Done()                                { e.u.Done() }
