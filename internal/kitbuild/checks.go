package kitbuild

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

// Findings are what a check found. Problems stop a build. Warnings are for the publisher to judge,
// since the publisher answers for the kit's licenses (spec §2.7).
type Findings struct {
	Problems []string
	Warnings []string
}

func (f *Findings) problem(format string, args ...any) {
	f.Problems = append(f.Problems, fmt.Sprintf(format, args...))
}
func (f *Findings) warn(format string, args ...any) {
	f.Warnings = append(f.Warnings, fmt.Sprintf(format, args...))
}

// Licenses whose terms require the license text in every copy, by the identifiers model hosts use.
// A kit is a copy, so it must carry the text (spec §2.2).
var copyLicenses = regexp.MustCompile(`^(apache-2\.0|mit|bsd-[23]-clause|cc-by-(sa-)?4\.0|llama[0-9.]*|gemma|openrail.*|bigscience-.*|creativeml-openrail-m)$`)

// Check runs the checks a kit must pass before it is published, beyond the schema: the license
// file its license requires, credits, and urls that pin what was tested.
func Check(m *manifest.Manifest) Findings {
	var f Findings

	license := strings.ToLower(strings.TrimSpace(m.Model.License))
	_, hasLicense := m.FileByRole("license")
	switch {
	case copyLicenses.MatchString(license) && !hasLicense:
		f.warn("the model's license (%s) requires its text in every copy, and the kit carries no license file (role: license)", m.Model.License)
	case !copyLicenses.MatchString(license) && !hasLicense:
		f.warn("the model's license is %s and the kit carries no license file: check its terms say no copy is needed", m.Model.License)
	}

	for _, k := range []string{"model", "engine", "kit"} {
		if strings.TrimSpace(m.Credits[k]) == "" {
			f.problem("credits.%s is missing (spec §2.7)", k)
		}
	}
	if _, ok := m.FileByRole("notice"); ok && m.Credits["attribution"] == "" {
		f.warn("the kit carries a notice file: if it asks for a sentence to be shown, put it in credits.attribution")
	}
	if strings.HasPrefix(license, "llama") && !strings.Contains(m.Credits["attribution"], "Built with Llama") {
		f.warn("Llama licenses ask redistributors to show \"Built with Llama\": put it in credits.attribution")
	}
	if m.Model.Quantization != nil && m.Model.Quantization.By != "" && m.Credits["quantization"] == "" {
		f.warn("the weights were quantized by %s, and credits.quantization does not say so", m.Model.Quantization.By)
	}

	for _, p := range m.PlatformNames() {
		if r, ok := m.Requires[p]; !ok || (r.MemoryGB == 0 && r.VRAMGB == 0) {
			f.warn("requires.%s declares no memory: people cannot tell whether the kit fits their machine (spec §2.5)", p)
		}
	}

	for _, file := range m.AllFiles() {
		if file.URL == "" {
			continue
		}
		if reason := unpinned(file.URL); reason != "" {
			f.warn("%s: %s; a later change there would no longer match the hash", file.File, reason)
		}
	}
	return f
}

var commitHash = regexp.MustCompile(`^[0-9a-f]{40}$`)

// unpinned says why a url may change under the kit, or "" when it names a fixed publication.
func unpinned(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "the url cannot be read"
	}
	if u.Host == "huggingface.co" {
		// https://huggingface.co/<org>/<repo>/resolve/<revision>/<file>
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, p := range parts {
			if p == "resolve" && i+1 < len(parts) {
				if !commitHash.MatchString(parts[i+1]) {
					return fmt.Sprintf("the url points to the revision %q, not to a commit", parts[i+1])
				}
				return ""
			}
		}
	}
	return ""
}
