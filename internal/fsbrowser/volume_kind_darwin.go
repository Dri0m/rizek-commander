//go:build darwin

package fsbrowser

/*
#cgo LDFLAGS: -framework DiskArbitration -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <DiskArbitration/DiskArbitration.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/param.h>

static int rizekVolumeDescriptionBool(CFDictionaryRef description, CFStringRef key) {
	CFTypeRef value = CFDictionaryGetValue(description, key);
	return value != NULL && CFGetTypeID(value) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)value);
}

static int rizekVolumeProtocolIs(CFDictionaryRef description, CFStringRef expected) {
	CFTypeRef value = CFDictionaryGetValue(description, kDADiskDescriptionDeviceProtocolKey);
	return value != NULL && CFGetTypeID(value) == CFStringGetTypeID() &&
		CFStringCompare((CFStringRef)value, expected, kCFCompareCaseInsensitive) == kCFCompareEqualTo;
}

// Returns a static string; "" when the kind cannot be determined.
static const char* rizekVolumeKind(const char* path) {
	struct statfs stat;
	if (statfs(path, &stat) != 0) {
		return "";
	}
	if ((stat.f_flags & MNT_LOCAL) == 0) {
		return "network";
	}
	if (strcmp(stat.f_fstypename, "cd9660") == 0 || strcmp(stat.f_fstypename, "udf") == 0 ||
		strcmp(stat.f_fstypename, "cddafs") == 0) {
		return "optical";
	}

	DASessionRef session = DASessionCreate(kCFAllocatorDefault);
	if (session == NULL) {
		return "";
	}
	const char* kind = "";
	DADiskRef disk = DADiskCreateFromBSDName(kCFAllocatorDefault, session, stat.f_mntfromname);
	if (disk != NULL) {
		CFDictionaryRef description = DADiskCopyDescription(disk);
		if (description != NULL) {
			if (rizekVolumeProtocolIs(description, CFSTR("Virtual Interface"))) {
				kind = "image";
			} else if (rizekVolumeProtocolIs(description, CFSTR("Secure Digital"))) {
				kind = "card";
			} else if (rizekVolumeDescriptionBool(description, kDADiskDescriptionDeviceInternalKey)) {
				kind = "internal";
			} else if (rizekVolumeProtocolIs(description, CFSTR("USB")) &&
				rizekVolumeDescriptionBool(description, kDADiskDescriptionMediaRemovableKey)) {
				kind = "usb";
			} else {
				kind = "external";
			}
			CFRelease(description);
		}
		CFRelease(disk);
	}
	CFRelease(session);
	return kind;
}
*/
import "C"

import "unsafe"

// volumeKind classifies a mounted volume for its icon: internal, external,
// usb, card, image, optical or network. It is "" when macOS does not say.
func volumeKind(mountPath string) string {
	cpath := C.CString(mountPath)
	defer C.free(unsafe.Pointer(cpath))
	return C.GoString(C.rizekVolumeKind(cpath))
}
