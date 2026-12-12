package main

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/openmodelkit/openmodelkit/internal/bench"
	"github.com/openmodelkit/openmodelkit/internal/engine"
	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
	"github.com/openmodelkit/openmodelkit/internal/verify"
)

func cmdVerify(ctx context.Context, args []string) error {
	var jsonOut, source, full, all bool
	var forced string
	_, pos, err := flags("verify", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
		fs.BoolVar(&source, "source", false, "also check every file against where it was published")
		fs.BoolVar(&full, "full", false, "hash every file again, ignoring the hash cache")
		fs.BoolVar(&all, "all-platforms", false, "check every platform's engine assets, not only this machine's")
		fs.StringVar(&forced, "platform", "", "check this platform's engine assets")
	})
	if err != nil {
		return err
	}
	arg, err := one(pos, "kit")
	if err != nil {
		return err
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Save()
	kit, err := loadKit(s, arg)
	if err != nil {
		return err
	}
	u := newUI(jsonOut)
	m := kit.Manifest

	files, scope := filesToCheck(m, forced, all, u)
	u.Step("Checking %d files (%s)", len(files), scope)
	integrity := verify.Integrity(s, kit, files, full, func(f manifest.File) store.Progress {
		return u.Progress("hashing " + path.Base(f.File))
	})
	u.Done()

	var authenticity []verify.FileResult
	if source {
		u.Step("Checking every file against its source")
		authenticity = verify.Authenticity(ctx, s, files)
	}

	failed := report(u, "Integrity", integrity)
	// What is in the folder besides the listed files, and whether the model files are data.
	var contentProblems []string
	if err := verify.Unlisted(kit); err != nil {
		contentProblems = append(contentProblems, err.Error())
	}
	if err := verify.CodeFree(kit); err != nil {
		contentProblems = append(contentProblems, err.Error())
	}
	if len(contentProblems) > 0 {
		failed = true
		if !jsonOut {
			u.Println("")
			u.Println("%s", u.Bold("Content"))
			for _, p := range contentProblems {
				u.Println("%s %s", u.Red("✗"), p)
			}
		}
	}
	if source {
		if report(u, "Authenticity", authenticity) {
			failed = true
		}
	}
	u.Result(map[string]any{"ok": !failed, "scope": scope, "integrity": integrity, "authenticity": authenticity, "content": contentProblems})
	if failed {
		return exitError(1)
	}
	if !jsonOut {
		u.Println("")
		unchecked := 0
		for _, r := range authenticity {
			if r.Status == verify.NotChecked || r.Status == verify.NotFound {
				unchecked++
			}
		}
		if source && unchecked > 0 {
			u.Println("%s %s", u.Green("The kit is intact."),
				u.Yellow(fmt.Sprintf("%d of %d files could not be checked against their source.", unchecked, len(authenticity))))
		} else if source {
			u.Println("%s", u.Green("The kit is intact, and its files match what their sources publish."))
		} else {
			u.Println("%s %s", u.Green("The kit is intact."), u.Dim("Add --source to check where its files come from."))
		}
	}
	return nil
}

// filesToCheck returns the model files plus the engine assets of the platforms in scope.
func filesToCheck(m *manifest.Manifest, forced string, all bool, u *ui.UI) ([]manifest.File, string) {
	if all {
		return m.AllFiles(), "all platforms"
	}
	if forced != "" {
		return m.FilesFor(forced), forced
	}
	if info, err := machine.Detect(); err == nil {
		if p, err := info.Choose(m.PlatformNames(), ""); err == nil {
			return m.FilesFor(p), p
		}
	}
	u.Warn("none of the kit's platforms fits this machine: checking all of them")
	return m.AllFiles(), "all platforms"
}

// report prints one section and says whether something failed (not-checked does not fail).
func report(u *ui.UI, title string, results []verify.FileResult) bool {
	failed := false
	u.Println("")
	u.Println("%s", u.Bold(title))
	for _, r := range results {
		var mark string
		switch r.Status {
		case verify.OK:
			mark = u.Green("✓")
		case verify.NotChecked, verify.NotFound:
			mark = u.Yellow("–")
		default:
			mark = u.Red("✗")
			failed = true
		}
		line := fmt.Sprintf("%s %s", mark, r.File)
		if r.Status != verify.OK {
			line += "  " + string(r.Status)
		}
		if r.Detail != "" {
			line += u.Dim("  (" + r.Detail + ")")
		}
		u.Println("%s", line)
	}
	return failed
}

// prepareRun is what run and test share: machine, platform, requirements, integrity, engine.
func prepareRun(ctx context.Context, s *store.Store, u *ui.UI, kit *manifest.Kit, forced string, force, unverified bool) (*machine.Info, string, *engine.Prepared, error) {
	info, err := machine.Detect()
	if err != nil {
		return nil, "", nil, err
	}
	platform, checks, fits, err := checkMachine(kit.Manifest, info, forced)
	if err != nil {
		return nil, "", nil, err
	}
	if !fits {
		for _, c := range checks {
			if c.OK != nil && !*c.OK {
				u.Warn("%s: needs %s, this machine has %s", c.What, c.Need, c.Have)
			}
		}
		if !force {
			return nil, "", nil, failf("requirements_not_met", "this machine does not meet the kit's requirements (--force to try anyway)")
		}
	}

	files := kit.Manifest.FilesFor(platform)
	u.Step("Checking the kit's files")
	results := verify.Integrity(s, kit, files, false, func(f manifest.File) store.Progress {
		return u.Progress("hashing " + path.Base(f.File))
	})
	u.Done()
	_ = s.Save()
	for _, r := range results {
		if r.Status != verify.OK {
			return nil, "", nil, fmt.Errorf("%s: %s %s (run omk verify for details)", r.File, r.Status, r.Detail)
		}
	}

	if err := verify.Unlisted(kit); err != nil {
		return nil, "", nil, err
	}
	if err := verify.CodeFree(kit); err != nil {
		return nil, "", nil, err
	}
	if err := engine.CheckPythonModule(kit, platform); err != nil {
		return nil, "", nil, err
	}
	if err := checkEngineOrigin(ctx, s, u, kit, platform, unverified); err != nil {
		return nil, "", nil, err
	}

	var log = u.Err
	if u.JSON {
		log = discard{}
	}
	prepared, err := engine.Prepare(s, kit, platform, log)
	if err != nil {
		return nil, "", nil, err
	}
	return info, platform, prepared, nil
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func cmdRun(ctx context.Context, args []string) error {
	var jsonOut, verbose, force, unverified, serve, hideThinking bool
	var port int
	var forced string
	var timeout time.Duration
	_, pos, err := flags("run", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON event lines (for apps)")
		fs.BoolVar(&verbose, "verbose", false, "show the engine's own output")
		fs.BoolVar(&force, "force", false, "run even if the machine does not meet the requirements")
		fs.BoolVar(&unverified, "unverified-engine", false, "run an engine that could not be verified with its publisher (offline machines)")
		fs.IntVar(&port, "port", 0, "port to listen on (default: a free one)")
		fs.StringVar(&forced, "platform", "", "use this platform of the kit")
		fs.DurationVar(&timeout, "timeout", 15*time.Minute, "how long to wait for the engine to be ready")
		fs.BoolVar(&hideThinking, "hidethinking", false, "in the chat, do not show the model's reasoning")
		fs.BoolVar(&serve, "serve", false, "only start the engine and its API, without the chat in the terminal")
	})
	if err != nil {
		return err
	}
	arg, err := one(pos, "kit")
	if err != nil {
		return err
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	kit, err := loadKit(s, arg)
	// One command to try a kit: a name that is not in the store yet is pulled first, with the same
	// checks as omk pull (disk, machine, questions).
	if errorCode(err) == "kit_not_found" && ref.Looks(arg) {
		var pullArgs []string
		if jsonOut {
			pullArgs = append(pullArgs, "--json")
		}
		if forced != "" {
			pullArgs = append(pullArgs, "--platform", forced)
		}
		if force {
			pullArgs = append(pullArgs, "--yes")
		}
		pullThenRun = true
		if err := cmdPull(ctx, append(pullArgs, arg)); err != nil {
			return err
		}
		kit, err = loadKit(s, arg)
	}
	if err != nil {
		return err
	}
	u := newUI(jsonOut)

	_, platform, prepared, err := prepareRun(ctx, s, u, kit, forced, force, unverified)
	if err != nil {
		return err
	}

	u.Step("Starting %s %s (%s)", kit.Manifest.Engine.Name, kit.Manifest.Engine.Tested, platform)
	if !u.Verbose {
		u.Println("%s", u.Dim(fmt.Sprintf("Starting %s from %s…", kit.Manifest.Engine.Name,
			summarizeOrigins(origins(kit.Manifest.Engine.Platforms[platform].Assets)))))
	}
	opt := engine.Options{Port: port, Timeout: timeout}
	if verbose && !jsonOut {
		opt.Echo = os.Stderr
	}
	run, err := engine.Start(ctx, s, kit, platform, prepared, opt)
	if err != nil {
		return err
	}
	defer run.Stop()

	// Everything an app needs to talk to the engine as the kit means it: where, which model name,
	// and the fields to send with each request (spec §2.6).
	u.Event("ready", map[string]any{"api": run.API, "ui": run.UI, "port": run.Port, "platform": platform,
		"pid": run.Group.Cmd.Process.Pid, "log": run.LogPath, "model": kit.Manifest.Engine.Launch.Model,
		"request": bench.RequestFields(kit.Manifest, ""), "context": kit.Manifest.Recipe.Context})
	// A person gets a conversation right away; an app (--json), a script (no terminal) or --serve
	// gets the engine and its addresses.
	if !jsonOut && !serve && ui.StdinIsTerminal() {
		return chatLoop(ctx, u, run, kit, hideThinking)
	}
	if !jsonOut {
		u.Println("")
		u.Println("%s %s is running.", u.Green("●"), u.Bold(kit.Manifest.Name))
		u.Println("")
		if run.UI != "" {
			u.Println("  Chat      %s", run.UI)
		}
		u.Println("  API       %s  (OpenAI-compatible)", run.API)
		if r := kit.Manifest.Recipe.Reasoning; r != nil {
			u.Println("  Reasoning default %s; send the level's fields in each request", r.Default)
		}
		u.Println("  Log       %s", run.LogPath)
		u.Println("")
		u.Println("%s", u.Dim("Ctrl-C to stop."))
	}

	select {
	case <-ctx.Done():
		u.Step("Stopping the engine")
		return nil
	case <-run.Exited():
		u.Event("exited", map[string]any{"error": fmt.Sprint(run.Group.Err())})
		return failf("engine_stopped", "the engine stopped on its own (%v); its log: %s", run.Group.Err(), run.LogPath)
	}
}

// checkEngineOrigin checks the engine against its publisher before it is started (spec §3, §4). A
// file that differs from what its publisher shows stops the run: the kit was altered. A file that
// could not be confirmed (offline, or its source no longer has it) runs only with
// --unverified-engine, unless it was confirmed on an earlier run. There is no question about the
// publisher: people run a kit because someone they know pointed them to it, and the line printed
// here says where the engine comes from.
func checkEngineOrigin(ctx context.Context, s *store.Store, u *ui.UI, kit *manifest.Kit, platform string, unverified bool) error {
	assets := kit.Manifest.Engine.Platforms[platform].Assets
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	results := verify.Authenticity(cctx, s, assets)
	unchecked := 0
	for _, r := range results {
		switch r.Status {
		case verify.Mismatch:
			return failf("engine_altered", "the engine file %s is not what its publisher published (%s): the kit was altered, so it will not be started", r.File, r.Detail)
		case verify.NotChecked, verify.NotFound:
			unchecked++
		}
	}

	// An engine runs only once its files were confirmed with their publisher, now or on an earlier
	// run (the result is remembered, so a verified kit runs offline). Trusting an origin is not
	// enough: a kit could name a trusted origin in its url and carry other bytes, and go unchecked
	// whenever the network is down (spec §3).
	if unchecked > 0 && !unverified {
		var names []string
		for _, r := range results {
			switch r.Status {
			case verify.NotChecked:
				names = append(names, path.Base(r.File)+" ("+r.Detail+")")
			case verify.NotFound:
				names = append(names, path.Base(r.File)+" (its source no longer has it: the kit's hashes still hold, but its publisher cannot confirm it)")
			}
		}
		offline := false
		for _, r := range results {
			if r.Status == verify.NotChecked {
				offline = true
			}
		}
		hint := "pass --unverified-engine to run it anyway"
		if offline {
			hint = "connect to the internet once so it can be checked (it is then remembered), or " + hint
		}
		return failf("engine_unverified", "the engine has not been verified with its publisher: %s. To start it, %s", strings.Join(names, "; "), hint)
	}

	name := kit.Manifest.Engine.Name
	shown := summarizeOrigins(origins(assets))
	u.Event("engine", map[string]any{"origins": origins(assets), "verified": unchecked == 0})
	if unchecked > 0 {
		u.Warn("%s from %s: not verified with its publisher (--unverified-engine)", name, shown)
		return nil
	}
	u.Step("%s from %s, as its publisher released it", name, shown)
	return nil
}

// summarizeOrigins keeps a long list of PyPI projects readable.
func summarizeOrigins(list []string) string {
	var other, pypi []string
	for _, o := range list {
		if p, ok := strings.CutPrefix(o, "pypi.org/project/"); ok {
			pypi = append(pypi, p)
		} else {
			other = append(other, o)
		}
	}
	if len(pypi) > 0 {
		shown := pypi
		if len(shown) > 4 {
			shown = append(append([]string{}, pypi[:4]...), fmt.Sprintf("… %d packages", len(pypi)))
		}
		other = append(other, "PyPI ("+strings.Join(shown, ", ")+")")
	}
	return strings.Join(other, ", ")
}

// origins names where files come from: github.com/<owner>/<repo>, PyPI, or the host.
func origins(files []manifest.File) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range files {
		o := originOf(f.URL)
		if o != "" && !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	return out
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case u.Host == "github.com" && len(parts) >= 2:
		return "github.com/" + strings.ToLower(parts[0]) + "/" + strings.ToLower(parts[1])
	case u.Host == "huggingface.co" && len(parts) >= 2:
		return "huggingface.co/" + strings.ToLower(parts[0]) + "/" + strings.ToLower(parts[1])
	case u.Host == "files.pythonhosted.org" && strings.HasSuffix(u.Path, ".whl"):
		// A wheel's project is the first part of its name (PEP 427), normalized (PEP 503).
		file, _ := url.PathUnescape(parts[len(parts)-1])
		project := strings.ToLower(strings.SplitN(file, "-", 2)[0])
		project = strings.NewReplacer("_", "-", ".", "-").Replace(project)
		return "pypi.org/project/" + project
	}
	return strings.ToLower(u.Host)
}
