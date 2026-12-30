package fsbrowser

type SortColumn string

const (
	SortName             SortColumn = "name"
	SortBaseName         SortColumn = "base_name"
	SortExtension        SortColumn = "extension"
	SortSize             SortColumn = "size"
	SortModified         SortColumn = "modified"
	SortKind             SortColumn = "kind"
	SortAttributes       SortColumn = "attributes"
	SortSymlinkTarget    SortColumn = "symlink_target"
	SortPath             SortColumn = "path"
	SortParentFolder     SortColumn = "parent_folder"
	SortLocation         SortColumn = "location"
	SortCreated          SortColumn = "created"
	SortChanged          SortColumn = "changed"
	SortAccessed         SortColumn = "accessed"
	SortUID              SortColumn = "uid"
	SortGID              SortColumn = "gid"
	SortMode             SortColumn = "mode"
	SortPermissions      SortColumn = "permissions"
	SortCompressedSize   SortColumn = "compressed_size"
	SortCompressionRatio SortColumn = "compression_ratio"
)

type SortDirection string

const (
	SortAscending  SortDirection = "asc"
	SortDescending SortDirection = "desc"
)

type FileKind string

const (
	FileKindRegular         FileKind = "regular"
	FileKindDirectory       FileKind = "directory"
	FileKindSymlink         FileKind = "symlink"
	FileKindBrokenSymlink   FileKind = "broken_symlink"
	FileKindFIFO            FileKind = "fifo"
	FileKindSocket          FileKind = "socket"
	FileKindCharDevice      FileKind = "char_device"
	FileKindBlockDevice     FileKind = "block_device"
	FileKindIrregular       FileKind = "irregular"
	FileKindNetworkLocation FileKind = "network_location"
)

type LocationKind string

const (
	LocationKindFilesystem LocationKind = "filesystem"
	LocationKindNetwork    LocationKind = "network"
	LocationKindArchive    LocationKind = "archive"
	LocationKindRemote     LocationKind = "remote"
)

type PathSegment struct {
	Label  string `json:"label"`
	Target string `json:"target"`
	Root   bool   `json:"root"`
}

type FileEntryMetadataFields uint32

const (
	FileEntryMetadataCreated FileEntryMetadataFields = 1 << iota
	FileEntryMetadataChanged
	FileEntryMetadataAccessed
	FileEntryMetadataUID
	FileEntryMetadataGID
	FileEntryMetadataMode
	FileEntryMetadataCompressedSize
	FileEntryMetadataCompressionRatio
)

type FileEntryMetadata struct {
	Supported           FileEntryMetadataFields `json:"supported,omitempty"`
	Available           FileEntryMetadataFields `json:"available,omitempty"`
	Loading             FileEntryMetadataFields `json:"loading,omitempty"`
	Failed              FileEntryMetadataFields `json:"failed,omitempty"`
	CreatedUnixMillis   int64                   `json:"createdUnixMillis,omitempty"`
	ChangedUnixMillis   int64                   `json:"changedUnixMillis,omitempty"`
	AccessedUnixMillis  int64                   `json:"accessedUnixMillis,omitempty"`
	UID                 uint32                  `json:"uid,omitempty"`
	GID                 uint32                  `json:"gid,omitempty"`
	POSIXMode           uint32                  `json:"posixMode,omitempty"`
	CompressedSizeBytes int64                   `json:"compressedSizeBytes,omitempty"`
}

type FileEntry struct {
	Name               string            `json:"name"`
	Extension          string            `json:"extension"`
	IconKey            string            `json:"iconKey"`
	Kind               string            `json:"kind"`
	LocationKind       string            `json:"locationKind,omitempty"`
	SizeBytes          int64             `json:"sizeBytes"`
	ModifiedUnixMillis int64             `json:"modifiedUnixMillis"`
	IsDir              bool              `json:"isDir"`
	IsParent           bool              `json:"isParent"`
	IsHidden           bool              `json:"isHidden"`
	AccessDenied       bool              `json:"accessDenied"`
	IsSymlink          bool              `json:"isSymlink"`
	SymlinkTarget      string            `json:"symlinkTarget,omitempty"`
	IsBrokenSymlink    bool              `json:"isBrokenSymlink"`
	Path               string            `json:"path"`
	ParentPath         string            `json:"parentPath,omitempty"`
	DisplayPath        string            `json:"displayPath,omitempty"`
	DisplayParentPath  string            `json:"displayParentPath,omitempty"`
	MetadataError      string            `json:"metadataError,omitempty"`
	Metadata           FileEntryMetadata `json:"metadata,omitempty,omitzero"`
}

type FileIconRequest struct {
	Key       string `json:"key"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	Extension string `json:"extension"`
	Refresh   bool   `json:"refresh"`
}

type FileIcon struct {
	Key     string `json:"key"`
	DataURL string `json:"dataUrl"`
	Error   string `json:"error,omitempty"`
}

type FileThumbnailRequest struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Refresh bool   `json:"refresh"`
}

type FileThumbnail struct {
	Key            string `json:"key"`
	AssetURL       string `json:"assetUrl"`
	Representation string `json:"representation,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	Error          string `json:"error,omitempty"`
}

type DirectoryListing struct {
	Path            string          `json:"path"`
	ParentPath      string          `json:"parentPath"`
	LocationKind    string          `json:"locationKind"`
	DisplayPath     string          `json:"displayPath"`
	PathSegments    []PathSegment   `json:"pathSegments"`
	ParentFocusPath string          `json:"parentFocusPath,omitempty"`
	Persistable     bool            `json:"persistable"`
	Entries         []FileEntry     `json:"entries"`
	FileCount       int             `json:"fileCount"`
	DirCount        int             `json:"dirCount"`
	TotalFileBytes  int64           `json:"totalFileBytes"`
	Error           string          `json:"error,omitempty"`
	Failure         *OperationIssue `json:"failure,omitempty"`
}

// DirectoryOpenRequest identifies one panel load. RequestID is generated by
// the caller and is also the cancellation key while the blocking open runs.
type DirectoryOpenRequest struct {
	RequestID        string            `json:"requestId"`
	Path             string            `json:"path"`
	Sort             VirtualResultSort `json:"sort"`
	FocusPath        string            `json:"focusPath,omitempty"`
	HideMacOSClutter bool              `json:"hideMacOSClutter,omitempty"`
}

// DirectoryOpenResult is a closed union. A successful result contains either
// Listing, or both Descriptor and Selection. Failed/canceled opens contain no
// authoritative payload so callers can retain the previous panel unchanged.
type DirectoryOpenResult struct {
	RequestID   string                          `json:"requestId"`
	Listing     *DirectoryListing               `json:"listing,omitempty"`
	Descriptor  *VirtualResultDescriptor        `json:"descriptor,omitempty"`
	Selection   *VirtualResultSelectionSnapshot `json:"selection,omitempty"`
	FocusOffset *uint64                         `json:"focusOffset,omitempty"`
	ErrorCode   VirtualResultErrorCode          `json:"errorCode,omitempty"`
	Error       string                          `json:"error,omitempty"`
}

type FlatViewRequest struct {
	Path             string `json:"path"`
	HideMacOSClutter bool   `json:"hideMacOSClutter,omitempty"`
}

type FlatViewWarning struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type FlatViewSnapshot struct {
	OperationID        string              `json:"operationId"`
	Status             FileOperationStatus `json:"status"`
	Path               string              `json:"path"`
	DisplayPath        string              `json:"displayPath"`
	LocationKind       string              `json:"locationKind"`
	ScannedDirectories int64               `json:"scannedDirectories"`
	CountedEntries     int64               `json:"countedEntries"`
	EstimatedBytes     int64               `json:"estimatedBytes"`
	WarningCount       int                 `json:"warningCount"`
	Warnings           []FlatViewWarning   `json:"warnings"`
	StartedUnixMillis  int64               `json:"startedUnixMillis"`
	FinishedUnixMillis int64               `json:"finishedUnixMillis"`
	Canceled           bool                `json:"canceled"`
	Partial            bool                `json:"partial"`
	Truncated          bool                `json:"truncated"`
	Error              string              `json:"error,omitempty"`
	Message            string              `json:"message,omitempty"`
}

type FileSearchStatus string

const (
	FileSearchStatusPreparing    FileSearchStatus = "preparing"
	FileSearchStatusRunning      FileSearchStatus = "running"
	FileSearchStatusPaused       FileSearchStatus = "paused"
	FileSearchStatusWaitingError FileSearchStatus = "waiting_error"
	FileSearchStatusStopping     FileSearchStatus = "stopping"
	FileSearchStatusCompleted    FileSearchStatus = "completed"
	FileSearchStatusStopped      FileSearchStatus = "stopped"
	FileSearchStatusFailed       FileSearchStatus = "failed"
)

type FileSearchSourceState string

const (
	FileSearchSourceAvailable     FileSearchSourceState = "available"
	FileSearchSourceDisconnecting FileSearchSourceState = "disconnecting"
	FileSearchSourceUnavailable   FileSearchSourceState = "unavailable"
)

type FileSearchMatchMode string

const (
	FileSearchMatchWildcard FileSearchMatchMode = "wildcard"
	FileSearchMatchRegexp   FileSearchMatchMode = "regexp"
)

type FileSearchRequest struct {
	Path                   string              `json:"path"`
	Pattern                string              `json:"pattern"`
	MatchMode              FileSearchMatchMode `json:"matchMode"`
	Recursive              bool                `json:"recursive"`
	CaseSensitive          bool                `json:"caseSensitive"`
	IncludeFiles           bool                `json:"includeFiles"`
	IncludeDirectories     bool                `json:"includeDirectories"`
	MinimumSizeBytes       *int64              `json:"minimumSizeBytes,omitempty"`
	MaximumSizeBytes       *int64              `json:"maximumSizeBytes,omitempty"`
	ModifiedFromUnixMillis int64               `json:"modifiedFromUnixMillis,omitempty"`
	ModifiedToUnixMillis   int64               `json:"modifiedToUnixMillis,omitempty"`
	ExpectedMountPath      string              `json:"expectedMountPath,omitempty"`
	HideMacOSClutter       bool                `json:"hideMacOSClutter,omitempty"`
}

type FileSearchWarning struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type FileSearchErrorPrompt struct {
	PromptID        string                     `json:"promptId"`
	Path            string                     `json:"path"`
	Message         string                     `json:"message"`
	Code            OperationFailureCode       `json:"code,omitempty"`
	Category        OperationFailureCategory   `json:"category,omitempty"`
	Stage           OperationFailureStage      `json:"stage,omitempty"`
	Severity        OperationFailureSeverity   `json:"severity,omitempty"`
	TechnicalDetail string                     `json:"technicalDetail,omitempty"`
	Recoverable     bool                       `json:"recoverable"`
	Actions         []OperationPromptAction    `json:"actions"`
	Reconnect       *OperationReconnectContext `json:"reconnect,omitempty"`
}

type FileSearchSnapshot struct {
	SearchID             string                 `json:"searchId"`
	Status               FileSearchStatus       `json:"status"`
	Request              FileSearchRequest      `json:"request"`
	Path                 string                 `json:"path"`
	DisplayPath          string                 `json:"displayPath"`
	LocationKind         string                 `json:"locationKind"`
	SourceState          FileSearchSourceState  `json:"sourceState"`
	CurrentPath          string                 `json:"currentPath,omitempty"`
	ScannedFiles         int64                  `json:"scannedFiles"`
	ScannedDirectories   int64                  `json:"scannedDirectories"`
	MatchCount           int64                  `json:"matchCount"`
	ScanEntriesPerSecond float64                `json:"scanEntriesPerSecond"`
	EstimatedBytes       int64                  `json:"estimatedBytes"`
	WarningCount         int                    `json:"warningCount"`
	Warnings             []FileSearchWarning    `json:"warnings"`
	Partial              bool                   `json:"partial"`
	Truncated            bool                   `json:"truncated"`
	StartedUnixMillis    int64                  `json:"startedUnixMillis"`
	FinishedUnixMillis   int64                  `json:"finishedUnixMillis"`
	Error                string                 `json:"error,omitempty"`
	Failure              *OperationIssue        `json:"failure,omitempty"`
	Prompt               *FileSearchErrorPrompt `json:"prompt,omitempty"`
	Message              string                 `json:"message,omitempty"`
}

type ArchiveBrowseOpenResult struct {
	SessionID   string `json:"sessionId,omitempty"`
	Path        string `json:"path"`
	SourcePath  string `json:"sourcePath"`
	DisplayPath string `json:"displayPath,omitempty"`
	NeedsIndex  bool   `json:"needsIndex"`
	Error       string `json:"error,omitempty"`
}

type ArchiveBrowseIndexRequest struct {
	SourcePath string `json:"sourcePath"`
}

type ArchiveBrowseIndexFailureCode string

const (
	ArchiveBrowseIndexInsufficientSpace ArchiveBrowseIndexFailureCode = "insufficient_space"
	ArchiveBrowseIndexDiskExhausted     ArchiveBrowseIndexFailureCode = "disk_exhausted"
)

type ArchiveBrowseIndexPhase string

const (
	ArchiveBrowseIndexPhasePreparing     ArchiveBrowseIndexPhase = "preparing"
	ArchiveBrowseIndexPhaseMaterializing ArchiveBrowseIndexPhase = "materializing"
	ArchiveBrowseIndexPhaseIndexing      ArchiveBrowseIndexPhase = "indexing"
)

type ArchiveBrowsePauseReason string

const (
	ArchiveBrowsePauseManual   ArchiveBrowsePauseReason = "manual"
	ArchiveBrowsePauseLowSpace ArchiveBrowsePauseReason = "low_space"
	// The two below are questions: Resume continues past the limit, once
	// per archive; Cancel stops opening it.
	ArchiveBrowsePauseEntryThreshold ArchiveBrowsePauseReason = "entry_threshold"
	ArchiveBrowsePauseWorkLimit      ArchiveBrowsePauseReason = "work_limit"
)

type ArchiveBrowseIndexPreflightResult struct {
	SourcePath            string                        `json:"sourcePath"`
	MaterializationNeeded bool                          `json:"materializationNeeded"`
	TemporaryBytesKnown   bool                          `json:"temporaryBytesKnown"`
	TemporaryBytes        int64                         `json:"temporaryBytes"`
	WarningThresholdBytes int64                         `json:"warningThresholdBytes"`
	LargePayloadWarning   bool                          `json:"largePayloadWarning"`
	AvailableBytesKnown   bool                          `json:"availableBytesKnown"`
	AvailableBytes        int64                         `json:"availableBytes"`
	RequiredBytes         int64                         `json:"requiredBytes"`
	MinimumFreeBytes      int64                         `json:"minimumFreeBytes"`
	ErrorCode             ArchiveBrowseIndexFailureCode `json:"errorCode,omitempty"`
	Error                 string                        `json:"error,omitempty"`
}

type ArchiveBrowseDirectoryRequest struct {
	Path          string            `json:"path"`
	Sort          VirtualResultSort `json:"sort"`
	FocusPath     string            `json:"focusPath,omitempty"`
	RefreshSource bool              `json:"refreshSource,omitempty"`
	// HideMacOSClutter omits clutter children from the view, its counts,
	// and every selection derived from it.
	HideMacOSClutter bool `json:"hideMacOSClutter,omitempty"`
}

type ArchiveBrowseDirectoryResult struct {
	Descriptor  VirtualResultDescriptor        `json:"descriptor"`
	Selection   VirtualResultSelectionSnapshot `json:"selection"`
	FocusOffset *uint64                        `json:"focusOffset,omitempty"`
	ErrorCode   VirtualResultErrorCode         `json:"errorCode,omitempty"`
	Error       string                         `json:"error,omitempty"`
}

type ArchiveBrowseIndexSnapshot struct {
	OperationID         string                        `json:"operationId"`
	Status              FileOperationStatus           `json:"status"`
	SourcePath          string                        `json:"sourcePath"`
	SessionID           string                        `json:"sessionId,omitempty"`
	Path                string                        `json:"path,omitempty"`
	DisplayPath         string                        `json:"displayPath,omitempty"`
	CountedEntries      int64                         `json:"countedEntries"`
	ProcessedEntries    int64                         `json:"processedEntries"`
	CountedBytes        int64                         `json:"countedBytes"`
	ProcessedBytes      int64                         `json:"processedBytes"`
	StartedUnixMillis   int64                         `json:"startedUnixMillis"`
	FinishedUnixMillis  int64                         `json:"finishedUnixMillis"`
	Canceled            bool                          `json:"canceled"`
	Worker              ArchiveWorkerSnapshot         `json:"worker"`
	Phase               ArchiveBrowseIndexPhase       `json:"phase"`
	PauseReason         ArchiveBrowsePauseReason      `json:"pauseReason,omitempty"`
	FailureCode         ArchiveBrowseIndexFailureCode `json:"failureCode,omitempty"`
	TemporaryBytesKnown bool                          `json:"temporaryBytesKnown"`
	TemporaryBytes      int64                         `json:"temporaryBytes"`
	AvailableBytesKnown bool                          `json:"availableBytesKnown"`
	AvailableBytes      int64                         `json:"availableBytes"`
	RequiredBytes       int64                         `json:"requiredBytes"`
	MinimumFreeBytes    int64                         `json:"minimumFreeBytes"`
	Error               string                        `json:"error,omitempty"`
	Message             string                        `json:"message,omitempty"`
}

type DirectorySizeStatus string

const (
	DirectorySizeStatusRunning   DirectorySizeStatus = "running"
	DirectorySizeStatusCompleted DirectorySizeStatus = "completed"
	DirectorySizeStatusWarning   DirectorySizeStatus = "warning"
	DirectorySizeStatusCanceled  DirectorySizeStatus = "canceled"
	DirectorySizeStatusFailed    DirectorySizeStatus = "failed"
)

type DirectorySizeCountSnapshot struct {
	SessionID          string              `json:"sessionId"`
	Path               string              `json:"path"`
	Status             DirectorySizeStatus `json:"status"`
	Bytes              int64               `json:"bytes"`
	Files              int64               `json:"files"`
	Dirs               int64               `json:"dirs"`
	StartedUnixMillis  int64               `json:"startedUnixMillis"`
	FinishedUnixMillis int64               `json:"finishedUnixMillis"`
	Canceled           bool                `json:"canceled"`
	Warning            string              `json:"warning,omitempty"`
	Error              string              `json:"error,omitempty"`
	Message            string              `json:"message,omitempty"`
}

type Volume struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MountPath string `json:"mountPath"`
	// Kind picks the volume icon: internal, external, usb, card, image,
	// optical or network. Empty when the platform does not say.
	Kind       string `json:"kind,omitempty"`
	FreeBytes  int64  `json:"freeBytes,omitempty"`
	TotalBytes int64  `json:"totalBytes,omitempty"`
}

type FileDescription struct {
	Path        string `json:"path"`
	Description string `json:"description"`
	Error       string `json:"error,omitempty"`
}

type FileChunk struct {
	Path       string `json:"path"`
	Offset     int64  `json:"offset"`
	BytesRead  int    `json:"bytesRead"`
	TotalBytes int64  `json:"totalBytes"`
	Mode       string `json:"mode"`
	Content    string `json:"content"`
	Truncated  bool   `json:"truncated"`
	ErrorCode  string `json:"errorCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

type ViewerOpenResult struct {
	SessionID           string `json:"sessionId"`
	Path                string `json:"path"`
	TotalBytes          int64  `json:"totalBytes"`
	Mode                string `json:"mode"`
	Language            string `json:"language,omitempty"`
	ToolOutputTruncated bool   `json:"toolOutputTruncated,omitempty"`
	ErrorCode           string `json:"errorCode,omitempty"`
	Error               string `json:"error,omitempty"`
}

type ViewerRange struct {
	SessionID    string      `json:"sessionId"`
	Path         string      `json:"path"`
	Offset       int64       `json:"offset"`
	BytesRead    int         `json:"bytesRead"`
	TotalBytes   int64       `json:"totalBytes"`
	Mode         string      `json:"mode"`
	FirstRow     int64       `json:"firstRow"`
	RowCount     int         `json:"rowCount"`
	TotalRows    int64       `json:"totalRows"`
	Rows         []ViewerRow `json:"rows"`
	Replacements int         `json:"replacements"`
	ErrorCode    string      `json:"errorCode,omitempty"`
	Error        string      `json:"error,omitempty"`
}

type ViewerRow struct {
	Offset    int64            `json:"offset"`
	Bytes     int              `json:"bytes"`
	Text      string           `json:"text,omitempty"`
	Hex       string           `json:"hex,omitempty"`
	Preview   string           `json:"preview,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
	Spans     []ViewerTextSpan `json:"spans,omitempty"`
}

// ViewerTextSpan marks a syntax class over UTF-16 code units of a row's text.
type ViewerTextSpan struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Class string `json:"class"`
}

type OpenEditorResult struct {
	Path     string `json:"path"`
	Launcher string `json:"launcher,omitempty"`
	Error    string `json:"error,omitempty"`
}

type OpenFileResult struct {
	Path     string `json:"path"`
	Launcher string `json:"launcher,omitempty"`
	Warning  string `json:"warning,omitempty"`
	Error    string `json:"error,omitempty"`
}

type ArchiveOpenPhase string

const (
	ArchiveOpenPhasePreparing     ArchiveOpenPhase = "preparing"
	ArchiveOpenPhaseMaterializing ArchiveOpenPhase = "materializing"
	ArchiveOpenPhaseSecuring      ArchiveOpenPhase = "securing"
	ArchiveOpenPhaseLaunching     ArchiveOpenPhase = "launching"
)

type ArchiveOpenSnapshot struct {
	OperationID        string              `json:"operationId"`
	Path               string              `json:"path"`
	DisplayName        string              `json:"displayName"`
	Status             FileOperationStatus `json:"status"`
	Phase              ArchiveOpenPhase    `json:"phase"`
	ProcessedBytes     int64               `json:"processedBytes"`
	TotalBytes         int64               `json:"totalBytes"`
	StartedUnixMillis  int64               `json:"startedUnixMillis"`
	FinishedUnixMillis int64               `json:"finishedUnixMillis"`
	CancelRequested    bool                `json:"cancelRequested"`
	LaunchAttempted    bool                `json:"launchAttempted"`
	Launcher           string              `json:"launcher,omitempty"`
	Warning            string              `json:"warning,omitempty"`
	Error              string              `json:"error,omitempty"`
	Message            string              `json:"message,omitempty"`
}

type NativeDragOutItem struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

type NativeDragOutErrorCode string

const (
	NativeDragOutErrorUnsupported   NativeDragOutErrorCode = "unsupported"
	NativeDragOutErrorUnavailable   NativeDragOutErrorCode = "unavailable"
	NativeDragOutErrorPolicyDenied  NativeDragOutErrorCode = "policy_denied"
	NativeDragOutErrorInvalidSource NativeDragOutErrorCode = "invalid_source"
	NativeDragOutErrorNativeFailed  NativeDragOutErrorCode = "native_failed"
)

type NativeDragOutCapability struct {
	Available         bool                   `json:"available"`
	PlatformSupported bool                   `json:"platformSupported"`
	MonitorInstalled  bool                   `json:"monitorInstalled"`
	ErrorCode         NativeDragOutErrorCode `json:"errorCode,omitempty"`
	Error             string                 `json:"error,omitempty"`
}

type NativeDragOutResult struct {
	Items     []NativeDragOutItem    `json:"items"`
	ErrorCode NativeDragOutErrorCode `json:"errorCode,omitempty"`
	Error     string                 `json:"error,omitempty"`
}

type OpenWithAffinity struct {
	ContentTypeIdentifier       string `json:"contentTypeIdentifier"`
	ApplicationBundleIdentifier string `json:"applicationBundleIdentifier"`
}

type OpenWithContentTypeInfo struct {
	Identifier                 string   `json:"identifier"`
	Description                string   `json:"description,omitempty"`
	PreferredFilenameExtension string   `json:"preferredFilenameExtension,omitempty"`
	PreferredMIMEType          string   `json:"preferredMimeType,omitempty"`
	FilenameExtensions         []string `json:"filenameExtensions"`
	MIMETypes                  []string `json:"mimeTypes"`
	ReferenceURL               string   `json:"referenceUrl,omitempty"`
	Dynamic                    bool     `json:"dynamic"`
	Declared                   bool     `json:"declared"`
	Public                     bool     `json:"public"`
}

type OpenWithApplication struct {
	ApplicationID string `json:"applicationId"`
	Name          string `json:"name"`
	IconDataURL   string `json:"iconDataUrl,omitempty"`
	Default       bool   `json:"default"`
}

type OpenWithAffinityDetail struct {
	ContentType     OpenWithContentTypeInfo `json:"contentType"`
	Application     OpenWithApplication     `json:"application"`
	ApplicationID   string                  `json:"applicationId"`
	ApplicationName string                  `json:"applicationName,omitempty"`
	Installed       bool                    `json:"installed"`
	Warning         string                  `json:"warning,omitempty"`
}

type OpenWithAffinitiesResult struct {
	Affinities []OpenWithAffinityDetail `json:"affinities"`
	Warning    string                   `json:"warning,omitempty"`
	Error      string                   `json:"error,omitempty"`
}

type OpenWithContentTypeResult struct {
	ContentType  OpenWithContentTypeInfo `json:"contentType"`
	Applications []OpenWithApplication   `json:"applications"`
	Warning      string                  `json:"warning,omitempty"`
	Error        string                  `json:"error,omitempty"`
}

type OpenWithAffinityMutationResult struct {
	Affinities []OpenWithAffinityDetail `json:"affinities"`
	Saved      bool                     `json:"saved,omitempty"`
	Deleted    bool                     `json:"deleted,omitempty"`
	Warning    string                   `json:"warning,omitempty"`
	Error      string                   `json:"error,omitempty"`
}

type OpenWithApplicationsResult struct {
	Path         string                `json:"path"`
	ContentType  string                `json:"contentType,omitempty"`
	Applications []OpenWithApplication `json:"applications"`
	Warning      string                `json:"warning,omitempty"`
	Error        string                `json:"error,omitempty"`
}

type OpenWithActionResult struct {
	Path          string `json:"path"`
	ApplicationID string `json:"applicationId,omitempty"`
	Launcher      string `json:"launcher,omitempty"`
	Launched      bool   `json:"launched"`
	Canceled      bool   `json:"canceled"`
	AffinitySaved bool   `json:"affinitySaved"`
	Warning       string `json:"warning,omitempty"`
	Error         string `json:"error,omitempty"`
}

type EjectVolumeResult struct {
	MountPath string `json:"mountPath"`
	Error     string `json:"error,omitempty"`
}

type NetworkOpenResult struct {
	Path       string   `json:"path"`
	MountPath  string   `json:"mountPath,omitempty"`
	MountPaths []string `json:"mountPaths"`
	Canceled   bool     `json:"canceled"`
	Error      string   `json:"error,omitempty"`
}

type SFTPAuthMethod string

const (
	SFTPAuthPassword   SFTPAuthMethod = "password"
	SFTPAuthPrivateKey SFTPAuthMethod = "private_key"
	SFTPAuthAgent      SFTPAuthMethod = "agent"
)

type SFTPProfile struct {
	ID                    string         `json:"id"`
	Name                  string         `json:"name"`
	Host                  string         `json:"host"`
	Port                  int            `json:"port"`
	Username              string         `json:"username"`
	AuthMethod            SFTPAuthMethod `json:"authMethod"`
	KeyPath               string         `json:"keyPath,omitempty"`
	DefaultRemotePath     string         `json:"defaultRemotePath,omitempty"`
	Notes                 string         `json:"notes,omitempty"`
	HasSavedPassword      bool           `json:"hasSavedPassword"`
	HasSavedKeyPassphrase bool           `json:"hasSavedKeyPassphrase"`
	// OverwriteWithoutAtomicRename is "refuse" (default) or "replaceViaBackup".
	OverwriteWithoutAtomicRename string `json:"overwriteWithoutAtomicRename,omitempty"`
}

type SFTPProfilesResult struct {
	Profiles []SFTPProfile `json:"profiles"`
	Error    string        `json:"error,omitempty"`
}

type SFTPProfileResult struct {
	Profile SFTPProfile `json:"profile"`
	Error   string      `json:"error,omitempty"`
}

type SFTPProfileSaveRequest struct {
	Profile             SFTPProfile `json:"profile"`
	Password            string      `json:"password,omitempty"`
	KeyPassphrase       string      `json:"keyPassphrase,omitempty"`
	ClearPassword       bool        `json:"clearPassword"`
	ClearKeyPassphrase  bool        `json:"clearKeyPassphrase"`
	RetainExistingOrder bool        `json:"retainExistingOrder"`
}

type SFTPHostKeyPin struct {
	Host                string                   `json:"host"`
	Port                int                      `json:"port"`
	Algorithm           string                   `json:"algorithm"`
	FingerprintSHA256   string                   `json:"fingerprintSha256"`
	AuthorizedKey       string                   `json:"authorizedKey"`
	FirstSeenUnixMillis int64                    `json:"firstSeenUnixMillis"`
	LastSeenUnixMillis  int64                    `json:"lastSeenUnixMillis"`
	ReplacementHistory  []SFTPHostKeyReplacement `json:"replacementHistory,omitempty"`
	ReplacedUnixMillis  int64                    `json:"replacedUnixMillis,omitempty"`
	PreviousFingerprint string                   `json:"previousFingerprint,omitempty"`
}

type SFTPHostKeyReplacement struct {
	Algorithm           string `json:"algorithm,omitempty"`
	FingerprintSHA256   string `json:"fingerprintSha256"`
	FirstSeenUnixMillis int64  `json:"firstSeenUnixMillis,omitempty"`
	LastSeenUnixMillis  int64  `json:"lastSeenUnixMillis,omitempty"`
	ReplacedUnixMillis  int64  `json:"replacedUnixMillis"`
}

type SFTPKnownHost struct {
	Host                string                   `json:"host"`
	Port                int                      `json:"port"`
	Algorithm           string                   `json:"algorithm"`
	FingerprintSHA256   string                   `json:"fingerprintSha256"`
	FirstSeenUnixMillis int64                    `json:"firstSeenUnixMillis"`
	LastSeenUnixMillis  int64                    `json:"lastSeenUnixMillis"`
	ReplacementHistory  []SFTPHostKeyReplacement `json:"replacementHistory"`
}

type SFTPKnownHostsResult struct {
	Hosts []SFTPKnownHost `json:"hosts"`
	Error string          `json:"error,omitempty"`
}

type SFTPForgetKnownHostResult struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Forgotten bool   `json:"forgotten"`
	Error     string `json:"error,omitempty"`
}

type SFTPHostKeyChallenge struct {
	ChallengeID         string `json:"challengeId"`
	Host                string `json:"host"`
	Port                int    `json:"port"`
	Algorithm           string `json:"algorithm"`
	FingerprintSHA256   string `json:"fingerprintSha256"`
	AuthorizedKey       string `json:"authorizedKey,omitempty"`
	Changed             bool   `json:"changed"`
	ExpectedFingerprint string `json:"expectedFingerprint,omitempty"`
	Message             string `json:"message"`
}

type SFTPTrustDecision string

const (
	SFTPTrustCancel      SFTPTrustDecision = "cancel"
	SFTPTrustOnce        SFTPTrustDecision = "once"
	SFTPTrustPermanently SFTPTrustDecision = "permanent"
	SFTPTrustReplace     SFTPTrustDecision = "replace"
)

type SFTPConnectRequest struct {
	ProfileID        string            `json:"profileId"`
	Password         string            `json:"password,omitempty"`
	KeyPassphrase    string            `json:"keyPassphrase,omitempty"`
	ChallengeID      string            `json:"challengeId,omitempty"`
	TrustDecision    SFTPTrustDecision `json:"trustDecision,omitempty"`
	OpenInPanelIndex int               `json:"openInPanelIndex,omitempty"`
}

type SFTPSession struct {
	SessionID    string `json:"sessionId"`
	ProfileID    string `json:"profileId"`
	Name         string `json:"name"`
	Host         string `json:"host"`
	Username     string `json:"username"`
	RootPath     string `json:"rootPath"`
	DisplayPath  string `json:"displayPath"`
	OpenedUnixMS int64  `json:"openedUnixMillis"`
}

type SFTPConnectResult struct {
	Session   SFTPSession           `json:"session"`
	Path      string                `json:"path,omitempty"`
	Challenge *SFTPHostKeyChallenge `json:"challenge,omitempty"`
	Error     string                `json:"error,omitempty"`
	Failure   *OperationIssue       `json:"failure,omitempty"`
}

type SFTPReconnectOperationRequest struct {
	OperationKind  string            `json:"operationKind"`
	OperationID    string            `json:"operationId"`
	PromptID       string            `json:"promptId"`
	Password       string            `json:"password,omitempty"`
	KeyPassphrase  string            `json:"keyPassphrase,omitempty"`
	ChallengeID    string            `json:"challengeId,omitempty"`
	TrustDecision  SFTPTrustDecision `json:"trustDecision,omitempty"`
	SavePassword   bool              `json:"savePassword"`
	SavePassphrase bool              `json:"saveKeyPassphrase"`
}

// SFTPReconnectSessionRequest re-dials an open SFTP session in place, keeping
// its session ID so panel paths inside it stay valid.
type SFTPReconnectSessionRequest struct {
	SessionID      string            `json:"sessionId"`
	Password       string            `json:"password,omitempty"`
	KeyPassphrase  string            `json:"keyPassphrase,omitempty"`
	ChallengeID    string            `json:"challengeId,omitempty"`
	TrustDecision  SFTPTrustDecision `json:"trustDecision,omitempty"`
	SavePassword   bool              `json:"savePassword"`
	SavePassphrase bool              `json:"saveKeyPassphrase"`
}

type SFTPReconnectOperationResult struct {
	Challenge          *SFTPHostKeyChallenge `json:"challenge,omitempty"`
	Error              string                `json:"error,omitempty"`
	Failure            *OperationIssue       `json:"failure,omitempty"`
	FileSearchSnapshot *FileSearchSnapshot   `json:"fileSearchSnapshot,omitempty"`
}

type SFTPSessionsResult struct {
	Sessions []SFTPSession   `json:"sessions"`
	Error    string          `json:"error,omitempty"`
	Failure  *OperationIssue `json:"failure,omitempty"`
}

type SFTPDisconnectResult struct {
	SessionID string          `json:"sessionId"`
	Error     string          `json:"error,omitempty"`
	Warning   string          `json:"warning,omitempty"`
	Failure   *OperationIssue `json:"failure,omitempty"`
}

type CreateDirectoryResult struct {
	OperationID   string `json:"operationId"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	AlreadyExists bool   `json:"alreadyExists"`
	Error         string `json:"error,omitempty"`
}

type RenameResult struct {
	OperationID   string `json:"operationId"`
	OldPath       string `json:"oldPath"`
	Path          string `json:"path"`
	Name          string `json:"name"`
	AlreadyExists bool   `json:"alreadyExists"`
	Unchanged     bool   `json:"unchanged"`
	Error         string `json:"error,omitempty"`
}

type PathFavoritesResult struct {
	Paths []string `json:"paths"`
	Error string   `json:"error,omitempty"`
}

type PanelSortState struct {
	Column    SortColumn    `json:"column"`
	Direction SortDirection `json:"direction"`
}

type PanelSortPreferences struct {
	Left  PanelSortState `json:"left"`
	Right PanelSortState `json:"right"`
}

type PanelSortPreferencesResult struct {
	Preferences PanelSortPreferences `json:"preferences"`
	Error       string               `json:"error,omitempty"`
}

type FileTableColumnPreferences struct {
	Columns []string               `json:"columns"`
	Layout  *FileTableColumnLayout `json:"layout,omitempty"`
}

type FileTableColumnLayout struct {
	ColumnIDs []string  `json:"columnIds"`
	Weights   []float64 `json:"weights"`
}

type FileTableColumnPreferencesResult struct {
	Preferences FileTableColumnPreferences `json:"preferences"`
	Error       string                     `json:"error,omitempty"`
}

type PanelViewModePreferences struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type PanelPathHistoryPreferences struct {
	Left  []string `json:"left"`
	Right []string `json:"right"`
}

type MainWindowPreferences struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized"`
}

type UIStatePreferences struct {
	PanelViewMode    PanelViewModePreferences    `json:"panelViewMode"`
	PanelPathHistory PanelPathHistoryPreferences `json:"panelPathHistory"`
	ActivePanel      string                      `json:"activePanel"`
	MainWindow       MainWindowPreferences       `json:"mainWindow"`
	HideMacOSClutter bool                        `json:"hideMacOSClutter,omitempty"`
}

type UIStatePreferencesResult struct {
	Preferences UIStatePreferences `json:"preferences"`
	Error       string             `json:"error,omitempty"`
}

type LastPanelPaths struct {
	LeftPath  string `json:"leftPath"`
	RightPath string `json:"rightPath"`
}

type LastPanelPathsResult struct {
	Paths LastPanelPaths `json:"paths"`
	Error string         `json:"error,omitempty"`
}

type CopySource struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}

type ArchiveCompressionLevelCapability struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type ArchiveFormatCapability struct {
	ID                      string                              `json:"id"`
	Extension               string                              `json:"extension"`
	Aliases                 []string                            `json:"aliases"`
	Suffixes                []string                            `json:"suffixes"`
	Container               bool                                `json:"container"`
	Stream                  bool                                `json:"stream"`
	SupportsSymlinks        bool                                `json:"supportsSymlinks"`
	DefaultCompressionLevel string                              `json:"defaultCompressionLevel"`
	CompressionLevels       []ArchiveCompressionLevelCapability `json:"compressionLevels"`
}

type FileOperationStatus string

const (
	FileOperationStatusSetup     FileOperationStatus = "setup"
	FileOperationStatusPreparing FileOperationStatus = "preparing"
	FileOperationStatusRunning   FileOperationStatus = "running"
	FileOperationStatusPaused    FileOperationStatus = "paused"
	FileOperationStatusCanceling FileOperationStatus = "canceling"
	FileOperationStatusCanceled  FileOperationStatus = "canceled"
	FileOperationStatusCompleted FileOperationStatus = "completed"
	FileOperationStatusFailed    FileOperationStatus = "failed"
)

type ArchiveWorkerSnapshot struct {
	WorkerID            int     `json:"workerId"`
	Status              string  `json:"status"`
	FromPath            string  `json:"fromPath"`
	ToPath              string  `json:"toPath"`
	FileSizeBytes       int64   `json:"fileSizeBytes"`
	ProcessedBytes      int64   `json:"processedBytes"`
	Percent             float64 `json:"percent"`
	SpeedBytesPerSecond float64 `json:"speedBytesPerSecond"`
	RemainingSeconds    float64 `json:"remainingSeconds"`
}

type OperationFailureCategory string

const (
	OperationFailureCategoryValidation   OperationFailureCategory = "validation"
	OperationFailureCategoryPolicy       OperationFailureCategory = "policy"
	OperationFailureCategoryFilesystem   OperationFailureCategory = "filesystem"
	OperationFailureCategoryNetworkMount OperationFailureCategory = "network_mount"
	OperationFailureCategorySFTP         OperationFailureCategory = "sftp"
	OperationFailureCategoryCleanup      OperationFailureCategory = "cleanup"
)

type OperationFailureCode string

const (
	OperationFailureCodeValidationFailed     OperationFailureCode = "validation_failed"
	OperationFailureCodePolicyDenied         OperationFailureCode = "policy_denied"
	OperationFailureCodeNotFound             OperationFailureCode = "not_found"
	OperationFailureCodePermissionDenied     OperationFailureCode = "permission_denied"
	OperationFailureCodeReadOnly             OperationFailureCode = "read_only"
	OperationFailureCodeAlreadyExists        OperationFailureCode = "already_exists"
	OperationFailureCodeNoSpace              OperationFailureCode = "no_space"
	OperationFailureCodeIOError              OperationFailureCode = "io_error"
	OperationFailureCodeDeviceUnavailable    OperationFailureCode = "device_unavailable"
	OperationFailureCodeNetworkUnavailable   OperationFailureCode = "network_unavailable"
	OperationFailureCodeSFTPSessionClosed    OperationFailureCode = "sftp_session_closed"
	OperationFailureCodeSFTPConnectionLost   OperationFailureCode = "sftp_connection_lost"
	OperationFailureCodeSFTPAuthFailed       OperationFailureCode = "sftp_auth_failed"
	OperationFailureCodeSFTPHostUnreachable  OperationFailureCode = "sftp_host_unreachable"
	OperationFailureCodeSFTPTimeout          OperationFailureCode = "sftp_timeout"
	OperationFailureCodeSFTPHostKeyUnknown   OperationFailureCode = "sftp_host_key_unknown"
	OperationFailureCodeSFTPHostKeyChanged   OperationFailureCode = "sftp_host_key_changed"
	OperationFailureCodeSFTPPermissionDenied OperationFailureCode = "sftp_permission_denied"
	OperationFailureCodeSFTPNotFound         OperationFailureCode = "sftp_not_found"
	OperationFailureCodeSFTPQuota            OperationFailureCode = "sftp_quota"
	OperationFailureCodeCleanupFailed        OperationFailureCode = "cleanup_failed"
	OperationFailureCodeUnknown              OperationFailureCode = "unknown"
)

type OperationFailureSeverity string

const (
	OperationFailureSeverityError   OperationFailureSeverity = "error"
	OperationFailureSeverityWarning OperationFailureSeverity = "warning"
)

type OperationFailureStage string

const (
	OperationFailureStagePrepare     OperationFailureStage = "prepare"
	OperationFailureStageReadSource  OperationFailureStage = "read_source"
	OperationFailureStageWriteTarget OperationFailureStage = "write_target"
	OperationFailureStageCleanup     OperationFailureStage = "cleanup"
	OperationFailureStageConnect     OperationFailureStage = "connect"
	OperationFailureStageListRemote  OperationFailureStage = "list_remote"
	OperationFailureStageRename      OperationFailureStage = "rename"
	OperationFailureStageDelete      OperationFailureStage = "delete"
	OperationFailureStageVerify      OperationFailureStage = "verify"
)

type OperationPromptActionID string

const (
	OperationPromptActionRetry          OperationPromptActionID = "retry"
	OperationPromptActionReconnectRetry OperationPromptActionID = "reconnect_retry"
	OperationPromptActionSkip           OperationPromptActionID = "skip"
	OperationPromptActionCancel         OperationPromptActionID = "cancel"
)

type OperationPromptAction struct {
	ID          OperationPromptActionID `json:"id"`
	Label       string                  `json:"label"`
	Description string                  `json:"description"`
	Danger      bool                    `json:"danger,omitempty"`
}

type OperationReconnectContext struct {
	Kind        string `json:"kind"`
	SessionID   string `json:"sessionId"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	Username    string `json:"username,omitempty"`
	AuthMethod  string `json:"authMethod,omitempty"`
	KeyPath     string `json:"keyPath,omitempty"`
}

type OperationIssue struct {
	Path            string                   `json:"path"`
	Target          string                   `json:"target,omitempty"`
	Message         string                   `json:"message"`
	Code            OperationFailureCode     `json:"code,omitempty"`
	Category        OperationFailureCategory `json:"category,omitempty"`
	Stage           OperationFailureStage    `json:"stage,omitempty"`
	Severity        OperationFailureSeverity `json:"severity,omitempty"`
	TechnicalDetail string                   `json:"technicalDetail,omitempty"`
	Recoverable     bool                     `json:"recoverable"`
	MountPath       string                   `json:"mountPath,omitempty"`
}

type OperationAuditEntry struct {
	OperationID        string                `json:"operationId"`
	Kind               string                `json:"kind"`
	Status             FileOperationStatus   `json:"status"`
	StartedUnixMillis  int64                 `json:"startedUnixMillis"`
	FinishedUnixMillis int64                 `json:"finishedUnixMillis"`
	Sources            []CopySource          `json:"sources"`
	SourceCount        int                   `json:"sourceCount"`
	SourcesTruncated   bool                  `json:"sourcesTruncated"`
	TargetPath         string                `json:"targetPath"`
	TargetIsDirectory  bool                  `json:"targetIsDirectory"`
	PlannedFiles       int64                 `json:"plannedFiles"`
	CopiedFiles        int64                 `json:"copiedFiles"`
	MovedFiles         int64                 `json:"movedFiles"`
	FailedFiles        int64                 `json:"failedFiles"`
	Canceled           bool                  `json:"canceled"`
	Totals             FileOperationTotals   `json:"totals"`
	Progress           FileOperationProgress `json:"progress"`
	Message            string                `json:"message,omitempty"`
	Issues             []OperationIssue      `json:"issues"`
	OmittedIssues      int64                 `json:"omittedIssues"`
	DeleteMode         DeleteMode            `json:"deleteMode,omitempty"`
	ArchiveFormat      string                `json:"archiveFormat,omitempty"`
}
