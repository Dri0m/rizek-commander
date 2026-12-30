package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type storedConfigVersion struct {
	Version int `json:"version"`
}

func rejectFutureConfigVersion(name string, version, supportedVersion int) error {
	if version <= supportedVersion {
		return nil
	}
	return fmt.Errorf(
		"unsupported %s version %d (maximum supported version is %d)",
		name,
		version,
		supportedVersion,
	)
}

// rejectFutureConfigFile protects a valid configuration file written by a
// newer Rizek build. Invalid JSON is not rejected here; the stores report it
// when they load, before any save.
func rejectFutureConfigFile(filePath, name string, supportedVersion int) error {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	var stored storedConfigVersion
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil
	}
	return rejectFutureConfigVersion(name, stored.Version, supportedVersion)
}
