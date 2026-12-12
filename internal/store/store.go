// Package store is omk's local store: blobs by hash, unpacked engines, Python environments, pulled
// kits, logs, and the caches that let omk skip work it has already done.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Store is the root of omk's data.
type Store struct {
	Root string
	// Source says where Root came from: "OMK_HOME", "config" (the user chose it), or "default".
	Source string
}

// Where the store is (spec §8.1), in order: the OMK_HOME environment variable, the "store" set in
// the configuration file, the system's usual place.
//
// A store the user chose may be on a disk that is not always connected. omk then stops instead of
// creating the folder: on macOS, creating /Volumes/<disk>/… while the disk is unplugged would write
// it onto the internal disk instead, without anyone noticing.
func Default() (*Store, error) {
	if h := os.Getenv("OMK_HOME"); h != "" {
		if err := reachable(h); err != nil {
			return nil, fmt.Errorf("OMK_HOME is %s: %w", h, err)
		}
		return &Store{Root: h, Source: "OMK_HOME"}, nil
	}
	if cfg, err := LoadConfig(); err == nil && cfg.Store != "" {
		if err := reachable(cfg.Store); err != nil {
			return nil, fmt.Errorf("the store is set to %s: %w "+
				"(omk store set <folder> to choose another, omk store set --default to go back)", cfg.Store, err)
		}
		return &Store{Root: cfg.Store, Source: "config"}, nil
	}
	root, err := DefaultRoot()
	if err != nil {
		return nil, err
	}
	return &Store{Root: root, Source: "default"}, nil
}

// reachable: a chosen store may be created, but only inside a folder that exists. A missing parent
// is almost always a disk that is not connected, and creating it would put the store on the system
// disk instead (spec §8.1).
func reachable(root string) error {
	if _, err := os.Stat(root); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Dir(root)); err != nil {
		return fmt.Errorf("%s does not exist: is its disk connected?", filepath.Dir(root))
	}
	return nil
}

// DefaultRoot is the system's usual place for the store.
func DefaultRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "OpenModelKit"), nil
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "OpenModelKit"), nil
	default:
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(base, "omk"), nil
	}
}

// ---- configuration ------------------------------------------------------------------------------

// Config is the configuration file shared by every client of the store (spec §8.1).
type Config struct {
	// Store is the folder of the store, when the user chose one.
	Store string `json:"store,omitempty"`
	// other keeps keys this omk does not know, so another client's settings survive a save.
	other map[string]json.RawMessage
}

// ConfigPath is where the configuration file lives. It stays on the system disk even when the
// store is elsewhere, so it can always be found.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir() // macOS: ~/Library/Application Support; Linux: ~/.config; Windows: %AppData%
	if err != nil {
		return "", err
	}
	name := "OpenModelKit"
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		name = "omk"
	}
	return filepath.Join(dir, name, "config.json"), nil
}

// LoadConfig reads the configuration file; a missing file is an empty configuration.
func LoadConfig() (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c.other); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if v, ok := c.other["store"]; ok {
		_ = json.Unmarshal(v, &c.Store)
		delete(c.other, "store")
	}
	return &c, nil
}

// SaveConfig writes the configuration file atomically.
func SaveConfig(c *Config) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	all := map[string]any{}
	for k, v := range c.other {
		all[k] = v
	}
	if c.Store != "" {
		all["store"] = c.Store
	}
	raw, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(raw, '\n'))
}

// SupportsLinks says whether a folder's filesystem can hard-link files. Without links (FAT,
// exFAT, most disks sold preformatted) every kit file is a copy of its blob: twice the space.
func SupportsLinks(dir string) bool {
	a := filepath.Join(dir, ".omk-link-test")
	b := a + "-2"
	defer os.Remove(a)
	defer os.Remove(b)
	if err := os.WriteFile(a, []byte("x"), 0o644); err != nil {
		return false
	}
	return os.Link(a, b) == nil
}

// Dir returns a subfolder of the store, creating it.
func (s *Store) Dir(parts ...string) (string, error) {
	d := filepath.Join(append([]string{s.Root}, parts...)...)
	return d, os.MkdirAll(d, 0o755)
}

// BlobPath is where a file with this hash lives in the store.
func (s *Store) BlobPath(sha string) string {
	return filepath.Join(s.Root, "blobs", "sha256", sha)
}

// HasBlob says whether the store already holds this file.
func (s *Store) HasBlob(sha string) bool {
	_, err := os.Stat(s.BlobPath(sha))
	return err == nil
}

// Key derives a short stable key from hashes, for engine and environment folders.
func Key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		io.WriteString(h, p)
		io.WriteString(h, "\n")
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

// ---- hash cache -------------------------------------------------------------------------------

// Hashing tens of gigabytes takes minutes, so a file's hash is remembered together with what
// identifies that exact file on disk (path, size, modification time). Any change to the file
// changes one of them and the hash is computed again. `omk verify --full` ignores the cache.

type hashEntry struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"mtime"`
	SHA256  string `json:"sha256"`
}

type hashCache struct {
	mu      sync.Mutex
	path    string
	entries map[string]hashEntry
	dirty   bool
}

// One hash cache per store root: two stores in one process (store move) never share one.
var (
	cachesMu sync.Mutex
	caches   = map[string]*hashCache{}
)

func (s *Store) hashes() *hashCache {
	cachesMu.Lock()
	defer cachesMu.Unlock()
	if c, ok := caches[s.Root]; ok {
		return c
	}
	c := &hashCache{path: filepath.Join(s.Root, "cache", "hashes.json"), entries: map[string]hashEntry{}}
	if raw, err := os.ReadFile(c.path); err == nil {
		_ = json.Unmarshal(raw, &c.entries)
	}
	caches[s.Root] = c
	return c
}

// Save writes the hash cache if it changed.
func (s *Store) Save() error {
	c := s.hashes()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return nil
	}
	raw, err := json.MarshalIndent(c.entries, "", " ")
	if err != nil {
		return err
	}
	if err := writeAtomic(c.path, raw); err != nil {
		return err
	}
	c.dirty = false
	return nil
}

// Progress is called while a file is hashed or downloaded, with bytes done and total.
type Progress func(done, total int64)

// RecordHash remembers the hash of a file that was just verified (a download, a link to a blob), so
// the next check does not read it again.
func (s *Store) RecordHash(path, sha string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	c := s.hashes()
	c.mu.Lock()
	c.entries[abs] = hashEntry{Size: st.Size(), ModTime: st.ModTime().UnixNano(), SHA256: sha}
	c.dirty = true
	c.mu.Unlock()
}

// HashFile returns the SHA-256 of a file, from the cache when the file has not changed.
func (s *Store) HashFile(path string, useCache bool, progress Progress) (string, int64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", 0, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", 0, err
	}
	if !st.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a regular file", path)
	}

	c := s.hashes()
	if useCache {
		c.mu.Lock()
		e, ok := c.entries[abs]
		c.mu.Unlock()
		if ok && e.Size == st.Size() && e.ModTime == st.ModTime().UnixNano() {
			return e.SHA256, e.Size, nil
		}
	}

	sum, err := hashReader(abs, st.Size(), progress)
	if err != nil {
		return "", 0, err
	}

	c.mu.Lock()
	c.entries[abs] = hashEntry{Size: st.Size(), ModTime: st.ModTime().UnixNano(), SHA256: sum}
	c.dirty = true
	c.mu.Unlock()
	return sum, st.Size(), nil
}

func hashReader(path string, total int64, progress Progress) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, 4<<20)
	var done int64
	last := time.Now()
	for {
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil && time.Since(last) > 200*time.Millisecond {
				progress(done, total)
				last = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	if progress != nil {
		progress(done, total)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- authenticity cache -----------------------------------------------------------------------

// Authentic remembers files whose hash was confirmed at their source, so the check runs once.
type Authentic struct {
	path    string
	Entries map[string]string `json:"entries"` // sha256 -> url it was confirmed against
}

// LoadAuthentic reads the authenticity cache.
func (s *Store) LoadAuthentic() *Authentic {
	a := &Authentic{path: filepath.Join(s.Root, "cache", "authentic.json"), Entries: map[string]string{}}
	if raw, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(raw, a)
	}
	return a
}

// Save writes the authenticity cache.
func (a *Authentic) Save() error {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(a, "", " ")
	if err != nil {
		return err
	}
	return writeAtomic(a.path, raw)
}

// writeAtomic writes a file through a temporary file of its own and a rename, so a reader never
// sees half a file and two writers never mix.
func writeAtomic(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), path)
}

// WriteAtomic is writeAtomic for other packages.
func WriteAtomic(path string, raw []byte) error { return writeAtomic(path, raw) }

// Lock takes one of the store's locks, waiting while another client holds it (spec §8.3): two
// clients never write the same <blob>.part, or prepare the same engine, at once. name is the blob's
// hash, or "engine-<key>", "python-<key>", "env-<key>". The lock files live in <store>/locks and
// are left there; they are empty.
func (s *Store) Lock(name string) (unlock func(), err error) {
	dir, err := s.Dir("locks")
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = unlockFile(f); f.Close() }, nil
}
