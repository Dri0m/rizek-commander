package fsbrowser

import (
	"context"
	"errors"
	"fmt"
)

type FileOperationTopology string

const (
	FileOperationTopologyLocal   FileOperationTopology = "local"
	FileOperationTopologyNetwork FileOperationTopology = "network"
	FileOperationTopologySFTP    FileOperationTopology = "sftp"
)

const fileOperationSFTPWorkerLimit = 8

type FileOperationTopologyPreferences struct {
	Workers         int   `json:"workers"`
	SpeedLimitBytes int64 `json:"speedLimitBytes"`
}

// FileOperationCloseAfterAttention selects, per operation kind, whether a
// cleanly completed operation window closes even after it showed a prompt, was
// paused, or was minimized. The zero value keeps such windows open.
type FileOperationCloseAfterAttention struct {
	Copy     bool `json:"copy"`
	Move     bool `json:"move"`
	Delete   bool `json:"delete"`
	Extract  bool `json:"extract"`
	Compress bool `json:"compress"`
}

type FileOperationPreferences struct {
	Local                FileOperationTopologyPreferences `json:"local"`
	Network              FileOperationTopologyPreferences `json:"network"`
	SFTP                 FileOperationTopologyPreferences `json:"sftp"`
	CopyConflict         FileConflictPolicy               `json:"copyConflict"`
	MoveConflict         FileConflictPolicy               `json:"moveConflict"`
	CopyQueue            FileOperationQueueID             `json:"copyQueue"`
	MoveQueue            FileOperationQueueID             `json:"moveQueue"`
	DeleteQueue          FileOperationQueueID             `json:"deleteQueue"`
	CopySkipMacOSClutter bool                             `json:"copySkipMacOSClutter"`
	CloseAfterAttention  FileOperationCloseAfterAttention `json:"closeAfterAttention"`

	// Tolerance options. Each has an absent-field default
	// in UnmarshalJSON.
	UnreadableSources         UnreadableSourcePolicy  `json:"unreadableSources"`
	CompressUnreadableSources UnreadableSourcePolicy  `json:"compressUnreadableSources"`
	MoveRemoveTransferred     bool                    `json:"moveRemoveTransferred"`
	StrictSourceChecks        bool                    `json:"strictSourceChecks"`
	StrictDeleteChecks        bool                    `json:"strictDeleteChecks"`
	ExtendedAttributes        ExtendedAttributePolicy `json:"extendedAttributes"`
	SyncBeforeCommit          bool                    `json:"syncBeforeCommit"`
	VerifyAfterWrite          bool                    `json:"verifyAfterWrite"`
	DeleteMode                DeleteMode              `json:"deleteMode"`
}

type FileOperationPreferencesResult struct {
	Preferences FileOperationPreferences `json:"preferences"`
	Error       string                   `json:"error,omitempty"`
}

type FileOperationEndpointDescriptor struct {
	Path string `json:"path"`
}

type FileOperationDefaultsRequest struct {
	Kind        FileOperationKind                 `json:"kind"`
	Sources     []FileOperationEndpointDescriptor `json:"sources"`
	Destination *FileOperationEndpointDescriptor  `json:"destination,omitempty"`
}

type FileOperationDefaultsRecommendation struct {
	Topology                 FileOperationTopology `json:"topology"`
	SelectedWorkers          int                   `json:"selectedWorkers,omitempty"`
	EffectiveWorkers         int                   `json:"effectiveWorkers,omitempty"`
	SelectedSpeedLimitBytes  int64                 `json:"selectedSpeedLimitBytes,omitempty"`
	EffectiveSpeedLimitBytes int64                 `json:"effectiveSpeedLimitBytes,omitempty"`
	ConflictDefault          FileConflictPolicy    `json:"conflictDefault,omitempty"`
	QueueDefault             FileOperationQueueID  `json:"queueDefault"`
	CopySkipMacOSClutter     bool                  `json:"copySkipMacOSClutter"`
	Behavior                 FileOperationBehavior `json:"behavior"`
	DeleteModeDefault        DeleteMode            `json:"deleteModeDefault,omitempty"`
}

func DefaultFileOperationPreferences() FileOperationPreferences {
	return FileOperationPreferences{
		Local:                FileOperationTopologyPreferences{Workers: 1},
		Network:              FileOperationTopologyPreferences{Workers: 8},
		SFTP:                 FileOperationTopologyPreferences{Workers: 8},
		CopyConflict:         FileConflictAsk,
		MoveConflict:         FileConflictAsk,
		CopyQueue:            FileOperationQueueImmediate,
		MoveQueue:            FileOperationQueueImmediate,
		DeleteQueue:          FileOperationQueueImmediate,
		CopySkipMacOSClutter: true,

		UnreadableSources:         UnreadableSourcesSkip,
		CompressUnreadableSources: UnreadableSourcesAbort,
		MoveRemoveTransferred:     true,
		ExtendedAttributes:        ExtendedAttributesNative,
		DeleteMode:                DeleteModeTrash,
	}
}

func ValidateFileOperationPreferences(value FileOperationPreferences) error {
	for name, topology := range map[string]FileOperationTopologyPreferences{
		"Local": value.Local, "Mounted network": value.Network, "SFTP": value.SFTP,
	} {
		if !validFileOperationWorkers(topology.Workers) {
			return fmt.Errorf("%s workers must be 1, 2, 4, or 8", name)
		}
		if topology.SpeedLimitBytes < 0 || topology.SpeedLimitBytes > fileOperationSpeedLimitMax {
			return fmt.Errorf("%s speed limit is out of range", name)
		}
	}
	if !validFileConflictPolicy(value.CopyConflict) {
		return fmt.Errorf("unsupported Copy conflict default %q", value.CopyConflict)
	}
	if !validFileConflictPolicy(value.MoveConflict) {
		return fmt.Errorf("unsupported Move conflict default %q", value.MoveConflict)
	}
	for name, queue := range map[string]FileOperationQueueID{
		"Copy": value.CopyQueue, "Move": value.MoveQueue, "Delete": value.DeleteQueue,
	} {
		if !validFileOperationQueue(queue) {
			return fmt.Errorf("unsupported %s queue default %q", name, queue)
		}
	}
	if !validUnreadableSourcePolicy(value.UnreadableSources) {
		return fmt.Errorf("unsupported unreadable-items default %q", value.UnreadableSources)
	}
	if !validUnreadableSourcePolicy(value.CompressUnreadableSources) {
		return fmt.Errorf("unsupported Compress unreadable-items default %q", value.CompressUnreadableSources)
	}
	if !validExtendedAttributePolicy(value.ExtendedAttributes) {
		return fmt.Errorf("unsupported extended-attributes default %q", value.ExtendedAttributes)
	}
	if value.DeleteMode != DeleteModeTrash && value.DeleteMode != DeleteModePermanent {
		return fmt.Errorf("unsupported Delete mode default %q", value.DeleteMode)
	}
	return nil
}

func (b *Browser) RecommendFileOperationDefaults(request FileOperationDefaultsRequest, preferences FileOperationPreferences) (FileOperationDefaultsRecommendation, error) {
	if err := ValidateFileOperationPreferences(preferences); err != nil {
		return FileOperationDefaultsRecommendation{}, err
	}
	if request.Kind != FileOperationCopy && request.Kind != FileOperationMove && request.Kind != FileOperationDelete &&
		request.Kind != FileOperationExtract && request.Kind != FileOperationCreate {
		return FileOperationDefaultsRecommendation{}, fmt.Errorf("unsupported file operation kind %q", request.Kind)
	}
	if len(request.Sources) == 0 {
		return FileOperationDefaultsRecommendation{}, errors.New("at least one source endpoint is required")
	}

	topology := FileOperationTopologyLocal
	mounts := b.captureMountSnapshot(context.Background())
	classify := func(endpoint FileOperationEndpointDescriptor) error {
		candidate, err := b.classifyFileOperationEndpoint(endpoint.Path, mounts, make(map[string]struct{}))
		if err != nil {
			return err
		}
		if candidate == FileOperationTopologySFTP || (candidate == FileOperationTopologyNetwork && topology == FileOperationTopologyLocal) {
			topology = candidate
		}
		return nil
	}
	for _, source := range request.Sources {
		if err := classify(source); err != nil {
			return FileOperationDefaultsRecommendation{}, err
		}
	}
	if request.Destination != nil {
		if err := classify(*request.Destination); err != nil {
			return FileOperationDefaultsRecommendation{}, err
		}
	}

	selected := preferences.Local
	if topology == FileOperationTopologyNetwork {
		selected = preferences.Network
	} else if topology == FileOperationTopologySFTP {
		selected = preferences.SFTP
	}
	recommendation := FileOperationDefaultsRecommendation{
		Topology: topology,
		Behavior: fileOperationBehaviorDefaults(request.Kind, preferences),
	}
	switch request.Kind {
	case FileOperationCopy, FileOperationExtract, FileOperationCreate:
		recommendation.SelectedWorkers = selected.Workers
		recommendation.EffectiveWorkers = selected.Workers
		if topology == FileOperationTopologySFTP && recommendation.EffectiveWorkers > fileOperationSFTPWorkerLimit {
			recommendation.EffectiveWorkers = fileOperationSFTPWorkerLimit
		}
		if request.Kind == FileOperationCreate ||
			(request.Kind == FileOperationExtract && b.archiveExtractionRequiresSingleWorker(request.Sources)) {
			recommendation.EffectiveWorkers = 1
		}
		recommendation.SelectedSpeedLimitBytes = selected.SpeedLimitBytes
		recommendation.EffectiveSpeedLimitBytes = selected.SpeedLimitBytes
		recommendation.ConflictDefault = preferences.CopyConflict
		if request.Kind == FileOperationCreate && recommendation.ConflictDefault == FileConflictOverwriteOlder {
			// A new archive has no age to compare.
			recommendation.ConflictDefault = FileConflictAsk
		}
		recommendation.QueueDefault = preferences.CopyQueue
		recommendation.CopySkipMacOSClutter = preferences.CopySkipMacOSClutter
	case FileOperationMove:
		recommendation.SelectedWorkers = selected.Workers
		recommendation.EffectiveWorkers = selected.Workers
		recommendation.SelectedSpeedLimitBytes = selected.SpeedLimitBytes
		recommendation.EffectiveSpeedLimitBytes = selected.SpeedLimitBytes
		recommendation.ConflictDefault = preferences.MoveConflict
		recommendation.QueueDefault = preferences.MoveQueue
	case FileOperationDelete:
		recommendation.QueueDefault = preferences.DeleteQueue
		recommendation.DeleteModeDefault = preferences.DeleteMode
	}
	return recommendation, nil
}

func (b *Browser) archiveExtractionRequiresSingleWorker(sources []FileOperationEndpointDescriptor) bool {
	for _, source := range sources {
		parsed, ok := parseArchiveVirtualPath(source.Path)
		if !ok {
			continue
		}
		b.archiveBrowseMutex.Lock()
		session := b.archiveBrowseSessions[parsed.SessionID]
		b.archiveBrowseMutex.Unlock()
		if session != nil && session.Format.id != archiveFormatZip {
			return true
		}
	}
	return false
}

func (b *Browser) classifyFileOperationEndpoint(value string, mounts mountSnapshot, seenArchives map[string]struct{}) (FileOperationTopology, error) {
	if value == "" {
		return FileOperationTopologyLocal, errors.New("operation endpoint path is required")
	}
	if IsRemotePath(value) {
		return FileOperationTopologySFTP, nil
	}
	if parsed, ok := parseArchiveVirtualPath(value); ok {
		if _, seen := seenArchives[parsed.SessionID]; seen {
			return FileOperationTopologyLocal, errors.New("archive backing endpoint is cyclic")
		}
		seenArchives[parsed.SessionID] = struct{}{}
		b.archiveBrowseMutex.Lock()
		session := b.archiveBrowseSessions[parsed.SessionID]
		if session == nil {
			b.archiveBrowseMutex.Unlock()
			return FileOperationTopologyLocal, errors.New("archive source session was closed")
		}
		sourcePath := session.SourcePath
		b.archiveBrowseMutex.Unlock()
		return b.classifyFileOperationEndpoint(sourcePath, mounts, seenArchives)
	}
	if record, ok := mounts.match(value); ok && record.kind.network() {
		return FileOperationTopologyNetwork, nil
	}
	if _, err := cleanAbsolutePath(value); err != nil {
		return FileOperationTopologyLocal, fmt.Errorf("operation endpoint must be a local, mounted network, SFTP, or archive path: %w", err)
	}
	return FileOperationTopologyLocal, nil
}
