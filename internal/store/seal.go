package store

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// A kit in the store is sealed: its folders are read-only, so nothing can add a file to it. An
// engine that keeps a cache beside the files it reads would otherwise leave a file the manifest does
// not list, and the next run would refuse the kit (spec §1, §8.2). Only the folders change: the
// files are hard links shared with their blobs, and sometimes with other tools' caches, so their own
// permissions stay as they are; a changed file is caught by its hash.
//
// Windows does not stop a program from creating files in a folder marked read-only, so there
// sealing does nothing.

const (
	sealedMode   fs.FileMode = 0o555
	unsealedMode fs.FileMode = 0o755
)

// Seal makes every folder of the kit at dir read-only.
func Seal(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	var dirs []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Deepest first, so the walk above never needs to enter a folder already sealed.
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.Chmod(dirs[i], sealedMode); err != nil {
			return err
		}
	}
	return nil
}

// Unseal makes every folder of the kit at dir writable again, for omk's own changes: pulling
// another version, rewriting the manifest, removing the kit. A missing dir is not an error.
func Unseal(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	}
	// Parents first: a sealed folder can still be read and entered, so the walk goes through.
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(p, unsealedMode)
		}
		return nil
	})
}

// RemoveKit removes a kit's folder, sealed or not.
func RemoveKit(dir string) error {
	if err := Unseal(dir); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// InStore says whether dir is a kit folder inside this store, the only kind omk seals.
func (s *Store) InStore(dir string) bool {
	kits, err := filepath.Abs(filepath.Join(s.Root, "kits"))
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(kits, abs)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// EditKit runs edit on a kit folder. A kit in the store is unsealed for it and sealed again
// afterwards; any other folder (an author's) is left as it is.
func (s *Store) EditKit(dir string, edit func() error) error {
	if !s.InStore(dir) {
		return edit()
	}
	if err := Unseal(dir); err != nil {
		return err
	}
	err := edit()
	if serr := Seal(dir); err == nil {
		err = serr
	}
	return err
}
