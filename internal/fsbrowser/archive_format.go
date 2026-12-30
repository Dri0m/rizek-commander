package fsbrowser

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	archiveFormatZip    = "zip"
	archiveFormatTar    = "tar"
	archiveFormatGzip   = "gz"
	archiveFormatZstd   = "zst"
	archiveFormatTarGz  = "tar.gz"
	archiveFormatTarZst = "tar.zst"

	archiveLevelNone    = "none"
	archiveLevelStore   = "store"
	archiveLevelFast    = "fast"
	archiveLevelDefault = "default"
	archiveLevelBest    = "best"
)

var errArchiveOperationCanceled = errors.New("archive operation canceled")

type archiveFormatInfo struct {
	id        string
	extension string
	aliases   []string
	suffixes  []string
	container bool
	stream    bool
	codec     string
}

var archiveFormats = []archiveFormatInfo{
	{
		id:        archiveFormatZip,
		extension: ".zip",
		aliases:   []string{".zip"},
		container: true,
	},
	{
		id:        archiveFormatTar,
		extension: ".tar",
		aliases:   []string{".tar"},
		container: true,
	},
	{
		id:        archiveFormatTarGz,
		extension: ".tar.gz",
		aliases:   []string{".tar.gz", "tgz", ".tgz"},
		suffixes:  []string{".tar.gz", ".tgz"},
		container: true,
		codec:     archiveFormatGzip,
	},
	{
		id:        archiveFormatTarZst,
		extension: ".tar.zst",
		aliases:   []string{"tar.zstd", ".tar.zst", ".tar.zstd", "tzst", ".tzst"},
		suffixes:  []string{".tar.zst", ".tar.zstd", ".tzst"},
		container: true,
		codec:     archiveFormatZstd,
	},
	{
		id:        archiveFormatGzip,
		extension: ".gz",
		aliases:   []string{"gzip", ".gz"},
		stream:    true,
		codec:     archiveFormatGzip,
	},
	{
		id:        archiveFormatZstd,
		extension: ".zst",
		aliases:   []string{"zstd", ".zst", ".zstd"},
		suffixes:  []string{".zstd", ".zst"},
		stream:    true,
		codec:     archiveFormatZstd,
	},
}

func (format archiveFormatInfo) supportsSymlinks() bool {
	return format.container
}
func normalizeArchiveFormatID(format string) string {
	trimmed := strings.ToLower(strings.TrimSpace(format))
	if trimmed == "" {
		return archiveFormatZip
	}
	for _, info := range archiveFormats {
		if trimmed == info.id {
			return info.id
		}
		for _, alias := range info.aliases {
			if trimmed == alias {
				return info.id
			}
		}
	}
	return trimmed
}
func defaultArchiveCompressionLevel(formatID string) string {
	switch normalizeArchiveFormatID(formatID) {
	case archiveFormatTar:
		return archiveLevelNone
	default:
		return archiveLevelDefault
	}
}
func ArchiveFormatCapabilities() []ArchiveFormatCapability {
	capabilities := make([]ArchiveFormatCapability, 0, len(archiveFormats))
	for _, format := range archiveFormats {
		capabilities = append(capabilities, ArchiveFormatCapability{
			ID:                      format.id,
			Extension:               format.extension,
			Aliases:                 append([]string(nil), format.aliases...),
			Suffixes:                archiveSuffixes(format),
			Container:               format.container,
			Stream:                  format.stream,
			SupportsSymlinks:        format.supportsSymlinks(),
			DefaultCompressionLevel: defaultArchiveCompressionLevel(format.id),
			CompressionLevels:       archiveCompressionLevelCapabilities(format),
		})
	}
	return capabilities
}
func archiveCompressionLevelCapabilities(format archiveFormatInfo) []ArchiveCompressionLevelCapability {
	switch format.id {
	case archiveFormatTar:
		return []ArchiveCompressionLevelCapability{{Value: archiveLevelNone, Label: "None"}}
	case archiveFormatZip:
		return []ArchiveCompressionLevelCapability{
			{Value: archiveLevelStore, Label: "Store (no compression)"},
			{Value: archiveLevelFast, Label: "Fast (Deflate 1)"},
			{Value: archiveLevelDefault, Label: "Default (Deflate 6)"},
			{Value: archiveLevelBest, Label: "Best (Deflate 9)"},
		}
	case archiveFormatGzip, archiveFormatTarGz:
		return []ArchiveCompressionLevelCapability{
			{Value: archiveLevelFast, Label: "Fast (GZIP 1)"},
			{Value: archiveLevelDefault, Label: "Default (GZIP 6)"},
			{Value: archiveLevelBest, Label: "Best (GZIP 9)"},
		}
	case archiveFormatZstd, archiveFormatTarZst:
		return []ArchiveCompressionLevelCapability{
			{Value: archiveLevelFast, Label: "Fast (ZSTD 1)"},
			{Value: archiveLevelDefault, Label: "Default (ZSTD 5)"},
			{Value: archiveLevelBest, Label: "Best (ZSTD 20)"},
		}
	default:
		return nil
	}
}
func detectArchiveFormat(filename string) (archiveFormatInfo, error) {
	name := strings.ToLower(filepath.Base(filename))
	for _, format := range archiveFormats {
		for _, suffix := range archiveSuffixes(format) {
			if strings.HasSuffix(name, suffix) {
				return format, nil
			}
		}
	}
	return archiveFormatInfo{}, fmt.Errorf("unsupported archive format: %s", filename)
}
func archiveSuffixes(format archiveFormatInfo) []string {
	if len(format.suffixes) > 0 {
		return append([]string(nil), format.suffixes...)
	}
	return []string{format.extension}
}
func looksLikeWindowsAbsolutePath(value string) bool {
	if len(value) >= 2 && value[1] == ':' && ((value[0] >= 'A' && value[0] <= 'Z') || (value[0] >= 'a' && value[0] <= 'z')) {
		return true
	}
	return strings.HasPrefix(value, "//")
}
