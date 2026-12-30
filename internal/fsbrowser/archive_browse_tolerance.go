package fsbrowser

import (
	"errors"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// archiveIndexRejectionSampleLimit bounds the remembered rejected entries;
// further ones are only counted.
const archiveIndexRejectionSampleLimit = 50

// archiveIndexRejection is one archive entry the index cannot represent.
type archiveIndexRejection struct {
	Name   string
	Reason string
}

// archiveIndexRejections collects entries left out of an index. The archive
// still opens; the listing and extraction report them.
type archiveIndexRejections struct {
	Total  int64
	Sample []archiveIndexRejection
}

func (rejections *archiveIndexRejections) add(name string, reason string) {
	rejections.Total++
	if len(rejections.Sample) < archiveIndexRejectionSampleLimit {
		if len(name) > 200 {
			name = strings.ToValidUTF8(name[:200], "") + "…"
		}
		rejections.Sample = append(rejections.Sample, archiveIndexRejection{Name: strings.ToValidUTF8(name, "�"), Reason: reason})
	}
}

// summary is the one-line text for an operation issue.
func (rejections archiveIndexRejections) summary() string {
	if rejections.Total == 0 {
		return ""
	}
	var text strings.Builder
	if rejections.Total == 1 {
		text.WriteString("1 entry of this archive cannot be represented and is left out")
	} else {
		text.WriteString(strconv.FormatInt(rejections.Total, 10) + " entries of this archive cannot be represented and are left out")
	}
	for index, rejection := range rejections.Sample {
		if index == 3 {
			text.WriteString("; …")
			break
		}
		if index == 0 {
			text.WriteString(": ")
		} else {
			text.WriteString("; ")
		}
		text.WriteString(rejection.Name + " (" + rejection.Reason + ")")
	}
	text.WriteString(".")
	return text.String()
}

// archiveEntryRejectedError marks a problem of one entry. Index builders
// return it without latching a failure: the entry is left out, the rest of
// the archive is indexed.
type archiveEntryRejectedError struct{ reason string }

func (err archiveEntryRejectedError) Error() string { return "archive entry rejected: " + err.reason }

func rejectArchiveEntry(reason string) error { return archiveEntryRejectedError{reason: reason} }

func archiveEntryRejection(err error) (string, bool) {
	var rejected archiveEntryRejectedError
	if errors.As(err, &rejected) {
		return rejected.reason, true
	}
	return "", false
}

// errArchiveEntryIsRoot is returned for "./", "." and "/": the archive root
// itself, which is not an entry.
var errArchiveEntryIsRoot = errors.New("archive entry is the archive root")

// normalizeArchiveBrowseEntryName maps a stored entry name to its path in the
// index. A leading "/" is dropped (tar convention), "." components are
// dropped, spaces and backslashes are kept as they are. A name with a ".."
// component is rejected: it has no place below the archive root.
func normalizeArchiveBrowseEntryName(name string) (string, bool, error) {
	if name == "" {
		return "", false, rejectArchiveEntry("empty name")
	}
	isDir := strings.HasSuffix(name, "/")
	parts := strings.Split(name, "/")
	kept := parts[:0]
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			return "", false, rejectArchiveEntry(`path contains ".."`)
		default:
			kept = append(kept, part)
		}
	}
	if len(kept) == 0 {
		return "", true, errArchiveEntryIsRoot
	}
	return strings.Join(kept, "/"), isDir, nil
}

// zipArchiveEntryName returns the name of a ZIP entry as one consistent
// string. Names not flagged as UTF-8 and not valid UTF-8 are decoded as
// CP437, the ZIP default. An archive not made on Unix whose name has
// backslashes and no slash uses them as separators.
func zipArchiveEntryName(name string, nonUTF8 bool, creatorVersion uint16) string {
	if nonUTF8 && !utf8.ValidString(name) {
		if decoded, err := charmap.CodePage437.NewDecoder().String(name); err == nil {
			name = decoded
		}
	}
	creator := creatorVersion >> 8
	if creator != 3 && creator != 19 && strings.Contains(name, `\`) && !strings.Contains(name, "/") {
		name = strings.ReplaceAll(name, `\`, "/")
	}
	return name
}

// archiveSymlinkStaysInside reports whether a symlink at position (its path
// relative to the extraction root) with this target cannot resolve outside
// that root. The target must be relative, and ".." may only come first and
// only as often as the link lies deep. A ".." after a name is refused: the
// name may be another link, so "a/.." is not where it looks. Nothing is ever
// extracted through a link, so links accepted by this rule cannot be chained
// into an escape either.
func archiveSymlinkStaysInside(position string, linkTarget string) bool {
	depth := 0
	for _, part := range strings.Split(path.Dir(position), "/") {
		if part != "" && part != "." {
			depth++
		}
	}
	return symlinkTargetStaysInside(depth, linkTarget)
}

// symlinkTargetStaysInside is the same rule for a link that lies depth folders
// below the root.
func symlinkTargetStaysInside(depth int, linkTarget string) bool {
	if linkTarget == "" || path.IsAbs(linkTarget) || looksLikeWindowsAbsolutePath(linkTarget) {
		return false
	}
	leading := true
	for _, part := range strings.Split(linkTarget, "/") {
		switch part {
		case "", ".":
		case "..":
			if !leading || depth == 0 {
				return false
			}
			depth--
		default:
			leading = false
		}
	}
	return true
}

// archiveCollisionKey folds a local destination path the way the volume
// does: Unicode normalization always (APFS ignores it even when it is
// case-sensitive), case only on a case-insensitive volume.
func archiveCollisionKey(key string, caseSensitive bool) string {
	key = norm.NFC.String(key)
	if !caseSensitive {
		key = strings.ToLower(key)
	}
	return key
}

const archiveUnsafeSymlinkMessage = "Symbolic link points outside the extraction folder and is not created."

const archiveSpecialFileMessage = "Special file is not extracted."
