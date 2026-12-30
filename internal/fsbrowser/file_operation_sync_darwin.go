//go:build darwin

package fsbrowser

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// barrierSync asks the drive to order the file's data before what follows.
// F_FULLFSYNC per file is far slower; plain fsync is not durable on Apple
// SSDs. Filesystems without the barrier (SMB, for one) get fsync.
func barrierSync(file *os.File) error {
	_, err := unix.FcntlInt(file.Fd(), unix.F_BARRIERFSYNC, 0)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTTY) {
		return unix.Fsync(int(file.Fd()))
	}
	return err
}
