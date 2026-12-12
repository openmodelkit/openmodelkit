package engine

import (
	"archive/zip"
	"fmt"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

// Packages that install or run other code: a kit may carry them as wheels, but never start them.
var toolPackages = map[string]bool{
	"pip": true, "setuptools": true, "wheel": true, "ensurepip": true, "pkg_resources": true,
	"distutils": true, "_distutils_hack": true, "virtualenv": true, "uv": true,
}

// CheckPythonModule makes sure a python engine starts a module of the kit's own wheels (spec §2.3).
// Without it, `{python} -m <module>` could name a module of the standard library that runs the code
// in its arguments (timeit, pdb, runpy, code, …) or an installer (pip).
func CheckPythonModule(kit *manifest.Kit, platform string) error {
	m := kit.Manifest
	if m.Engine.Kind != manifest.KindPython {
		return nil
	}
	cmd := m.Engine.Launch.Command
	if p := m.Engine.Platforms[platform]; len(p.Command) > 0 {
		cmd = p.Command
	}
	if len(cmd) != 3 {
		return fmt.Errorf("a python engine starts as {python} -m <module>")
	}
	module := cmd[2]
	top := strings.SplitN(module, ".", 2)[0]
	if toolPackages[top] {
		return fmt.Errorf("the engine module %s is an installer, not an engine (§2.3)", module)
	}
	rel := strings.ReplaceAll(module, ".", "/")
	want := []string{rel + ".py", rel + "/__main__.py", rel + "/__init__.py"}
	for _, a := range m.Engine.Platforms[platform].Assets {
		if !strings.HasSuffix(a.File, ".whl") {
			continue
		}
		zr, err := zip.OpenReader(kit.Path(a.File))
		if err != nil {
			return fmt.Errorf("%s: %w", a.File, err)
		}
		found := false
		for _, f := range zr.File {
			for _, w := range want {
				if f.Name == w {
					found = true
				}
			}
		}
		zr.Close()
		if found {
			return nil
		}
	}
	return fmt.Errorf("the engine module %s is not in the kit's wheels: a python engine starts a module the kit carries (§2.3)", module)
}
