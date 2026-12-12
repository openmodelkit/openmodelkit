package fetch

import "golang.org/x/sys/unix"

// cloneFile makes an APFS clone: a new file sharing the original's blocks until either changes.
func cloneFile(src, dst string) error { return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW) }
