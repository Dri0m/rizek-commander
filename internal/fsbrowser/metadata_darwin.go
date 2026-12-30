//go:build darwin

package fsbrowser

/*
#include <copyfile.h>
#include <stdlib.h>
#include <sys/stat.h>

// A copied Finder lock would block the commit rename and even the removal of
// the staged file. Other flags, such as hidden, are kept.
static int rizek_clear_copied_lock(const char *path) {
	struct stat info;
	if (lstat(path, &info) != 0) return -1;
	if ((info.st_flags & (UF_IMMUTABLE | UF_APPEND)) == 0) return 0;
	return lchflags(path, info.st_flags & ~(UF_IMMUTABLE | UF_APPEND));
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// preserveExtendedMetadata copies everything but the source's lock: the copy
// of a locked file is not locked.
func preserveExtendedMetadata(source string, target string) error {
	cSource := C.CString(source)
	defer C.free(unsafe.Pointer(cSource))
	cTarget := C.CString(target)
	defer C.free(unsafe.Pointer(cTarget))

	flags := C.COPYFILE_METADATA | C.COPYFILE_NOFOLLOW
	result, copyErr := C.copyfile(cSource, cTarget, nil, C.copyfile_flags_t(flags))
	if result == 0 {
		copyErr = nil
	}
	// A failed copyfile may have set the flags already.
	cleared, clearErr := C.rizek_clear_copied_lock(cTarget)
	if cleared == 0 {
		clearErr = nil
	}
	if err := errors.Join(copyErr, clearErr); err != nil {
		return fmt.Errorf("preserve metadata %s -> %s: %w", source, target, err)
	}
	return nil
}
