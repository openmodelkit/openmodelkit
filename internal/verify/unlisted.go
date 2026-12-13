package verify

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/manifest"
)

// Files the system writes into folders on its own; they are never part of a kit.
var systemFiles = map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}

// Unlisted refuses files in the kit folder that the manifest does not list (spec §1): an engine
// that loads a folder would load them too, unverified.
func Unlisted(kit *manifest.Kit) error {
	listed := map[string]bool{manifest.FileName: true, "README.md": true, ".omk-pending.yaml": true}
	for _, f := range kit.Manifest.AllFiles() {
		listed[f.File] = true
	}
	var extra []string
	err := filepath.WalkDir(kit.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		rel, _ := filepath.Rel(kit.Dir, p)
		rel = filepath.ToSlash(rel)
		// A kit published on a git host is a repository: its git folder and the git files at the
		// root are the host's, not the kit's (spec §1).
		if rel == ".git" && d.IsDir() {
			return filepath.SkipDir
		}
		// A tool's own state for this folder, such as where omk push published it (spec §1).
		if rel == ".omk" && d.IsDir() {
			return filepath.SkipDir
		}
		if rel == ".gitattributes" || rel == ".gitignore" {
			return nil
		}
		if d.IsDir() || systemFiles[name] || strings.HasPrefix(name, "._") {
			return nil
		}
		if !listed[rel] {
			extra = append(extra, rel)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(extra) > 0 {
		more := ""
		if len(extra) > 5 {
			more = fmt.Sprintf(" and %d more", len(extra)-5)
			extra = extra[:5]
		}
		return fmt.Errorf("the kit folder holds files its manifest does not list: %s%s (§1); remove them, or list them with omk hash", strings.Join(extra, ", "), more)
	}
	return nil
}
