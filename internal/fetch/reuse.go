package fetch

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/openmodelkit/openmodelkit/internal/store"
)

// Other tools already keep files by their SHA-256 (spec §8.4). Before downloading a file, omk looks
// for it there, read-only:
//
//   - the Hugging Face cache: <hub>/models--<org>--<repo>/blobs/<sha256> (large files are named by
//     their SHA-256);
//   - Ollama: <models>/blobs/sha256-<sha256>.
//
// A file found there enters omk's store as a clone (no extra space, the original untouched), a
// hard link, or a copy, and is hashed before it is kept. omk never writes to, moves or deletes
// another tool's files.

// Elsewhere returns a file with this hash and size in another tool's cache, or "".
func Elsewhere(sha string, size int64) string {
	for _, candidate := range candidates(sha) {
		matches, _ := filepath.Glob(candidate)
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && st.Mode().IsRegular() && (size == 0 || st.Size() == size) {
				return m
			}
		}
	}
	return ""
}

func candidates(sha string) []string {
	home, _ := os.UserHomeDir()
	var out []string

	var hubs []string
	if d := os.Getenv("HF_HUB_CACHE"); d != "" {
		hubs = append(hubs, d)
	}
	if d := os.Getenv("HF_HOME"); d != "" {
		hubs = append(hubs, filepath.Join(d, "hub"))
	}
	if d := os.Getenv("XDG_CACHE_HOME"); d != "" {
		hubs = append(hubs, filepath.Join(d, "huggingface", "hub"))
	}
	hubs = append(hubs, filepath.Join(home, ".cache", "huggingface", "hub"))
	for _, h := range hubs {
		out = append(out, filepath.Join(h, "models--*", "blobs", sha))
	}

	var ollama []string
	if d := os.Getenv("OLLAMA_MODELS"); d != "" {
		ollama = append(ollama, d)
	}
	ollama = append(ollama, filepath.Join(home, ".ollama", "models"))
	if runtime.GOOS == "linux" {
		ollama = append(ollama, "/usr/share/ollama/.ollama/models")
	}
	for _, o := range ollama {
		out = append(out, filepath.Join(o, "blobs", "sha256-"+sha))
	}
	return out
}

// Adopt brings a file into the store as the blob sha, verified by its hash. allowLink permits a
// hard link: right for another tool's content-addressed cache, whose files never change; wrong
// for a user's own folder, where a file edited in place would change the blob too.
func Adopt(s *store.Store, src, sha string, allowLink bool, progress store.Progress) error {
	unlock, err := s.Lock(sha)
	if err != nil {
		return err
	}
	defer unlock()
	if s.HasBlob(sha) {
		return nil
	}
	dst := s.BlobPath(sha)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	part := dst + ".part"
	_ = os.Remove(part)
	if err := cloneFile(src, part); err != nil {
		linked := allowLink && os.Link(src, part) == nil
		if !linked {
			if err := copyPlain(src, part); err != nil {
				return err
			}
		}
	}
	got, _, err := s.HashFile(part, false, progress)
	if err != nil {
		_ = os.Remove(part)
		return err
	}
	if got != sha {
		_ = os.Remove(part)
		return errMismatch
	}
	return os.Rename(part, dst)
}

func copyPlain(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFrom(in, dst)
}

// CloneOrCopy puts a copy of src at dst: a clone where the filesystem makes one (no space used
// until either changes), else a plain copy. Never a hard link, so dst stays apart from src.
func CloneOrCopy(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dst)
	if err := cloneFile(src, dst); err == nil {
		return nil
	}
	return copyPlain(src, dst)
}
