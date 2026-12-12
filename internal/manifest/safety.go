package manifest

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// A kit starts a program on the user's machine. These rules (spec §2.3, §2.2) keep what a manifest
// can make that program be to the engine the kit carries: a manifest cannot start another program,
// inject code into the engine through its environment, or ship code disguised as model files.

var pythonModule = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// checkCommand: a binary engine's program is a file inside {engine}; a Python engine is started as
// {python} -m <module>, a module of the wheels the kit carries.
func checkCommand(kind, where string, cmd []string) []string {
	if len(cmd) == 0 {
		return nil
	}
	switch kind {
	case "python":
		if len(cmd) != 3 || cmd[0] != "{python}" || cmd[1] != "-m" || !pythonModule.MatchString(cmd[2]) {
			return []string{fmt.Sprintf(`%s: a python engine starts as ["{python}", "-m", "<module>"]`, where)}
		}
	default:
		p := cmd[0]
		rest, ok := strings.CutPrefix(p, "{engine}/")
		if !ok || rest == "" || strings.Contains(p, "\\") || strings.Contains(rest, "{") {
			return []string{fmt.Sprintf("%s: the program must be a file inside {engine}, such as {engine}/bin/server (is %q)", where, p)}
		}
		for _, seg := range strings.Split(rest, "/") {
			if seg == ".." || seg == "." || seg == "" {
				return []string{fmt.Sprintf("%s: %q must not leave {engine}", where, p)}
			}
		}
		if isInterpreter(p) {
			return []string{fmt.Sprintf("%s: %q is an interpreter; a binary engine is a server program (§2.3)", where, p)}
		}
	}
	return nil
}

// Environment variables a kit may set. This is a list of what is allowed, not of what is
// forbidden: variables that load code into a process are many and differ per runtime, driver and
// OS (LD_PRELOAD, DYLD_*, PYTHONPATH, CUDA_INJECTION64_PATH, VK_ICD_FILENAMES, PATHEXT, …), and a
// list of them is never complete. What a kit needs is settings: threads, devices, offline mode.
// The list grows when a real kit needs a variable that loads nothing.
var (
	allowedEnvPrefixes = []string{
		"GGML_", "LLAMA_", "MLX_", "OMP_", "MKL_", "OPENBLAS_", "VECLIB_", "BLIS_", "HF_HUB_",
	}
	allowedEnv = map[string]bool{
		"HF_HUB_OFFLINE": true, "TRANSFORMERS_OFFLINE": true, "HF_DATASETS_OFFLINE": true,
		"TOKENIZERS_PARALLELISM": true, "CUDA_VISIBLE_DEVICES": true, "CUDA_DEVICE_ORDER": true,
		"CUDA_MODULE_LOADING": true, "HIP_VISIBLE_DEVICES": true, "ROCR_VISIBLE_DEVICES": true,
		"GPU_DEVICE_ORDINAL": true, "ONEAPI_DEVICE_SELECTOR": true, "ZE_AFFINITY_MASK": true,
		"PYTHONUNBUFFERED": true, "PYTHONIOENCODING": true, "PYTHONUTF8": true,
		"PYTORCH_ENABLE_MPS_FALLBACK": true,
	}
)

// AllowedEnv reports whether a kit may set this variable (spec §2.3).
func AllowedEnv(name string) bool {
	up := strings.ToUpper(name)
	if allowedEnv[up] {
		return true
	}
	for _, p := range allowedEnvPrefixes {
		if strings.HasPrefix(up, p) {
			return true
		}
	}
	return false
}

func checkEnv(where string, env map[string]string) []string {
	var bad []string
	for k, v := range env {
		// A value naming a file of the kit is how a library would be injected: settings are words
		// and numbers, never paths.
		if !AllowedEnv(k) || strings.Contains(v, "{") || strings.ContainsAny(v, `/\`) {
			bad = append(bad, k)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	return []string{fmt.Sprintf("%s: a kit may not set %s: a kit sets only engine settings, without paths (§2.3)", where, strings.Join(bad, ", "))}
}

// Programs that run code they are given: a kit's binary engine cannot be one of them, or its
// arguments could hold a program (python -c, node -e, sh -c).
var interpreters = map[string]bool{
	"python": true, "python3": true, "pythonw": true, "node": true, "nodejs": true, "deno": true, "bun": true,
	"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true, "ksh": true, "csh": true, "tcsh": true,
	"cmd": true, "powershell": true, "pwsh": true, "wscript": true, "cscript": true, "mshta": true,
	"perl": true, "ruby": true, "php": true, "lua": true, "luajit": true, "tclsh": true, "wish": true,
	"java": true, "osascript": true, "rscript": true, "julia": true, "env": true,
}

func isInterpreter(program string) bool {
	base := strings.ToLower(path.Base(program))
	base = strings.TrimSuffix(base, ".exe")
	if interpreters[base] {
		return true
	}
	// python3.12, python3.12t, ruby3.3, …
	for name := range interpreters {
		if strings.HasPrefix(base, name) && len(base) > len(name) && (base[len(name)] == '.' || (base[len(name)] >= '0' && base[len(name)] <= '9')) {
			return true
		}
	}
	return false
}

// openAddresses are the arguments that would make the engine listen on every network interface.
// The engine listens on 127.0.0.1 (§2.3); a client also checks it after the start.
var openAddresses = map[string]bool{"0.0.0.0": true, "::": true, "[::]": true, "*": true}

func checkArgs(where string, args []string) []string {
	for _, a := range args {
		v := a
		if i := strings.LastIndex(a, "="); i >= 0 {
			v = a[i+1:]
		}
		if openAddresses[v] {
			return []string{fmt.Sprintf("%s: %q would make the engine listen on the network; it listens on 127.0.0.1 (§2.3)", where, a)}
		}
	}
	return nil
}

// Model files are data. Code belongs to the engine, so a model folder may not carry it: no Python
// (Hugging Face's trust_remote_code), no native libraries, no executables, and no file formats
// whose loading runs code (Python pickle, the format of PyTorch's .bin, .pt, .pth, .ckpt). The
// content of every file is checked too, by verify.CodeFree: a pickle renamed .bin is still refused.
var codeExtensions = map[string]bool{
	".py": true, ".pyc": true, ".pyo": true, ".pyd": true, ".so": true, ".dylib": true, ".dll": true,
	".exe": true, ".sh": true, ".bat": true, ".cmd": true, ".ps1": true, ".js": true,
	".pkl": true, ".pickle": true, ".pt": true, ".pth": true, ".ckpt": true,
}

func checkModelFiles(files []File) []string {
	var out []string
	for _, f := range files {
		if codeExtensions[strings.ToLower(path.Ext(f.File))] {
			out = append(out, fmt.Sprintf("model file %s: model files are data; code and pickle formats are not allowed (§2.2)", f.File))
		}
	}
	return out
}

func checkSafety(m *Manifest) []string {
	var out []string
	out = append(out, checkCommand(m.Engine.Kind, "engine.launch.command", m.Engine.Launch.Command)...)
	out = append(out, checkArgs("engine.launch.command", m.Engine.Launch.Command)...)
	out = append(out, checkEnv("engine.launch.env", m.Engine.Launch.Env)...)
	var args []string
	for _, a := range m.Engine.Launch.Args {
		switch v := a.(type) {
		case string:
			args = append(args, v)
		case []any:
			for _, x := range v {
				if s, ok := x.(string); ok {
					args = append(args, s)
				}
			}
		}
	}
	out = append(out, checkArgs("engine.launch.args", args)...)
	out = append(out, checkArgs("recipe.args", m.Recipe.Args)...)
	for _, name := range m.PlatformNames() {
		p := m.Engine.Platforms[name]
		out = append(out, checkCommand(m.Engine.Kind, "engine.platforms."+name+".command", p.Command)...)
		out = append(out, checkArgs("engine.platforms."+name+".command", p.Command)...)
		out = append(out, checkEnv("engine.platforms."+name+".env", p.Env)...)
		for _, a := range p.Assets {
			if a.URL == "" {
				out = append(out, fmt.Sprintf("engine.platforms.%s: %s has no url: an engine asset names where it was published (§4)", name, a.File))
			}
		}
	}
	out = append(out, checkModelFiles(m.Model.Files)...)
	return out
}
