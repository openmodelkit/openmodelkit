// Package ref parses kit references, the names people pull kits by (spec §7):
//
//	[host/]org/kit[:version]
//
// The host defaults to huggingface.co. The first part is a host when it contains a dot or a colon,
// or is "localhost". Names are compared without regard to case.
package ref

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultHost is where a reference without a host points.
const DefaultHost = "huggingface.co"

// Ref is a parsed kit reference.
type Ref struct {
	Host    string // e.g. huggingface.co, example.org, localhost:8080
	Org     string
	Kit     string
	Version string // "" = the latest
}

var part = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Parse reads a reference.
func Parse(s string) (Ref, error) {
	var r Ref
	if s == "" {
		return r, fmt.Errorf("empty kit name")
	}
	rest := s
	if i := strings.LastIndex(rest, ":"); i > strings.LastIndex(rest, "/") {
		r.Version, rest = rest[i+1:], rest[:i]
		if r.Version == "" {
			return r, fmt.Errorf("%q: empty version after ':'", s)
		}
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 2:
		r.Host, r.Org, r.Kit = DefaultHost, parts[0], parts[1]
	case len(parts) == 3 && isHost(parts[0]):
		r.Host, r.Org, r.Kit = strings.ToLower(parts[0]), parts[1], parts[2]
	default:
		return r, fmt.Errorf("%q is not a kit name: write <org>/<kit>, or <host>/<org>/<kit>, with an optional :<version>", s)
	}
	for _, p := range []string{r.Org, r.Kit} {
		if !part.MatchString(p) || strings.Contains(p, "..") {
			return r, fmt.Errorf("%q: %q is not a valid name part (letters, digits, '.', '_', '-')", s, p)
		}
	}
	if r.Version != "" && !part.MatchString(r.Version) {
		return r, fmt.Errorf("%q: %q is not a valid version", s, r.Version)
	}
	return r, nil
}

func isHost(s string) bool {
	return strings.ContainsAny(s, ".:") || s == "localhost"
}

// Looks says whether s is meant as a reference rather than a local path or a URL.
func Looks(s string) bool {
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "~") ||
		strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.Contains(s, `\`) ||
		filepath.IsAbs(s) {
		return false
	}
	_, err := Parse(s)
	return err == nil
}

// String is the full reference, as typed with every part.
func (r Ref) String() string {
	s := r.Host + "/" + r.Org + "/" + r.Kit
	if r.Version != "" {
		s += ":" + r.Version
	}
	return s
}

// Short is the reference as people write it: without the default host.
func (r Ref) Short() string {
	s := r.Org + "/" + r.Kit
	if r.Host != DefaultHost {
		s = r.Host + "/" + s
	}
	if r.Version != "" {
		s += ":" + r.Version
	}
	return s
}

// StorePath is where the kit lives in the store, relative to <store>/kits: lower case, so the same
// kit never lands in two folders on a case-sensitive disk. A ":" in the host (a port) becomes "_".
func (r Ref) StorePath() string {
	host := strings.ReplaceAll(strings.ToLower(r.Host), ":", "_")
	return filepath.Join(host, strings.ToLower(r.Org), strings.ToLower(r.Kit))
}

// Revision is the revision to fetch on Hugging Face: the tag v<version>, or main.
func (r Ref) Revision() string {
	if r.Version == "" {
		return "main"
	}
	return "v" + strings.TrimPrefix(r.Version, "v")
}

// BaseURL is where the kit's files are served from (spec §7).
func (r Ref) BaseURL() string {
	if r.Host == DefaultHost {
		return fmt.Sprintf("https://huggingface.co/%s/%s/resolve/%s", r.Org, r.Kit, r.Revision())
	}
	scheme := "https"
	if isLoopback(r.Host) {
		scheme = "http"
	}
	version := "latest"
	if r.Version != "" {
		version = r.Revision()
	}
	return fmt.Sprintf("%s://%s/%s/%s/%s", scheme, r.Host, r.Org, r.Kit, version)
}

// isLoopback: only this machine is reached over plain http. The host is compared whole, so
// localhost.example.com is not loopback.
func isLoopback(host string) bool {
	h := host
	if i := strings.LastIndex(h, ":"); i >= 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	switch strings.Trim(h, "[]") {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}
