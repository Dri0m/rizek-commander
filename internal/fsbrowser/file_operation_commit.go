package fsbrowser

import (
	"errors"

	"golang.org/x/sys/unix"
)

func isExclusiveRenameUnsupported(err error) bool {
	return errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP)
}
