package fsbrowser

import (
	"errors"
	"fmt"
	"os"
	"time"
)

type metadataPreservationMode int

const (
	metadataPreserveBasic metadataPreservationMode = iota
	metadataPreserveExtended
)

type metadataFileOps struct {
	chmod   func(string, os.FileMode) error
	chtimes func(string, time.Time, time.Time) error
}

var preserveExtendedMetadataProvider = preserveExtendedMetadata

var errSandboxExtendedMetadataUnsupported = errors.New("extended metadata preservation is disabled in filesystem sandbox mode")

func directoryPopulationMode(_ os.FileMode) os.FileMode {
	return 0o700
}

func applyCopiedBasicMetadata(target string, info os.FileInfo, ops metadataFileOps) error {
	if info == nil || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if ops.chtimes != nil {
		if err := ops.chtimes(target, info.ModTime(), info.ModTime()); err != nil {
			return fmt.Errorf("preserve modification time for %s: %w", target, err)
		}
	}
	if ops.chmod != nil {
		if err := ops.chmod(target, info.Mode().Perm()); err != nil {
			return fmt.Errorf("preserve permissions for %s: %w", target, err)
		}
	}
	return nil
}

func preserveCopiedMetadata(source string, target string, info os.FileInfo, mode metadataPreservationMode, ops metadataFileOps) error {
	if info.Mode()&os.ModeSymlink == 0 {
		if ops.chmod != nil {
			_ = ops.chmod(target, info.Mode().Perm())
		}
		if ops.chtimes != nil {
			_ = ops.chtimes(target, info.ModTime(), info.ModTime())
		}
	}
	if mode != metadataPreserveExtended {
		return nil
	}
	return preserveExtendedMetadataProvider(source, target)
}
