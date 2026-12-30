package fsbrowser

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFileOperationPreferencesLegacyFileGetsToleranceDefaults(t *testing.T) {
	legacy := []byte(`{
		"local":{"workers":2,"speedLimitBytes":0},
		"network":{"workers":4,"speedLimitBytes":1024},
		"sftp":{"workers":8,"speedLimitBytes":0},
		"copyConflict":"skip","moveConflict":"overwrite",
		"copyQueue":"A","moveQueue":"-","deleteQueue":"B",
		"copySkipMacOSClutter":false,
		"closeAfterAttention":{"copy":true,"move":false,"delete":false,"extract":false,"compress":false}
	}`)
	var decoded FileOperationPreferences
	if err := json.Unmarshal(legacy, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := ValidateFileOperationPreferences(decoded); err != nil {
		t.Fatalf("legacy preferences are invalid after decoding: %v", err)
	}
	want := DefaultFileOperationPreferences()
	want.Local.Workers = 2
	want.Network = FileOperationTopologyPreferences{Workers: 4, SpeedLimitBytes: 1024}
	want.CopyConflict, want.MoveConflict = FileConflictSkip, FileConflictOverwrite
	want.CopyQueue, want.DeleteQueue = FileOperationQueueA, FileOperationQueueB
	want.CopySkipMacOSClutter = false
	want.CloseAfterAttention.Copy = true
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("decoded = %#v\nwant %#v", decoded, want)
	}
}

func TestFileOperationPreferencesKeepExplicitToleranceValues(t *testing.T) {
	stored := DefaultFileOperationPreferences()
	stored.UnreadableSources = UnreadableSourcesAbort
	stored.CompressUnreadableSources = UnreadableSourcesSkip
	stored.MoveRemoveTransferred = false
	stored.StrictSourceChecks = true
	stored.StrictDeleteChecks = true
	stored.ExtendedAttributes = ExtendedAttributesNever
	stored.SyncBeforeCommit = true
	stored.DeleteMode = DeleteModePermanent
	data, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var decoded FileOperationPreferences
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, stored) {
		t.Fatalf("decoded = %#v\nwant %#v", decoded, stored)
	}
}

func TestValidateFileOperationPreferencesRejectsUnknownToleranceValues(t *testing.T) {
	for name, mutate := range map[string]func(*FileOperationPreferences){
		"unreadable":          func(value *FileOperationPreferences) { value.UnreadableSources = "ignore" },
		"compress unreadable": func(value *FileOperationPreferences) { value.CompressUnreadableSources = "" },
		"attributes":          func(value *FileOperationPreferences) { value.ExtendedAttributes = "sometimes" },
		"delete mode":         func(value *FileOperationPreferences) { value.DeleteMode = "shred" },
	} {
		value := DefaultFileOperationPreferences()
		mutate(&value)
		if err := ValidateFileOperationPreferences(value); err == nil {
			t.Errorf("%s: invalid value was accepted", name)
		}
	}
}

func TestFileOperationBehaviorDefaultsPerKind(t *testing.T) {
	preferences := DefaultFileOperationPreferences()
	preferences.StrictDeleteChecks = true
	preferences.SyncBeforeCommit = true
	preferences.MoveRemoveTransferred = false

	if got := fileOperationBehaviorDefaults(FileOperationCopy, preferences); got != (FileOperationBehavior{
		UnreadableSources: UnreadableSourcesSkip, ExtendedAttributes: ExtendedAttributesNative, SyncBeforeCommit: true,
	}) {
		t.Fatalf("copy behavior = %#v", got)
	}
	if got := fileOperationBehaviorDefaults(FileOperationMove, preferences); !got.KeepPartiallyMovedRoots {
		t.Fatalf("move behavior = %#v", got)
	}
	if got := fileOperationBehaviorDefaults(FileOperationDelete, preferences); !got.StrictSourceChecks || got.SyncBeforeCommit {
		t.Fatalf("delete behavior = %#v", got)
	}
	if got := fileOperationBehaviorDefaults(FileOperationCreate, preferences); got.UnreadableSources != UnreadableSourcesAbort {
		t.Fatalf("compress behavior = %#v", got)
	}
}

func TestNormalizeFileOperationBehaviorZeroValueSelectsDefaults(t *testing.T) {
	copyBehavior, err := normalizeFileOperationBehavior(FileOperationCopy, FileOperationBehavior{})
	if err != nil || copyBehavior.UnreadableSources != UnreadableSourcesSkip ||
		copyBehavior.ExtendedAttributes != ExtendedAttributesNative || copyBehavior.StrictSourceChecks {
		t.Fatalf("copy behavior = %#v, %v", copyBehavior, err)
	}
	compress, err := normalizeFileOperationBehavior(FileOperationCreate, FileOperationBehavior{})
	if err != nil || compress.UnreadableSources != UnreadableSourcesAbort {
		t.Fatalf("compress behavior = %#v, %v", compress, err)
	}
	if _, err := normalizeFileOperationBehavior(FileOperationCopy, FileOperationBehavior{UnreadableSources: "ignore"}); err == nil {
		t.Fatal("unknown unreadable policy was accepted")
	}
	if _, err := normalizeFileOperationBehavior(FileOperationCopy, FileOperationBehavior{ExtendedAttributes: "sometimes"}); err == nil {
		t.Fatal("unknown attribute policy was accepted")
	}
}
