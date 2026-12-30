package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

const (
	e2eAdaptiveStoreMemoryBytesEnv   = "RIZEK_E2E_ADAPTIVE_STORE_MEMORY_BYTES"
	e2eAdaptiveProcessMemoryBytesEnv = "RIZEK_E2E_ADAPTIVE_PROCESS_MEMORY_BYTES"
	e2eDirectoryEntryThresholdEnv    = "RIZEK_E2E_DIRECTORY_ENTRY_THRESHOLD"
)

type e2eAdaptiveResultOverrides struct {
	enabled                 bool
	storeMemoryBytes        int64
	processMemoryBytes      int64
	directoryEntryThreshold int
}

// parseE2EAdaptiveResultOverrides is kept separate from ordinary appConfig.
// Only the rizek_e2e build calls it; production builds ignore these variables.
func parseE2EAdaptiveResultOverrides(env []string, mode fsbrowser.FilesystemMode) (e2eAdaptiveResultOverrides, error) {
	storeRaw, hasStore := envValueWithPresence(env, e2eAdaptiveStoreMemoryBytesEnv)
	processRaw, hasProcess := envValueWithPresence(env, e2eAdaptiveProcessMemoryBytesEnv)
	directoryRaw, hasDirectory := envValueWithPresence(env, e2eDirectoryEntryThresholdEnv)
	present := 0
	for _, value := range []bool{hasStore, hasProcess, hasDirectory} {
		if value {
			present++
		}
	}
	if present == 0 {
		return e2eAdaptiveResultOverrides{}, nil
	}
	if present != 3 {
		return e2eAdaptiveResultOverrides{}, fmt.Errorf("all adaptive-result E2E overrides must be provided together")
	}
	if fsbrowser.FilesystemMode(strings.ToLower(strings.TrimSpace(string(mode)))) != fsbrowser.FilesystemModeSandbox {
		return e2eAdaptiveResultOverrides{}, fmt.Errorf("adaptive-result E2E overrides require filesystem sandbox mode")
	}

	storeBytes, err := parseCanonicalPositiveInt64(e2eAdaptiveStoreMemoryBytesEnv, storeRaw)
	if err != nil {
		return e2eAdaptiveResultOverrides{}, err
	}
	processBytes, err := parseCanonicalPositiveInt64(e2eAdaptiveProcessMemoryBytesEnv, processRaw)
	if err != nil {
		return e2eAdaptiveResultOverrides{}, err
	}
	directoryThreshold, err := parseCanonicalPositiveInt(e2eDirectoryEntryThresholdEnv, directoryRaw)
	if err != nil {
		return e2eAdaptiveResultOverrides{}, err
	}
	return e2eAdaptiveResultOverrides{
		enabled:                 true,
		storeMemoryBytes:        storeBytes,
		processMemoryBytes:      processBytes,
		directoryEntryThreshold: directoryThreshold,
	}, nil
}

func parseCanonicalPositiveInt64(name, raw string) (int64, error) {
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || parsed <= 0 || strconv.FormatInt(parsed, 10) != raw {
		return 0, fmt.Errorf("%s must be a canonical positive base-10 integer", name)
	}
	return parsed, nil
}

func parseCanonicalPositiveInt(name, raw string) (int, error) {
	parsed, err := strconv.ParseInt(raw, 10, 0)
	if err != nil || parsed <= 0 || strconv.FormatInt(parsed, 10) != raw {
		return 0, fmt.Errorf("%s must be a canonical positive base-10 integer", name)
	}
	return int(parsed), nil
}
