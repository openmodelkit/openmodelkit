package main

import (
	"context"
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

func cmdVersion(context.Context, []string) error {
	v := "omk " + version
	if commit != "" {
		v += " (" + commit + ")"
	}
	fmt.Println(v)
	fmt.Println("spec 0.1")
	return nil
}

func cmdInfo(_ context.Context, args []string) error {
	var jsonOut bool
	_, pos, err := flags("info", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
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
	u := newUI(jsonOut)
	m := kit.Manifest
	if jsonOut {
		u.Result(map[string]any{"dir": kit.Dir, "manifest": m})
		return nil
	}

	var size int64
	for _, f := range m.Model.Files {
		size += f.Size
	}
	u.Println("%s", u.Bold(m.Name))
	u.Println("")
	rows := [][]string{
		{"Model", m.Model.Repo + "  (" + m.Model.License + ")"},
		{"Produces", strings.Join(m.Model.Type, ", ") + capabilities(m)},
	}
	if q := m.Model.Quantization; q != nil {
		rows = append(rows, []string{"Quantization", strings.TrimSpace(q.Variant + " by " + q.By)})
	}
	rows = append(rows,
		[]string{"Weights", fmt.Sprintf("%s in %d files", ui.Bytes(size), len(m.Model.Files))},
		[]string{"Engine", fmt.Sprintf("%s %s (%s)", m.Engine.Name, m.Engine.Tested, m.Engine.Kind)},
		[]string{"Platforms", strings.Join(m.PlatformNames(), ", ")},
		[]string{"Context", fmt.Sprintf("%d tokens", m.Recipe.Context)},
	)
	if r := m.Recipe.Reasoning; r != nil {
		levels := make([]string, 0, len(r.Levels))
		for l := range r.Levels {
			levels = append(levels, l)
		}
		sort.Strings(levels)
		rows = append(rows, []string{"Reasoning", strings.Join(levels, ", ") + "  (default " + r.Default + ")"})
	}
	for _, p := range m.PlatformNames() {
		if req, ok := m.Requires[p]; ok {
			rows = append(rows, []string{"Requires", p + ": " + describeReq(req)})
		}
	}
	for _, t := range m.TestedOn {
		rows = append(rows, []string{"Tested on", fmt.Sprintf("%s · %s · %.1f tok/s · %.1f GB · by %s",
			t.Machine, t.Platform, t.Results.Short.GenerationTPS, t.PeakMemoryGB, t.TestedBy)})
	}
	var credits []string
	for _, k := range []string{"model", "quantization", "engine", "kit"} {
		if v := m.Credits[k]; v != "" {
			credits = append(credits, k+": "+v)
		}
	}
	if len(credits) > 0 {
		rows = append(rows, []string{"Credits", strings.Join(credits, " · ")})
	}
	if a := m.Credits["attribution"]; a != "" {
		rows = append(rows, []string{"Attribution", a})
	}
	rows = append(rows, []string{"Folder", kit.Dir})
	for i := range rows {
		rows[i][0] = u.Dim(rows[i][0])
	}
	u.Table(rows)
	return nil
}

func capabilities(m *manifest.Manifest) string {
	if len(m.Model.Capabilities) == 0 {
		return ""
	}
	return "  · " + strings.Join(m.Model.Capabilities, ", ")
}

func describeReq(r manifest.Requirement) string {
	var parts []string
	if r.MemoryGB > 0 {
		parts = append(parts, fmt.Sprintf("%g GB memory", r.MemoryGB))
	}
	if r.VRAMGB > 0 {
		parts = append(parts, fmt.Sprintf("%g GB GPU memory", r.VRAMGB))
	}
	if r.OS != "" {
		parts = append(parts, "OS "+r.OS+"+")
	}
	if r.Driver != "" {
		parts = append(parts, r.Driver)
	}
	return strings.Join(parts, ", ")
}

// checkMachine chooses the platform and evaluates its requirements. fits is false when a
// requirement is not met.
func checkMachine(m *manifest.Manifest, info *machine.Info, forced string) (platform string, checks []machine.Check, fits bool, err error) {
	platform, err = info.Choose(m.PlatformNames(), forced)
	if err != nil {
		return "", nil, false, err
	}
	req := m.Requires[platform]
	checks = info.CheckRequirement(req.MemoryGB, req.VRAMGB, req.OS, req.Driver)
	fits = true
	for _, c := range checks {
		if c.OK != nil && !*c.OK {
			fits = false
		}
	}
	return platform, checks, fits, nil
}

func cmdCheck(_ context.Context, args []string) error {
	var jsonOut bool
	var forced string
	_, pos, err := flags("check", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
		fs.StringVar(&forced, "platform", "", "use this platform of the kit")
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
	info, err := machine.Detect()
	if err != nil {
		return err
	}
	u := newUI(jsonOut)

	platform, checks, fits, cerr := checkMachine(kit.Manifest, info, forced)
	if jsonOut {
		out := map[string]any{"machine": info, "fits": cerr == nil && fits}
		if cerr != nil {
			out["error"] = cerr.Error()
		} else {
			out["platform"], out["checks"] = platform, checks
		}
		u.Result(out)
		if cerr != nil || !fits {
			return exitError(1)
		}
		return nil
	}

	u.Println("%s  %s", u.Dim("Machine "), info.Description())
	u.Println("%s  %s · backends: %s", u.Dim("System  "), info.OSName, strings.Join(info.BackendList(), ", "))
	if cerr != nil {
		u.Println("")
		u.Println("%s %s", u.Red("✗"), cerr.Error())
		return exitError(1)
	}
	u.Println("%s  %s", u.Dim("Platform"), platform)
	u.Println("")
	if len(checks) == 0 {
		u.Println("%s", u.Dim("The kit declares no requirements for this platform."))
	}
	for _, c := range checks {
		mark := u.Dim("?")
		if c.OK != nil {
			if *c.OK {
				mark = u.Green("✓")
			} else {
				mark = u.Red("✗")
			}
		}
		have := c.Have
		if have == "" {
			have = "unknown"
		}
		u.Println("%s %-17s needs %-14s has %s", mark, c.What, c.Need, have)
	}
	u.Println("")
	if !fits {
		u.Println("%s", u.Red("This machine does not meet the kit's requirements."))
		return exitError(1)
	}
	if tested := testedHere(kit.Manifest, platform, info); tested != "" {
		u.Println("%s %s", u.Green("This machine can run the kit."), u.Dim("Tested on the same machine: "+tested))
	} else {
		u.Println("%s", u.Green("This machine can run the kit."))
	}
	return nil
}

func testedHere(m *manifest.Manifest, platform string, info *machine.Info) string {
	for _, t := range m.TestedOn {
		if t.Platform == platform && t.Machine == info.Description() {
			return fmt.Sprintf("%.1f tok/s, %.1f GB (%s)", t.Results.Short.GenerationTPS, t.PeakMemoryGB, t.Date)
		}
	}
	return ""
}
