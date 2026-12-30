package main

import (
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestParseE2EAdaptiveResultOverrides(t *testing.T) {
	validEnv := []string{
		e2eAdaptiveStoreMemoryBytesEnv + "=32768",
		e2eAdaptiveProcessMemoryBytesEnv + "=65536",
		e2eDirectoryEntryThresholdEnv + "=64",
	}
	overrides, err := parseE2EAdaptiveResultOverrides(validEnv, fsbrowser.FilesystemModeSandbox)
	if err != nil {
		t.Fatalf("parse valid overrides: %v", err)
	}
	if !overrides.enabled || overrides.storeMemoryBytes != 32768 || overrides.processMemoryBytes != 65536 || overrides.directoryEntryThreshold != 64 {
		t.Fatalf("parsed overrides = %+v", overrides)
	}

	disabled, err := parseE2EAdaptiveResultOverrides(nil, fsbrowser.FilesystemModeNormal)
	if err != nil || disabled.enabled {
		t.Fatalf("absent overrides = %+v, err=%v", disabled, err)
	}
}

func TestParseE2EAdaptiveResultOverridesRejectsPartialNonSandboxAndNonCanonicalValues(t *testing.T) {
	valid := map[string]string{
		e2eAdaptiveStoreMemoryBytesEnv:   "32768",
		e2eAdaptiveProcessMemoryBytesEnv: "65536",
		e2eDirectoryEntryThresholdEnv:    "64",
	}
	envFrom := func(values map[string]string) []string {
		result := make([]string, 0, len(values))
		for _, name := range []string{
			e2eAdaptiveStoreMemoryBytesEnv,
			e2eAdaptiveProcessMemoryBytesEnv,
			e2eDirectoryEntryThresholdEnv,
		} {
			if value, ok := values[name]; ok {
				result = append(result, name+"="+value)
			}
		}
		return result
	}
	clone := func(values map[string]string) map[string]string {
		result := make(map[string]string, len(values))
		for name, value := range values {
			result[name] = value
		}
		return result
	}

	tests := []struct {
		name string
		env  []string
		mode fsbrowser.FilesystemMode
		want string
	}{
		{name: "partial", env: []string{e2eAdaptiveStoreMemoryBytesEnv + "=1"}, mode: fsbrowser.FilesystemModeSandbox, want: "provided together"},
		{name: "normal mode", env: envFrom(valid), mode: fsbrowser.FilesystemModeNormal, want: "sandbox"},
		{name: "readonly mode", env: envFrom(valid), mode: fsbrowser.FilesystemModeReadonly, want: "sandbox"},
	}
	for _, name := range []string{
		e2eAdaptiveStoreMemoryBytesEnv,
		e2eAdaptiveProcessMemoryBytesEnv,
		e2eDirectoryEntryThresholdEnv,
	} {
		for _, value := range []string{"", "0", "-1", "+1", "01", " 1", "1 ", "1.0", "0x10", "999999999999999999999999999999999999"} {
			values := clone(valid)
			values[name] = value
			tests = append(tests, struct {
				name string
				env  []string
				mode fsbrowser.FilesystemMode
				want string
			}{name: name + "=" + value, env: envFrom(values), mode: fsbrowser.FilesystemModeSandbox, want: name})
		}
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			overrides, err := parseE2EAdaptiveResultOverrides(test.env, test.mode)
			if overrides.enabled {
				t.Fatalf("invalid input enabled overrides: %+v", overrides)
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}
