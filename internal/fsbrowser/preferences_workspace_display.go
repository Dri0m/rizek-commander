package fsbrowser

import (
	"encoding/json"
	"fmt"
)

type StartupPanelsPolicy string
type ActivePanelPolicy string
type ViewSortPolicy string
type MainFramePolicy string
type DateTimeStyle string
type DateTimePrecision string
type FileSizeStyle string
type TooltipDisclosure string

// IconSet chooses the icons of file table rows and tiles.
type IconSet string

const (
	StartupPanelsRestore StartupPanelsPolicy = "restore"
	StartupPanelsFixed   StartupPanelsPolicy = "fixed"
	StartupPanelsDefault StartupPanelsPolicy = "default"

	ActivePanelRestore ActivePanelPolicy = "restore"
	ActivePanelLeft    ActivePanelPolicy = "left"
	ActivePanelRight   ActivePanelPolicy = "right"

	ViewSortRestore ViewSortPolicy = "restore"
	ViewSortFixed   ViewSortPolicy = "fixed"

	MainFrameDefault  MainFramePolicy = "default"
	MainFrameRemember MainFramePolicy = "remember"
	MainFrameFixed    MainFramePolicy = "fixed"

	DateTimeSystemShort DateTimeStyle = "system_short"
	DateTimeISO         DateTimeStyle = "iso"
	DateTimeCommander   DateTimeStyle = "commander"

	DateTimeMinutes DateTimePrecision = "minutes"
	DateTimeSeconds DateTimePrecision = "seconds"

	FileSizeRawBytes     FileSizeStyle = "raw_bytes"
	FileSizeDecimal      FileSizeStyle = "decimal"
	FileSizeIEC          FileSizeStyle = "iec"
	FileSizeCommanderKiB FileSizeStyle = "commander_kib"

	TooltipHoldOption TooltipDisclosure = "option"
	TooltipAlways     TooltipDisclosure = "always"

	// Rizek's own icon set; application bundles keep their own icon.
	IconSetRizek IconSet = "rizek"
	// Icons from macOS, including the application assigned to a file type.
	IconSetSystem IconSet = "system"
)

type StartupWorkspacePreferences struct {
	StartupPanels   StartupPanelsPolicy   `json:"startupPanels"`
	FixedLeftPath   string                `json:"fixedLeftPath"`
	FixedRightPath  string                `json:"fixedRightPath"`
	ActivePanel     ActivePanelPolicy     `json:"activePanel"`
	ViewSort        ViewSortPolicy        `json:"viewSort"`
	FixedLeftView   string                `json:"fixedLeftView"`
	FixedRightView  string                `json:"fixedRightView"`
	FixedLeftSort   PanelSortState        `json:"fixedLeftSort"`
	FixedRightSort  PanelSortState        `json:"fixedRightSort"`
	RememberHistory bool                  `json:"rememberHistory"`
	FramePolicy     MainFramePolicy       `json:"framePolicy"`
	FixedFrame      MainWindowPreferences `json:"fixedFrame"`
}

type PanelsDisplayPreferences struct {
	DateTimeStyle       DateTimeStyle     `json:"dateTimeStyle"`
	DateTimePrecision   DateTimePrecision `json:"dateTimePrecision"`
	FileSizeStyle       FileSizeStyle     `json:"fileSizeStyle"`
	TooltipDisclosure   TooltipDisclosure `json:"tooltipDisclosure"`
	IconSet             IconSet           `json:"iconSet"`
	DockActivityEnabled bool              `json:"dockActivityEnabled"`
}

// Existing preference files and older clients omit the fields defaulted here.
func (p *PanelsDisplayPreferences) UnmarshalJSON(data []byte) error {
	type plain PanelsDisplayPreferences
	value := plain{DockActivityEnabled: true, IconSet: IconSetRizek}
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*p = PanelsDisplayPreferences(value)
	return nil
}

type PreferencesSnapshot struct {
	FileOperations          FileOperationPreferences           `json:"fileOperations"`
	StartupWorkspace        StartupWorkspacePreferences        `json:"startupWorkspace"`
	PanelsDisplay           PanelsDisplayPreferences           `json:"panelsDisplay"`
	ResourceLimits          ResourceLimitPreferences           `json:"resourceLimits"`
	ArchiveTemporaryStorage ArchiveTemporaryStoragePreferences `json:"archiveTemporaryStorage"`
}

type PreferencesSnapshotResult struct {
	Preferences                      PreferencesSnapshot                `json:"preferences"`
	EffectiveResourceLimits          ResourceLimitPreferences           `json:"effectiveResourceLimits"`
	EffectiveArchiveTemporaryStorage ArchiveTemporaryStoragePreferences `json:"effectiveArchiveTemporaryStorage"`
	Usage                            ResourceUsageSnapshot              `json:"usage"`
	StartupWarning                   string                             `json:"startupWarning,omitempty"`
	Error                            string                             `json:"error,omitempty"`
}

func DefaultStartupWorkspacePreferences() StartupWorkspacePreferences {
	return StartupWorkspacePreferences{
		StartupPanels:   StartupPanelsRestore,
		ActivePanel:     ActivePanelRestore,
		ViewSort:        ViewSortRestore,
		FixedLeftView:   "details",
		FixedRightView:  "details",
		FixedLeftSort:   PanelSortState{Column: SortName, Direction: SortAscending},
		FixedRightSort:  PanelSortState{Column: SortName, Direction: SortAscending},
		RememberHistory: true,
		FramePolicy:     MainFrameRemember,
	}
}

func DefaultPanelsDisplayPreferences() PanelsDisplayPreferences {
	return PanelsDisplayPreferences{
		DateTimeStyle:       DateTimeCommander,
		DateTimePrecision:   DateTimeMinutes,
		FileSizeStyle:       FileSizeRawBytes,
		TooltipDisclosure:   TooltipHoldOption,
		IconSet:             IconSetRizek,
		DockActivityEnabled: true,
	}
}

func ResolveStartupPanelPaths(
	explicitOrSandbox bool,
	preferences StartupWorkspacePreferences,
	restored LastPanelPaths,
) LastPanelPaths {
	if explicitOrSandbox {
		return LastPanelPaths{}
	}
	switch preferences.StartupPanels {
	case StartupPanelsFixed:
		return LastPanelPaths{
			LeftPath:  preferences.FixedLeftPath,
			RightPath: preferences.FixedRightPath,
		}
	case StartupPanelsDefault:
		return LastPanelPaths{}
	default:
		return restored
	}
}

func ValidateStartupWorkspacePreferences(value StartupWorkspacePreferences) error {
	if !oneOf(value.StartupPanels, StartupPanelsRestore, StartupPanelsFixed, StartupPanelsDefault) {
		return fmt.Errorf("invalid startup panels policy %q", value.StartupPanels)
	}
	if !oneOf(value.ActivePanel, ActivePanelRestore, ActivePanelLeft, ActivePanelRight) {
		return fmt.Errorf("invalid active panel policy %q", value.ActivePanel)
	}
	if !oneOf(value.ViewSort, ViewSortRestore, ViewSortFixed) {
		return fmt.Errorf("invalid view and sort policy %q", value.ViewSort)
	}
	if value.FixedLeftView != "details" && value.FixedLeftView != "thumbnails" {
		return fmt.Errorf("invalid fixed left view %q", value.FixedLeftView)
	}
	if value.FixedRightView != "details" && value.FixedRightView != "thumbnails" {
		return fmt.Errorf("invalid fixed right view %q", value.FixedRightView)
	}
	if !validSortState(value.FixedLeftSort) || !validSortState(value.FixedRightSort) {
		return fmt.Errorf("invalid fixed panel sort")
	}
	if !oneOf(value.FramePolicy, MainFrameDefault, MainFrameRemember, MainFrameFixed) {
		return fmt.Errorf("invalid main frame policy %q", value.FramePolicy)
	}
	return nil
}

func ValidatePanelsDisplayPreferences(value PanelsDisplayPreferences) error {
	if !oneOf(value.DateTimeStyle, DateTimeSystemShort, DateTimeISO, DateTimeCommander) {
		return fmt.Errorf("invalid date and time style %q", value.DateTimeStyle)
	}
	if !oneOf(value.DateTimePrecision, DateTimeMinutes, DateTimeSeconds) {
		return fmt.Errorf("invalid date and time precision %q", value.DateTimePrecision)
	}
	if !oneOf(value.FileSizeStyle, FileSizeRawBytes, FileSizeDecimal, FileSizeIEC, FileSizeCommanderKiB) {
		return fmt.Errorf("invalid file size style %q", value.FileSizeStyle)
	}
	if !oneOf(value.TooltipDisclosure, TooltipHoldOption, TooltipAlways) {
		return fmt.Errorf("invalid tooltip disclosure %q", value.TooltipDisclosure)
	}
	if !oneOf(value.IconSet, IconSetRizek, IconSetSystem) {
		return fmt.Errorf("invalid icon set %q", value.IconSet)
	}
	return nil
}

func oneOf[T comparable](value T, allowed ...T) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func validSortState(value PanelSortState) bool {
	validColumn := false
	for _, candidate := range []SortColumn{SortName, SortBaseName, SortExtension, SortSize, SortModified, SortKind, SortAttributes, SortSymlinkTarget, SortPath, SortParentFolder, SortLocation, SortCreated, SortChanged, SortAccessed, SortUID, SortGID, SortMode, SortPermissions, SortCompressedSize, SortCompressionRatio} {
		if value.Column == candidate {
			validColumn = true
			break
		}
	}
	return validColumn && (value.Direction == SortAscending || value.Direction == SortDescending)
}
