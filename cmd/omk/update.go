package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/store"
)

// omk tells the user when a newer release exists, and how to get it. It never updates itself:
// Homebrew and Scoop own the binary they installed, and a program that replaces itself is a
// target.
//
// The check runs at every start. What the previous check found is shown at once, before the
// command's own output; a fresh check runs in the background and its answer is saved for next
// time (and shown at the end if it finished in time and is new). It asks github.com where its
// "latest release" page redirects, which needs no API and has no rate limit, gives up after two
// seconds, and sends nothing about the user or the machine. OMK_NO_UPDATE_CHECK=1 turns it off.

const latestPage = "https://github.com/openmodelkit/openmodelkit/releases/latest"

type updateState struct {
	Checked time.Time `json:"checked"`
	Latest  string    `json:"latest"`
}

// startUpdateCheck shows what the last check found and starts a new one. The returned function,
// called when the command ends, shows a newer release found by this check, if any.
func startUpdateCheck(args []string) func() {
	if version == "dev" || strings.Contains(version, "SNAPSHOT") || os.Getenv("OMK_NO_UPDATE_CHECK") != "" ||
		!term.IsTerminal(int(os.Stderr.Fd())) {
		return func() {}
	}
	for _, a := range args {
		if a == "--json" || a == "-json" {
			return func() {}
		}
	}
	s, err := store.Default()
	if err != nil {
		return func() {}
	}
	path := filepath.Join(s.Root, "cache", "update.json")

	var st updateState
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}

	result := make(chan string, 1)
	go func() {
		latest, ok := fetchLatest()
		if ok { // a network failure keeps the last answer; a real answer, even "none", replaces it
			if raw, err := json.Marshal(updateState{Checked: time.Now(), Latest: latest}); err == nil {
				_ = store.WriteAtomic(path, raw)
			}
		}
		result <- latest
	}()

	// Shown at the end, never before the command's own output: a fresh answer when it came in time,
	// otherwise the last one saved.
	return func() {
		latest := st.Latest
		select {
		case fresh := <-result:
			if fresh != "" {
				latest = fresh
			}
		case <-time.After(300 * time.Millisecond):
			// Never make the user wait: the answer is saved for next time.
		}
		if latest != "" && newer(latest, version) {
			notify(latest)
		}
	}
}

func notify(latest string) {
	fmt.Fprintf(os.Stderr, "omk %s is available (you have %s). Update with: %s\n\n", latest, version, upgradeCommand())
}

// fetchLatest reads the tag the "latest release" page redirects to. ok is false when GitHub could
// not be asked; a "" tag with ok means there is no release.
func fetchLatest() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, latestPage, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("User-Agent", fetch.UserAgent)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", false
	}
	return tagFromLocation(resp.Header.Get("Location")), true
}

// tagFromLocation reads ".../releases/tag/v0.2.0" → "0.2.0". Without releases GitHub redirects to
// the releases list, which has no tag: no update.
func tagFromLocation(loc string) string {
	const marker = "/releases/tag/"
	i := strings.Index(loc, marker)
	if i < 0 {
		return ""
	}
	tag := loc[i+len(marker):]
	if j := strings.IndexAny(tag, "/?#"); j >= 0 {
		tag = tag[:j]
	}
	return strings.TrimPrefix(tag, "v")
}

// newer reports whether version a is higher than b (numeric major.minor.patch, pre-releases lower).
func newer(a, b string) bool {
	pa, preA := splitVersion(a)
	pb, preB := splitVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return !preA && preB
}

func splitVersion(v string) ([3]int, bool) {
	v = strings.TrimPrefix(v, "v")
	core, pre, hasPre := strings.Cut(v, "-")
	var out [3]int
	for i, p := range strings.SplitN(core, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out, hasPre && pre != ""
}

// upgradeCommand says how this copy of omk was installed, from where its binary lives.
func upgradeCommand() string {
	exe, err := os.Executable()
	if err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
	}
	p := strings.ToLower(filepath.ToSlash(exe))
	switch {
	case strings.Contains(p, "/cellar/") || strings.Contains(p, "/homebrew/") || strings.Contains(p, "/linuxbrew/"):
		return "brew upgrade omk"
	case strings.Contains(p, "/scoop/"):
		return "scoop update omk"
	case runtime.GOOS == "windows":
		return "irm https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.ps1 | iex"
	default:
		return "curl -fsSL https://raw.githubusercontent.com/openmodelkit/openmodelkit/main/install.sh | sh"
	}
}
