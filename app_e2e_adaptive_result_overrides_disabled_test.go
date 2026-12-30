//go:build !rizek_e2e

package main

import (
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestProductionBuildIgnoresE2EAdaptiveResultEnvironment(t *testing.T) {
	env := []string{
		e2eAdaptiveStoreMemoryBytesEnv + "=1",
		e2eAdaptiveProcessMemoryBytesEnv + "=1",
		e2eDirectoryEntryThresholdEnv + "=1",
	}
	overrides, err := loadE2EAdaptiveResultOverrides(env, fsbrowser.FilesystemModeNormal)
	if err != nil || overrides.enabled {
		t.Fatalf("production override load = %+v, err=%v", overrides, err)
	}
}
