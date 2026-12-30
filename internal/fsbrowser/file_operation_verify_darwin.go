//go:build darwin

package fsbrowser

import (
	"os"

	"golang.org/x/sys/unix"
)

// dropCachedData makes the following reads of a synced file come from the
// device: the kernel keeps written pages cached, and a plain read-back would
// compare memory with memory. Measured on APFS, HFS+, exFAT and FAT32 images:
// only invalidating the mapping (or uncached writes) makes a change behind
// the cache visible; F_NOCACHE on the reading handle alone does not.
func dropCachedData(file *os.File, size int64) error {
	if size > 0 {
		mapping, err := unix.Mmap(int(file.Fd()), 0, int(size), unix.PROT_READ, unix.MAP_SHARED)
		if err != nil {
			return err
		}
		err = unix.Msync(mapping, unix.MS_INVALIDATE)
		if unmapErr := unix.Munmap(mapping); err == nil {
			err = unmapErr
		}
		if err != nil {
			return err
		}
	}
	// Keep the read-back itself out of the cache where the volume allows it.
	_, _ = unix.FcntlInt(file.Fd(), unix.F_NOCACHE, 1)
	return nil
}
