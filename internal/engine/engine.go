// Package engine prepares a kit's engine (unpacks its release assets, or builds its Python
// environment from the kit's wheels), starts it with the recipe, and waits until it answers.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/proc"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

const completeMarker = ".omk-complete"

// Prepared is an engine ready to start.
type Prepared struct {
	Dir    string // {engine}: where binary assets were unpacked
	Python string // {python}: the environment's interpreter (python kind)
}

// Prepare makes the engine of one platform ready, reusing earlier work from the store.
func Prepare(s *store.Store, kit *manifest.Kit, platform string, log io.Writer) (*Prepared, error) {
	m := kit.Manifest
	p, ok := m.Engine.Platforms[platform]
	if !ok {
		return nil, fmt.Errorf("the kit has no platform %s", platform)
	}
	switch m.Engine.Kind {
	case manifest.KindBinary:
		return prepareBinary(s, kit, platform, p, log)
	case manifest.KindPython:
		return preparePython(s, kit, platform, p, log)
	}
	return nil, fmt.Errorf("unknown engine kind %q", m.Engine.Kind)
}

func prepareBinary(s *store.Store, kit *manifest.Kit, platform string, p manifest.Platform, log io.Writer) (*Prepared, error) {
	var hashes []string
	for _, a := range p.Assets {
		hashes = append(hashes, a.SHA256)
	}
	root, err := s.Dir("engines")
	if err != nil {
		return nil, err
	}
	key := store.Key(hashes...)
	dir := filepath.Join(root, key)
	if done(dir) {
		return &Prepared{Dir: dir}, nil
	}
	unlock, err := s.Lock("engine-" + key)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if done(dir) { // another client prepared it while we waited
		return &Prepared{Dir: dir}, nil
	}

	fmt.Fprintf(log, "Unpacking %s %s for %s…\n", kit.Manifest.Engine.Name, kit.Manifest.Engine.Tested, platform)
	tmp := fmt.Sprintf("%s.partial-%d", dir, os.Getpid())
	_ = os.RemoveAll(tmp)
	for _, a := range p.Assets {
		if err := Unpack(kit.Path(a.File), tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
	}
	if err := markDone(tmp, kit.Manifest, platform); err != nil {
		return nil, err
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	return &Prepared{Dir: dir}, nil
}

func preparePython(s *store.Store, kit *manifest.Kit, platform string, p manifest.Platform, log io.Writer) (*Prepared, error) {
	var interp manifest.File
	var wheels []manifest.File
	for _, a := range p.Assets {
		if a.Role == "python" {
			interp = a
		} else {
			wheels = append(wheels, a)
		}
	}

	// 1. The interpreter, unpacked once per build.
	pyRoot, err := s.Dir("pythons")
	if err != nil {
		return nil, err
	}
	pyDir := filepath.Join(pyRoot, interp.SHA256[:24])
	unlockPy, err := s.Lock("python-" + interp.SHA256[:24])
	if err != nil {
		return nil, err
	}
	defer unlockPy()
	if !done(pyDir) {
		fmt.Fprintf(log, "Unpacking Python (%s)…\n", filepath.Base(interp.File))
		tmp := fmt.Sprintf("%s.partial-%d", pyDir, os.Getpid())
		_ = os.RemoveAll(tmp)
		if err := Unpack(kit.Path(interp.File), tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return nil, err
		}
		if err := markDone(tmp, kit.Manifest, platform); err != nil {
			return nil, err
		}
		_ = os.RemoveAll(pyDir)
		if err := os.Rename(tmp, pyDir); err != nil {
			return nil, err
		}
	}
	base, err := findInterpreter(pyDir)
	if err != nil {
		return nil, err
	}

	// 2. The environment, once per interpreter + exact set of wheels. A venv records absolute
	// paths, so it is built in place; the marker is written last, and a folder without it is
	// rebuilt.
	keys := []string{interp.SHA256}
	for _, w := range wheels {
		keys = append(keys, w.SHA256)
	}
	sort.Strings(keys[1:])
	envRoot, err := s.Dir("envs")
	if err != nil {
		return nil, err
	}
	envKey := store.Key(keys...)
	envDir := filepath.Join(envRoot, envKey)
	envPython := venvPython(envDir)
	if done(envDir) {
		return &Prepared{Python: envPython}, nil
	}
	unlockEnv, err := s.Lock("env-" + envKey)
	if err != nil {
		return nil, err
	}
	defer unlockEnv()
	if done(envDir) {
		return &Prepared{Python: envPython}, nil
	}

	fmt.Fprintf(log, "Creating the Python environment (%d wheels)…\n", len(wheels))
	_ = os.RemoveAll(envDir)
	if out, err := exec.Command(base, "-m", "venv", envDir).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("creating the environment: %v\n%s", err, out)
	}
	args := []string{"-m", "pip", "install", "--no-index", "--no-deps", "--disable-pip-version-check",
		"--no-warn-script-location", "--quiet"}
	for _, w := range wheels {
		args = append(args, kit.Path(w.File))
	}
	cmd := exec.Command(envPython, args...)
	cmd.Env = cleanPythonEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("installing the wheels: %v\n%s", err, out)
	}
	if err := markDone(envDir, kit.Manifest, platform); err != nil {
		return nil, err
	}
	return &Prepared{Python: envPython}, nil
}

func findInterpreter(dir string) (string, error) {
	candidates := []string{
		filepath.Join(dir, "python", "bin", "python3"),
		filepath.Join(dir, "python", "python.exe"),
		filepath.Join(dir, "bin", "python3"),
		filepath.Join(dir, "python.exe"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("no Python interpreter found in the unpacked archive (%s)", dir)
}

func venvPython(env string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(env, "Scripts", "python.exe")
	}
	return filepath.Join(env, "bin", "python3")
}

// cleanPythonEnv keeps the user's own Python settings out of the kit's environment.
func cleanPythonEnv(env []string) []string {
	out := env[:0:0]
	for _, e := range env {
		k, _, _ := strings.Cut(e, "=")
		switch strings.ToUpper(k) {
		case "PYTHONPATH", "PYTHONHOME", "PYTHONSTARTUP", "VIRTUAL_ENV", "PIP_INDEX_URL", "PIP_EXTRA_INDEX_URL", "PIP_CONFIG_FILE":
			continue
		}
		out = append(out, e)
	}
	return append(out, "PYTHONNOUSERSITE=1")
}

func done(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, completeMarker))
	return err == nil
}

func markDone(dir string, m *manifest.Manifest, platform string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	info, _ := json.Marshal(map[string]string{"engine": m.Engine.Name, "build": m.Engine.Tested, "platform": platform})
	return os.WriteFile(filepath.Join(dir, completeMarker), info, 0o644)
}

// ---- launch ------------------------------------------------------------------------------------

var placeholder = regexp.MustCompile(`\{([a-z_.]+)\}`)

// errMissing marks a placeholder that has no value, which drops the group it is in.
var errMissing = errors.New("missing value")

// Values builds the placeholder values for one run.
func Values(kit *manifest.Kit, prepared *Prepared, port int) map[string]string {
	m := kit.Manifest
	v := map[string]string{
		"kit":     kit.Dir,
		"port":    strconv.Itoa(port),
		"context": strconv.Itoa(m.Recipe.Context),
	}
	if prepared.Dir != "" {
		v["engine"] = prepared.Dir
	}
	if prepared.Python != "" {
		v["python"] = prepared.Python
	}
	if w, ok := m.FileByRole("weights"); ok {
		if m.Model.Load == "folder" {
			v["weights"] = filepath.Dir(kit.Path(w.File))
		} else {
			v["weights"] = kit.Path(w.File)
		}
	}
	for _, role := range []string{"mmproj", "draft"} {
		if f, ok := m.FileByRole(role); ok {
			v[role] = kit.Path(f.File)
		}
	}
	for k, val := range m.Recipe.Sampling {
		v["sampling."+k] = fmt.Sprint(val)
	}
	return v
}

func expand(s string, values map[string]string) (string, error) {
	var missing error
	out := placeholder.ReplaceAllStringFunc(s, func(match string) string {
		name := match[1 : len(match)-1]
		val, ok := values[name]
		if !ok {
			if name == "recipe.args" {
				missing = fmt.Errorf("{recipe.args} must be an argument of its own")
			} else if known(name) {
				missing = errMissing
			} else {
				missing = fmt.Errorf("unknown placeholder %s", match)
			}
			return match
		}
		return val
	})
	return out, missing
}

func known(name string) bool {
	switch name {
	case "kit", "port", "context", "engine", "python", "weights", "mmproj", "draft":
		return true
	}
	return strings.HasPrefix(name, "sampling.")
}

// Command builds the full command line of the engine.
func Command(kit *manifest.Kit, platform string, values map[string]string) ([]string, error) {
	l := kit.Manifest.Engine.Launch
	command := l.Command
	if p := kit.Manifest.Engine.Platforms[platform]; len(p.Command) > 0 {
		command = p.Command
	}
	var out []string
	for _, c := range command {
		s, err := expand(c, values)
		if err != nil {
			return nil, fmt.Errorf("launch.command %q: %w", c, err)
		}
		out = append(out, s)
	}
	if len(out) > 0 {
		out[0] = withExe(out[0])
	}

	for _, a := range l.Args {
		switch arg := a.(type) {
		case string:
			if arg == "{recipe.args}" {
				out = append(out, kit.Manifest.Recipe.Args...)
				continue
			}
			s, err := expand(arg, values)
			if err != nil {
				return nil, fmt.Errorf("launch.args %q: %w", arg, err)
			}
			out = append(out, s)
		case []any:
			var group []string
			drop := false
			for _, item := range arg {
				str, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("launch.args: a group may hold strings only")
				}
				s, err := expand(str, values)
				if errors.Is(err, errMissing) {
					drop = true
					break
				}
				if err != nil {
					return nil, fmt.Errorf("launch.args %q: %w", str, err)
				}
				group = append(group, s)
			}
			if !drop {
				out = append(out, group...)
			}
		default:
			return nil, fmt.Errorf("launch.args: unexpected %T", a)
		}
	}
	return out, nil
}

// withExe adds ".exe" on Windows when the manifest names the program without it.
func withExe(path string) string {
	if runtime.GOOS != "windows" || strings.HasSuffix(strings.ToLower(path), ".exe") {
		return path
	}
	if _, err := os.Stat(path); err != nil {
		if _, err := os.Stat(path + ".exe"); err == nil {
			return path + ".exe"
		}
	}
	return path
}

// FreePort asks the OS for a free local port.
func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Running is a started engine.
type Running struct {
	Group   *proc.Group
	Port    int
	Base    string // http://127.0.0.1:<port>
	API     string // OpenAI-compatible base URL
	UI      string // the engine's own page, if any
	LogPath string
	Args    []string
	exited  chan struct{}
}

// Exited is closed when the engine process has ended, stopped by omk or not.
func (r *Running) Exited() <-chan struct{} { return r.exited }

// Options tunes Start.
type Options struct {
	Port int // 0 = choose a free one
	// AllowNetwork lets the engine answer on the network, when the user asked for it.
	AllowNetwork bool
	Timeout      time.Duration // how long to wait for the engine to answer
	Echo         io.Writer     // also copy the engine's output here (nil = log file only)
}

// Start prepares nothing: it launches a prepared engine and waits until it is ready.
func Start(ctx context.Context, s *store.Store, kit *manifest.Kit, platform string, prepared *Prepared, opt Options) (*Running, error) {
	// The engine may not add files to a kit of the store (store.Seal). A kit pulled by an older omk
	// is sealed here, on its first run.
	if s.InStore(kit.Dir) {
		if err := store.Seal(kit.Dir); err != nil {
			return nil, err
		}
	}
	port := opt.Port
	if port == 0 {
		var err error
		if port, err = FreePort(); err != nil {
			return nil, err
		}
	}
	values := Values(kit, prepared, port)
	argv, err := Command(kit, platform, values)
	if err != nil {
		return nil, err
	}

	logDir, err := s.Dir("logs")
	if err != nil {
		return nil, err
	}
	logPath := filepath.Join(logDir, fmt.Sprintf("%s-%s.log", kit.Manifest.Name, time.Now().Format("20060102-150405")))
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(logFile, "$ %s\n\n", strings.Join(argv, " "))

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = kit.Dir
	env := os.Environ()
	if kit.Manifest.Engine.Kind == manifest.KindPython {
		env = cleanPythonEnv(env)
	}
	envVars := map[string]string{}
	for k, v := range kit.Manifest.Engine.Launch.Env {
		envVars[k] = v
	}
	for k, v := range kit.Manifest.Engine.Platforms[platform].Env {
		envVars[k] = v
	}
	for k, v := range envVars {
		ev, err := expand(v, values)
		if err != nil {
			logFile.Close()
			return nil, fmt.Errorf("launch.env %s: %w", k, err)
		}
		env = append(env, k+"="+ev)
	}
	cmd.Env = env
	var out io.Writer = logFile
	if opt.Echo != nil {
		out = io.MultiWriter(logFile, opt.Echo)
	}
	cmd.Stdout, cmd.Stderr = out, out

	group, err := proc.Start(cmd)
	if err != nil {
		logFile.Close()
		return nil, fmt.Errorf("starting %s: %w", argv[0], err)
	}

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	r := &Running{Group: group, Port: port, Base: base, API: base + kit.Manifest.Engine.Launch.API,
		LogPath: logPath, Args: argv, exited: make(chan struct{})}
	if ui := kit.Manifest.Engine.Launch.UI; ui != "" {
		r.UI = base + ui
	}

	go func() {
		<-group.Done()
		logFile.Close()
		close(r.exited)
	}()

	timeout := opt.Timeout
	if timeout == 0 {
		timeout = 15 * time.Minute
	}
	if err := waitReady(ctx, base+kit.Manifest.Engine.Launch.Ready.HTTP, timeout, group); err != nil {
		group.Stop(5 * time.Second)
		return nil, fmt.Errorf("%w\n%s", err, tail(logPath, 25))
	}
	if !opt.AllowNetwork {
		if addr := ExposedOn(port); addr != "" {
			group.Stop(5 * time.Second)
			return nil, fmt.Errorf("the engine answers on %s, not only on 127.0.0.1: it was stopped. A kit's engine listens on this machine only (§2.3)", addr)
		}
	}
	return r, nil
}

// ExposedOn returns an address of this machine's network interfaces where something answers on
// port, or "". It checks what the engine actually does, whatever its arguments say.
func ExposedOn(port int) string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() || ipnet.IP.IsLinkLocalUnicast() || ipnet.IP.IsLinkLocalMulticast() {
			continue
		}
		hostport := net.JoinHostPort(ipnet.IP.String(), strconv.Itoa(port))
		if c, err := net.DialTimeout("tcp", hostport, 300*time.Millisecond); err == nil {
			c.Close()
			return hostport
		}
	}
	return ""
}

func waitReady(ctx context.Context, url string, timeout time.Duration, group *proc.Group) error {
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-group.Done():
			return fmt.Errorf("the engine stopped before it was ready (%v)", group.Err())
		default:
		}
		resp, err := client.Get(url)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("the engine did not answer on %s within %s", url, timeout)
}

// tail returns the last lines of the engine log, to show why it failed.
func tail(path string, n int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	// The end of the log is enough: an engine can log gigabytes.
	if st, err := f.Stat(); err == nil && st.Size() > 64<<10 {
		_, _ = f.Seek(-64<<10, io.SeekEnd)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return "Engine log (" + path + "):\n  " + strings.Join(lines, "\n  ")
}

// Stop stops the engine and every process it started.
func (r *Running) Stop() { r.Group.Stop(10 * time.Second) }
