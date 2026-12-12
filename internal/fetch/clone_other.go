//go:build !darwin && !linux

package fetch

import "errors"

// cloneFile is not available here: a hard link or a copy is used instead.
func cloneFile(src, dst string) error { return errors.New("no clone") }
