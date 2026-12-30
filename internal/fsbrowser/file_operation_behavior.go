package fsbrowser

import (
	"encoding/json"
	"fmt"
)

// UnreadableSourcePolicy selects what planning does with a source entry that
// cannot be inspected or listed.
type UnreadableSourcePolicy string

const (
	UnreadableSourcesSkip  UnreadableSourcePolicy = "skip"
	UnreadableSourcesAbort UnreadableSourcePolicy = "abort"
)

// ExtendedAttributePolicy selects when macOS extended metadata is copied.
type ExtendedAttributePolicy string

const (
	ExtendedAttributesAlways ExtendedAttributePolicy = "always"
	ExtendedAttributesNative ExtendedAttributePolicy = "native"
	ExtendedAttributesNever  ExtendedAttributePolicy = "never"
)

// FileOperationBehavior carries the per-operation tolerance settings. The
// frontend receives it from RecommendFileOperationDefaults and returns it with
// the Start request. Its zero value selects every default.
type FileOperationBehavior struct {
	UnreadableSources       UnreadableSourcePolicy  `json:"unreadableSources"`
	StrictSourceChecks      bool                    `json:"strictSourceChecks"`
	KeepPartiallyMovedRoots bool                    `json:"keepPartiallyMovedRoots"`
	ExtendedAttributes      ExtendedAttributePolicy `json:"extendedAttributes"`
	SyncBeforeCommit        bool                    `json:"syncBeforeCommit"`
	// VerifyAfterWrite reads every staged file back before its commit.
	VerifyAfterWrite bool `json:"verifyAfterWrite"`
}

func validUnreadableSourcePolicy(policy UnreadableSourcePolicy) bool {
	return policy == UnreadableSourcesSkip || policy == UnreadableSourcesAbort
}

func validExtendedAttributePolicy(policy ExtendedAttributePolicy) bool {
	return policy == ExtendedAttributesAlways || policy == ExtendedAttributesNative || policy == ExtendedAttributesNever
}

// normalizeFileOperationBehavior fills omitted enums with the defaults for
// kind and rejects unknown values.
func normalizeFileOperationBehavior(kind FileOperationKind, behavior FileOperationBehavior) (FileOperationBehavior, error) {
	if behavior.UnreadableSources == "" {
		behavior.UnreadableSources = UnreadableSourcesSkip
		if kind == FileOperationCreate {
			behavior.UnreadableSources = UnreadableSourcesAbort
		}
	}
	if behavior.ExtendedAttributes == "" {
		behavior.ExtendedAttributes = ExtendedAttributesNative
	}
	if kind == FileOperationDelete {
		behavior.VerifyAfterWrite = false
	}
	if !validUnreadableSourcePolicy(behavior.UnreadableSources) {
		return behavior, fmt.Errorf("unsupported unreadable-source policy %q", behavior.UnreadableSources)
	}
	if !validExtendedAttributePolicy(behavior.ExtendedAttributes) {
		return behavior, fmt.Errorf("unsupported extended-attribute policy %q", behavior.ExtendedAttributes)
	}
	return behavior, nil
}

// fileOperationBehaviorDefaults maps stored preferences to one operation kind.
func fileOperationBehaviorDefaults(kind FileOperationKind, preferences FileOperationPreferences) FileOperationBehavior {
	behavior := FileOperationBehavior{
		UnreadableSources:  preferences.UnreadableSources,
		StrictSourceChecks: preferences.StrictSourceChecks,
		ExtendedAttributes: preferences.ExtendedAttributes,
		SyncBeforeCommit:   preferences.SyncBeforeCommit,
		VerifyAfterWrite:   preferences.VerifyAfterWrite,
	}
	switch kind {
	case FileOperationMove:
		behavior.KeepPartiallyMovedRoots = !preferences.MoveRemoveTransferred
	case FileOperationDelete:
		behavior.StrictSourceChecks = preferences.StrictDeleteChecks
		behavior.SyncBeforeCommit = false
		behavior.VerifyAfterWrite = false
	case FileOperationCreate:
		behavior.UnreadableSources = preferences.CompressUnreadableSources
	}
	return behavior
}

// Preference files written before these options existed lack the fields. Apply
// each default only when its field is absent, so an explicit false is kept.
func (value *FileOperationPreferences) UnmarshalJSON(data []byte) error {
	type plain FileOperationPreferences
	defaults := DefaultFileOperationPreferences()
	decoded := plain{
		UnreadableSources:         defaults.UnreadableSources,
		CompressUnreadableSources: defaults.CompressUnreadableSources,
		MoveRemoveTransferred:     defaults.MoveRemoveTransferred,
		StrictSourceChecks:        defaults.StrictSourceChecks,
		StrictDeleteChecks:        defaults.StrictDeleteChecks,
		ExtendedAttributes:        defaults.ExtendedAttributes,
		SyncBeforeCommit:          defaults.SyncBeforeCommit,
		VerifyAfterWrite:          defaults.VerifyAfterWrite,
		DeleteMode:                defaults.DeleteMode,
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*value = FileOperationPreferences(decoded)
	return nil
}
