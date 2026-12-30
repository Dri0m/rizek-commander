//go:build darwin

package fsbrowser

/*
#include <stdlib.h>
#include <string.h>
#include <sys/attr.h>
#include <sys/mount.h>
#include <errno.h>
#include <unistd.h>

// 1: the volume stores extended attributes itself; 0: it does not (macOS
// then writes "._" sidecar files); -1: unknown.
static int rizek_volume_native_xattr(const char *path) {
	struct attrlist request;
	struct {
		u_int32_t length;
		vol_capabilities_attr_t capabilities;
	} __attribute__((aligned(4), packed)) reply;
	memset(&request, 0, sizeof(request));
	memset(&reply, 0, sizeof(reply));
	request.bitmapcount = ATTR_BIT_MAP_COUNT;
	request.volattr = ATTR_VOL_INFO | ATTR_VOL_CAPABILITIES;
	if (getattrlist(path, &request, &reply, sizeof(reply), 0) != 0) {
		return -1;
	}
	if (!(reply.capabilities.valid[VOL_CAPABILITIES_INTERFACES] & VOL_CAP_INT_EXTENDED_ATTR)) {
		return -1;
	}
	return (reply.capabilities.capabilities[VOL_CAPABILITIES_INTERFACES] & VOL_CAP_INT_EXTENDED_ATTR) ? 1 : 0;
}

// 1: names differing only in case are different files; 0: the same file;
// -1: unknown.
// -2: the path does not exist (ask its parent).
static int rizek_volume_case_sensitive(const char *path) {
	errno = 0;
	long result = pathconf(path, _PC_CASE_SENSITIVE);
	if (result < 0) {
		return (errno == ENOENT || errno == ENOTDIR) ? -2 : -1;
	}
	return result ? 1 : 0;
}
*/
import "C"

import (
	"path/filepath"
	"unsafe"
)

// volumeStoresExtendedAttributes reports whether the volume holding path has
// native extended-attribute storage. Unknown counts as native.
func volumeStoresExtendedAttributes(path string) bool {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	return C.rizek_volume_native_xattr(cPath) != 0
}

// volumeCaseSensitivity reports whether the volume holding path, or its
// nearest existing ancestor, tells names apart by case, and whether it says.
func volumeCaseSensitivity(path string) (sensitive bool, known bool) {
	for {
		cPath := C.CString(path)
		result := C.rizek_volume_case_sensitive(cPath)
		C.free(unsafe.Pointer(cPath))
		if result != -2 {
			return result == 1, result >= 0
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false, false
		}
		path = parent
	}
}
