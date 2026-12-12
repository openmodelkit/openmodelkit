package engine

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Unpack extracts an archive into dest. It refuses entries that would land outside dest (absolute
// paths, "..", or symlinks pointing out), keeps executable bits, and recreates symlinks.
func Unpack(archive, dest string) error {
	st, err := os.Stat(archive)
	if err != nil {
		return err
	}
	b := &budget{left: maxUnpacked(st.Size())}
	name := strings.ToLower(archive)
	switch {
	case strings.HasSuffix(name, ".zip"), strings.HasSuffix(name, ".whl"):
		return unzip(archive, dest, b)
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		f, err := os.Open(archive)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return fmt.Errorf("%s: %w", archive, err)
		}
		defer gz.Close()
		return untar(gz, dest, b)
	case strings.HasSuffix(name, ".tar"):
		f, err := os.Open(archive)
		if err != nil {
			return err
		}
		defer f.Close()
		return untar(f, dest, b)
	}
	return fmt.Errorf("%s: unsupported archive format", archive)
}

// safeJoin resolves an archive entry name inside dest, or fails.
func safeJoin(dest, name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) || (len(name) > 1 && name[1] == ':') {
		return "", fmt.Errorf("archive entry %q has an absolute path", name)
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry %q points outside the folder", name)
	}
	return filepath.Join(dest, clean), nil
}

func untar(r io.Reader, dest string, b *budget) error {
	tr := tar.NewReader(r)
	var links [][2]string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(dest, h.Name)
		if err != nil {
			return err
		}
		if err := checkNoLinks(dest, target); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := writeFileIn(target, tr, os.FileMode(h.Mode)&0o777, b); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := checkLink(dest, target, h.Linkname); err != nil {
				return err
			}
			links = append(links, [2]string{target, h.Linkname})
		case tar.TypeLink:
			src, err := safeJoin(dest, h.Linkname)
			if err != nil {
				return err
			}
			if err := checkNoLinks(dest, src); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.Link(src, target); err != nil {
				return copyFile(src, target)
			}
		}
	}
	// Symlinks last, once their targets exist (Windows needs that to copy instead).
	for _, l := range links {
		if err := checkNoLinks(dest, l[0]); err != nil {
			return err
		}
		if err := makeLink(l[0], l[1]); err != nil {
			return err
		}
	}
	return nil
}

func unzip(archive, dest string, b *budget) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("%s: %w", archive, err)
	}
	defer zr.Close()
	var links [][2]string
	for _, f := range zr.File {
		target, err := safeJoin(dest, f.Name)
		if err != nil {
			return err
		}
		if err := checkNoLinks(dest, target); err != nil {
			return err
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case mode&os.ModeSymlink != 0:
			rc, err := f.Open()
			if err != nil {
				return err
			}
			linkname, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return err
			}
			if err := checkLink(dest, target, string(linkname)); err != nil {
				return err
			}
			links = append(links, [2]string{target, string(linkname)})
		default:
			rc, err := f.Open()
			if err != nil {
				return err
			}
			perm := mode.Perm()
			if perm == 0 {
				perm = 0o644
			}
			err = writeFileIn(target, rc, perm, b)
			rc.Close()
			if err != nil {
				return err
			}
		}
	}
	for _, l := range links {
		if err := checkNoLinks(dest, l[0]); err != nil {
			return err
		}
		if err := makeLink(l[0], l[1]); err != nil {
			return err
		}
	}
	return nil
}

func checkLink(dest, target, linkname string) error {
	// Absolute on any system: "/x" and "\\x" are absolute on Windows too (the root of the drive),
	// and so is anything with a drive letter or a volume name.
	if filepath.IsAbs(linkname) || strings.HasPrefix(linkname, "/") || strings.HasPrefix(linkname, "\\") ||
		(len(linkname) > 1 && linkname[1] == ':') || filepath.VolumeName(linkname) != "" {
		return fmt.Errorf("symlink %s points to an absolute path", target)
	}
	resolved := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(linkname)))
	rel, err := filepath.Rel(dest, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("symlink %s points outside the folder", target)
	}
	return nil
}

func makeLink(target, linkname string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.Remove(target)
	if runtime.GOOS != "windows" {
		return os.Symlink(linkname, target)
	}
	// Windows: symlinks need privileges most users lack; a copy behaves the same for an engine.
	src := filepath.Join(filepath.Dir(target), filepath.FromSlash(linkname))
	if err := os.Symlink(linkname, target); err == nil {
		return nil
	}
	return copyFile(src, target)
}

// checkNoLinks refuses a path that goes through a symbolic link already on disk. checkLink judges a
// link by its text; this judges the disk: a link to "..", followed by a link through it, would
// otherwise reach outside dest, and so would a file written through it (spec §2.3).
func checkNoLinks(dest, target string) error {
	rel, err := filepath.Rel(dest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the folder", target)
	}
	p := dest
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts[:len(parts)-1] {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive entry %s goes through the symbolic link %s", rel, p)
		}
	}
	return nil
}

// maxUnpacked bounds what one archive may expand to: a release archive compresses an engine a few
// times, never a hundredfold. It stops an archive built to fill the disk.
func maxUnpacked(archiveSize int64) int64 {
	limit := archiveSize * 50
	if limit < 16<<30 {
		limit = 16 << 30
	}
	return limit
}

type budget struct{ left int64 }

func (b *budget) Write(p []byte) (int, error) {
	b.left -= int64(len(p))
	if b.left < 0 {
		return 0, fmt.Errorf("the archive expands to more than its allowed size: refused")
	}
	return len(p), nil
}

func writeFile(target string, r io.Reader, perm os.FileMode) error {
	return writeFileIn(target, r, perm, nil)
}

func writeFileIn(target string, r io.Reader, perm os.FileMode, b *budget) error {
	if b != nil {
		r = io.TeeReader(r, b)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if perm&0o400 == 0 {
		perm |= 0o644
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	return writeFile(dst, in, st.Mode().Perm())
}
