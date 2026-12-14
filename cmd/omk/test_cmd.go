package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/openmodelkit/openmodelkit/internal/bench"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

type testEvents struct{ u *ui.UI }

func (e testEvents) Step(format string, args ...any) { e.u.Step(format, args...) }
func (e testEvents) PromptDone(name string, r manifest.PromptResult, m *bench.Measure) {
	answer := ""
	if m != nil {
		answer = m.Text
	}
	e.u.Event("prompt", map[string]any{"prompt": name, "result": r, "answer": answer})
	if !e.u.JSON {
		e.u.Println("%s %-6s  prompt %6d tokens at %7.1f tok/s · generated %d at %5.1f tok/s",
			e.u.Green("✓"), name, r.PromptTokens, r.PromptTPS, r.Generated, r.GenerationTPS)
		// The tester reads the start of each answer before putting a name on the result.
		e.u.Println("  %s", e.u.Dim(excerpt(answer, 240)))
	}
}

// excerpt is the start of an answer on one line.
func excerpt(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func cmdTest(ctx context.Context, args []string) error {
	var jsonOut, noWrite, force, verbose, unverified bool
	var name, save, forced string
	_, pos, err := flags("test", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
		fs.StringVar(&name, "name", "", "who ran the test (tested_by); asked at the end if omitted")
		fs.StringVar(&save, "save", "", "also write the result to this file")
		fs.BoolVar(&noWrite, "no-write", false, "do not add the result to the kit's omk.yaml")
		fs.BoolVar(&force, "force", false, "run even if the machine does not meet the requirements")
		fs.BoolVar(&verbose, "verbose", false, "show the engine's own output")
		fs.StringVar(&forced, "platform", "", "test this platform of the kit")
		fs.BoolVar(&unverified, "unverified-engine", false, "run an engine that could not be verified with its publisher (offline machines)")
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
	if err != nil {
		return err
	}
	if !contains(kit.Manifest.Model.Type, "text") {
		return fmt.Errorf("the standard test covers text models; this kit produces %s", strings.Join(kit.Manifest.Model.Type, ", "))
	}
	u := newUI(jsonOut)

	info, platform, prepared, err := prepareRun(ctx, s, u, kit, forced, force, unverified)
	if err != nil {
		return err
	}
	u.Println("Testing %s on %s (%s): three prompts, the engine restarted for each.", u.Bold(kit.Manifest.Name), info.Description(), platform)
	u.Println("")

	var echo io.Writer
	if verbose && !jsonOut {
		echo = os.Stderr
	}
	start := time.Now()
	result, err := bench.Run(ctx, s, kit, platform, info, prepared, testEvents{u}, echo)
	if err != nil {
		return err
	}
	u.Println("")
	u.Println("Peak memory %.1f GB%s · %s", result.PeakMemoryGB, vram(result), time.Since(start).Round(time.Second))

	// The name comes last, right before the result is recorded (spec §5.3: no name, no acceptance).
	if name == "" && !noWrite {
		if answer, ok := u.Ask("\nName to credit for this test (tested_by): "); ok {
			name = answer
		}
	}
	result.TestedBy = name

	if save != "" {
		out, err := yaml.Marshal(result)
		if err != nil {
			return err
		}
		if err := os.WriteFile(save, out, 0o644); err != nil {
			return err
		}
		u.Println("Result written to %s", save)
	}

	written := false
	switch {
	case noWrite:
	case name == "":
		u.Warn("no name given: the result is not added to the kit (rerun with --name, or use --save)")
	default:
		if err := bench.Acceptance(kit.Manifest, *result); err != nil {
			u.Warn("not added to the kit: %v", err)
			break
		}
		raw, err := manifest.AppendResult(kit.Raw, *result)
		if err != nil {
			return err
		}
		if err := s.EditKit(kit.Dir, func() error { return manifest.WriteFile(kit.Dir, raw) }); err != nil {
			return err
		}
		written = true
		u.Println("Added to %s as a tested_on line.", kit.Path(manifest.FileName))
	}

	u.Result(map[string]any{"result": result, "written": written})
	return nil
}

func vram(r *manifest.Result) string {
	if r.PeakVRAMGB > 0 {
		return fmt.Sprintf(" (GPU %.1f GB)", r.PeakVRAMGB)
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
