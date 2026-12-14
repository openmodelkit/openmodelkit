package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/fetch"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/store"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

// prepareTarget checks a folder chosen for the store and creates it. Its parent must exist: a
// missing parent is usually a disk that is not connected, and creating it would put the store on
// the system disk instead.
func prepareTarget(u *ui.UI, dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Dir(abs)); err != nil {
		return "", fmt.Errorf("%s does not exist: is the disk connected?", filepath.Dir(abs))
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", abs, err)
	}
	if !store.SupportsLinks(abs) {
		u.Warn("this disk cannot link files (it is probably formatted FAT or exFAT): every kit will take twice " +
			"its space. To avoid that, format it as APFS (Mac), NTFS (Windows) or ext4 (Linux).")
	}
	return abs, nil
}

func storeSet(u *ui.UI, current *store.Store, dir string, toDefault bool) error {
	cfg, err := store.LoadConfig()
	if err != nil {
		return err
	}
	if toDefault {
		cfg.Store = ""
		if err := store.SaveConfig(cfg); err != nil {
			return err
		}
		root, _ := store.DefaultRoot()
		u.Println("%s The store is back in its usual place: %s", u.Green("✓"), root)
		return nil
	}
	abs, err := prepareTarget(u, dir)
	if err != nil {
		return err
	}
	cfg.Store = abs
	if err := store.SaveConfig(cfg); err != nil {
		return err
	}
	u.Println("%s From now on kits go to %s", u.Green("✓"), abs)
	if n := len(storeKits(current)); n > 0 && current.Root != abs {
		u.Println("%s", u.Dim(fmt.Sprintf("The %d kits you already have stay in %s; omk store move %s brings them over.",
			n, current.Root, abs)))
	}
	return nil
}

// storeMove copies the store to dir, verifying every file, switches to it, then removes the old
// copy. Unpacked engines and Python environments are not copied: they are rebuilt on the next run.
func storeMove(u *ui.UI, from *store.Store, dir string) error {
	if from.Source == "OMK_HOME" {
		return fmt.Errorf("the store is set by OMK_HOME: unset it, then run omk store move again")
	}
	abs, err := prepareTarget(u, dir)
	if err != nil {
		return err
	}
	oldRoot, _ := filepath.Abs(from.Root)
	if abs == oldRoot {
		return fmt.Errorf("the store is already in %s", abs)
	}
	if strings.HasPrefix(abs+string(filepath.Separator), oldRoot+string(filepath.Separator)) ||
		strings.HasPrefix(oldRoot+string(filepath.Separator), abs+string(filepath.Separator)) {
		return fmt.Errorf("the new folder cannot be inside the old store, or contain it")
	}

	blobDir := filepath.Join(oldRoot, "blobs", "sha256")
	entries, _ := os.ReadDir(blobDir)
	var need int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !strings.HasSuffix(e.Name(), ".part") {
			need += info.Size()
		}
	}
	if free, err := store.FreeSpace(abs); err == nil && free < need+need/20 {
		return fmt.Errorf("not enough space on the new disk: the store holds %s, %s is free", ui.Bytes(need), ui.Bytes(free))
	}

	to := &store.Store{Root: abs, Source: "config"}
	u.Step("Copying %s to %s", ui.Bytes(need), abs)
	for _, e := range entries {
		name := e.Name()
		if !isBlobName(name) || to.HasBlob(name) {
			continue // .part files, and anything that is not a blob (.DS_Store)
		}
		if err := fetch.Adopt(to, filepath.Join(blobDir, name), name, true, u.Progress(name[:12]+"…")); err != nil {
			u.Done()
			return fmt.Errorf("copying %s: %w (the old store is untouched)", name, err)
		}
	}
	u.Done()

	for _, k := range storeKits(from) {
		src := filepath.Join(oldRoot, "kits", filepath.FromSlash(k))
		dst := filepath.Join(abs, "kits", filepath.FromSlash(k))
		kit, err := manifest.LoadUnchecked(src)
		if err != nil {
			continue
		}
		for _, f := range kit.Manifest.AllFiles() {
			if _, err := os.Stat(kit.Path(f.File)); err != nil || !to.HasBlob(f.SHA256) {
				continue // a platform that was never pulled
			}
			target := filepath.Join(dst, filepath.FromSlash(f.File))
			if err := fetch.LinkOrCopy(to.BlobPath(f.SHA256), target); err != nil {
				return err
			}
			to.RecordHash(target, f.SHA256)
			to.RecordHash(to.BlobPath(f.SHA256), f.SHA256)
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		for _, extra := range []string{manifest.FileName, "README.md"} {
			if b, err := os.ReadFile(filepath.Join(src, extra)); err == nil {
				if err := os.WriteFile(filepath.Join(dst, extra), b, 0o644); err != nil {
					return err
				}
			}
		}
		if err := store.Seal(dst); err != nil {
			return err
		}
	}
	for _, c := range []string{"authentic.json", "update.json"} {
		if b, err := os.ReadFile(filepath.Join(oldRoot, "cache", c)); err == nil {
			_ = os.MkdirAll(filepath.Join(abs, "cache"), 0o755)
			_ = os.WriteFile(filepath.Join(abs, "cache", c), b, 0o644)
		}
	}
	_ = to.Save()

	cfg, err := store.LoadConfig()
	if err != nil {
		return err
	}
	cfg.Store = abs
	if err := store.SaveConfig(cfg); err != nil {
		return err
	}

	// Everything is verified in the new place: remove the old copy. Only omk's own folders go; the
	// old root itself stays (on macOS it is also where the configuration file lives).
	_ = store.Unseal(filepath.Join(oldRoot, "kits"))
	for _, d := range []string{"blobs", "kits", "engines", "pythons", "envs", "logs", "cache"} {
		_ = os.RemoveAll(filepath.Join(oldRoot, d))
	}
	u.Println("%s The store is now in %s (%d kits, %s). The old copy in %s was removed.",
		u.Green("✓"), abs, len(storeKits(to)), ui.Bytes(need), oldRoot)
	return nil
}

// isBlobName: a blob is named by its SHA-256, 64 hex digits.
func isBlobName(name string) bool {
	if len(name) != 64 {
		return false
	}
	for _, c := range name {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
