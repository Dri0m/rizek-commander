package fsbrowser

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

var macOSClutterPatterns = []string{
	".DS_Store",
	"__MACOSX/",
	".AppleDouble/",
	".Spotlight-V100/",
	".fseventsd/",
	".Trashes/",
	".Trash/",
	".TemporaryItems/",
	".DocumentRevisions-V100/",
	".apdisk",
	".com.apple.timemachine.*",
	".VolumeIcon.icns",
	"Icon\\r",
	".localized",
	"._* AppleDouble sidecars",
}

var appleDoubleMagicPrefixes = [][]byte{
	{0x00, 0x05, 0x16, 0x07, 0x00, 0x01, 0x00, 0x00},
	{0x00, 0x05, 0x16, 0x07, 0x00, 0x02, 0x00, 0x00},
}

func MacOSClutterPatterns() []string {
	patterns := make([]string, len(macOSClutterPatterns))
	copy(patterns, macOSClutterPatterns)
	return patterns
}

func ShouldSkipMacOSClutter(path string, info os.FileInfo, readHeader func(string, int) ([]byte, error)) bool {
	return isMacOSClutter(filepath.Base(path), path, info != nil && info.IsDir(), readHeader)
}

// isMacOSClutterEntry matches a listed entry without following symlinks:
// symlinks are never treated as directories and their targets are never read.
func isMacOSClutterEntry(entry FileEntry, readHeader func(string, int) ([]byte, error)) bool {
	if entry.IsParent {
		return false
	}
	if entry.IsSymlink || !isRegularFileKind(entry.Kind) {
		readHeader = nil
	}
	return isMacOSClutter(entry.Name, entry.Path, entry.IsDir && !entry.IsSymlink, readHeader)
}

// isMacOSClutterInfo matches an Lstat result; symlinks are never treated as
// directories and only regular files have their header read.
func isMacOSClutterInfo(name, path string, info os.FileInfo, readHeader func(string, int) ([]byte, error)) bool {
	if !info.Mode().IsRegular() {
		readHeader = nil
	}
	return isMacOSClutter(name, path, info.IsDir() && info.Mode()&os.ModeSymlink == 0, readHeader)
}

// isMacOSClutterArchiveNode matches one archive entry by name. Archive entry
// headers are not read, so ._* sidecars outside __MACOSX stay visible.
func isMacOSClutterArchiveNode(node *archiveBrowseNode) bool {
	return isMacOSClutter(node.Name, "", node.Kind == FileKindDirectory, nil)
}

// archivePathInMacOSClutter reports whether an archive entry below root is
// clutter or lies inside a clutter directory.
func archivePathInMacOSClutter(root string, node *archiveBrowseNode) bool {
	relative := node.Path
	if root != "" {
		relative = strings.TrimPrefix(relative, root+"/")
	}
	parts := strings.Split(relative, "/")
	for index, part := range parts {
		if isMacOSClutter(part, "", index < len(parts)-1 || node.Kind == FileKindDirectory, nil) {
			return true
		}
	}
	return false
}

func isMacOSClutter(name string, path string, isDir bool, readHeader func(string, int) ([]byte, error)) bool {
	switch name {
	case ".DS_Store", ".apdisk", ".VolumeIcon.icns", ".localized":
		return true
	case "__MACOSX", ".AppleDouble", ".Spotlight-V100", ".fseventsd", ".Trashes", ".Trash", ".TemporaryItems", ".DocumentRevisions-V100":
		return isDir
	case "Icon\r":
		return true
	}

	if strings.HasPrefix(name, ".com.apple.timemachine.") {
		return true
	}

	if strings.HasPrefix(name, "._") && !isDir && readHeader != nil {
		header, err := readHeader(path, 8)
		if err != nil {
			return false
		}
		for _, magic := range appleDoubleMagicPrefixes {
			if bytes.Equal(header, magic) {
				return true
			}
		}
	}

	return false
}
