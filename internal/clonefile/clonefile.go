//go:build darwin

package clonefile

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// Clone copies src to dst using clonefile(2). Directories are cloned
// recursively in a single syscall. dst must not exist yet.
//
// Symlinks are cloned as symlinks (CLONE_NOFOLLOW), and ownership is not
// copied (CLONE_NOOWNERCOPY) to avoid EPERM on files owned by other users.
func Clone(src, dst string) error {
	if err := unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY); err != nil {
		return fmt.Errorf("clonefile %s -> %s: %w", src, dst, err)
	}

	return nil
}

// Supported reports whether src and dstDir live on the same APFS volume,
// which is the condition for clonefile(2) to succeed with zero copy.
// Both paths must exist.
func Supported(src, dstDir string) (bool, error) {
	var srcFS, dstFS unix.Statfs_t

	if err := unix.Statfs(src, &srcFS); err != nil {
		return false, fmt.Errorf("statfs %s: %w", src, err)
	}
	if err := unix.Statfs(dstDir, &dstFS); err != nil {
		return false, fmt.Errorf("statfs %s: %w", dstDir, err)
	}

	if unix.ByteSliceToString(srcFS.Fstypename[:]) != "apfs" {
		return false, nil
	}

	return srcFS.Fsid == dstFS.Fsid, nil
}
