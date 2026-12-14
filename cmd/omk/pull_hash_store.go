package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
	"github.com/openmodelkit/openmodelkit/internal/verify"
)

type pullEvents struct {
	u   *ui.UI
	bar func(item string) store.Progress
}

func (e pullEvents) File(f manifest.File, state string) {
	e.u.Event("file", map[string]any{"file": f.File, "state": state, "size": f.Size})
	switch state {
	case "have":
		e.u.Step("%s already in the store", f.File)
	case "found":
		e.u.Step("%s found on this computer, not downloaded", f.File)
	default:
		e.u.Step("%s %s (%s)", state, f.File, ui.Bytes(f.Size))
	}
}

func (e pullEvents) Progress(f manifest.File) store.Progress { return e.bar(f.File) }

// downloading is set while a pull fetches files: stopping then leaves the partial files, and the
// same command continues from them.
var downloading bool

// pullThenRun is set when omk run pulls a missing kit: the run follows, so no "run it with" hint.
var pullThenRun bool

func cmdPull(ctx context.Context, args []string) error {
	var jsonOut, all, yes bool
	var forced string
	_, pos, err := flags("pull", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON event lines")
		fs.BoolVar(&yes, "yes", false, "download even if the machine does not meet the requirements, without asking")
		fs.BoolVar(&all, "all-platforms", false, "fetch every platform's engine, not only this machine's")
		fs.StringVar(&forced, "platform", "", "fetch this platform's engine")
		fs.Bool("verbose", false, "show every step")
	})
	if err != nil {
		return err
	}
	arg, err := one(pos, "source")
	if err != nil {
		return err
	}
	src, storePath, err := fetch.ParseSource(arg)
	if err != nil {
		return err
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	u := newUI(jsonOut)

	u.Step("Reading the manifest from %s", src)
	raw, err := src.Manifest(ctx)
	if err != nil {
		return err
	}
	m, err := manifest.Parse(raw)
	if err != nil {
		return err
	}
	if err := manifest.Validate(raw, m); err != nil {
		return err
	}

	// First what this machine would fetch, then whether the disk can hold it, and only then the
	// questions about the machine: asking "continue?" is pointless when the disk is full.
	var (
		files    []manifest.File
		info     *machine.Info
		platform string
		checks   []machine.Check
		fits     = true
	)
	if all {
		files = m.AllFiles()
	} else {
		if info, err = machine.Detect(); err != nil {
			return err
		}
		platform, checks, fits, err = checkMachine(m, info, forced)
		if err != nil {
			return err
		}
		u.Step("Platform %s", platform)
		files = m.FilesFor(platform)
	}

	var missing, local int64
	for _, f := range files {
		switch {
		case s.HasBlob(f.SHA256):
		case fetch.Elsewhere(f.SHA256, f.Size) != "":
			local += f.Size
		default:
			missing += f.Size
		}
	}

	// Files found elsewhere may still take space as a copy; count them too, to be safe.
	if root, err := s.Dir(); err == nil {
		need := missing + local
		if free, err := store.FreeSpace(root); err == nil && free < need+need/20 {
			return failf("disk_space", "not enough disk space: the kit needs %s, %s is free on the disk of %s",
				ui.Bytes(need), ui.Bytes(free), root)
		}
	}

	if !all {
		if err := machineGate(u, displayRef(arg, m), checks, fits, yes); err != nil {
			return err
		}
	}
	if local > 0 {
		u.Step("%d files: %s to download, %s already on this computer", len(files), ui.Bytes(missing), ui.Bytes(local))
	} else {
		u.Step("%d files, %s to download", len(files), ui.Bytes(missing))
	}
	// Who publishes it and how big it is: the one line a person needs before a download.
	u.Println("%s · %s", u.Bold(displayRef(arg, m)), ui.Bytes(totalSize(files)))

	downloading = true
	dir, err := fetch.Pull(ctx, s, src, storePath, raw, files, pullEvents{u, u.Total("Downloading", missing)})
	downloading = false
	u.Done()
	if err != nil {
		return err
	}
	if kit, err := manifest.LoadUnchecked(dir); err == nil {
		if err := verify.CodeFree(kit); err != nil {
			_ = store.RemoveKit(dir)
			pruneBlobs(s)
			return err
		}
	}
	u.Event("pulled", map[string]any{"kit": m.Name, "dir": dir})
	if pullThenRun {
		return nil
	}
	name := arg
	if storePath == "" || strings.HasPrefix(storePath, "url") {
		name = dir
	}
	u.Println("%s Ready. Start it with: omk run %s", u.Green("✓"), name)
	return nil
}

func cmdHash(_ context.Context, args []string) error {
	_, pos, err := flags("hash", args, func(*flag.FlagSet) {})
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
	kit, err := manifest.LoadUnchecked(arg)
	if err != nil {
		return err
	}
	u := newUI(false)
	raw, err := hashKit(u, s, kit)
	if err != nil {
		return err
	}
	parsed, err := manifest.Parse(raw)
	if err != nil {
		return err
	}
	if err := manifest.Validate(raw, parsed); err != nil {
		u.Println("")
		return fmt.Errorf("hashes written, but the manifest is not valid yet:\n%w", err)
	}
	u.Println("")
	u.Println("%s", u.Green("Hashes written; the manifest is valid."))
	return nil
}

// hashKit computes the SHA-256 and size of every file the manifest lists, writes the ones that
// changed into omk.yaml, and returns the manifest as written. Files in model/ or engine/ the
// manifest does not list are reported.
func hashKit(u *ui.UI, s *store.Store, kit *manifest.Kit) ([]byte, error) {
	m := kit.Manifest
	raw := kit.Raw

	listed := map[string]bool{}
	hashOne := func(yamlPath string, f manifest.File) error {
		listed[f.File] = true
		if strings.Contains(f.File, "..") || strings.HasPrefix(f.File, "/") {
			return fmt.Errorf("%s: paths must be relative to the kit and stay inside it", f.File)
		}
		st, err := os.Lstat(kit.Path(f.File))
		if err != nil {
			return fmt.Errorf("%s: %w", f.File, err)
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link: kits must not contain links (spec §1)", f.File)
		}
		sum, size, err := s.HashFile(kit.Path(f.File), true, u.Progress("hashing "+path.Base(f.File)))
		u.Done()
		if err != nil {
			return err
		}
		if sum == f.SHA256 && size == f.Size {
			u.Println("%s %s", u.Green("✓"), f.File)
			return nil
		}
		f.SHA256, f.Size = sum, size
		raw, err = manifest.SetFileEntry(raw, yamlPath, f)
		if err != nil {
			return err
		}
		u.Println("%s %s %s", u.Yellow("↻"), f.File, u.Dim(sum[:16]+"…"))
		return nil
	}

	for i, f := range m.Model.Files {
		if err := hashOne(fmt.Sprintf("$.model.files[%d]", i), f); err != nil {
			return nil, err
		}
	}
	for _, p := range m.PlatformNames() {
		for j, a := range m.Engine.Platforms[p].Assets {
			if err := hashOne(fmt.Sprintf("$.engine.platforms.'%s'.assets[%d]", p, j), a); err != nil {
				return nil, err
			}
		}
	}

	// Files in model/ or engine/ the manifest does not list would travel with the kit unverified.
	for _, dir := range []string{"model", "engine"} {
		_ = filepath.WalkDir(kit.Path(dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(kit.Dir, p)
			rel = filepath.ToSlash(rel)
			if !listed[rel] && !strings.HasPrefix(path.Base(rel), ".") {
				u.Warn("%s is in the kit but not in the manifest", rel)
			}
			return nil
		})
	}

	if err := s.EditKit(kit.Dir, func() error { return manifest.WriteFile(kit.Dir, raw) }); err != nil {
		return nil, err
	}
	return raw, nil
}

func cmdStore(_ context.Context, args []string) error {
	var toDefault bool
	_, pos, err := flags("store", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&toDefault, "default", false, "with set: put the store back in its usual place")
	})
	if err != nil {
		return err
	}
	sub := "ls"
	if len(pos) > 0 {
		sub = pos[0]
	}
	u := newUI(false)
	if sub == "set" {
		if !toDefault && len(pos) != 2 {
			return fmt.Errorf("where? omk store set <folder>, or omk store set --default")
		}
		var current *store.Store
		if current, err = openStore(); err != nil {
			current = &store.Store{}
		}
		dir := ""
		if len(pos) == 2 {
			dir = pos[1]
		}
		return storeSet(u, current, dir, toDefault)
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	switch sub {
	case "move":
		if len(pos) != 2 {
			return fmt.Errorf("where? omk store move <folder>")
		}
		return storeMove(u, s, pos[1])
	case "path":
		fmt.Println(s.Root)
	case "ls":
		where := map[string]string{"default": "its usual place", "config": "chosen with omk store set", "OMK_HOME": "from OMK_HOME"}[s.Source]
		u.Println("%s %s %s", u.Dim("Store"), s.Root, u.Dim("("+where+")"))
		for _, part := range []string{"kits", "blobs/sha256", "engines", "pythons", "envs"} {
			entries, _ := os.ReadDir(filepath.Join(s.Root, filepath.FromSlash(part)))
			var size int64
			var names []string
			for _, e := range entries {
				if strings.Contains(e.Name(), ".part") {
					continue
				}
				size += dirSize(filepath.Join(s.Root, filepath.FromSlash(part), e.Name()))
				names = append(names, e.Name())
			}
			if part == "kits" {
				// Kit files are hard links to blobs: their size is already counted there.
				u.Println("%-14s %3d", part, len(storeKits(s)))
			} else {
				u.Println("%-14s %3d  %s", part, len(names), ui.Bytes(size))
			}
			if part == "kits" {
				for _, k := range storeKits(s) {
					u.Println("  %s", k)
				}
			}
		}
	case "gc":
		return storeGC(s, u)
	default:
		return fmt.Errorf("unknown store command %q (ls, path, set, move, gc)", sub)
	}
	return nil
}

// storeGC removes blobs, engines and environments no pulled kit uses.
func storeGC(s *store.Store, u *ui.UI) error {
	keep := usedBlobs(s)
	var freed int64
	blobs, _ := os.ReadDir(filepath.Join(s.Root, "blobs", "sha256"))
	for _, b := range blobs {
		name := strings.TrimSuffix(b.Name(), ".part")
		if !keep[name] {
			p := filepath.Join(s.Root, "blobs", "sha256", b.Name())
			freed += dirSize(p)
			_ = os.Remove(p)
		}
	}
	// Engines and environments are rebuilt on demand, so they can all go: only blobs are costly.
	for _, d := range []string{"engines", "pythons", "envs"} {
		freed += dirSize(filepath.Join(s.Root, d))
		_ = os.RemoveAll(filepath.Join(s.Root, d))
	}
	u.Println("Freed %s. Engines and environments are prepared again on the next run.", ui.Bytes(freed))
	return nil
}

func dirSize(p string) int64 {
	var total int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// machineGate tells the user, before gigabytes are downloaded, whether this machine meets the kit's
// requirements and whether the kit was tested on a machine like it, and asks when it matters.
// machineGate asks only when the machine is below what the kit's publisher declared as its minimum
// (requires, spec §2.5): "<kit> needs at least 24 GB of memory. Continue? [y/N]". A machine that
// meets the requirements goes on without a word.
func machineGate(u *ui.UI, name string, checks []machine.Check, fits, yes bool) error {
	if fits {
		return nil
	}
	var needs []string
	for _, c := range checks {
		if c.OK != nil && !*c.OK {
			needs = append(needs, needPhrase(c))
		}
	}
	msg := fmt.Sprintf("%s needs %s.", name, strings.Join(needs, " and "))
	if yes {
		u.Warn("%s Downloading anyway (--yes).", msg)
		return nil
	}
	answer, asked := u.Ask(u.Yellow(msg) + " Continue? [y/N] ")
	if !asked {
		return failf("requirements_not_met", "%s Pass --yes to download it anyway.", msg)
	}
	if !isYes(answer, false) {
		return failf("declined", "not downloaded")
	}
	return nil
}

// needPhrase says what a requirement asks for, in words.
func needPhrase(c machine.Check) string {
	switch c.What {
	case "memory":
		return "at least " + c.Need + " of memory"
	case "GPU memory":
		return "a GPU with at least " + c.Need
	case "operating system":
		return "a newer operating system (" + strings.TrimSuffix(c.Need, "+") + " or later)"
	case "driver":
		return "a newer graphics driver (" + c.Need + ")"
	}
	return c.What + " " + c.Need
}

// displayRef is how a kit is named to a person: who publishes it and the kit, as typed for a name
// ("unsloth/Qwen3-4B-Q4_K_M", with its host when it is not the default), the kit's name otherwise.
func displayRef(arg string, m *manifest.Manifest) string {
	if ref.Looks(arg) {
		if r, err := ref.Parse(arg); err == nil {
			return r.Short()
		}
	}
	return m.Name
}

func totalSize(files []manifest.File) int64 {
	var n int64
	for _, f := range files {
		n += f.Size
	}
	return n
}

func isYes(answer string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "":
		return def
	case "y", "yes", "s", "si", "sì":
		return true
	}
	return false
}
