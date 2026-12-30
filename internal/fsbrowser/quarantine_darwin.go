//go:build darwin

package fsbrowser

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

const quarantineAttribute = "com.apple.quarantine"

// quarantineUserApproved is set once the user has agreed to open the marked
// file. That answer was about the archive, not about what is inside it.
const quarantineUserApproved = 0x0040

// readQuarantine returns the "downloaded" mark for files taken out of an
// archive, or nil when the archive has none.
func readQuarantine(file *os.File) ([]byte, error) {
	value := make([]byte, 4096)
	size, err := unix.Fgetxattr(int(file.Fd()), quarantineAttribute, value)
	if errors.Is(err, unix.ENOATTR) || errors.Is(err, errors.ErrUnsupported) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the download mark: %w", err)
	}
	return withoutQuarantineApproval(value[:size]), nil
}

// withoutQuarantineApproval clears the approved bit in "flags;time;app;id".
func withoutQuarantineApproval(value []byte) []byte {
	flags, rest, _ := bytes.Cut(value, []byte(";"))
	number, err := strconv.ParseUint(string(flags), 16, 32)
	if err != nil || number&quarantineUserApproved == 0 {
		return value
	}
	return append(fmt.Appendf(nil, "%04x;", number&^quarantineUserApproved), rest...)
}

func writeQuarantine(file *os.File, mark []byte) error {
	if err := unix.Fsetxattr(int(file.Fd()), quarantineAttribute, mark, 0); err != nil {
		return fmt.Errorf("write the download mark: %w", err)
	}
	return nil
}
