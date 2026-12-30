package fsbrowser

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DataDog/zstd"
	"github.com/Dri0m/rizek-commander/internal/streamcopy"
)

type ArchiveExtractionScope string

const (
	ArchiveExtractionAll      ArchiveExtractionScope = "all"
	ArchiveExtractionSelected ArchiveExtractionScope = "selected"
)

type ArchiveExtractionRequest struct {
	ArchivePath          string                 `json:"archivePath"`
	CreateArchiveFolders bool                   `json:"createArchiveFolders"`
	Scope                ArchiveExtractionScope `json:"scope"`
	Source               OperationSourceInput   `json:"source"`
	SelectedEntryIDs     []uint64               `json:"selectedEntryIDs,omitempty"`
	TargetPath           string                 `json:"targetPath"`
	ConflictPolicy       FileConflictPolicy     `json:"conflictPolicy"`
	SpeedLimitBytes      int64                  `json:"speedLimitBytes"`
	Workers              int                    `json:"workers"`
	Queue                FileOperationQueueID   `json:"queue"`
	Behavior             FileOperationBehavior  `json:"behavior"`
}

type archiveExtractionRequest = ArchiveExtractionRequest

const (
	archiveExtractionAll      = ArchiveExtractionAll
	archiveExtractionSelected = ArchiveExtractionSelected
)

type archiveExtractionHooks struct {
	caseSensitiveVolume func(string) bool
	openSource          archiveBrowseSourceOpener
	afterPlan           func()
	conflictReady       func()
	beforeDecompress    func(string)
	beforeCopy          func(plannedLocalEntry, *byteRateLimiter)
	beforeCheckpoint    func()
}

type archiveExtractionProvider struct {
	session     *archiveBrowseSession
	source      archiveBrowseSource
	roots       []*archiveBrowseNode
	summary     OperationSourceSummary
	release     func() error
	releaseOnce sync.Once
	releaseErr  error
	closeOwned  func() error
}

func (p *archiveExtractionProvider) Summary() OperationSourceSummary {
	return cloneOperationSourceSummary(p.summary)
}

func (p *archiveExtractionProvider) ForEach(ctx context.Context, visit func(CopySource) error) error {
	for _, node := range p.roots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(CopySource{
			Path: archiveVirtualPath(p.session.ID, node.Path), Name: node.Name, Kind: string(node.Kind),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (p *archiveExtractionProvider) Release() error {
	if p == nil {
		return nil
	}
	p.releaseOnce.Do(func() {
		if p.release != nil {
			p.releaseErr = p.release()
		}
		if p.closeOwned != nil {
			p.releaseErr = errors.Join(p.releaseErr, p.closeOwned())
		}
		p.roots = nil
	})
	return p.releaseErr
}

type archiveExtractionPlan struct {
	// sharedRoot is set when an earlier archive extracts into the same folder.
	sharedRoot bool
	local      *fileOperationPlan
	provider   *archiveExtractionProvider
	entryIDs   map[string]uint64
	// skipped are entries that are never extracted (special files, symlinks
	// that leave the extraction root); each is reported as an issue.
	skipped []plannedLocalEntry
}

type archiveExtractionBatchPlan struct {
	parts []*archiveExtractionPlan
}

func (b *Browser) startArchiveExtraction(request archiveExtractionRequest) (FileOperationSnapshot, error) {
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if !validFileOperationWorkers(request.Workers) {
		return FileOperationSnapshot{}, fmt.Errorf("archive extraction workers must be 1, 2, 4, or 8")
	}
	if request.SpeedLimitBytes < 0 || request.SpeedLimitBytes > fileOperationSpeedLimitMax {
		return FileOperationSnapshot{}, errors.New("archive extraction speed limit is out of range")
	}
	if !validFileConflictPolicy(request.ConflictPolicy) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported archive extraction conflict policy %q", request.ConflictPolicy)
	}
	if request.Scope != archiveExtractionAll && request.Scope != archiveExtractionSelected {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported archive extraction scope %q", request.Scope)
	}
	targetPath := TrimPathStart(request.TargetPath)
	if sessionID, remotePath, err := decodeRemotePath(targetPath); err == nil {
		request.TargetPath = encodeRemotePath(sessionID, remotePath)
	} else {
		cleanTarget, cleanErr := cleanAbsolutePath(targetPath)
		if cleanErr != nil {
			return FileOperationSnapshot{}, fmt.Errorf("archive extraction target must be a local or SFTP directory: %w", cleanErr)
		}
		request.TargetPath = cleanTarget
	}
	request.SelectedEntryIDs = append([]uint64(nil), request.SelectedEntryIDs...)
	if request.ArchivePath == "" && (request.Scope != archiveExtractionAll ||
		(len(request.Source.Sources) == 0 && request.Source.SelectionRef == nil)) {
		return FileOperationSnapshot{}, errors.New("direct archive extraction requires all-entry sources")
	}

	var provider operationSourceProvider
	if request.ArchivePath != "" && len(request.Source.Sources) == 0 && request.Source.SelectionRef == nil {
		legacyProvider, err := b.newArchiveExtractionProvider(request, nil)
		if err != nil {
			return FileOperationSnapshot{}, err
		}
		provider = legacyProvider
	} else if request.ArchivePath != "" && request.Scope == archiveExtractionAll {
		request.Source = OperationSourceInput{Sources: []CopySource{{
			Path: request.ArchivePath, Name: "archive", Kind: string(FileKindDirectory),
		}}}
	}
	var plan *archiveExtractionBatchPlan
	// The executor releases the planned providers. When the operation is
	// canceled after planning the executor never runs, so cancellation releases
	// them instead; stopCancelRelease reports which side owns the release.
	var stopCancelRelease func() bool
	started, startErr := b.startFileOperation(fileOperationStart{
		Kind: FileOperationExtract, Queue: request.Queue, Behavior: request.Behavior,
		RequestedWorkers: request.Workers, EffectiveWorkers: request.Workers,
		SpeedLimitBytes: request.SpeedLimitBytes, Source: request.Source, Provider: provider,
		TargetPath: request.TargetPath, TargetIsDirectory: true,
		Prepare: func(ctx context.Context, session *fileOperationSession) error {
			var providers []*archiveExtractionProvider
			if request.ArchivePath == "" {
				var providerErr error
				providers, providerErr = b.newDirectArchiveExtractionProviders(ctx, session.provider)
				if providerErr != nil {
					return providerErr
				}
			} else {
				extractionProvider, providerErr := b.newArchiveExtractionProvider(request, session.provider)
				if providerErr != nil {
					return providerErr
				}
				providers = []*archiveExtractionProvider{extractionProvider}
			}
			var prepareErr error
			plan, prepareErr = b.prepareArchiveExtractionBatch(ctx, session, request, providers)
			if prepareErr == nil {
				prepareErr = ctx.Err()
			}
			if prepareErr != nil {
				releaseArchiveExtractionProviders(providers)
				return prepareErr
			}
			stopCancelRelease = context.AfterFunc(ctx, func() { releaseArchiveExtractionProviders(providers) })
			return nil
		},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			if stopCancelRelease != nil && !stopCancelRelease() {
				return ctx.Err()
			}
			return b.executeArchiveExtractionBatch(ctx, session, request, plan)
		},
	})
	if startErr != nil {
		if provider != nil {
			return FileOperationSnapshot{}, errors.Join(startErr, provider.Release())
		}
		return FileOperationSnapshot{}, startErr
	}
	return started, nil
}

func (b *Browser) StartArchiveExtraction(request ArchiveExtractionRequest) (FileOperationSnapshot, error) {
	behavior, behaviorErr := normalizeFileOperationBehavior(FileOperationExtract, request.Behavior)
	if behaviorErr != nil {
		return FileOperationSnapshot{}, behaviorErr
	}
	request.Behavior = behavior
	return b.startArchiveExtraction(request)
}

func (b *Browser) newArchiveExtractionProvider(request archiveExtractionRequest, selection operationSourceProvider) (*archiveExtractionProvider, error) {
	parts, ok := parseArchiveVirtualPath(request.ArchivePath)
	if !ok || parts.EntryPath != "" {
		return nil, errors.New("archive extraction requires an open archive root")
	}
	session, root, release, found := b.leaseArchiveBrowseEntry(request.ArchivePath)
	if !found || root == nil || root.Path != "" {
		return nil, errArchiveCopySourceClosed
	}
	fail := func(err error) (*archiveExtractionProvider, error) {
		return nil, errors.Join(err, release())
	}

	roots := make([]*archiveBrowseNode, 0)
	switch request.Scope {
	case archiveExtractionAll:
		roots = append(roots, root)
	case archiveExtractionSelected:
		entryIDs := append([]uint64(nil), request.SelectedEntryIDs...)
		if len(entryIDs) == 0 && selection != nil {
			err := selection.ForEach(context.Background(), func(source CopySource) error {
				parts, ok := parseArchiveVirtualPath(source.Path)
				if !ok || parts.SessionID != session.ID || parts.EntryPath == "" {
					return errors.New("selected archive extraction source is outside the open archive")
				}
				node, found, lookupErr := session.Index.lookup(parts.EntryPath)
				if lookupErr != nil {
					return lookupErr
				}
				if !found || node.EntryID == 0 {
					return errors.New("selected archive extraction entry is unavailable")
				}
				entryIDs = append(entryIDs, node.EntryID)
				return nil
			})
			if err != nil {
				return fail(err)
			}
		}
		if len(entryIDs) == 0 {
			return fail(errors.New("selected archive extraction scope is empty"))
		}
		seen := make(map[uint64]struct{}, len(entryIDs))
		for _, entryID := range entryIDs {
			if entryID == 0 {
				return fail(errors.New("selected archive extraction entry identity is invalid"))
			}
			if _, duplicate := seen[entryID]; duplicate {
				continue
			}
			seen[entryID] = struct{}{}
			node, found, err := session.Index.lookupID(entryID)
			if err != nil {
				return fail(err)
			}
			if !found || node.Path == "" {
				return fail(fmt.Errorf("selected archive extraction entry %d is unavailable", entryID))
			}
			roots = append(roots, node)
		}
		roots = collapseArchiveExtractionRoots(roots)
		if len(roots) == 0 {
			return fail(errors.New("selected archive extraction scope is empty"))
		}
	}

	sources := make([]CopySource, 0, min(len(roots), fileOperationSourcePreviewLimit))
	for _, node := range roots {
		sources = append(sources, CopySource{
			Path: archiveVirtualPath(session.ID, node.Path), Name: node.Name, Kind: string(node.Kind),
		})
		if len(sources) == fileOperationSourcePreviewLimit {
			break
		}
	}
	source := archiveBrowseSource{
		Path: session.SourcePath, Name: session.SourceName, Format: session.Format,
		Size: session.SourceSize, SizeKnown: true, Staged: session.Staged,
		RealPath: session.SourcePath, Identity: session.SourceIdentity,
		workLimitWaived: session.WorkLimitWaived, fromSession: true,
	}
	return &archiveExtractionProvider{
		session: session, source: source, roots: roots, release: release,
		summary: OperationSourceSummary{
			SourceCount: uint64(len(roots)), Preview: sources,
			SourcesTruncated: len(roots) > len(sources),
			Capabilities:     OperationSourceCapabilities{HasArchive: true, HasDirectories: request.Scope == archiveExtractionAll || archiveExtractionRootsHaveDirectory(roots)},
			AffectedRoot:     request.ArchivePath,
		},
	}, nil
}

func archiveExtractionRootsHaveDirectory(roots []*archiveBrowseNode) bool {
	for _, root := range roots {
		if root != nil && root.Kind == FileKindDirectory {
			return true
		}
	}
	return false
}

func (b *Browser) newDirectArchiveExtractionProviders(ctx context.Context, selection operationSourceProvider) ([]*archiveExtractionProvider, error) {
	if selection == nil {
		return nil, errors.New("direct archive extraction sources are unavailable")
	}
	providers := make([]*archiveExtractionProvider, 0)
	seen := make(map[string]struct{})
	fail := func(err error) ([]*archiveExtractionProvider, error) {
		return nil, errors.Join(err, releaseArchiveExtractionProviders(providers))
	}
	err := selection.ForEach(ctx, func(selected CopySource) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		cleanPath, err := cleanAbsolutePath(TrimPathStart(selected.Path))
		if err != nil {
			return fmt.Errorf("archive extraction source must be a local file: %w", err)
		}
		key := strings.ToLower(cleanPath)
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("duplicate archive extraction source: %s", cleanPath)
		}
		seen[key] = struct{}{}
		source, err := b.archiveBrowseSourceForPath(ctx, cleanPath, false, nil)
		if err != nil {
			return fmt.Errorf("prepare archive extraction source: %w", err)
		}
		browseSession, err := b.createArchiveBrowseSession(ctx, source, nil)
		if err != nil {
			return fmt.Errorf("index archive extraction source: %w", err)
		}
		partRequest := archiveExtractionRequest{ArchivePath: archiveVirtualPath(browseSession.ID, ""), Scope: archiveExtractionAll}
		provider, err := b.newArchiveExtractionProvider(partRequest, nil)
		if err != nil {
			_ = b.CloseArchiveBrowseSession(browseSession.ID)
			return err
		}
		ownedSessionID := browseSession.ID
		provider.closeOwned = func() error { return b.CloseArchiveBrowseSession(ownedSessionID) }
		providers = append(providers, provider)
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if len(providers) == 0 {
		return fail(errors.New("direct archive extraction sources are empty"))
	}
	return providers, nil
}

func releaseArchiveExtractionProviders(providers []*archiveExtractionProvider) error {
	var releaseErr error
	for _, provider := range providers {
		releaseErr = errors.Join(releaseErr, provider.Release())
	}
	return releaseErr
}

func archiveExtractionFolderName(source archiveBrowseSource) (string, error) {
	name := source.Name
	lower := strings.ToLower(name)
	for _, suffix := range archiveSuffixes(source.Format) {
		if strings.HasSuffix(lower, suffix) {
			name = name[:len(name)-len(suffix)]
			break
		}
	}
	if name == "" {
		name = "Extracted"
	}
	if child, err := remoteProviderChild("/", name); err != nil || child != "/"+name {
		return "", fmt.Errorf("archive name cannot be used as an extraction folder: %s", source.Name)
	}
	return name, nil
}

func (b *Browser) archiveExtractionChildTarget(targetPath string, source archiveBrowseSource) (string, error) {
	name, err := archiveExtractionFolderName(source)
	if err != nil {
		return "", err
	}
	target, display, err := b.resolveCopyEndpoint(targetPath)
	if err != nil {
		return "", err
	}
	if target.isRemote() {
		child, err := copyEndpointProviderChild(target, name)
		if err != nil {
			return "", err
		}
		return copyEndpointDisplay(child, display), nil
	}
	child, err := cleanAbsolutePath(filepath.Join(display, name))
	if err != nil || !cleanLocalPathEqualOrInside(child, display) || child == display {
		return "", errors.New("archive extraction folder escapes target")
	}
	return child, nil
}

func collapseArchiveExtractionRoots(roots []*archiveBrowseNode) []*archiveBrowseNode {
	sort.SliceStable(roots, func(left, right int) bool { return roots[left].Path < roots[right].Path })
	result := make([]*archiveBrowseNode, 0, len(roots))
	for _, candidate := range roots {
		covered := false
		for _, existing := range result {
			if candidate.Path == existing.Path || (existing.Kind == FileKindDirectory && strings.HasPrefix(candidate.Path, existing.Path+"/")) {
				covered = true
				break
			}
		}
		if !covered {
			result = append(result, candidate)
		}
	}
	return result
}

func (b *Browser) prepareArchiveExtractionBatch(ctx context.Context, session *fileOperationSession, request archiveExtractionRequest, providers []*archiveExtractionProvider) (*archiveExtractionBatchPlan, error) {
	if len(providers) == 0 {
		return nil, errors.New("archive extraction sources are empty")
	}
	batch := &archiveExtractionBatchPlan{parts: make([]*archiveExtractionPlan, 0, len(providers))}
	var totals FileOperationTotals
	plans := make([]*fileOperationPlan, 0, len(providers))
	targetRoots := make(map[string]struct{})
	effectiveWorkers := request.Workers
	for _, provider := range providers {
		partRequest := request
		partRequest.ArchivePath = archiveVirtualPath(provider.session.ID, "")
		if request.CreateArchiveFolders {
			var err error
			partRequest.TargetPath, err = b.archiveExtractionChildTarget(request.TargetPath, provider.source)
			if err != nil {
				return nil, err
			}
		}
		part, err := b.buildArchiveExtractionPlan(ctx, partRequest, provider)
		if err != nil {
			return nil, err
		}
		if provider.source.Format.id != archiveFormatZip {
			effectiveWorkers = 1
		} else if part.local.UsesSFTP && effectiveWorkers > fileOperationSFTPWorkerLimit {
			effectiveWorkers = fileOperationSFTPWorkerLimit
		}
		// Archives can share a folder, on some volumes under two spellings.
		rootKey := sameNameCandidateKey(plannedLocalEntry{Target: part.local.TargetEndpoint, TargetPath: part.local.TargetDirectory})
		_, part.sharedRoot = targetRoots[rootKey]
		targetRoots[rootKey] = struct{}{}
		if part.local.Totals.Bytes > math.MaxInt64-totals.Bytes {
			return nil, errors.New("archive extraction byte total is too large")
		}
		addFileOperationTotals(&totals, part.local.Totals)
		batch.parts = append(batch.parts, part)
		plans = append(plans, part.local)
	}
	conflicts, err := b.finishConflictPlans(ctx, plans...)
	if err != nil {
		return nil, err
	}
	applyConflictPolicies(request.ConflictPolicy, b.conflictTargetExists(ctx), plans...)
	session.mu.Lock()
	session.snapshotValue.EffectiveWorkers = effectiveWorkers
	session.snapshotValue.Totals = totals
	session.snapshotValue.Conflicts = cloneFileOperationSnapshot(FileOperationSnapshot{Conflicts: conflicts}).Conflicts
	if request.ConflictPolicy == FileConflictAsk && session.snapshotValue.Conflicts != nil {
		session.snapshotValue.Status = FileOperationStatusWaitingConflict
		session.snapshotValue.Message = "Resolve name conflicts."
		session.snapshotValue.HadUserPrompt = true
		session.conflictReady = make(chan FileConflictResolution, 1)
		ready := session.conflictReady
		session.snapshotValue.Revision++
		session.mu.Unlock()
		if b.archiveExtractionHooks.conflictReady != nil {
			b.archiveExtractionHooks.conflictReady()
		}
		select {
		case resolution := <-ready:
			if resolution == ResolveFileConflictCancel {
				return nil, context.Canceled
			}
			applyConflictPolicies(FileConflictPolicy(resolution), b.conflictTargetExists(ctx), plans...)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else {
		session.snapshotValue.Conflicts = nil
		session.snapshotValue.Revision++
		session.mu.Unlock()
	}
	if b.archiveExtractionHooks.afterPlan != nil {
		b.archiveExtractionHooks.afterPlan()
	}
	return batch, nil
}

func (b *Browser) buildArchiveExtractionPlan(ctx context.Context, request archiveExtractionRequest, provider *archiveExtractionProvider) (*archiveExtractionPlan, error) {
	if provider == nil || provider.session == nil {
		return nil, errArchiveCopySourceClosed
	}
	target, targetDisplay, err := b.resolveCopyEndpoint(request.TargetPath)
	if err != nil {
		return nil, fmt.Errorf("resolve archive extraction target: %w", err)
	}
	targetInfo, targetErr := b.copyEndpointLstat(ctx, target, targetDisplay)
	createTargetDirectory := false
	var targetParents []plannedTargetParent
	switch {
	case targetErr == nil:
		if !targetInfo.IsDir() || targetInfo.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("archive extraction target must be a non-symlink directory")
		}
	case errors.Is(targetErr, fs.ErrNotExist):
		parent := copyEndpointDir(target, targetDisplay)
		parentDisplay := copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))
		if targetParents, err = b.planTargetParents(ctx, parent, parentDisplay); err != nil {
			return nil, err
		}
		if len(targetParents) == 0 {
			if !target.isRemote() {
				if err := refuseVolumesFirstLevel(targetDisplay); err != nil {
					return nil, err
				}
			}
			parentInfo, parentErr := b.copyEndpointLstat(ctx, parent, parentDisplay)
			if parentErr != nil || !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("archive extraction target parent must be a non-symlink directory: %s", parentDisplay)
			}
		}
		if !target.isRemote() {
			if err := b.fileOpsPolicy.CheckCreate(targetParentPolicyPath(targetParents, targetDisplay)); err != nil {
				return nil, fmt.Errorf("archive extraction target is not writable: %w", err)
			}
		}
		createTargetDirectory = true
	default:
		return nil, fmt.Errorf("inspect archive extraction target: %w", redactCopyEndpointError(target, targetErr))
	}
	if !target.isRemote() && !createTargetDirectory {
		if err := b.fileOpsPolicy.CheckCreate(filepath.Join(targetDisplay, ".rizek-extraction-probe")); err != nil {
			return nil, fmt.Errorf("archive extraction target is not writable: %w", err)
		}
	}
	if target.isRemote() && !target.Session.filesystemAvailable() {
		return nil, errors.New("archive extraction target is unavailable")
	}

	nodes := make(map[uint64]*archiveBrowseNode)
	for _, root := range provider.roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if root.Path == "" || root.Kind == FileKindDirectory {
			err := provider.session.Index.subtree(root.Path, func(node *archiveBrowseNode) error {
				if node.Path != "" {
					nodes[node.EntryID] = node
				}
				return ctx.Err()
			})
			if err != nil {
				return nil, err
			}
		} else {
			nodes[root.EntryID] = root
		}
	}
	for _, node := range nodes {
		if err := validateArchiveExtractionNode(node); err != nil {
			return nil, err
		}
		for ancestor := path.Dir(node.Path); ancestor != "." && ancestor != ""; ancestor = path.Dir(ancestor) {
			parent, found, err := provider.session.Index.lookup(ancestor)
			if err != nil {
				return nil, err
			}
			if !found || parent.Kind != FileKindDirectory {
				return nil, fmt.Errorf("archive extraction parent directory is unavailable: %s", ancestor)
			}
			nodes[parent.EntryID] = parent
		}
	}
	ordered := make([]*archiveBrowseNode, 0, len(nodes))
	for _, node := range nodes {
		ordered = append(ordered, node)
	}
	sort.SliceStable(ordered, func(left, right int) bool { return ordered[left].Path < ordered[right].Path })
	if len(ordered) == 0 {
		return nil, errors.New("archive extraction plan is empty")
	}

	local := &fileOperationPlan{
		SourceArchive:         filepath.Base(provider.source.Path),
		TargetDirectory:       targetDisplay,
		TargetEndpoint:        target,
		CreateTargetDirectory: createTargetDirectory,
		TargetParents:         targetParents,
		localFinalRoots:       make(map[int]string),
		UsesSFTP:              target.isRemote(),
		UsesArchive:           true,
	}
	if !target.isRemote() {
		local.localFinalRoots[0] = targetDisplay
	}
	entryIDs := make(map[string]uint64, len(ordered))
	plannedKinds := make(map[string]FileKind, len(ordered))
	incompatibleDirectories := make(map[string]struct{})
	var skipped []plannedLocalEntry
	for _, node := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := validateArchiveExtractionNode(node); err != nil {
			return nil, err
		}
		finalEndpoint := target
		finalPath := targetDisplay
		for _, component := range strings.Split(node.Path, "/") {
			if target.isRemote() {
				finalEndpoint, err = copyEndpointProviderChild(finalEndpoint, component)
				if err != nil {
					return nil, fmt.Errorf("archive extraction target escapes extraction root: %s", node.Path)
				}
				finalPath = copyEndpointDisplay(finalEndpoint, copyDisplayJoin(finalPath, component))
			} else {
				finalPath = filepath.Join(finalPath, component)
			}
		}
		if !target.isRemote() {
			finalPath, err = cleanAbsolutePath(finalPath)
			if err != nil || !cleanLocalPathEqualOrInside(finalPath, targetDisplay) {
				return nil, fmt.Errorf("archive extraction target escapes extraction root: %s", node.Path)
			}
		}
		for ancestor := path.Dir(node.Path); ancestor != "." && ancestor != ""; ancestor = path.Dir(ancestor) {
			if kind, found := plannedKinds[path.Clean(ancestor)]; found && kind != FileKindDirectory {
				return nil, fmt.Errorf("archive extraction entry descends through non-directory: %s", node.Path)
			}
		}
		plannedKinds[path.Clean(node.Path)] = node.Kind
		virtualPath := archiveVirtualPath(provider.session.ID, node.Path)
		entry := plannedLocalEntry{
			RootID: 0, SourcePath: virtualPath, ArchiveSourcePath: virtualPath,
			TargetPath: finalPath, Target: finalEndpoint, Kind: node.Kind,
			Info:       archiveBrowseFileInfo{name: node.Name, size: node.Size, mode: node.Mode, modTime: node.ModTime},
			LinkTarget: node.LinkTarget, Depth: strings.Count(node.Path, "/"),
		}
		if err := validateLocalFinalPath(local, entry); err != nil {
			return nil, err
		}
		if reason := archiveExtractionSkipReason(node.Kind, node.Path, node.LinkTarget); reason != "" {
			entry.Action, entry.Problem = plannedSourceUnreadable, reason
			skipped = append(skipped, entry)
			if node.Kind == FileKindDirectory {
				local.Totals.Dirs++
			} else {
				local.Totals.Files++
			}
			continue
		}
		if archiveCopyPathBelowAny(node.Path, incompatibleDirectories) {
			entry.Action = plannedSkipIncompatible
		} else if err := b.classifyCopyTarget(ctx, &entry, nil); err != nil {
			return nil, err
		}
		if node.Kind == FileKindDirectory && entry.Action == plannedSkipIncompatible {
			incompatibleDirectories[node.Path] = struct{}{}
		}
		entryIDs[virtualPath] = node.EntryID
		switch node.Kind {
		case FileKindDirectory:
			local.Directories = append(local.Directories, entry)
			local.Totals.Dirs++
		case FileKindRegular, FileKindSymlink:
			local.Transfers = append(local.Transfers, entry)
			local.Totals.Files++
			if node.Kind == FileKindRegular {
				if node.Size > math.MaxInt64-local.Totals.Bytes {
					return nil, errors.New("archive extraction byte total is too large")
				}
				local.Totals.Bytes += node.Size
			}
		}
	}
	return &archiveExtractionPlan{local: local, provider: provider, entryIDs: entryIDs, skipped: skipped}, nil
}

func validateArchiveExtractionNode(node *archiveBrowseNode) error {
	if node == nil || node.EntryID == 0 || node.Path == "" {
		return errors.New("archive extraction index entry is invalid")
	}
	normalized, _, err := normalizeArchiveBrowseEntryName(node.Path)
	if err != nil || normalized != node.Path {
		return fmt.Errorf("unsafe indexed archive extraction path: %s", node.Path)
	}
	if node.ArchiveName != "" {
		archiveName, _, archiveErr := normalizeArchiveBrowseEntryName(node.ArchiveName)
		if archiveErr != nil || archiveName != node.Path {
			return fmt.Errorf("archive extraction index identity disagrees with source entry: %s", node.Path)
		}
	}
	switch node.Kind {
	case FileKindDirectory:
	case FileKindRegular:
		if node.Size < 0 {
			return fmt.Errorf("archive extraction entry size is invalid: %s", node.Path)
		}
	case FileKindSymlink, FileKindFIFO, FileKindCharDevice, FileKindBlockDevice:
		// Planned as a skip with an issue where it cannot be created safely.
	default:
		return fmt.Errorf("unsupported archive extraction entry kind: %s", node.Path)
	}
	return nil
}

// archiveExtractionSkipReason says why an indexed entry is not extracted, or
// "" when it is. position is the entry's path relative to the extraction root.
func archiveExtractionSkipReason(kind FileKind, position string, linkTarget string) string {
	switch kind {
	case FileKindDirectory, FileKindRegular:
		return ""
	case FileKindSymlink:
		if archiveSymlinkStaysInside(position, linkTarget) {
			return ""
		}
		return archiveUnsafeSymlinkMessage
	default:
		return archiveSpecialFileMessage
	}
}

func (b *Browser) executeArchiveExtractionBatch(ctx context.Context, session *fileOperationSession, request archiveExtractionRequest, batch *archiveExtractionBatchPlan) error {
	if batch == nil || len(batch.parts) == 0 {
		return errors.New("archive extraction plan is unavailable")
	}
	providers := make([]*archiveExtractionProvider, 0, len(batch.parts))
	for _, part := range batch.parts {
		providers = append(providers, part.provider)
	}
	defer releaseArchiveExtractionProviders(providers)
	if len(batch.parts) > 1 {
		openSource := b.archiveExtractionHooks.openSource
		if openSource == nil {
			openSource = b.openArchiveBrowseSourceFile
		}
		for _, part := range batch.parts {
			file, _, err := openSource(part.provider.source)
			if err != nil {
				return fmt.Errorf("open archive extraction source before mutation: %w", err)
			}
			if err := file.Close(); err != nil {
				return fmt.Errorf("close archive extraction source before mutation: %w", err)
			}
		}
	}
	session.mu.Lock()
	effectiveWorkers := session.snapshotValue.EffectiveWorkers
	session.mu.Unlock()
	partPlans := make([]*fileOperationPlan, len(batch.parts))
	for index, part := range batch.parts {
		partPlans[index] = part.local
	}
	shared := newSharedFolders(partPlans)
	defer b.finishSharedFolders(ctx, session, shared)
	for index, part := range batch.parts {
		partRequest := request
		partRequest.ArchivePath = archiveVirtualPath(part.provider.session.ID, "")
		partRequest.TargetPath = part.local.TargetDirectory
		partRequest.Workers = effectiveWorkers
		part.local.finishLater = func(entry plannedLocalEntry) bool { return shared.hold(part.local, entry, index+1) }
		if err := b.executeArchiveExtraction(ctx, session, partRequest, part); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (b *Browser) executeArchiveExtraction(ctx context.Context, session *fileOperationSession, request archiveExtractionRequest, plan *archiveExtractionPlan) error {
	if plan == nil || plan.local == nil || plan.provider == nil {
		return errors.New("archive extraction plan is unavailable")
	}
	defer plan.provider.Release()
	for _, entry := range plan.skipped {
		session.recordCopyUnreadable(entry)
	}
	if index := plan.provider.session.Index; index != nil && index.rejected.Total > 0 {
		session.addIssue(OperationIssue{
			Path: plan.provider.source.Path, Message: index.rejected.summary(),
			Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityWarning,
		})
	}
	openSource := b.archiveExtractionHooks.openSource
	if openSource == nil {
		openSource = b.openArchiveBrowseSourceFile
	}
	runtime := localCopyRuntime{
		ops: operationFileOps{
			policy: b.fileOpsPolicy, renameNoReplace: b.localCopyHooks.renameNoReplace,
			fileManagerNoReplace: b.localCopyHooks.fileManagerNoReplace,
		},
		hooks: b.localCopyHooks,
	}
	if !plan.local.TargetEndpoint.isRemote() {
		quarantine := plan.provider.session.Quarantine
		if quarantine.err != nil {
			return fmt.Errorf("inspect archive extraction source: %w", quarantine.err)
		}
		runtime.quarantine = quarantine.mark
	}

	var tarReader *tar.Reader
	var streamReader io.Reader
	var closeSource func() error
	switch plan.provider.source.Format.id {
	case archiveFormatZip:
		file, _, err := openSource(plan.provider.source)
		if err != nil {
			return fmt.Errorf("open archive extraction source: %w", err)
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("close archive extraction source before mutation: %w", err)
		}
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		if plan.provider.source.Format.id != archiveFormatTar && b.archiveExtractionHooks.beforeDecompress != nil {
			b.archiveExtractionHooks.beforeDecompress(plan.provider.source.Format.id)
		}
		var err error
		tarReader, _, closeSource, err = b.tarReaderForArchiveSource(ctx, plan.provider.source, nil, session.checkpoint, openSource)
		if err != nil {
			return fmt.Errorf("open archive extraction source: %w", err)
		}
	case archiveFormatGzip, archiveFormatZstd:
		if b.archiveExtractionHooks.beforeDecompress != nil {
			b.archiveExtractionHooks.beforeDecompress(plan.provider.source.Format.id)
		}
		var entryName string
		var err error
		streamReader, _, entryName, _, closeSource, err = b.streamReaderForArchiveBrowseSource(ctx, plan.provider.source, nil, openSource)
		if err != nil {
			return fmt.Errorf("open archive extraction source: %w", err)
		}
		if len(plan.local.Transfers) != 1 {
			_ = closeSource()
			return errors.New("stream archive extraction plan must contain one file")
		}
		node, err := plan.lookupNode(plan.local.Transfers[0])
		if err != nil || node.Path != entryName {
			_ = closeSource()
			return errors.New("stream archive extraction identity changed")
		}
	default:
		return fmt.Errorf("unsupported archive extraction format %s", plan.provider.source.Format.id)
	}
	if err := b.createTargetParents(ctx, session, plan.local.TargetParents, runtime.ops); err != nil {
		if closeSource != nil {
			_ = closeSource()
		}
		return err
	}
	createTarget := plan.local.CreateTargetDirectory
	if createTarget && plan.sharedRoot {
		// An earlier archive of this operation has usually created it.
		info, err := b.copyEndpointLstat(ctx, plan.local.TargetEndpoint, plan.local.TargetDirectory)
		createTarget = err != nil || !info.IsDir()
	}
	if createTarget {
		if err := session.checkpoint(ctx); err != nil {
			if closeSource != nil {
				_ = closeSource()
			}
			return err
		}
		if _, err := b.copyEndpointLstat(ctx, plan.local.TargetEndpoint, plan.local.TargetDirectory); !errors.Is(err, fs.ErrNotExist) {
			if closeSource != nil {
				_ = closeSource()
			}
			if err == nil {
				return errors.New("archive extraction target changed after planning")
			}
			return fmt.Errorf("revalidate archive extraction target: %w", redactCopyEndpointError(plan.local.TargetEndpoint, err))
		}
		if err := b.copyEndpointMkdir(ctx, plan.local.TargetEndpoint, plan.local.TargetDirectory, directoryPopulationMode(0), runtime.ops); err != nil {
			if closeSource != nil {
				_ = closeSource()
			}
			return fmt.Errorf("create archive extraction target: %w", redactCopyEndpointError(plan.local.TargetEndpoint, err))
		}
		// "Foo.app.zip" can extract to a folder that is itself the program.
		if err := session.markNewDirectory(runtime.quarantine, plan.local.TargetDirectory, runtime.ops, b.localCopyHooks.nativeExtendedAttributes); err != nil {
			if closeSource != nil {
				_ = closeSource()
			}
			return fmt.Errorf("create archive extraction target: %w", err)
		}
	}

	createdDirectories, blockedDirectories := b.createArchiveExtractionDirectories(ctx, session, runtime, plan.local)
	if err := ctx.Err(); err != nil {
		if closeSource != nil {
			_ = closeSource()
		}
		return err
	}

	switch plan.provider.source.Format.id {
	case archiveFormatZip:
		b.executeZipArchiveExtraction(ctx, session, request, runtime, plan, blockedDirectories, openSource)
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		entries := append(append([]plannedLocalEntry(nil), plan.local.Directories...), plan.local.Transfers...)
		pending := b.executeTarArchiveExtraction(ctx, session, runtime, plan, blockedDirectories, tarReader, entries)
		// Several hard links to one content: one more pass per extra link.
		for len(pending) > 0 && ctx.Err() == nil {
			if closeErr := closeSource(); closeErr != nil {
				closeSource = func() error { return nil }
				b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, closeErr)
				break
			}
			var openErr error
			tarReader, _, closeSource, openErr = b.tarReaderForArchiveSource(ctx, plan.provider.source, nil, session.checkpoint, openSource)
			if openErr != nil {
				closeSource = func() error { return nil }
				b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, openErr)
				break
			}
			waiting := len(pending)
			pending = b.executeTarArchiveExtraction(ctx, session, runtime, plan, blockedDirectories, tarReader, pending)
			if len(pending) >= waiting {
				break
			}
		}
		if closeErr := closeSource(); closeErr != nil && ctx.Err() == nil {
			session.addError(OperationIssue{
				Path: request.ArchivePath, Target: request.TargetPath,
				Message: fmt.Sprintf("close archive extraction source: %v", closeErr),
				Stage:   OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
			})
		}
	case archiveFormatGzip, archiveFormatZstd:
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Phase = FileOperationPhaseTransferring
			snapshot.Workers = []FileOperationWorkerSnapshot{{Index: 1}}
		})
		entry := plan.local.Transfers[0]
		if copyPathBelowBlocked(entry.TargetPath, blockedDirectories) {
			session.recordCopySkip(entry, "Parent destination directory is unavailable.")
			_ = closeSource()
		} else {
			node, _ := plan.lookupNode(entry)
			b.executeArchiveExtractionRegular(ctx, session, runtime, entry, node, 0, plan.local.localFinalRoots[0], newArchiveExactSizeReader(streamReader, node.Size), closeSource)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.finalizeArchiveExtractionDirectories(ctx, session, runtime, plan.local, createdDirectories)
	return ctx.Err()
}

func (b *Browser) createArchiveExtractionDirectories(ctx context.Context, session *fileOperationSession, runtime localCopyRuntime, plan *fileOperationPlan) (map[string]plannedLocalEntry, map[string]struct{}) {
	created := make(map[string]plannedLocalEntry)
	blocked := make(map[string]struct{})
	session.update(func(snapshot *FileOperationSnapshot) { snapshot.Phase = FileOperationPhaseCreatingDirectories })
	for _, entry := range plan.Directories {
		if session.checkpoint(ctx) != nil {
			break
		}
		if copyPathBlockedBy(entry.TargetPath, blocked) {
			session.recordCopySkip(entry, "Parent destination directory is unavailable.")
			continue
		}
		if entry.Action == plannedSkipIncompatible {
			blocked[entry.TargetPath] = struct{}{}
			session.recordCopySkip(entry, "A file or symlink already exists where a directory is required.")
			continue
		}
		info, err := b.copyEndpointLstat(ctx, entry.Target, entry.TargetPath)
		switch {
		case err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0:
			session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.CompletedDirs++ })
		case err == nil:
			blocked[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, errors.New("destination changed to an incompatible entry"))
		case errors.Is(err, fs.ErrNotExist):
			if err := b.copyEndpointMkdir(ctx, entry.Target, entry.TargetPath, directoryPopulationMode(entry.Info.Mode()), runtime.ops); err != nil {
				if directoryExistsAfterMkdirFailure(b.copyEndpointLstat(ctx, entry.Target, entry.TargetPath)) {
					session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.CompletedDirs++ })
					continue
				}
				blocked[entry.TargetPath] = struct{}{}
				session.recordCopyFailure(entry, fmt.Errorf("create directory: %w", redactCopyEndpointError(entry.Target, err)))
				continue
			}
			if err := session.markNewDirectory(runtime.quarantine, entry.TargetPath, runtime.ops, b.localCopyHooks.nativeExtendedAttributes); err != nil {
				blocked[entry.TargetPath] = struct{}{}
				session.recordCopyFailure(entry, fmt.Errorf("create directory: %w", err))
				continue
			}
			created[entry.TargetPath] = entry
			session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.CompletedDirs++ })
		default:
			blocked[entry.TargetPath] = struct{}{}
			session.recordCopyFailure(entry, fmt.Errorf("inspect destination directory: %w", redactCopyEndpointError(entry.Target, err)))
		}
	}
	return created, blocked
}

func (b *Browser) executeZipArchiveExtraction(ctx context.Context, session *fileOperationSession, request archiveExtractionRequest, runtime localCopyRuntime, plan *archiveExtractionPlan, blocked map[string]struct{}, openSource archiveBrowseSourceOpener) {
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseTransferring
		snapshot.Workers = make([]FileOperationWorkerSnapshot, snapshot.EffectiveWorkers)
		for index := range snapshot.Workers {
			snapshot.Workers[index].Index = index + 1
		}
	})
	jobs := make(chan plannedLocalEntry)
	var workers sync.WaitGroup
	effectiveWorkers := request.Workers
	if plan.local.UsesSFTP && effectiveWorkers > fileOperationSFTPWorkerLimit {
		effectiveWorkers = fileOperationSFTPWorkerLimit
	}
	for workerIndex := 0; workerIndex < effectiveWorkers; workerIndex++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			for entry := range jobs {
				if ctx.Err() != nil {
					return
				}
				if copyPathBelowBlocked(entry.TargetPath, blocked) {
					session.recordCopySkip(entry, "Parent destination directory is unavailable.")
					continue
				}
				node, err := plan.lookupNode(entry)
				if err != nil {
					session.recordCopyFailure(entry, err)
					continue
				}
				if node.Kind == FileKindSymlink {
					b.executeArchiveExtractionSymlink(ctx, session, runtime, entry, index, plan.local.localFinalRoots[0])
					continue
				}
				reader, err := b.openZipEntryReaderWithOpener(plan.provider.source, node, openSource)
				if err != nil {
					session.recordCopyFailure(entry, fmt.Errorf("open archive entry: %w", err))
					continue
				}
				b.executeArchiveExtractionRegular(ctx, session, runtime, entry, node, index, plan.local.localFinalRoots[0], reader, reader.Close)
			}
		}(workerIndex)
	}
sendLoop:
	for _, entry := range plan.local.Transfers {
		if session.checkpoint(ctx) != nil {
			break
		}
		select {
		case jobs <- entry:
		case <-ctx.Done():
			break sendLoop
		}
	}
	close(jobs)
	workers.Wait()
}

// archiveHardLinkBufferBytes: hard links to a content up to this size are all
// written in the pass that reads it; a larger one costs a pass per link.
const archiveHardLinkBufferBytes = 16 * 1024 * 1024

// executeTarArchiveExtraction serves entries from one pass over the archive
// and returns the hard links that still wait for their content: the stream
// gives each content once, so a pass serves one entry per content. The caller
// runs further passes for the rest.
func (b *Browser) executeTarArchiveExtraction(ctx context.Context, session *fileOperationSession, runtime localCopyRuntime, plan *archiveExtractionPlan, blocked map[string]struct{}, reader *tar.Reader, entries []plannedLocalEntry) (pending []plannedLocalEntry) {
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseTransferring
		snapshot.Workers = []FileOperationWorkerSnapshot{{Index: 1}}
	})
	// byContent maps the ordinal of a header to the entries that need it:
	// the entry itself and hard links to it.
	byContent := make(map[uint64][]plannedLocalEntry)
	for _, entry := range entries {
		node, err := plan.lookupNode(entry)
		if err != nil || node.TarOrdinal == 0 {
			continue
		}
		if node.LinkOrdinal != 0 {
			byContent[node.LinkOrdinal] = append(byContent[node.LinkOrdinal], entry)
		} else {
			byContent[node.TarOrdinal] = append([]plannedLocalEntry{entry}, byContent[node.TarOrdinal]...)
		}
	}
	var ordinal uint64
	for {
		if err := session.checkpoint(ctx); err != nil {
			return nil
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, err)
			return nil
		}
		ordinal++
		waiting, selected := byContent[ordinal]
		if !selected {
			continue
		}
		delete(byContent, ordinal)
		entry := waiting[0]
		node, lookupErr := plan.lookupNode(entry)
		if lookupErr != nil {
			session.recordCopyFailure(entry, lookupErr)
			return nil
		}
		if node.LinkOrdinal != 0 {
			if (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || header.Size != node.Size {
				session.recordCopyFailure(entry, errors.New("archive entry identity changed after planning"))
				return nil
			}
		} else {
			entryPath, _, pathErr := normalizeArchiveBrowseEntryName(header.Name)
			if pathErr != nil || entryPath != node.Path || !archiveTarHeaderMatchesNode(header, node) {
				session.recordCopyFailure(entry, errors.New("archive entry identity changed after planning"))
				return nil
			}
		}
		if len(waiting) > 1 && node.Kind == FileKindRegular && header.Size <= archiveHardLinkBufferBytes {
			// Hard links to a small content: read it once, write each copy.
			content := make([]byte, header.Size)
			if _, err := io.ReadFull(reader, content); err != nil {
				b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, err)
				return nil
			}
			for _, copyEntry := range waiting {
				copyNode, err := plan.lookupNode(copyEntry)
				if err != nil || copyNode.Size != header.Size {
					session.recordCopyFailure(copyEntry, errors.New("archive entry identity changed after planning"))
					continue
				}
				if copyPathBelowBlocked(copyEntry.TargetPath, blocked) {
					session.recordCopySkip(copyEntry, "Parent destination directory is unavailable.")
					continue
				}
				b.executeArchiveExtractionRegular(ctx, session, runtime, copyEntry, copyNode, 0, plan.local.localFinalRoots[0], newArchiveExactSizeReader(bytes.NewReader(content), copyNode.Size), nil)
				if ctx.Err() != nil {
					return nil
				}
			}
			continue
		}
		// A larger content is served once per pass.
		pending = append(pending, waiting[1:]...)
		switch node.Kind {
		case FileKindDirectory:
			continue
		case FileKindSymlink:
			if copyPathBelowBlocked(entry.TargetPath, blocked) {
				session.recordCopySkip(entry, "Parent destination directory is unavailable.")
				continue
			}
			b.executeArchiveExtractionSymlink(ctx, session, runtime, entry, 0, plan.local.localFinalRoots[0])
		case FileKindRegular:
			if copyPathBelowBlocked(entry.TargetPath, blocked) {
				session.recordCopySkip(entry, "Parent destination directory is unavailable.")
				if _, err := io.Copy(io.Discard, reader); err != nil {
					b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, err)
					return nil
				}
				continue
			}
			b.executeArchiveExtractionRegular(ctx, session, runtime, entry, node, 0, plan.local.localFinalRoots[0], newArchiveExactSizeReader(reader, node.Size), nil)
			if ctx.Err() != nil {
				return nil
			}
			if _, err := io.Copy(io.Discard, reader); err != nil {
				b.recordArchiveExtractionSequenceFailure(session, plan.provider.source.Path, plan.local.TargetDirectory, err)
				return nil
			}
		}
	}
	for _, waiting := range byContent {
		for _, entry := range waiting {
			session.recordCopyFailure(entry, errors.New("planned archive entry was not found during sequential extraction"))
		}
	}
	return pending
}

func archiveTarHeaderMatchesNode(header *tar.Header, node *archiveBrowseNode) bool {
	if header == nil || node == nil {
		return false
	}
	switch node.Kind {
	case FileKindDirectory:
		return header.Typeflag == tar.TypeDir || ((header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA) && header.Size == 0 && strings.HasSuffix(header.Name, "/"))
	case FileKindRegular:
		return (header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA) && header.Size == node.Size
	case FileKindSymlink:
		return header.Typeflag == tar.TypeSymlink && header.Linkname == node.LinkTarget
	default:
		return false
	}
}

func (b *Browser) executeArchiveExtractionRegular(ctx context.Context, session *fileOperationSession, runtime localCopyRuntime, entry plannedLocalEntry, node *archiveBrowseNode, workerIndex int, finalRoot string, reader io.Reader, closeReader func() error) {
	if entry.Action == plannedSkipExisting {
		session.recordExpectedCopySkip(entry)
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	if entry.Action == plannedSkipSameName {
		session.recordCopySkip(entry, entry.Problem)
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	if entry.Action == plannedSkipIncompatible {
		session.recordCopySkip(entry, entry.incompatibleMessage())
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	if entry.Action == plannedSkipOverwriteUnavailable {
		session.recordCopySkip(entry, "SFTP server cannot safely replace an existing item.")
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	if node == nil || node.Kind != FileKindRegular {
		session.recordCopyFailure(entry, errors.New("archive extraction entry is not a regular file"))
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	if session.verifyRefused(entry.Target) {
		session.recordVerifyFailure(entry, errVerifyNotSent)
		if closeReader != nil {
			_ = closeReader()
		}
		return
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Workers[workerIndex] = FileOperationWorkerSnapshot{
			Index: workerIndex + 1, SourcePath: entry.SourcePath, TargetPath: entry.TargetPath, BytesTotal: node.Size,
		}
	})
	defer session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Workers[workerIndex] = FileOperationWorkerSnapshot{Index: workerIndex + 1}
	})

	target, temp, tempPath, err := b.createCopyTempFile(ctx, entry, runtime.ops)
	if err != nil {
		if closeReader != nil {
			_ = closeReader()
		}
		session.recordCopyFailure(entry, fmt.Errorf("create staged file: %w", redactCopyEndpointError(entry.Target, err)))
		return
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		cleanupCtx := context.WithoutCancel(ctx)
		if err := b.removeCopyEndpoint(cleanupCtx, temp, tempPath, runtime.ops); err != nil && !errors.Is(err, fs.ErrNotExist) {
			session.addIssue(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath,
				Message: "Temporary extraction cleanup failed.", Stage: OperationFailureStageCleanup,
				Severity: OperationFailureSeverityWarning,
			})
		}
	}()
	if err := validateLocalTempSibling(entry, finalRoot, temp, tempPath); err != nil {
		_ = target.Close()
		if closeReader != nil {
			_ = closeReader()
		}
		session.recordCopyFailure(entry, err)
		return
	}
	if b.archiveExtractionHooks.beforeCopy != nil {
		b.archiveExtractionHooks.beforeCopy(entry, session.limiter)
	}
	var limiters []streamcopy.Limiter
	if session.limiter != nil {
		limiters = []streamcopy.Limiter{session.limiter}
	}
	destination, writtenDigest := session.verifyDestination(target)
	written, copyErr := streamcopy.Copy(ctx, destination, reader, streamcopy.Options{
		BufferSize: localCopyBufferSize,
		BeforeChunk: func(ctx context.Context) error {
			if b.archiveExtractionHooks.beforeCheckpoint != nil {
				b.archiveExtractionHooks.beforeCheckpoint()
			}
			return session.checkpoint(ctx)
		},
		Limiters: limiters,
		OnProgress: func(progress streamcopy.Progress) {
			session.addTransferredBytes(progress.DeltaBytes, progress.At)
			session.update(func(snapshot *FileOperationSnapshot) {
				snapshot.Workers[workerIndex].BytesCompleted = progress.BytesWritten
			})
		},
		Now: session.now,
	})
	var syncErr error
	if copyErr == nil && !entry.Target.isRemote() {
		syncErr = session.markQuarantine(runtime.quarantine, target, tempPath, runtime.ops, b.localCopyHooks.nativeExtendedAttributes)
		if syncErr == nil {
			syncErr = session.syncStaged(target, tempPath, runtime.ops)
		}
	}
	stagedInfo := verifyHandleInfo(target)
	closeTargetErr := errors.Join(syncErr, target.Close())
	var closeSourceErr error
	if closeReader != nil {
		closeSourceErr = closeReader()
	}
	if copyErr != nil || closeTargetErr != nil || closeSourceErr != nil {
		session.recordCopyFailure(entry, fmt.Errorf("extract data: %w", redactCopyTransferError(entry, errors.Join(copyErr, closeTargetErr, closeSourceErr))))
		return
	}
	if written != node.Size {
		session.recordCopyFailure(entry, fmt.Errorf("extract data: expected %d bytes, wrote %d", node.Size, written))
		return
	}
	if err := session.verifyReadBack(ctx, writtenDigest, written, workerIndex, func() (io.ReadCloser, error) {
		return openVerifyReadBack(ctx, temp, tempPath, stagedInfo, runtime.ops, b.localCopyHooks.beforeVerifyReadBack)
	}); err != nil {
		if ctx.Err() == nil {
			session.noteVerifyRefused(entry.Target, err)
			session.recordVerifyFailure(entry, redactCopyEndpointError(entry.Target, err))
		}
		return
	}
	if err := b.applyCopyEndpointMetadata(ctx, entry, temp, tempPath, runtime.ops); err != nil {
		session.recordCopyFailure(entry, redactCopyEndpointError(entry.Target, err))
		return
	}
	if err := session.checkpoint(ctx); err != nil {
		return
	}
	removeSidecar := func(string) {}
	if !entry.Target.isRemote() {
		removeSidecar = session.watchSidecar(runtime.ops, entry.TargetPath, b.localCopyHooks.nativeExtendedAttributes)
	}
	var commitErr error
	if entry.Target.isRemote() && entry.Action == plannedOverwrite {
		var warning string
		warning, commitErr = replaceRemote(ctx, entry.Target.Session, temp.RemotePath, entry.Target.RemotePath, entry.ViaBackup)
		if warning != "" {
			session.addCopyWarning(entry, errors.New(warning))
		}
	} else if entry.Target.isRemote() {
		commitErr = entry.Target.Session.RenameNoReplace(ctx, temp.RemotePath, entry.Target.RemotePath)
	} else if entry.Action == plannedOverwrite {
		commitErr = runtime.commitReplace(tempPath, entry.TargetPath)
	} else {
		commitErr = commitKeepBothLocal(runtime.ops, tempPath, &entry)
	}
	if commitErr != nil {
		session.recordCopyFailure(entry, fmt.Errorf("commit staged item: %w", redactCopyEndpointError(entry.Target, commitErr)))
		return
	}
	removeSidecar(entry.TargetPath)
	committed = true
	session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.CompletedFiles++ })
}

func (b *Browser) executeArchiveExtractionSymlink(ctx context.Context, session *fileOperationSession, runtime localCopyRuntime, entry plannedLocalEntry, workerIndex int, finalRoot string) {
	if entry.Action == plannedSkipExisting {
		session.recordExpectedCopySkip(entry)
		return
	}
	if entry.Action == plannedSkipSameName {
		session.recordCopySkip(entry, entry.Problem)
		return
	}
	if entry.Action == plannedSkipIncompatible {
		session.recordCopySkip(entry, entry.incompatibleMessage())
		return
	}
	if entry.Action == plannedSkipOverwriteUnavailable {
		session.recordCopySkip(entry, "SFTP server cannot safely replace an existing item.")
		return
	}
	if err := session.checkpoint(ctx); err != nil {
		return
	}
	temp, tempPath, err := b.createCopyTempSymlink(ctx, entry, runtime.ops)
	if err != nil {
		session.recordCopyFailure(entry, fmt.Errorf("create staged symlink: %w", redactCopyEndpointError(entry.Target, err)))
		return
	}
	committed := false
	defer func() {
		if !committed {
			_ = b.removeCopyEndpoint(context.WithoutCancel(ctx), temp, tempPath, runtime.ops)
		}
	}()
	if err := validateLocalTempSibling(entry, finalRoot, temp, tempPath); err != nil {
		session.recordCopyFailure(entry, err)
		return
	}
	if !entry.Target.isRemote() {
		if err := session.verifyStagedSymlink(runtime.ops, tempPath, entry.LinkTarget); err != nil {
			session.recordVerifyFailure(entry, err)
			return
		}
	}
	if err := session.checkpoint(ctx); err != nil {
		return
	}
	if entry.Target.isRemote() && entry.Action == plannedOverwrite {
		var warning string
		warning, err = replaceRemote(ctx, entry.Target.Session, temp.RemotePath, entry.Target.RemotePath, entry.ViaBackup)
		if warning != "" {
			session.addCopyWarning(entry, errors.New(warning))
		}
	} else if entry.Target.isRemote() {
		err = entry.Target.Session.RenameNoReplace(ctx, temp.RemotePath, entry.Target.RemotePath)
	} else if entry.Action == plannedOverwrite {
		err = runtime.commitReplace(tempPath, entry.TargetPath)
	} else {
		err = commitKeepBothLocal(runtime.ops, tempPath, &entry)
	}
	if err != nil {
		session.recordCopyFailure(entry, fmt.Errorf("commit staged symlink: %w", redactCopyEndpointError(entry.Target, err)))
		return
	}
	committed = true
	session.update(func(snapshot *FileOperationSnapshot) { snapshot.Progress.CompletedFiles++ })
	_ = workerIndex
}

func (b *Browser) finalizeArchiveExtractionDirectories(ctx context.Context, session *fileOperationSession, runtime localCopyRuntime, plan *fileOperationPlan, created map[string]plannedLocalEntry) {
	session.update(func(snapshot *FileOperationSnapshot) { snapshot.Phase = FileOperationPhaseFinalizingMetadata })
	for _, entry := range plan.DirectoryMetadata {
		if _, ok := created[entry.TargetPath]; !ok {
			continue
		}
		if plan.finishLater != nil && plan.finishLater(entry) {
			continue
		}
		if session.checkpoint(ctx) != nil {
			return
		}
		if err := b.applyCopyEndpointMetadata(ctx, entry, entry.Target, entry.TargetPath, runtime.ops); err != nil {
			session.addError(OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath, Message: redactCopyEndpointError(entry.Target, err).Error(),
				Stage: OperationFailureStageWriteTarget, Severity: OperationFailureSeverityError,
			})
		}
	}
}

func (plan *archiveExtractionPlan) lookupNode(entry plannedLocalEntry) (*archiveBrowseNode, error) {
	entryID := plan.entryIDs[entry.SourcePath]
	if entryID == 0 {
		return nil, errors.New("archive extraction entry identity is unavailable")
	}
	node, found, err := plan.provider.session.Index.lookupID(entryID)
	if err != nil {
		return nil, err
	}
	parts, ok := parseArchiveVirtualPath(entry.SourcePath)
	if !found || !ok || parts.SessionID != plan.provider.session.ID || node.Path != parts.EntryPath {
		return nil, errors.New("archive extraction entry identity changed after planning")
	}
	return node, nil
}

func (b *Browser) recordArchiveExtractionSequenceFailure(session *fileOperationSession, source, target string, err error) {
	session.addError(OperationIssue{
		Path: source, Target: target, Message: fmt.Sprintf("read archive extraction sequence: %v", err),
		Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
	})
}

func (b *Browser) indexStreamArchiveBrowseSource(ctx context.Context, source *archiveBrowseSource, progress *archiveBrowseIndexOperation) (resultIndex *archiveBrowseIndex, resultErr error) {
	reader, identity, entryName, modTime, closeReader, err := b.streamReaderForArchiveBrowseSource(ctx, *source, progress, b.openArchiveBrowseSourceFile)
	if err != nil {
		return nil, err
	}
	closed := false
	source.Identity = identity
	defer func() {
		if !closed {
			resultErr = errors.Join(resultErr, archiveBrowseOptionalStorageError("close source", closeReader()))
		}
	}()
	builder, err := b.newArchiveBrowseIndex(ctx, progress)
	if err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			resultErr = errors.Join(resultErr, builder.abort(b.archiveBrowseTempStore))
		}
	}()
	// Sizing decompresses the whole stream; keep it cancelable even without a
	// progress operation (direct extraction planning).
	// A single compressed stream gets the same expansion limit as a
	// compressed TAR while it is sized.
	if limit := b.archiveWorkLimitBytes(*source); limit > 0 {
		limited := newArchiveBrowseExpandedByteReader(reader, limit)
		limited.onLimit = b.archiveWorkLimitQuestion(ctx, source, progress)
		reader = limited
	}
	cancelable := &archiveBeforeReadReader{ctx: ctx, reader: reader, beforeRead: func(ctx context.Context) error { return ctx.Err() }}
	size, err := io.CopyBuffer(io.Discard, cancelable, make([]byte, archiveBrowseStageBufferBytes))
	if err != nil {
		return nil, err
	}
	if err := builder.add(entryName, FileKindRegular, size, 0o644, modTime, ""); err != nil {
		return nil, err
	}
	if progress != nil {
		progress.incrementEntry()
	}
	closeErr := closeReader()
	closed = true
	if closeErr != nil {
		return nil, closeErr
	}
	index, err := builder.finish(b.archiveBrowseTempStore)
	finished = true
	if err != nil {
		return nil, err
	}
	return index, nil
}

func (b *Browser) streamReaderForArchiveBrowseSource(ctx context.Context, source archiveBrowseSource, progress *archiveBrowseIndexOperation, openSource archiveBrowseSourceOpener) (io.Reader, os.FileInfo, string, time.Time, func() error, error) {
	if openSource == nil {
		openSource = b.openArchiveBrowseSourceFile
	}
	file, identity, err := openSource(source)
	if err != nil {
		return nil, nil, "", time.Time{}, func() error { return nil }, err
	}
	var reader io.Reader = file
	if progress != nil {
		reader = newArchiveBrowseProgressReader(ctx, reader, source.Path, source.Size, progress)
	}
	closers := []io.Closer{file}
	headerName := ""
	modTime := time.Time{}
	switch source.Format.id {
	case archiveFormatGzip:
		gzipReader, err := gzip.NewReader(reader)
		if err != nil {
			_ = file.Close()
			return nil, nil, "", time.Time{}, func() error { return nil }, err
		}
		headerName = gzipReader.Name
		modTime = gzipReader.ModTime
		closers = append([]io.Closer{gzipReader}, closers...)
		reader = gzipReader
	case archiveFormatZstd:
		zstdReader := zstd.NewReader(reader)
		closers = append([]io.Closer{zstdReader}, closers...)
		reader = zstdReader
	default:
		_ = file.Close()
		return nil, nil, "", time.Time{}, func() error { return nil }, fmt.Errorf("unsupported stream archive format %s", source.Format.id)
	}
	entryName, err := streamArchiveEntryName(source, headerName)
	if err != nil {
		_ = closeAll(closers)
		return nil, nil, "", time.Time{}, func() error { return nil }, err
	}
	return reader, identity, entryName, modTime, func() error { return closeAll(closers) }, nil
}

func streamArchiveEntryName(source archiveBrowseSource, headerName string) (string, error) {
	// A stored name with a folder part contributes its base name.
	name := strings.TrimSpace(headerName)
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = strings.TrimSpace(name[index+1:])
	}
	if name == "." || name == ".." {
		name = ""
	}
	if name == "" {
		name = filepath.Base(source.Name)
		lower := strings.ToLower(name)
		for _, suffix := range archiveSuffixes(source.Format) {
			if strings.HasSuffix(lower, strings.ToLower(suffix)) {
				name = name[:len(name)-len(suffix)]
				break
			}
		}
	}
	normalized, isDir, err := normalizeArchiveBrowseEntryName(name)
	if err != nil || isDir || strings.Contains(normalized, "/") {
		return "", fmt.Errorf("unsafe stream archive entry name: %s", name)
	}
	return normalized, nil
}

type archiveExactSizeReader struct {
	reader    io.Reader
	expected  int64
	readBytes int64
	terminal  error
}

func newArchiveExactSizeReader(reader io.Reader, expected int64) io.Reader {
	return &archiveExactSizeReader{reader: reader, expected: expected}
}

func (r *archiveExactSizeReader) Read(buffer []byte) (int, error) {
	if r.terminal != nil {
		return 0, r.terminal
	}
	if r.readBytes == r.expected {
		var probe [1]byte
		n, err := r.reader.Read(probe[:])
		if n > 0 {
			r.terminal = errors.New("archive entry exceeds indexed uncompressed size")
			return 0, r.terminal
		}
		if err == nil {
			return 0, nil
		}
		if errors.Is(err, io.EOF) {
			r.terminal = io.EOF
			return 0, io.EOF
		}
		r.terminal = err
		return 0, err
	}
	remaining := r.expected - r.readBytes
	if int64(len(buffer)) > remaining {
		buffer = buffer[:remaining]
	}
	n, err := r.reader.Read(buffer)
	r.readBytes += int64(n)
	if errors.Is(err, io.EOF) && r.readBytes != r.expected {
		r.terminal = fmt.Errorf("archive entry ended at %d bytes; expected %d", r.readBytes, r.expected)
		return n, r.terminal
	}
	if err != nil {
		r.terminal = err
	}
	return n, err
}
