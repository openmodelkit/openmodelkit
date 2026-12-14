package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/machine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

// displayName turns a store path into the name people type: org/kit on the default host.
func displayName(storePath string) string {
	if strings.HasPrefix(storePath, "huggingface.co/") {
		return strings.TrimPrefix(storePath, "huggingface.co/")
	}
	// The store writes a port's ":" as "_": show it as people type it.
	host, rest, ok := strings.Cut(storePath, "/")
	if i := strings.LastIndex(host, "_"); ok && i > 0 && isDigits(host[i+1:]) {
		host = host[:i] + ":" + host[i+1:]
	}
	if ok {
		return host + "/" + rest
	}
	return storePath
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func cmdList(_ context.Context, args []string) error {
	var jsonOut bool
	if _, _, err := flags("list", args, func(fs *flag.FlagSet) {
		fs.BoolVar(&jsonOut, "json", false, "print JSON")
	}); err != nil {
		return err
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	u := newUI(jsonOut)
	info, _ := machine.Detect()

	type row struct {
		Name    string `json:"name"`
		Kit     string `json:"kit"`
		Dir     string `json:"dir"`
		Size    int64  `json:"size"`
		Version string `json:"version,omitempty"`
		Tested  bool   `json:"tested_on_this_machine"`
	}
	rows := []row{} // [] in JSON, never null
	for _, k := range storeKits(s) {
		dir := filepath.Join(s.Root, "kits", filepath.FromSlash(k))
		kit, err := manifest.LoadUnchecked(dir)
		if err != nil {
			continue
		}
		var size int64
		for _, f := range kit.Manifest.AllFiles() {
			if st, err := os.Stat(kit.Path(f.File)); err == nil {
				size += st.Size()
			}
		}
		r := row{Name: displayName(k), Kit: kit.Manifest.Name, Dir: dir, Size: size, Version: kit.Manifest.Version}
		if info != nil {
			for _, t := range kit.Manifest.TestedOn {
				if t.Machine == info.Description() {
					r.Tested = true
				}
			}
		}
		rows = append(rows, r)
	}

	if jsonOut {
		u.Result(rows)
		return nil
	}
	if len(rows) == 0 {
		u.Println("No kits yet. Get one with: omk pull <org>/<kit>")
		return nil
	}
	table := [][]string{{u.Dim("NAME"), u.Dim("VERSION"), u.Dim("SIZE"), u.Dim("TESTED HERE")}}
	for _, r := range rows {
		tested := ""
		if r.Tested {
			tested = u.Green("yes")
		}
		table = append(table, []string{r.Name, r.Version, ui.Bytes(r.Size), tested})
	}
	u.Table(table)
	return nil
}

func cmdRm(_ context.Context, args []string) error {
	_, pos, err := flags("rm", args, func(*flag.FlagSet) {})
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("which kit? omk rm <kit>")
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	u := newUI(false)
	kitsRoot := filepath.Join(s.Root, "kits")
	for _, arg := range pos {
		kit, err := loadKit(s, arg)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(kitsRoot, kit.Dir)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%s is not in omk's store: omk only removes kits it pulled, never your own folders", kit.Dir)
		}
		if err := store.RemoveKit(kit.Dir); err != nil {
			return err
		}
		removeEmptyParents(filepath.Dir(kit.Dir), kitsRoot)
		u.Println("%s removed %s", u.Green("✓"), displayName(filepath.ToSlash(rel)))
	}
	freed := pruneBlobs(s)
	u.Println("%s", u.Dim("Freed "+ui.Bytes(freed)+" (files still used by other kits are kept)."))
	return nil
}

// pruneBlobs removes the blobs no kit in the store lists, and returns the space freed.
func pruneBlobs(s *store.Store) int64 {
	keep := usedBlobs(s)
	var freed int64
	dir := filepath.Join(s.Root, "blobs", "sha256")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") || keep[e.Name()] {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if st, err := os.Stat(p); err == nil {
			freed += st.Size()
		}
		_ = os.Remove(p)
	}
	return freed
}

func removeEmptyParents(dir, stop string) {
	for dir != stop && strings.HasPrefix(dir, stop) {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

// usedBlobs lists the blobs some kit in the store needs, counting the kits whose pull is still
// running (their pending manifest), so cleaning never removes what another client is bringing in.
func usedBlobs(s *store.Store) map[string]bool {
	keep := map[string]bool{}
	_ = filepath.WalkDir(filepath.Join(s.Root, "kits"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (d.Name() != manifest.FileName && d.Name() != fetch.PendingName) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		m, err := manifest.Parse(raw)
		if err != nil {
			return nil
		}
		for _, f := range m.AllFiles() {
			keep[f.SHA256] = true
		}
		return nil
	})
	return keep
}
