package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type VolumeProvider interface {
	ListVolumes() ([]Volume, error)
}

type Browser struct {
	volumeProvider                VolumeProvider
	mountService                  mountService
	defaultPath                   string
	fileOpsPolicy                 *FilesystemPolicy
	fileDescriptionRunner         fileDescriptionRunner
	viewerToolRunner              viewerToolRunner
	toolInputCopyBeforeChunk      func(context.Context) error
	editorOpenRunner              editorOpenRunner
	fileOpenRunner                fileOpenRunner
	openWithProvider              openWithProvider
	openWithAffinityStore         OpenWithAffinityStore
	openWithChooserMutex          sync.Mutex
	renameNoReplace               func(string, string) error
	beforeRenameHook              func()
	mkdirOverride                 func(string, os.FileMode) error
	volumeEjectRunner             volumeEjectRunner
	fileIconProvider              fileIconProvider
	fileIconLRU                   *fileIconLRU
	iconCacheMutex                sync.Mutex
	fileThumbnailProvider         fileThumbnailProvider
	fileThumbnailCache            *fileThumbnailCache
	thumbnailRequestMutex         sync.Mutex
	thumbnailContext              context.Context
	thumbnailCancel               context.CancelFunc
	thumbnailWG                   sync.WaitGroup
	thumbnailShutdown             bool
	imageViewerMutex              sync.Mutex
	imageViewerCurrent            *imageViewerSession
	imageViewerStandby            []*imageViewerSession // nearest prefetch first
	imageViewerClosing            bool
	imageViewerWG                 sync.WaitGroup
	imageViewerLanes              imageViewerLanes
	imageViewerCommand            imageViewerCommand
	imageViewerSpare              *imageViewerDecoder // started while the viewer is open
	imageViewerWarming            bool
	directoryAccessProber         directoryAccessProber
	directoryOpenMutex            sync.Mutex
	directoryOpenWG               sync.WaitGroup
	directoryOpenOperations       map[string]*directoryOpenOperation
	directoryOpenShutdown         bool
	directoryOpenEntryThreshold   int
	directoryOpenWalkOptions      ordinaryDirectoryWalkOptions
	directoryOpenConfigure        func(*virtualResultSession)
	viewerSessions                map[string]viewerSession
	viewerSessionMutex            sync.Mutex
	viewerReadWG                  sync.WaitGroup
	viewerClosing                 bool
	nextViewerSessionID           int64
	archiveBrowseSessions         map[string]*archiveBrowseSession
	archiveBrowseSessionPins      map[string]int
	archiveBrowseClosePending     map[string]struct{}
	archiveBrowseMutex            sync.Mutex
	nextArchiveBrowseSessionID    int64
	archiveBrowseTempStore        *archiveBrowseTempStore
	archiveBrowseWarningBytes     int64
	archiveBrowseViewerMaxBytes   int64
	archiveTarWorkLimit           int64
	archiveEntryPromptThreshold   int64
	archiveBrowseMinimumFreeBytes int64
	archiveBrowseSpaceProbe       func(string) (int64, error)
	archiveBrowseStorageMutex     sync.Mutex
	archiveBrowseStorageReserved  int64
	archiveBrowseBeforePublish    func()
	archiveBrowseIndexFactory     archiveBrowseIndexFactory
	archiveBrowseMemory           *adaptiveResultMemoryCoordinator
	archiveBrowseAdaptiveHooks    archiveBrowseIndexHooks
	archiveBrowseIndexBytes       int64
	archiveBrowseIndexQuota       int64
	archiveBrowseIndexPoolQuota   int64
	archiveBrowseFailedCandidates []archiveBrowseFailedCandidate
	archiveBrowseCleanupErr       error
	archiveBrowseViewsClosing     bool
	archiveBrowseViews            map[string]archiveBrowseViewOwner
	archiveBrowseSelections       map[string]*archiveBrowseSelection
	archiveBrowseFrozen           map[string]*archiveBrowseFrozen
	nextArchiveBrowseViewID       int64
	archiveBrowseIndexOperations  map[string]*archiveBrowseIndexOperation
	archiveBrowseIndexMutex       sync.Mutex
	archiveBrowseIndexWG          sync.WaitGroup
	archiveBrowseIndexShutdown    bool
	nextArchiveBrowseIndexID      int64
	archiveOpenManager            *archiveOpenManager
	archiveOpenQuarantine         archiveOpenQuarantineProvider
	archiveOpenMaxEntryBytes      int64
	archiveOpenOperationMutex     sync.Mutex
	archiveOpenOperations         map[string]*archiveOpenOperation
	archiveOpenActiveByPath       map[string]string
	archiveOpenOperationShutdown  bool
	nextArchiveOpenOperationID    int64
	archiveOpenProgressHook       func(ArchiveOpenSnapshot)
	archiveOpenBeforeLaunchHook   func(ArchiveOpenSnapshot)
	multiRenameSessions           map[string]*multiRenameSession
	fileOperations                map[string]*fileOperationSession
	fileQueues                    *fileOperationQueues
	localCopyHooks                localCopyHooks
	archiveExtractionHooks        archiveExtractionHooks
	archiveCreationHooks          archiveCreationHooks
	localMoveHooks                localMoveHooks
	localDeleteHooks              localDeleteHooks
	trashPath                     TrashPathFunc
	operationMutex                sync.Mutex
	operationWG                   sync.WaitGroup
	operationShutdown             bool
	nextOperationID               int64
	dockUpdates                   chan struct{}
	dockResults                   []FileOperationDockInfo
	directorySizeSessions         map[string]*directorySizeSession
	directorySizeMutex            sync.Mutex
	directorySizeWG               sync.WaitGroup
	directorySizeShutdown         bool
	nextDirectorySizeID           int64
	directorySizeEmitter          func(DirectorySizeCountSnapshot)
	flatViewOperations            map[string]*flatViewOperation
	flatViewMutex                 sync.Mutex
	flatViewWG                    sync.WaitGroup
	flatViewShutdown              bool
	nextFlatViewID                int64
	flatViewLimits                flatViewLimits
	flatViewWalkOverride          flatViewWalkOverride
	fileSearchSessions            map[string]*fileSearchSession
	fileSearchMutex               sync.Mutex
	fileSearchWG                  sync.WaitGroup
	fileSearchShutdown            bool
	nextFileSearchID              int64
	fileSearchLimits              fileSearchLimits
	newSessionLimits              *newSessionResourceLimits
	fileSearchWalkOverride        fileSearchWalkOverride
	fileSearchBeforeReadDir       func(string)
	fileSearchAfterReadDir        func(string)
	operationAudit                *operationAuditLog
	toolTaskMutex                 sync.Mutex
	toolTaskWG                    sync.WaitGroup
	toolTaskContext               context.Context
	toolTaskCancel                func()
	toolTaskClosing               bool
	toolTempRoot                  string
	volumeMonitor                 VolumeMonitor
	volumeMonitorDebounce         time.Duration
	volumeMonitorMutex            sync.Mutex
	volumeMonitorCancel           func()
	volumeMonitorRunning          bool
	networkLocationProvider       NetworkLocationProvider
	networkOpenMutex              sync.Mutex
	networkOpenWG                 sync.WaitGroup
	networkOpenSessions           map[*networkOpenSession]struct{}
	networkOpenShutdown           bool
	remoteSessions                map[string]*remoteSession
	remoteSessionMutex            sync.Mutex
	nextRemoteSessionID           int64
	remoteDialer                  RemoteDialer
	sftpHostKeyStore              SFTPHostKeyStore
	remoteTraversalLimits         remoteTraversalLimits
	sftpPendingChallenges         map[string]sftpPendingHostKey
	sftpPendingMutex              sync.Mutex
	nextSFTPChallengeID           int64
	virtualResults                *virtualResultManager
}

type BrowserOptions struct {
	VolumeProvider        VolumeProvider
	DefaultPath           string
	FileOpsPolicy         *FilesystemPolicy
	VolumeMonitor         VolumeMonitor
	VolumeDebounce        time.Duration
	VolumeEject           volumeEjectRunner
	NetworkProvider       NetworkLocationProvider
	RenameNoReplace       func(string, string) error
	RemoteDialer          RemoteDialer
	SFTPHostKeyStore      SFTPHostKeyStore
	OpenWithAffinityStore OpenWithAffinityStore
	TrashPath             TrashPathFunc
	StartupLimits         BrowserStartupLimits

	flatViewLimits              flatViewLimits
	flatViewWalkOverride        flatViewWalkOverride
	fileSearchLimits            fileSearchLimits
	fileSearchWalkOverride      fileSearchWalkOverride
	fileSearchBeforeReadDir     func(string)
	fileSearchAfterReadDir      func(string)
	directoryOpenEntryThreshold int
	directoryOpenWalkOptions    ordinaryDirectoryWalkOptions
	directoryOpenConfigure      func(*virtualResultSession)
	remoteTraversalLimits       remoteTraversalLimits

	// mountService is intentionally package-private. Filesystem operations use it
	// for best-effort mount provenance; production callers cannot replace mount
	// discovery with an implementation that bypasses filesystem policy.
	mountService  mountService
	mkdirOverride func(string, os.FileMode) error

	virtualResults                *virtualResultManager
	thumbnailCacheRoot            string
	thumbnailCacheMaxBytes        int64
	archiveBrowseTempBaseRoot     string
	archiveBrowseWarningThreshold int64
	archiveTarWorkLimit           int64
	archiveEntryPromptThreshold   int64
	archiveBrowseMinimumFreeBytes int64
	archiveBrowseSpaceProbe       func(string) (int64, error)
	archiveBrowseTempFS           archiveBrowseTempFS
	archiveBrowseBeforePublish    func()
	archiveBrowseIndexFactory     archiveBrowseIndexFactory
	archiveBrowseMemory           *adaptiveResultMemoryCoordinator
	archiveBrowseAdaptiveHooks    archiveBrowseIndexHooks
	archiveOpenTempBaseRoot       string
	archiveOpenQuarantine         archiveOpenQuarantineProvider
	archiveOpenMaxEntryBytes      int64
	archiveOpenProgressHook       func(ArchiveOpenSnapshot)
	archiveOpenBeforeLaunchHook   func(ArchiveOpenSnapshot)
}

func NewBrowser(volumeProvider VolumeProvider) *Browser {
	return NewBrowserWithDefaultPath(volumeProvider, "")
}

func NewBrowserWithDefaultPath(volumeProvider VolumeProvider, defaultPath string) *Browser {
	return NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: volumeProvider,
		DefaultPath:    defaultPath,
		FileOpsPolicy:  NewNormalFilesystemPolicy(),
	})
}

func NewBrowserWithOptions(options BrowserOptions) *Browser {
	startup := options.StartupLimits
	if err := ValidateResourceLimitPreferences(startup.Resources); err != nil {
		startup.Resources = DefaultResourceLimitPreferences()
	}
	if err := ValidateArchiveTemporaryStoragePreferences(startup.ArchiveTemporary); err != nil {
		startup.ArchiveTemporary = DefaultArchiveTemporaryStoragePreferences()
	}
	volumeProvider := options.VolumeProvider
	if volumeProvider == nil {
		volumeProvider = LocalVolumeProvider{VolumesPath: "/Volumes"}
	}
	fileOpsPolicy := options.FileOpsPolicy
	if fileOpsPolicy == nil {
		fileOpsPolicy = NewNormalFilesystemPolicy()
	}
	volumeMonitor := options.VolumeMonitor
	if volumeMonitor == nil {
		volumeMonitor = newVolumeMonitor()
	}
	volumeDebounce := options.VolumeDebounce
	if volumeDebounce == 0 {
		volumeDebounce = defaultVolumeMonitorDebounce
	}
	networkProvider := options.NetworkProvider
	if networkProvider == nil {
		networkProvider = newNetworkLocationProvider(volumeProvider)
	}
	mountService := options.mountService
	if mountService == nil {
		mountService = newMountService()
	}
	renameNoReplace := options.RenameNoReplace
	if renameNoReplace == nil {
		renameNoReplace = atomicRenameNoReplace
	}
	virtualResults := options.virtualResults
	if virtualResults == nil {
		memory := newAdaptiveResultMemoryCoordinatorWithLimits(startup.Resources.ResultMemoryThresholdBytes, startup.Resources.SharedResultMemoryBudgetBytes)
		virtualResults = newVirtualResultManagerWithLimits(startup.PrivateTemporaryRoot, startup.Resources.GenericResultPoolBytes, startup.Resources.GenericResultSessionQuotaBytes, memory)
	}
	archiveWarningBytes := options.archiveBrowseWarningThreshold
	if archiveWarningBytes <= 0 {
		archiveWarningBytes = startup.ArchiveTemporary.NestedArchiveWarningBytes
	}
	archiveMinimumFreeBytes := options.archiveBrowseMinimumFreeBytes
	if archiveMinimumFreeBytes <= 0 {
		archiveMinimumFreeBytes = startup.ArchiveTemporary.MinimumFreeReserveBytes
	}
	archiveSpaceProbe := options.archiveBrowseSpaceProbe
	if archiveSpaceProbe == nil {
		archiveSpaceProbe = defaultArchiveBrowseAvailableSpace
	}
	directoryOpenEntryThreshold := options.directoryOpenEntryThreshold
	if directoryOpenEntryThreshold <= 0 {
		directoryOpenEntryThreshold = startup.Resources.DirectoryVirtualizationThreshold
	}
	archiveBrowseMemory := options.archiveBrowseMemory
	if archiveBrowseMemory == nil {
		archiveBrowseMemory = virtualResults.memory
	}
	archiveOpenQuarantine := options.archiveOpenQuarantine
	if archiveOpenQuarantine == nil {
		archiveOpenQuarantine = propagateArchiveOpenQuarantine
	}
	archiveOpenMaxEntryBytes := options.archiveOpenMaxEntryBytes
	if archiveOpenMaxEntryBytes <= 0 {
		archiveOpenMaxEntryBytes = startup.ArchiveTemporary.NativeOpenMaxEntryBytes
	}
	resolvedSearchLimits := firstFileSearchLimits(options.fileSearchLimits, startup.Resources)
	resolvedFlatViewLimits := firstFlatViewLimits(options.flatViewLimits, startup.Resources)
	resolvedArchiveLimits := startup.ArchiveTemporary
	resolvedArchiveLimits.NestedArchiveWarningBytes = archiveWarningBytes
	resolvedArchiveLimits.MinimumFreeReserveBytes = archiveMinimumFreeBytes
	resolvedArchiveLimits.NativeOpenMaxEntryBytes = archiveOpenMaxEntryBytes
	resolvedSessionResources := startup.Resources
	resolvedSessionResources.SearchEstimatedBudgetBytes = resolvedSearchLimits.MaxEstimatedBytes
	resolvedSessionResources.SearchRetainedWarnings = resolvedSearchLimits.MaxWarnings
	resolvedSessionResources.FlatViewEstimatedBudgetBytes = resolvedFlatViewLimits.MaxEstimatedBytes
	resolvedSessionResources.FlatViewRetainedWarnings = resolvedFlatViewLimits.MaxWarnings
	newSessionLimits := newNewSessionResourceLimits(resolvedSessionResources, resolvedArchiveLimits)
	newSessionLimits.search = resolvedSearchLimits
	newSessionLimits.flat = resolvedFlatViewLimits
	trashPath := options.TrashPath
	if trashPath == nil {
		trashPath = nativeTrashPath
	}

	return &Browser{
		volumeProvider:                volumeProvider,
		mountService:                  mountService,
		mkdirOverride:                 options.mkdirOverride,
		defaultPath:                   options.DefaultPath,
		fileOpsPolicy:                 fileOpsPolicy,
		fileIconProvider:              newFileIconProvider(),
		fileThumbnailProvider:         newFileThumbnailProvider(),
		openWithProvider:              newOpenWithProvider(),
		openWithAffinityStore:         options.OpenWithAffinityStore,
		renameNoReplace:               renameNoReplace,
		volumeEjectRunner:             options.VolumeEject,
		fileIconLRU:                   newFileIconLRUWithLimits(startup.Resources.NativeIconCacheEntries, startup.Resources.NativeIconCacheBytes),
		fileThumbnailCache:            newFileThumbnailCache(options.thumbnailCacheRoot, firstPositiveInt64(options.thumbnailCacheMaxBytes, startup.Resources.ThumbnailCacheBytes)),
		directoryAccessProber:         newDirectoryAccessProber(),
		directoryOpenOperations:       make(map[string]*directoryOpenOperation),
		directoryOpenEntryThreshold:   directoryOpenEntryThreshold,
		directoryOpenWalkOptions:      options.directoryOpenWalkOptions,
		directoryOpenConfigure:        options.directoryOpenConfigure,
		viewerSessions:                make(map[string]viewerSession),
		archiveBrowseSessions:         make(map[string]*archiveBrowseSession),
		archiveBrowseSessionPins:      make(map[string]int),
		archiveBrowseClosePending:     make(map[string]struct{}),
		archiveBrowseTempStore:        newArchiveBrowseTempStore(firstNonEmpty(options.archiveBrowseTempBaseRoot, startup.PrivateTemporaryRoot), options.archiveBrowseTempFS),
		archiveBrowseWarningBytes:     archiveWarningBytes,
		archiveBrowseViewerMaxBytes:   startup.ArchiveTemporary.ViewerMaxEntryBytes,
		archiveTarWorkLimit:           options.archiveTarWorkLimit,
		archiveEntryPromptThreshold:   options.archiveEntryPromptThreshold,
		archiveBrowseMinimumFreeBytes: archiveMinimumFreeBytes,
		archiveBrowseSpaceProbe:       archiveSpaceProbe,
		archiveBrowseBeforePublish:    options.archiveBrowseBeforePublish,
		archiveBrowseIndexFactory:     options.archiveBrowseIndexFactory,
		archiveBrowseMemory:           archiveBrowseMemory,
		archiveBrowseAdaptiveHooks:    options.archiveBrowseAdaptiveHooks,
		archiveBrowseIndexQuota:       startup.Resources.ArchiveIndexQuotaBytes,
		archiveBrowseIndexPoolQuota:   startup.Resources.ArchiveIndexPoolBytes,
		archiveOpenManager:            newArchiveOpenManagerWithRetention(firstNonEmpty(options.archiveOpenTempBaseRoot, startup.PrivateTemporaryRoot), startup.ArchiveTemporary.StaleOpenRetentionHours),
		archiveOpenQuarantine:         archiveOpenQuarantine,
		archiveOpenMaxEntryBytes:      archiveOpenMaxEntryBytes,
		archiveOpenOperations:         make(map[string]*archiveOpenOperation),
		archiveOpenActiveByPath:       make(map[string]string),
		archiveOpenProgressHook:       options.archiveOpenProgressHook,
		archiveOpenBeforeLaunchHook:   options.archiveOpenBeforeLaunchHook,
		archiveBrowseViews:            make(map[string]archiveBrowseViewOwner),
		archiveBrowseSelections:       make(map[string]*archiveBrowseSelection),
		archiveBrowseFrozen:           make(map[string]*archiveBrowseFrozen),
		archiveBrowseIndexOperations:  make(map[string]*archiveBrowseIndexOperation),
		multiRenameSessions:           make(map[string]*multiRenameSession),
		fileOperations:                make(map[string]*fileOperationSession),
		fileQueues:                    newFileOperationQueues(),
		trashPath:                     trashPath,
		directorySizeSessions:         make(map[string]*directorySizeSession),
		flatViewOperations:            make(map[string]*flatViewOperation),
		flatViewLimits:                resolvedFlatViewLimits,
		flatViewWalkOverride:          options.flatViewWalkOverride,
		fileSearchSessions:            make(map[string]*fileSearchSession),
		fileSearchLimits:              resolvedSearchLimits,
		newSessionLimits:              newSessionLimits,
		fileSearchWalkOverride:        options.fileSearchWalkOverride,
		fileSearchBeforeReadDir:       options.fileSearchBeforeReadDir,
		fileSearchAfterReadDir:        options.fileSearchAfterReadDir,
		operationAudit:                newOperationAuditLog(),
		volumeMonitor:                 volumeMonitor,
		volumeMonitorDebounce:         volumeDebounce,
		networkLocationProvider:       networkProvider,
		networkOpenSessions:           make(map[*networkOpenSession]struct{}),
		remoteSessions:                make(map[string]*remoteSession),
		remoteDialer:                  normalizeRemoteDialer(options.RemoteDialer),
		sftpHostKeyStore:              options.SFTPHostKeyStore,
		remoteTraversalLimits:         options.remoteTraversalLimits.withDefaults(),
		sftpPendingChallenges:         make(map[string]sftpPendingHostKey),
		virtualResults:                virtualResults,
	}
}

func firstPositiveInt64(primary, fallback int64) int64 {
	if primary > 0 {
		return primary
	}
	return fallback
}

func firstNonEmpty(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}

func firstFileSearchLimits(primary fileSearchLimits, resources ResourceLimitPreferences) fileSearchLimits {
	if primary.MaxMatches != 0 || primary.MaxEstimatedBytes != 0 || primary.MaxWarnings != 0 {
		return primary.withDefaults()
	}
	return fileSearchLimits{MaxEstimatedBytes: resources.SearchEstimatedBudgetBytes, MaxWarnings: resources.SearchRetainedWarnings}
}

func firstFlatViewLimits(primary flatViewLimits, resources ResourceLimitPreferences) flatViewLimits {
	if primary.MaxEntries != 0 || primary.MaxEstimatedBytes != 0 || primary.MaxWarnings != 0 {
		return primary.withDefaults()
	}
	return flatViewLimits{MaxEstimatedBytes: resources.FlatViewEstimatedBudgetBytes, MaxWarnings: resources.FlatViewRetainedWarnings}
}

func (b *Browser) UpdateNewSessionResourceLimits(resources ResourceLimitPreferences, archive ArchiveTemporaryStoragePreferences) error {
	if err := ValidateResourceLimitPreferences(resources); err != nil {
		return err
	}
	if err := ValidateArchiveTemporaryStoragePreferences(archive); err != nil {
		return err
	}
	b.newSessionLimits.update(resources, archive)
	if b.archiveOpenManager != nil {
		b.archiveOpenManager.setRetentionHours(archive.StaleOpenRetentionHours)
	}
	return nil
}

func (b *Browser) currentArchiveTemporaryPreferences() ArchiveTemporaryStoragePreferences {
	if b != nil && b.newSessionLimits != nil {
		_, _, archive := b.newSessionLimits.snapshot()
		return archive
	}
	return DefaultArchiveTemporaryStoragePreferences()
}

func (b *Browser) Close() error {
	b.cancelImageViewers()
	closeErr := b.StopVolumeChangeMonitoring()
	b.CloseAllDirectoryOpens()
	b.CloseAllArchiveBrowseIndexOperations()
	b.CloseAllOperations()
	closeErr = errors.Join(closeErr, b.CloseAllFlatViews())
	closeErr = errors.Join(closeErr, b.CloseAllFileSearches())
	b.CloseAllDirectorySizeCounts()
	b.CloseAllNetworkLocationOpens()
	b.CloseAllRemoteSessions()
	b.imageViewerWG.Wait()
	b.CloseAllFileThumbnails()
	b.closeAllToolTasks()
	closeErr = errors.Join(closeErr, b.closeAllViewers(true))
	if b.archiveOpenManager != nil {
		b.shutdownArchiveOpenOperations()
		closeErr = errors.Join(closeErr, b.archiveOpenManager.Close())
	}
	if b.virtualResults != nil {
		closeErr = errors.Join(closeErr, b.virtualResults.Close())
	}
	b.CloseAllArchiveBrowseSessions()
	if b.archiveBrowseTempStore != nil {
		tempCloseErr := b.archiveBrowseTempStore.Close()
		closeErr = errors.Join(closeErr, tempCloseErr)
		if b.archiveBrowseTempStore.cleanupComplete() {
			b.releaseFailedArchiveBrowseCandidatesAfterRootCleanup()
			b.archiveBrowseMutex.Lock()
			b.archiveBrowseCleanupErr = nil
			b.archiveBrowseMutex.Unlock()
		}
	}
	b.archiveBrowseMutex.Lock()
	archiveCleanupErr := b.archiveBrowseCleanupErr
	b.archiveBrowseMutex.Unlock()
	closeErr = errors.Join(closeErr, archiveCleanupErr)
	closeErr = errors.Join(closeErr, b.removeToolTempRoot())
	if b.fileOpsPolicy == nil {
		return closeErr
	}
	closeErr = errors.Join(closeErr, b.fileOpsPolicy.Close())
	return closeErr
}

func (b *Browser) ListDirectory(path string, sortColumn string, sortDirection string) DirectoryListing {
	if IsArchivePath(path) {
		return DirectoryListing{
			Path:         strings.TrimSpace(path),
			LocationKind: string(LocationKindArchive),
			DisplayPath:  strings.TrimSpace(path),
			Persistable:  false,
			Entries:      make([]FileEntry, 0),
			Error:        "archive directories require OpenArchiveBrowseDirectory",
		}
	}
	if IsNetworkPath(path) {
		return b.ListNetworkDirectory(path, sortColumn, sortDirection)
	}
	if IsRemotePath(path) {
		return b.ListRemoteDirectory(path, sortColumn, sortDirection)
	}
	if isVirtualPathCandidate(path) {
		return DirectoryListing{
			Path:         strings.TrimSpace(path),
			LocationKind: string(LocationKindFilesystem),
			DisplayPath:  strings.TrimSpace(path),
			Persistable:  false,
			Entries:      make([]FileEntry, 0),
			Error:        virtualPathDeniedError("list", path).Error(),
		}
	}

	resolvedPath, resolveErr := resolveListPath(path, b.defaultPath)
	parent := parentPath(resolvedPath)
	if b.fileOpsPolicy.IsSandboxRootPath(resolvedPath) {
		parent = ""
	}
	listing := DirectoryListing{
		Path:         resolvedPath,
		ParentPath:   parent,
		LocationKind: string(LocationKindFilesystem),
		DisplayPath:  resolvedPath,
		PathSegments: filesystemPathSegments(resolvedPath),
		Persistable:  true,
		Entries:      make([]FileEntry, 0),
	}

	if resolveErr != nil {
		listing.Error = resolveErr.Error()
		return listing
	}

	expectedDirectory, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		listing.Error = err.Error()
		return listing
	}

	if listing.ParentPath != "" {
		listing.Entries = append(listing.Entries, FileEntry{
			Name:         "[..]",
			IconKey:      parentIconKey,
			Kind:         string(FileKindDirectory),
			LocationKind: string(LocationKindFilesystem),
			IsDir:        true,
			IsParent:     true,
			Path:         listing.ParentPath,
		})
	}

	if err := b.walkOrdinaryDirectoryEntries(
		context.Background(),
		resolvedPath,
		expectedDirectory,
		ordinaryDirectoryWalkOptions{metadataWorkers: b.ordinaryDirectoryMetadataWorkers(context.Background(), resolvedPath)},
		func(entry FileEntry) error {
			addOrdinaryDirectoryEntry(&listing, entry)
			return nil
		},
	); err != nil {
		listing.Entries = listing.Entries[:0]
		listing.FileCount = 0
		listing.DirCount = 0
		listing.TotalFileBytes = 0
		listing.Error = err.Error()
		return listing
	}

	sortEntries(listing.Entries, normalizeSortColumn(sortColumn), normalizeSortDirection(sortDirection))
	return listing
}

func (b *Browser) NormalizeSavedPanelPath(path string) (string, error) {
	trimmedPath := TrimPathStart(path)
	if trimmedPath == "" {
		return "", nil
	}
	if isVirtualPathCandidate(trimmedPath) {
		return "", virtualPathDeniedError("saved panel path", trimmedPath)
	}

	resolvedPath, err := cleanAbsolutePath(trimmedPath)
	if err != nil {
		return "", err
	}
	if err := b.fileOpsPolicy.CheckList(resolvedPath); err != nil {
		return "", err
	}
	info, err := b.fileOpsPolicy.Stat(resolvedPath)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("path is not a directory: %s", resolvedPath)
	}
	return resolvedPath, nil
}

func fileKindForMode(mode os.FileMode) FileKind {
	if mode&os.ModeSymlink != 0 {
		return FileKindSymlink
	}
	if mode.IsDir() {
		return FileKindDirectory
	}
	if mode.IsRegular() {
		return FileKindRegular
	}
	if mode&os.ModeNamedPipe != 0 {
		return FileKindFIFO
	}
	if mode&os.ModeSocket != 0 {
		return FileKindSocket
	}
	if mode&os.ModeDevice != 0 {
		if mode&os.ModeCharDevice != 0 {
			return FileKindCharDevice
		}
		return FileKindBlockDevice
	}
	return FileKindIrregular
}

func isRegularFileKind(kind string) bool {
	return kind == string(FileKindRegular) || kind == string(FileKindSymlink)
}

func (b *Browser) resolveSymlinkEntry(directory string, name string) (string, os.FileInfo, error) {
	linkPath := filepath.Join(directory, name)
	target, err := b.fileOpsPolicy.Readlink(linkPath)
	if err != nil {
		return "", nil, err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(directory, target)
	}
	target = filepath.Clean(target)

	info, err := b.fileOpsPolicy.Stat(linkPath)
	if err != nil {
		return target, nil, err
	}
	return target, info, nil
}

func (b *Browser) ListVolumes() []Volume {
	if b.fileOpsPolicy != nil && b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return []Volume{sandboxVolume(b.fileOpsPolicy.SandboxRoot())}
	}

	volumes, err := b.volumeProvider.ListVolumes()
	if err != nil {
		volumes = []Volume{rootVolume()}
	}

	return normalizeVolumes(volumes)
}

func resolveListPath(path string, defaultPath string) (string, error) {
	if strings.TrimSpace(path) == "" {
		if strings.TrimSpace(defaultPath) != "" {
			return cleanAbsolutePath(defaultPath)
		}

		home, err := os.UserHomeDir()
		if err != nil {
			return ".", err
		}
		return cleanAbsolutePath(home)
	}

	return cleanAbsolutePath(path)
}

// TrimPathStart drops leading whitespace, which no absolute path has. Names
// may end in whitespace, so the end of a path is never trimmed.
func TrimPathStart(path string) string {
	return strings.TrimLeftFunc(path, unicode.IsSpace)
}

func cleanAbsolutePath(path string) (string, error) {
	if isVirtualPathCandidate(path) {
		return "", virtualPathDeniedError("resolve path", path)
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}

	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path), err
	}
	return filepath.Clean(absolutePath), nil
}

func parentPath(path string) string {
	cleanPath := filepath.Clean(path)
	parent := filepath.Dir(cleanPath)
	if parent == cleanPath {
		return ""
	}
	return parent
}

func extensionForName(name string) string {
	dotIndex := strings.LastIndex(name, ".")
	if dotIndex <= 0 || dotIndex == len(name)-1 {
		return ""
	}
	return name[dotIndex+1:]
}

func normalizeSortColumn(column string) SortColumn {
	switch SortColumn(strings.ToLower(strings.TrimSpace(column))) {
	case SortBaseName:
		return SortBaseName
	case SortExtension:
		return SortExtension
	case SortSize:
		return SortSize
	case SortModified:
		return SortModified
	case SortKind:
		return SortKind
	case SortAttributes:
		return SortAttributes
	case SortSymlinkTarget:
		return SortSymlinkTarget
	case SortPath:
		return SortPath
	case SortParentFolder:
		return SortParentFolder
	case SortLocation:
		return SortLocation
	case SortCreated:
		return SortCreated
	case SortChanged:
		return SortChanged
	case SortAccessed:
		return SortAccessed
	case SortUID:
		return SortUID
	case SortGID:
		return SortGID
	case SortMode:
		return SortMode
	case SortPermissions:
		return SortPermissions
	case SortCompressedSize:
		return SortCompressedSize
	case SortCompressionRatio:
		return SortCompressionRatio
	default:
		return SortName
	}
}

func normalizeSortDirection(direction string) SortDirection {
	if SortDirection(strings.ToLower(strings.TrimSpace(direction))) == SortDescending {
		return SortDescending
	}
	return SortAscending
}

func sortEntries(entries []FileEntry, column SortColumn, direction SortDirection) {
	sort.SliceStable(entries, func(i, j int) bool {
		left := entries[i]
		right := entries[j]

		if left.IsParent || right.IsParent {
			return left.IsParent && !right.IsParent
		}

		if field := metadataFieldsForSort(column); field != 0 {
			leftRank := metadataSortRank(left, field)
			rightRank := metadataSortRank(right, field)
			if leftRank != rightRank {
				return leftRank < rightRank
			}
		}

		if left.IsDir != right.IsDir {
			return left.IsDir
		}

		primary := compareEntries(left, right, column)
		if primary != 0 {
			if direction == SortDescending {
				return primary > 0
			}
			return primary < 0
		}

		nameCompare := strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
		if nameCompare != 0 {
			return nameCompare < 0
		}

		return strings.Compare(left.Path, right.Path) < 0
	})
}

func compareEntries(left FileEntry, right FileEntry, column SortColumn) int {
	switch column {
	case SortBaseName:
		return strings.Compare(strings.ToLower(entryBaseName(left)), strings.ToLower(entryBaseName(right)))
	case SortExtension:
		return strings.Compare(strings.ToLower(left.Extension), strings.ToLower(right.Extension))
	case SortSize:
		return compareInt64(left.SizeBytes, right.SizeBytes)
	case SortModified:
		return compareInt64(left.ModifiedUnixMillis, right.ModifiedUnixMillis)
	case SortKind:
		return strings.Compare(strings.ToLower(left.Kind), strings.ToLower(right.Kind))
	case SortAttributes:
		return strings.Compare(strings.ToLower(entryAttributes(left)), strings.ToLower(entryAttributes(right)))
	case SortSymlinkTarget:
		return strings.Compare(strings.ToLower(left.SymlinkTarget), strings.ToLower(right.SymlinkTarget))
	case SortPath:
		return strings.Compare(strings.ToLower(entrySortablePath(left)), strings.ToLower(entrySortablePath(right)))
	case SortParentFolder:
		return strings.Compare(strings.ToLower(entryParentFolder(left)), strings.ToLower(entryParentFolder(right)))
	case SortLocation:
		return strings.Compare(strings.ToLower(left.LocationKind), strings.ToLower(right.LocationKind))
	case SortCreated:
		return compareInt64(left.Metadata.CreatedUnixMillis, right.Metadata.CreatedUnixMillis)
	case SortChanged:
		return compareInt64(left.Metadata.ChangedUnixMillis, right.Metadata.ChangedUnixMillis)
	case SortAccessed:
		return compareInt64(left.Metadata.AccessedUnixMillis, right.Metadata.AccessedUnixMillis)
	case SortUID:
		return compareUint32(left.Metadata.UID, right.Metadata.UID)
	case SortGID:
		return compareUint32(left.Metadata.GID, right.Metadata.GID)
	case SortMode, SortPermissions:
		return compareUint32(left.Metadata.POSIXMode, right.Metadata.POSIXMode)
	case SortCompressedSize:
		return compareInt64(left.Metadata.CompressedSizeBytes, right.Metadata.CompressedSizeBytes)
	case SortCompressionRatio:
		return compareFloat64(entryCompressionRatio(left), entryCompressionRatio(right))
	default:
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	}
}

func entryCompressionRatio(entry FileEntry) float64 {
	if entry.SizeBytes <= 0 {
		return 0
	}
	return float64(entry.Metadata.CompressedSizeBytes) / float64(entry.SizeBytes)
}

func compareUint32(left, right uint32) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func compareFloat64(left, right float64) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

func entryBaseName(entry FileEntry) string {
	if entry.Extension == "" {
		return entry.Name
	}
	suffix := "." + entry.Extension
	if strings.HasSuffix(entry.Name, suffix) {
		return strings.TrimSuffix(entry.Name, suffix)
	}
	return entry.Name
}

func entryParentFolder(entry FileEntry) string {
	if strings.TrimSpace(entry.DisplayParentPath) != "" {
		return entry.DisplayParentPath
	}
	if strings.TrimSpace(entry.ParentPath) != "" {
		return entry.ParentPath
	}
	if strings.TrimSpace(entry.Path) == "" {
		return ""
	}
	parent := filepath.Dir(entry.Path)
	if parent == "." {
		return ""
	}
	return parent
}

func entrySortablePath(entry FileEntry) string {
	if strings.TrimSpace(entry.DisplayPath) != "" {
		return entry.DisplayPath
	}
	return entry.Path
}

func entryAttributes(entry FileEntry) string {
	attributes := make([]string, 0, 6)
	if entry.IsParent {
		attributes = append(attributes, "parent")
	}
	if entry.IsHidden {
		attributes = append(attributes, "hidden")
	}
	if entry.AccessDenied {
		attributes = append(attributes, "access denied")
	}
	if entry.IsBrokenSymlink {
		attributes = append(attributes, "broken symlink")
	} else if entry.IsSymlink {
		attributes = append(attributes, "symlink")
	}
	if entry.MetadataError != "" {
		attributes = append(attributes, "metadata error")
	}
	return strings.Join(attributes, ", ")
}

func compareInt64(left int64, right int64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}
