package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/openmodelkit/openmodelkit/internal/bench"
	"github.com/openmodelkit/openmodelkit/internal/kitbuild"
	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ref"
	"github.com/openmodelkit/openmodelkit/internal/ui"
	"github.com/openmodelkit/openmodelkit/internal/verify"
)

// cmdBuild prepares a kit folder for publishing and publishes nothing: manifest, hashes, checks,
// test, model card. Every step is skipped when its result is already there, so it can be run
// again after each fix.
func cmdBuild(ctx context.Context, args []string) error {
	var runName, tester string
	var replaceCard, noTest bool
	_, pos, err := flags("build", args, func(fs *flag.FlagSet) {
		fs.StringVar(&runName, "t", "", "the name people will run the kit by (org/kit, host/org/kit): used for the model card and remembered for omk push")
		fs.StringVar(&tester, "tester", "", "who runs the test (tested_by); credits.kit by default")
		fs.BoolVar(&replaceCard, "card", false, "replace a README.md written by hand with the generated model card")
		fs.BoolVar(&noTest, "no-test", false, "do not run the test on this machine")
	})
	if err != nil {
		return err
	}
	arg, err := one(pos, "kit folder")
	if err != nil {
		return err
	}
	dir, err := filepath.Abs(arg)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", arg)
	}
	if runName != "" {
		if _, err := ref.Parse(runName); err != nil {
			return fmt.Errorf("-t %s: %w", runName, err)
		}
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	defer s.Save()
	u := newUI(false)

	// 1. The manifest: a first one from the files in the folder when there is none.
	if _, err := os.Stat(filepath.Join(dir, manifest.FileName)); errors.Is(err, os.ErrNotExist) {
		raw, err := kitbuild.Scaffold(dir)
		if err != nil {
			return err
		}
		if err := manifest.WriteFile(dir, raw); err != nil {
			return err
		}
		u.Println("%s Wrote a first %s from the files in the folder.", u.Green("✓"), manifest.FileName)
	}

	// 2. Hashes.
	u.Step("hashing the files")
	kit, err := manifest.LoadUnchecked(dir)
	if err != nil {
		return err
	}
	raw, err := hashKit(u, s, kit)
	if err != nil {
		return err
	}
	if todos := kitbuild.Todos(raw); len(todos) > 0 {
		u.Println("")
		u.Println("Fill these in %s, then run omk build again:", filepath.Join(dir, manifest.FileName))
		for _, t := range todos {
			u.Println("  %s", t)
		}
		return exitError(1)
	}

	// 3. The manifest is valid, and the folder holds only what it lists, with no code among the
	// model files.
	kit, err = manifest.Load(dir)
	if err != nil {
		return err
	}
	if err := verify.Unlisted(kit); err != nil {
		return err
	}
	if err := verify.CodeFree(kit); err != nil {
		return err
	}
	u.Println("%s manifest valid, every file listed, no code among the model files", u.Green("✓"))

	// 4. License and credits.
	found := kitbuild.Check(kit.Manifest)
	if len(found.Problems) > 0 {
		for _, p := range found.Problems {
			u.Println("%s %s", u.Red("✗"), p)
		}
		return exitError(1)
	}
	u.Println("%s credits", u.Green("✓"))

	// 5. Results measured on other files no longer describe the kit (spec §5.4), then the test, on
	// this machine, unless a result for these files is already there.
	m := kit.Manifest
	raw, dropped, err := manifest.DropResults(kit.Raw, func(r manifest.Result) bool {
		_, ok := m.Engine.Platforms[r.Platform]
		return ok && r.Fingerprint == bench.Fingerprint(m, r.Platform)
	})
	if err != nil {
		return err
	}
	if dropped > 0 {
		if err := manifest.WriteFile(dir, raw); err != nil {
			return err
		}
		if kit, err = manifest.Load(dir); err != nil {
			return err
		}
		m = kit.Manifest
		u.Warn("removed %d tested_on line(s) measured on other files or another recipe", dropped)
	}
	if contains(m.Model.Type, "text") {
		if !noTest {
			kit, err = testHere(ctx, u, kit, tester)
			if err != nil {
				return err
			}
			m = kit.Manifest
		}
		if !hasMatchingResult(m) {
			u.Println("%s no test result matches these files: run omk test on a machine the kit runs on, then omk build again", u.Red("✗"))
			return exitError(1)
		}
	}

	// 6. The model card.
	readme := filepath.Join(dir, "README.md")
	existing, err := os.ReadFile(readme)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if runName == "" {
		// The name it was given before, or pushed to.
		if saved := savedDestinations(dir); len(saved) > 0 {
			runName = saved[0]
		}
	} else if err := saveDestination(dir, runName); err != nil {
		// -t names where the kit is going, so push and later builds use it without asking again.
		return err
	}
	card, written, err := kitbuild.WriteCard(string(existing), m, runName, replaceCard)
	if err != nil {
		return err
	}
	switch {
	case !written:
		u.Warn("README.md was written by hand, so it was left as it is; omk build --card replaces it with the generated model card")
	case card == string(existing):
		u.Println("%s model card up to date", u.Green("✓"))
	default:
		if err := os.WriteFile(readme, []byte(card), 0o644); err != nil {
			return err
		}
		u.Println("%s model card written to README.md", u.Green("✓"))
	}
	if runName == "" && written {
		u.Warn("the model card has no command to run the kit: pass -t org/kit to add it")
	}

	u.Println("")
	u.Println("%s", u.Green(fmt.Sprintf("%s is ready to publish (%d files).", m.Name, len(m.AllFiles())+2)))
	if len(found.Warnings) > 0 {
		u.Println("")
		u.Println("Check these yourself before publishing. You answer for the kit and its licenses, and these checks are not legal advice.")
		for _, w := range found.Warnings {
			u.Println("  %s %s", u.Yellow("!"), w)
		}
	}
	return nil
}

// testHere runs the standard test when this machine runs the kit and has no result for these
// files yet, and returns the kit as it is afterwards.
func testHere(ctx context.Context, u *ui.UI, kit *manifest.Kit, tester string) (*manifest.Kit, error) {
	m := kit.Manifest
	info, err := machine.Detect()
	if err != nil {
		return nil, err
	}
	platform, _, fits, err := checkMachine(m, info, "")
	if err != nil || !fits {
		u.Warn("this machine cannot run the kit, so it is not tested here")
		return kit, nil
	}
	fp := bench.Fingerprint(m, platform)
	for _, t := range m.TestedOn {
		if t.Platform == platform && t.Machine == info.Description() && t.Fingerprint == fp {
			u.Println("%s already tested on this machine with these files", u.Green("✓"))
			return kit, nil
		}
	}
	if tester == "" {
		tester = m.Credits["kit"]
	}
	u.Println("")
	if err := cmdTest(ctx, []string{kit.Dir, "--name", tester, "--platform", platform}); err != nil {
		return nil, err
	}
	u.Println("")
	return manifest.Load(kit.Dir)
}

// hasMatchingResult reports whether a tested_on line was measured on the kit's files as they are.
func hasMatchingResult(m *manifest.Manifest) bool {
	for _, t := range m.TestedOn {
		if _, ok := m.Engine.Platforms[t.Platform]; ok && t.Fingerprint == bench.Fingerprint(m, t.Platform) {
			return true
		}
	}
	return false
}
