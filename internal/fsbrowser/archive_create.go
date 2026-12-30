package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/DataDog/zstd"
	"github.com/Dri0m/rizek-commander/internal/streamcopy"
)

type ArchiveCreationRequest struct {
	Source           OperationSourceInput  `json:"source"`
	TargetPath       string                `json:"targetPath"`
	Format           string                `json:"format"`
	CompressionLevel string                `json:"compressionLevel"`
	ConflictPolicy   FileConflictPolicy    `json:"conflictPolicy"`
	SkipMacOSClutter bool                  `json:"skipMacOSClutter"`
	SeparateArchives bool                  `json:"separateArchives"`
	SpeedLimitBytes  int64                 `json:"speedLimitBytes"`
	Queue            FileOperationQueueID  `json:"queue"`
	Behavior         FileOperationBehavior `json:"behavior"`
}

const archiveCreationFinalizingMessage = "Finalizing archive..."
const archiveCreationCheckingMessage = "Checking archive..."

type archiveCreationHooks struct {
	afterPlan             func()
	beforeSourceOpen      func(string)
	beforeCheckpoint      func()
	wrapSource            func(io.ReadCloser) io.ReadCloser
	wrapDestination       func(io.WriteCloser) io.WriteCloser
	writerCloseError      error
	compressorCloseError  error
	destinationCloseError error
}

type archiveCreationEntry struct {
	plannedLocalEntry
	ArchivePath string
}

// archiveCreationOutput is one archive file written by a creation operation.
// A normal request has one output; SeparateArchives has one per source root.
type archiveCreationOutput struct {
	Entries []archiveCreationEntry
	Totals  FileOperationTotals
	Target  *plannedLocalEntry
}

// archiveTargetViaBackup reports whether an Overwrite of this output was
// planned as the non-atomic replacement.
func (output *archiveCreationOutput) viaBackup() bool {
	return output.Target.ViaBackup
}

type archiveCreationPlan struct {
	Outputs []*archiveCreationOutput
	// Targets holds the Target of every output, so existing archives and
	// archives with one name are resolved like the targets of a Copy.
	Targets fileOperationPlan
	// TargetParents are the missing ancestors of the one archive target.
	TargetParents   []plannedTargetParent
	Totals          FileOperationTotals
	ConflictSummary *FileOperationConflictSummary
	Format          archiveFormatInfo
	Compression     string
	// Unreadable lists inputs left out of the archive because they could not
	// be read (only with the skip setting); UnreadableCount includes the ones
	// beyond planningIssueLimit.
	Unreadable      []OperationIssue
	UnreadableCount int64
}

func (plan *archiveCreationPlan) addUnreadable(sourcePath string, message string) {
	plan.UnreadableCount++
	if len(plan.Unreadable) < planningIssueLimit {
		plan.Unreadable = append(plan.Unreadable, OperationIssue{
			Path: sourcePath, Message: message,
			Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
		})
	}
}

type archiveCreationSourceRoot struct {
	Leaf     string
	Endpoint plannedCopyEndpoint
	Display  string
	Info     os.FileInfo
}

type archiveCreationWriter struct {
	format          archiveFormatInfo
	compression     string
	zipWriter       *zip.Writer
	tarWriter       *tar.Writer
	streamWriter    io.Writer
	closeWriter     func() error
	closeCompressor func() error
	destination     io.WriteCloser
	hooks           archiveCreationHooks
}

func (b *Browser) StartArchiveCreation(request ArchiveCreationRequest) (FileOperationSnapshot, error) {
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if request.SpeedLimitBytes < 0 || request.SpeedLimitBytes > fileOperationSpeedLimitMax {
		return FileOperationSnapshot{}, errors.New("archive creation speed limit is out of range")
	}
	// A new archive has no meaningful age to compare with an existing one.
	if !validFileConflictPolicy(request.ConflictPolicy) || request.ConflictPolicy == FileConflictOverwriteOlder {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported archive creation conflict policy %q", request.ConflictPolicy)
	}
	behavior, behaviorErr := normalizeFileOperationBehavior(FileOperationCreate, request.Behavior)
	if behaviorErr != nil {
		return FileOperationSnapshot{}, behaviorErr
	}
	request.Behavior = behavior
	format, err := archiveCreationFormat(request.Format, request.TargetPath, request.SeparateArchives)
	if err != nil {
		return FileOperationSnapshot{}, err
	}
	compression, err := normalizeArchiveCreationCompression(format, request.CompressionLevel)
	if err != nil {
		return FileOperationSnapshot{}, err
	}
	target, targetDisplay, err := b.resolveCopyEndpoint(TrimPathStart(request.TargetPath))
	if err != nil {
		return FileOperationSnapshot{}, fmt.Errorf("resolve archive target: %w", err)
	}
	request.TargetPath = targetDisplay
	request.Format = format.id
	request.CompressionLevel = compression

	return b.startFileOperation(fileOperationStart{
		Kind: FileOperationCreate, Queue: request.Queue, Behavior: request.Behavior,
		RequestedWorkers: 1, EffectiveWorkers: 1,
		SpeedLimitBytes: request.SpeedLimitBytes, Source: request.Source,
		TargetPath: request.TargetPath, TargetIsDirectory: request.SeparateArchives,
		ArchiveFormat: request.Format,
		Prepare: func(ctx context.Context, session *fileOperationSession) error {
			return b.prepareArchiveCreation(ctx, session, request, target, format)
		},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			return b.executeArchiveCreation(ctx, session)
		},
	})
}

func archiveCreationFormat(requested string, targetPath string, targetIsDirectory bool) (archiveFormatInfo, error) {
	id := normalizeArchiveFormatID(requested)
	var selected archiveFormatInfo
	for _, candidate := range archiveFormats {
		if candidate.id == id {
			selected = candidate
			break
		}
	}
	if selected.id == "" {
		return archiveFormatInfo{}, fmt.Errorf("unsupported archive creation format %q", requested)
	}
	if targetIsDirectory {
		return selected, nil
	}
	formatPath := targetPath
	if _, remotePath, err := decodeRemotePath(targetPath); err == nil {
		formatPath = remotePath
	}
	detected, err := detectArchiveFormat(formatPath)
	if err != nil || detected.id != selected.id {
		return archiveFormatInfo{}, fmt.Errorf("archive target extension does not match %s", selected.id)
	}
	return selected, nil
}

func normalizeArchiveCreationCompression(format archiveFormatInfo, value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		value = defaultArchiveCompressionLevel(format.id)
	}
	allowed := map[string]bool{}
	for _, capability := range archiveCompressionLevelCapabilities(format) {
		allowed[capability.Value] = true
	}
	if !allowed[value] {
		return "", fmt.Errorf("unsupported %s compression preset %q", format.id, value)
	}
	return value, nil
}

func (b *Browser) prepareArchiveCreation(ctx context.Context, session *fileOperationSession, request ArchiveCreationRequest, target plannedCopyEndpoint, format archiveFormatInfo) error {
	plan, err := b.buildArchiveCreationPlan(ctx, request, session.provider, target, format)
	if err != nil {
		return err
	}
	session.mu.Lock()
	session.archiveCreatePlan = plan
	session.snapshotValue.Totals = plan.Totals
	session.snapshotValue.Conflicts = cloneFileOperationSnapshot(FileOperationSnapshot{Conflicts: plan.ConflictSummary}).Conflicts
	if request.ConflictPolicy == FileConflictAsk && plan.ConflictSummary != nil {
		session.snapshotValue.Status = FileOperationStatusWaitingConflict
		session.snapshotValue.Message = "Resolve name conflicts."
		session.snapshotValue.HadUserPrompt = true
		session.conflictReady = make(chan FileConflictResolution, 1)
		ready := session.conflictReady
		session.snapshotValue.Revision++
		session.mu.Unlock()
		if b.archiveCreationHooks.afterPlan != nil {
			b.archiveCreationHooks.afterPlan()
		}
		select {
		case resolution := <-ready:
			if resolution == ResolveFileConflictCancel {
				return context.Canceled
			}
			if resolution == ResolveFileConflictOverwriteOlder {
				return errors.New("unsupported archive creation conflict resolution")
			}
			applyConflictPolicies(FileConflictPolicy(resolution), b.conflictTargetExists(ctx), &plan.Targets)
			plan.ConflictSummary = nil
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	session.snapshotValue.Conflicts = nil
	session.snapshotValue.Revision++
	session.mu.Unlock()
	if b.archiveCreationHooks.afterPlan != nil {
		b.archiveCreationHooks.afterPlan()
	}
	return nil
}

func (b *Browser) buildArchiveCreationPlan(ctx context.Context, request ArchiveCreationRequest, provider operationSourceProvider, target plannedCopyEndpoint, format archiveFormatInfo) (*archiveCreationPlan, error) {
	if provider == nil {
		return nil, errors.New("archive creation source selection is unavailable")
	}
	if provider.Summary().Capabilities.HasArchive {
		return nil, errors.New("opened archives cannot be archive creation sources")
	}
	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return errors.New("opened archives cannot be archive creation sources")
		}
		if _, _, err := decodeRemotePath(source.Path); err != nil {
			clean, cleanErr := cleanAbsolutePath(source.Path)
			if cleanErr != nil {
				return fmt.Errorf("resolve archive source: %w", cleanErr)
			}
			source.Path = clean
		}
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("archive creation source selection is empty")
	}

	plan := &archiveCreationPlan{Format: format, Compression: request.CompressionLevel}
	roots := make([]archiveCreationSourceRoot, 0, len(sources))
	seenNames := make(map[string]struct{})
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		leaf, err := operationCopySourceLeaf(source)
		if err != nil {
			return nil, err
		}
		if _, err := remoteProviderChild("/", leaf); err != nil {
			return nil, errors.New("archive source has no safe top-level name")
		}
		if _, duplicate := seenNames[leaf]; duplicate && !request.SeparateArchives {
			return nil, fmt.Errorf("multiple archive sources resolve to the same top-level name %q", leaf)
		}
		seenNames[leaf] = struct{}{}
		sourceEndpoint, sourceDisplay, err := b.resolveCopyEndpoint(source.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve archive source: %w", err)
		}
		info, err := b.copyEndpointLstat(ctx, sourceEndpoint, sourceDisplay)
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, sourceEndpoint, request.Behavior, err) {
				return nil, fmt.Errorf("inspect archive source %s: %w", sourceDisplay, redactCopyEndpointError(sourceEndpoint, err))
			}
			plan.addUnreadable(sourceDisplay, unreadableSourceMessage(sourceEndpoint, err))
			continue
		}
		roots = append(roots, archiveCreationSourceRoot{Leaf: leaf, Endpoint: sourceEndpoint, Display: sourceDisplay, Info: info})
	}
	if len(roots) == 0 {
		return nil, errors.New("none of the archive sources could be read")
	}

	targetDisplay := copyEndpointDisplay(target, request.TargetPath)
	var targetDirInfo os.FileInfo
	var err error
	if request.SeparateArchives {
		info, err := b.copyEndpointStat(ctx, target, targetDisplay)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("archive target folder must already exist: %s", targetDisplay)
		}
		targetDirInfo = info
		for index, root := range roots {
			outputTarget, outputDisplay, err := archiveCreationSeparateTarget(target, targetDisplay, root.Leaf+format.extension)
			if err != nil {
				return nil, err
			}
			plan.Outputs = append(plan.Outputs, &archiveCreationOutput{Target: &plannedLocalEntry{
				RootID: index, SourcePath: root.Display, TargetPath: outputDisplay, Target: outputTarget, Kind: FileKindRegular, Info: root.Info,
			}})
		}
	} else {
		parent := copyEndpointDir(target, targetDisplay)
		parentDisplay := copyEndpointDisplay(parent, copyDisplayDir(targetDisplay))
		if plan.TargetParents, err = b.planTargetParents(ctx, parent, parentDisplay); err != nil {
			return nil, err
		}
		if len(plan.TargetParents) == 0 {
			// A folder that does not exist yet cannot be one of the inputs.
			if targetDirInfo, err = b.copyEndpointStat(ctx, parent, parentDisplay); err != nil {
				return nil, fmt.Errorf("inspect archive target parent %s: %w", parentDisplay, redactCopyEndpointError(parent, err))
			}
		}
		plan.Outputs = []*archiveCreationOutput{{Target: &plannedLocalEntry{TargetPath: targetDisplay, Target: target, Kind: FileKindRegular}}}
	}

	rootKeys := make(map[string]bool, len(roots))
	for _, root := range roots {
		rootKeys[copyEndpointKey(root.Endpoint, root.Display)] = root.Info.IsDir()
	}
	for _, output := range plan.Outputs {
		if !output.Target.Target.isRemote() {
			if err := b.fileOpsPolicy.CheckCreate(targetParentPolicyPath(plan.TargetParents, output.Target.TargetPath)); err != nil {
				return nil, err
			}
		}
		if archiveTargetIsInput(*output.Target, rootKeys) {
			return nil, errors.New("archive target cannot be one of its own planned inputs")
		}
	}

	for rootID, root := range roots {
		output := plan.Outputs[0]
		if request.SeparateArchives {
			output = plan.Outputs[rootID]
		}
		guard := newRemoteTraversalGuard(b.remoteTraversalLimits)
		if err := b.walkArchiveCreationSource(ctx, request, plan, output, guard, rootID, root.Endpoint, root.Display, root.Leaf, root.Info, 0); err != nil {
			return nil, err
		}
	}

	if request.SeparateArchives {
		// A top-level source skipped as macOS clutter has nothing to archive.
		plan.Outputs = slices.DeleteFunc(plan.Outputs, func(output *archiveCreationOutput) bool { return len(output.Entries) == 0 })
		if len(plan.Outputs) == 0 && plan.UnreadableCount == 0 {
			return nil, errors.New("archive creation sources were all skipped as macOS clutter")
		}
	}
	if plan.UnreadableCount > 0 {
		entries := 0
		for _, output := range plan.Outputs {
			entries += len(output.Entries)
		}
		if entries == 0 {
			return nil, errors.New("none of the archive sources could be read")
		}
		plan.Totals.Files += plan.UnreadableCount
	}
	if err := b.checkArchiveCreationTargetIdentity(ctx, plan, roots, target, targetDirInfo); err != nil {
		return nil, err
	}

	for _, output := range plan.Outputs {
		if format.stream && (len(output.Entries) != 1 || output.Entries[0].Kind != FileKindRegular) {
			return nil, fmt.Errorf("%s creation requires exactly one regular file per archive", strings.ToUpper(format.id))
		}
		if err := b.classifyArchiveCreationTarget(ctx, output); err != nil {
			return nil, err
		}
		plan.Totals.Files += output.Totals.Files
		plan.Totals.Dirs += output.Totals.Dirs
		plan.Totals.Bytes += output.Totals.Bytes
	}
	plan.Targets = fileOperationPlan{TargetDirectory: targetDisplay, TargetEndpoint: target}
	for _, output := range plan.Outputs {
		plan.Targets.Transfers = append(plan.Targets.Transfers, *output.Target)
	}
	for index, output := range plan.Outputs {
		output.Target = &plan.Targets.Transfers[index]
	}
	if plan.ConflictSummary, err = b.finishConflictPlans(ctx, &plan.Targets); err != nil {
		return nil, err
	}
	applyConflictPolicies(request.ConflictPolicy, b.conflictTargetExists(ctx), &plan.Targets)
	return plan, nil
}

// archiveTargetIsInput reports whether the target is a selected source or
// inside a selected folder. rootKeys tells folders from other sources.
func archiveTargetIsInput(target plannedLocalEntry, rootKeys map[string]bool) bool {
	if _, found := rootKeys[copyEndpointKey(target.Target, target.TargetPath)]; found {
		return true
	}
	endpoint, display := target.Target, target.TargetPath
	for {
		parent := copyEndpointDir(endpoint, display)
		parentDisplay := copyEndpointDisplay(parent, copyDisplayDir(display))
		if parent.RemotePath == endpoint.RemotePath && parentDisplay == display {
			return false
		}
		endpoint, display = parent, parentDisplay
		if rootKeys[copyEndpointKey(endpoint, display)] {
			return true
		}
	}
}

// checkArchiveCreationTargetIdentity rejects local targets that are planned
// inputs under another spelling, such as a case variant on a case-insensitive
// volume, which the path comparisons above cannot detect.
func (b *Browser) checkArchiveCreationTargetIdentity(ctx context.Context, plan *archiveCreationPlan, roots []archiveCreationSourceRoot, target plannedCopyEndpoint, targetDirInfo os.FileInfo) error {
	if target.isRemote() {
		return nil
	}
	errOwnInput := errors.New("archive target cannot be one of its own planned inputs")
	for _, output := range plan.Outputs {
		for _, entry := range output.Entries {
			if targetDirInfo != nil && entry.Kind == FileKindDirectory && !entry.Source.isRemote() && os.SameFile(entry.Info, targetDirInfo) {
				return errOwnInput
			}
		}
	}
	for _, output := range plan.Outputs {
		info, err := b.copyEndpointLstat(ctx, output.Target.Target, output.Target.TargetPath)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect archive target: %w", err)
		}
		for _, root := range roots {
			if !root.Endpoint.isRemote() && os.SameFile(root.Info, info) {
				return errOwnInput
			}
		}
	}
	return nil
}

func archiveCreationSeparateTarget(directory plannedCopyEndpoint, directoryDisplay string, name string) (plannedCopyEndpoint, string, error) {
	if directory.isRemote() {
		child, err := copyEndpointProviderChild(directory, name)
		if err != nil {
			return plannedCopyEndpoint{}, "", errors.New("archive source has no safe archive name")
		}
		return child, copyEndpointDisplay(child, ""), nil
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return plannedCopyEndpoint{}, "", errors.New("archive source has no safe archive name")
	}
	return directory, filepath.Join(directoryDisplay, name), nil
}

func (b *Browser) classifyArchiveCreationTarget(ctx context.Context, output *archiveCreationOutput) error {
	info, err := b.copyEndpointLstat(ctx, output.Target.Target, output.Target.TargetPath)
	if errors.Is(err, fs.ErrNotExist) {
		output.Target.Action, output.Target.TargetAbsent = plannedTransfer, true
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect archive target: %w", redactCopyEndpointError(output.Target.Target, err))
	}
	output.Target.TargetInfo = info
	targetKind := fileKindForMode(info.Mode())
	switch {
	case targetKind != FileKindRegular && targetKind != FileKindSymlink:
		output.Target.Action = plannedSkipIncompatible
	case output.Target.Target.isRemote() && !output.Target.Target.Session.SupportsPosixRename() &&
		!output.Target.Target.Session.replaceViaBackupByDefault():
		output.Target.Action = plannedSkipOverwriteUnavailable
	case output.Target.Target.isRemote() && !output.Target.Target.Session.SupportsPosixRename():
		output.Target.Action = plannedOverwrite
		output.Target.ViaBackup = true
	default:
		output.Target.Action = plannedOverwrite
	}
	return nil
}

func (b *Browser) walkArchiveCreationSource(ctx context.Context, request ArchiveCreationRequest, plan *archiveCreationPlan, output *archiveCreationOutput, guard *remoteTraversalGuard, rootID int, source plannedCopyEndpoint, sourceDisplay string, archivePath string, info os.FileInfo, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.SkipMacOSClutter && b.shouldSkipCopyClutter(ctx, source, sourceDisplay, info) {
		return nil
	}
	cleanName := path.Clean(archivePath)
	if cleanName != archivePath || cleanName == "." || strings.Contains(archivePath, `\`) ||
		strings.HasPrefix(cleanName, "/") || strings.HasPrefix(cleanName, "../") {
		return errors.New("archive source name is unsafe")
	}
	entry := archiveCreationEntry{
		plannedLocalEntry: plannedLocalEntry{
			RootID: rootID, SourcePath: sourceDisplay, Source: source,
			Kind: fileKindForMode(info.Mode()), Info: info, Depth: depth,
		},
		ArchivePath: archivePath,
	}
	if entry.Kind == FileKindSymlink {
		var err error
		if source.isRemote() {
			entry.LinkTarget, err = source.Session.ReadLink(ctx, source.RemotePath)
		} else {
			entry.LinkTarget, err = b.fileOpsPolicy.Readlink(sourceDisplay)
		}
		if err != nil {
			if sourceInspectionFatal(ctx, source, request.Behavior, err) {
				return fmt.Errorf("read archive source symlink %s: %w", sourceDisplay, redactCopyEndpointError(source, err))
			}
			plan.addUnreadable(sourceDisplay, unreadableSourceMessage(source, err))
			return nil
		}
	}
	switch entry.Kind {
	case FileKindDirectory:
		if source.isRemote() {
			if err := guard.Enter(source.RemotePath, depth); err != nil {
				return err
			}
		}
		children, err := b.copyEndpointReadDir(ctx, source, sourceDisplay, info)
		if err != nil {
			if sourceInspectionFatal(ctx, source, request.Behavior, err) {
				return fmt.Errorf("list archive source directory %s: %w", sourceDisplay, redactCopyEndpointError(source, err))
			}
			plan.addUnreadable(sourceDisplay, unreadableSourceMessage(source, err))
			return nil
		}
		output.Entries = append(output.Entries, entry)
		output.Totals.Dirs++
		sort.SliceStable(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
		for _, child := range children {
			var childSource plannedCopyEndpoint
			if source.isRemote() {
				childSource, err = copyEndpointProviderChild(source, child.Name())
				if err != nil {
					return err
				}
			} else {
				childSource = copyEndpointJoin(source, child.Name())
			}
			childDisplay := copyEndpointDisplay(childSource, filepath.Join(sourceDisplay, child.Name()))
			childInfo, err := b.copyEndpointLstat(ctx, childSource, childDisplay)
			if err != nil {
				if sourceInspectionFatal(ctx, childSource, request.Behavior, err) {
					return fmt.Errorf("inspect archive source %s: %w", childDisplay, redactCopyEndpointError(childSource, err))
				}
				plan.addUnreadable(childDisplay, unreadableSourceMessage(childSource, err))
				continue
			}
			if err := b.walkArchiveCreationSource(ctx, request, plan, output, guard, rootID, childSource, childDisplay, path.Join(archivePath, child.Name()), childInfo, depth+1); err != nil {
				return err
			}
		}
	case FileKindRegular, FileKindSymlink:
		output.Entries = append(output.Entries, entry)
		output.Totals.Files++
		if entry.Kind == FileKindRegular {
			output.Totals.Bytes += info.Size()
		}
	default:
		return fmt.Errorf("unsupported archive source kind at %s", sourceDisplay)
	}
	return nil
}

// archiveOutputError is a failure of one archive that says nothing about the
// others: its name was taken, or it could not be verified or put in place.
type archiveOutputError struct {
	error
	// reported is set when an issue already gives the cause.
	reported bool
}

func (b *Browser) executeArchiveCreation(ctx context.Context, session *fileOperationSession) error {
	session.mu.Lock()
	plan := session.archiveCreatePlan
	session.mu.Unlock()
	if plan == nil {
		return errors.New("archive creation plan is unavailable")
	}
	for _, issue := range plan.Unreadable {
		session.addError(issue)
	}
	if plan.UnreadableCount > 0 {
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Progress.FailedFiles += plan.UnreadableCount
		})
		written := false
		for _, output := range plan.Outputs {
			written = written || output.Target.willBeWritten()
		}
		if written {
			message := fmt.Sprintf("%d items could not be read and are not in the archive.", plan.UnreadableCount)
			if plan.UnreadableCount == 1 {
				message = "1 item could not be read and is not in the archive."
			}
			session.mu.Lock()
			session.completedWithErrorsMessage = message
			session.mu.Unlock()
		}
	}
	if err := b.createTargetParents(ctx, session, plan.TargetParents, operationFileOps{policy: b.fileOpsPolicy}); err != nil {
		return err
	}
	for _, output := range plan.Outputs {
		if output.Target.Action == plannedSkipSameName {
			session.addError(OperationIssue{
				Path: output.Target.SourcePath, Target: output.Target.TargetPath, Message: output.Target.Problem,
				Stage: OperationFailureStagePrepare, Severity: OperationFailureSeverityError,
			})
		}
		err := b.executeArchiveCreationOutput(ctx, session, plan, output)
		var outputErr archiveOutputError
		if errors.As(err, &outputErr) && len(plan.Outputs) > 1 {
			session.update(func(snapshot *FileOperationSnapshot) {
				snapshot.Progress.CompletedFiles -= output.Totals.Files
				snapshot.Progress.CompletedDirs -= output.Totals.Dirs
				snapshot.Progress.FailedFiles += output.Totals.Files
				snapshot.Progress.FailedDirs += output.Totals.Dirs
			})
			if !outputErr.reported {
				session.addError(OperationIssue{
					Path: output.Target.SourcePath, Target: output.Target.TargetPath, Message: err.Error(),
					Stage: OperationFailureStageWriteTarget, Severity: OperationFailureSeverityError,
				})
			}
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *Browser) executeArchiveCreationOutput(ctx context.Context, session *fileOperationSession, plan *archiveCreationPlan, output *archiveCreationOutput) error {
	if !output.Target.willBeWritten() {
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Progress.SkippedFiles += output.Totals.Files
			snapshot.Progress.SkippedDirs += output.Totals.Dirs
		})
		return nil
	}
	if err := session.checkpoint(ctx); err != nil {
		return err
	}
	ops := operationFileOps{
		policy: b.fileOpsPolicy, renameNoReplace: b.localCopyHooks.renameNoReplace,
		fileManagerNoReplace: b.localCopyHooks.fileManagerNoReplace,
	}
	target, temp, tempDisplay, err := b.createCopyTempFile(ctx, *output.Target, ops)
	if err != nil {
		return fmt.Errorf("create staged archive: %w", redactCopyEndpointError(output.Target.Target, err))
	}
	stagedInfo := verifyHandleInfo(target)
	if b.archiveCreationHooks.wrapDestination != nil {
		target = b.archiveCreationHooks.wrapDestination(target)
	}
	// Every byte of the archive, headers included, goes through this writer.
	var writtenDigest *verifyDigest
	if session.behavior.VerifyAfterWrite {
		writtenDigest = &verifyDigest{}
		target = &verifyWriteCloser{verifyWriter: verifyWriter{destination: target, digest: writtenDigest}, closer: target}
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if err := b.removeCopyEndpoint(context.Background(), temp, tempDisplay, ops); err != nil && !errors.Is(err, fs.ErrNotExist) {
			session.addIssue(OperationIssue{Target: output.Target.TargetPath, Message: "Temporary archive cleanup failed.", Stage: OperationFailureStageCleanup, Severity: OperationFailureSeverityWarning})
		}
	}()
	if err := validateLocalTempSibling(*output.Target, output.Target.TargetPath, temp, tempDisplay); err != nil {
		_ = target.Close()
		return err
	}
	writer, err := newArchiveCreationWriter(target, plan.Format, plan.Compression, b.archiveCreationHooks)
	if err != nil {
		_ = target.Close()
		return err
	}
	sourceBytesBefore := session.completedBytes()
	for _, entry := range output.Entries {
		if b.archiveCreationHooks.beforeCheckpoint != nil {
			b.archiveCreationHooks.beforeCheckpoint()
		}
		if err := session.checkpoint(ctx); err != nil {
			return errors.Join(err, writer.Close())
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Phase = FileOperationPhaseTransferring
			if snapshot.Message == archiveCreationFinalizingMessage {
				snapshot.Message = ""
			}
			snapshot.Workers = []FileOperationWorkerSnapshot{{Index: 1, SourcePath: entry.SourcePath, TargetPath: output.Target.TargetPath, BytesTotal: entry.Info.Size()}}
		})
		if err := b.writeArchiveCreationEntry(ctx, session, writer, entry); err != nil {
			session.update(func(snapshot *FileOperationSnapshot) {
				if entry.Kind == FileKindDirectory {
					snapshot.Progress.FailedDirs++
				} else {
					snapshot.Progress.FailedFiles++
				}
			})
			return errors.Join(err, writer.Close())
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			if entry.Kind == FileKindDirectory {
				snapshot.Progress.CompletedDirs++
			} else {
				snapshot.Progress.CompletedFiles++
			}
			snapshot.Workers = []FileOperationWorkerSnapshot{{Index: 1}}
		})
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseFinalizing
		snapshot.Message = archiveCreationFinalizingMessage
		snapshot.Workers = []FileOperationWorkerSnapshot{}
	})
	if err := writer.Close(); err != nil {
		return fmt.Errorf("finalize archive: %w", redactCopyEndpointError(output.Target.Target, err))
	}
	if !output.Target.Target.isRemote() {
		if err := session.syncStaged(nil, tempDisplay, ops); err != nil {
			return err
		}
	}
	if writtenDigest != nil {
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Message = archiveCreationCheckingMessage
		})
		// The read-back stands for the source bytes this archive really took.
		err := session.verifyReadBack(ctx, writtenDigest, session.completedBytes()-sourceBytesBefore, -1, func() (io.ReadCloser, error) {
			return openVerifyReadBack(ctx, temp, tempDisplay, stagedInfo, ops, b.localCopyHooks.beforeVerifyReadBack)
		})
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Message = archiveCreationFinalizingMessage
		})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			session.addError(OperationIssue{
				Target: output.Target.TargetPath, Message: redactCopyEndpointError(output.Target.Target, err).Error(),
				Stage: OperationFailureStageVerify, Severity: OperationFailureSeverityError,
			})
			failed := errors.New("the archive failed verification and was not kept")
			// A server that refuses this read refuses it for every archive.
			if errors.Is(err, errVerifyReadBackRefused) || copyEntryRemoteUnavailable(*output.Target, output.Target.Target.isRemote(), err) {
				return failed
			}
			return archiveOutputError{error: failed, reported: true}
		}
	}
	if err := session.checkpoint(ctx); err != nil {
		return err
	}
	now := session.now()
	if output.Target.Target.isRemote() {
		if err := errors.Join(
			output.Target.Target.Session.Chmod(ctx, temp.RemotePath, 0o644),
			output.Target.Target.Session.Chtimes(ctx, temp.RemotePath, now, now),
		); err != nil {
			return fmt.Errorf("apply archive metadata: %w", redactRemoteError(err))
		}
	} else if err := errors.Join(ops.chmod(tempDisplay, 0o644), ops.chtimes(tempDisplay, now, now)); err != nil {
		return fmt.Errorf("apply archive metadata: %w", err)
	}
	if err := session.checkpoint(ctx); err != nil {
		return err
	}
	var commitErr error
	if output.Target.Target.isRemote() {
		if output.Target.Action == plannedOverwrite {
			var warning string
			warning, commitErr = replaceRemote(ctx, output.Target.Target.Session, temp.RemotePath, output.Target.Target.RemotePath, output.viaBackup())
			if warning != "" {
				session.addCopyWarning(*output.Target, errors.New(warning))
			}
		} else {
			commitErr = output.Target.Target.Session.RenameNoReplace(ctx, temp.RemotePath, output.Target.Target.RemotePath)
		}
	} else if output.Target.Action == plannedOverwrite {
		if b.localCopyHooks.commitReplace != nil {
			commitErr = b.localCopyHooks.commitReplace(tempDisplay, output.Target.TargetPath)
		} else {
			commitErr = ops.commitReplace(tempDisplay, output.Target.TargetPath)
		}
	} else {
		commitErr = ops.commitNoReplace(tempDisplay, output.Target.TargetPath)
	}
	if commitErr != nil {
		if output.Target.Action != plannedOverwrite && ctx.Err() == nil {
			// Servers do not name this cause, so look.
			if _, err := b.copyEndpointLstat(ctx, output.Target.Target, output.Target.TargetPath); err == nil {
				return archiveOutputError{error: errors.New("An item with this name already exists, so this archive was not created.")}
			}
		}
		failed := fmt.Errorf("commit archive: %w", redactCopyEndpointError(output.Target.Target, commitErr))
		if ctx.Err() != nil || copyEntryRemoteUnavailable(*output.Target, output.Target.Target.isRemote(), commitErr) {
			return failed
		}
		return archiveOutputError{error: failed}
	}
	committed = true
	return nil
}

func newArchiveCreationWriter(destination io.WriteCloser, format archiveFormatInfo, compression string, hooks archiveCreationHooks) (*archiveCreationWriter, error) {
	result := &archiveCreationWriter{format: format, compression: compression, destination: destination, hooks: hooks}
	switch format.id {
	case archiveFormatZip:
		result.zipWriter = zip.NewWriter(destination)
		if compression != archiveLevelStore {
			level := flate.DefaultCompression
			if compression == archiveLevelFast {
				level = flate.BestSpeed
			}
			if compression == archiveLevelBest {
				level = flate.BestCompression
			}
			result.zipWriter.RegisterCompressor(zip.Deflate, func(writer io.Writer) (io.WriteCloser, error) { return flate.NewWriter(writer, level) })
		}
		result.closeWriter = result.zipWriter.Close
	case archiveFormatTar:
		result.tarWriter = tar.NewWriter(destination)
		result.closeWriter = result.tarWriter.Close
	case archiveFormatTarGz:
		compressor, err := gzip.NewWriterLevel(destination, gzipCompressionLevel(compression))
		if err != nil {
			return nil, err
		}
		result.tarWriter = tar.NewWriter(compressor)
		result.closeWriter = result.tarWriter.Close
		result.closeCompressor = compressor.Close
	case archiveFormatTarZst:
		compressor := zstd.NewWriterLevel(destination, zstdCompressionLevel(compression))
		result.tarWriter = tar.NewWriter(compressor)
		result.closeWriter = result.tarWriter.Close
		result.closeCompressor = compressor.Close
	case archiveFormatGzip:
		compressor, err := gzip.NewWriterLevel(destination, gzipCompressionLevel(compression))
		if err != nil {
			return nil, err
		}
		result.streamWriter = compressor
		result.closeCompressor = compressor.Close
	case archiveFormatZstd:
		compressor := zstd.NewWriterLevel(destination, zstdCompressionLevel(compression))
		result.streamWriter = compressor
		result.closeCompressor = compressor.Close
	default:
		return nil, fmt.Errorf("unsupported archive creation format %q", format.id)
	}
	return result, nil
}

func gzipCompressionLevel(preset string) int {
	if preset == archiveLevelFast {
		return gzip.BestSpeed
	}
	if preset == archiveLevelBest {
		return gzip.BestCompression
	}
	return gzip.DefaultCompression
}

func zstdCompressionLevel(preset string) int {
	if preset == archiveLevelFast {
		return zstd.BestSpeed
	}
	if preset == archiveLevelBest {
		return zstd.BestCompression
	}
	return zstd.DefaultCompression
}

func (writer *archiveCreationWriter) Close() error {
	var writerErr, compressorErr, destinationErr error
	if writer.closeWriter != nil {
		writerErr = writer.closeWriter()
	}
	writerErr = errors.Join(writerErr, writer.hooks.writerCloseError)
	if writer.closeCompressor != nil {
		compressorErr = writer.closeCompressor()
	}
	compressorErr = errors.Join(compressorErr, writer.hooks.compressorCloseError)
	if writer.destination != nil {
		destinationErr = writer.destination.Close()
	}
	destinationErr = errors.Join(destinationErr, writer.hooks.destinationCloseError)
	writer.destination = nil
	return errors.Join(writerErr, compressorErr, destinationErr)
}

func (b *Browser) writeArchiveCreationEntry(ctx context.Context, session *fileOperationSession, writer *archiveCreationWriter, entry archiveCreationEntry) error {
	strict := session.behavior.StrictSourceChecks
	entry, err := b.revalidateArchiveCreationEntry(ctx, entry, strict)
	if err != nil {
		return err
	}
	if entry.Kind == FileKindDirectory {
		return writer.writeDirectory(entry)
	}
	if entry.Kind == FileKindSymlink {
		return writer.writeSymlink(entry)
	}
	if entry.Kind != FileKindRegular {
		return errors.New("unsupported archive source kind")
	}
	if b.archiveCreationHooks.beforeSourceOpen != nil {
		b.archiveCreationHooks.beforeSourceOpen(entry.SourcePath)
	}
	// The header states the size, so the source is opened first and the entry
	// describes the file as it is now. A change while it is read still fails.
	source, opened, validateOpened, err := b.openArchiveCreationSource(ctx, entry, strict)
	if err != nil {
		return err
	}
	if !strict {
		session.adjustPlannedBytes(entry.Info.Size(), opened.Size())
		entry.Info = opened
	}
	destination, err := writer.regularEntry(entry)
	if err != nil {
		_ = source.Close()
		return err
	}
	if b.archiveCreationHooks.wrapSource != nil {
		source = b.archiveCreationHooks.wrapSource(source)
	}
	var limiters []streamcopy.Limiter
	if session.limiter != nil {
		limiters = []streamcopy.Limiter{session.limiter}
	}
	written, copyErr := streamcopy.Copy(ctx, destination, source, streamcopy.Options{
		BufferSize: localCopyBufferSize, BeforeChunk: session.checkpoint, Limiters: limiters,
		OnProgress: func(progress streamcopy.Progress) {
			session.addTransferredBytes(progress.DeltaBytes, progress.At)
			session.update(func(snapshot *FileOperationSnapshot) {
				if len(snapshot.Workers) > 0 {
					snapshot.Workers[0].BytesCompleted = progress.BytesWritten
				}
			})
		},
		Now: session.now,
	})
	validateErr := validateOpened()
	closeErr := source.Close()
	if copyErr != nil || validateErr != nil || closeErr != nil {
		return fmt.Errorf("write archive entry %s: %w", entry.ArchivePath, errors.Join(copyErr, validateErr, closeErr))
	}
	if written != entry.Info.Size() {
		return fmt.Errorf("write archive entry %s: expected %d bytes, consumed %d", entry.ArchivePath, entry.Info.Size(), written)
	}
	return nil
}

// revalidateArchiveCreationEntry checks the source before it is written. In
// relaxed mode only the kind must match, and a symlink is archived with its
// current target.
func (b *Browser) revalidateArchiveCreationEntry(ctx context.Context, entry archiveCreationEntry, strict bool) (archiveCreationEntry, error) {
	if entry.Source.isRemote() {
		if strict && entry.Kind == FileKindSymlink {
			return entry, revalidateRemotePlannedSymlink(ctx, entry.plannedLocalEntry)
		}
		if err := revalidateRemoteSourcePath(ctx, entry.Source, entry.Info, strict); err != nil {
			return entry, err
		}
		if entry.Kind == FileKindSymlink {
			target, err := entry.Source.Session.ReadLink(ctx, entry.Source.RemotePath)
			if err != nil {
				return entry, errRemoteSourceChanged
			}
			entry.LinkTarget = target
		}
		return entry, nil
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	if entry.Kind != FileKindSymlink {
		return entry, revalidateLocalSourcePath(ops, entry.SourcePath, entry.Info, strict, false)
	}
	before, err := ops.lstat(entry.SourcePath)
	if err == nil && strict {
		err = validateLocalPlannedInfo(entry.Info, before)
	} else if err == nil {
		err = validateLocalSourceIdentity(entry.Info, before)
	}
	if err != nil {
		return entry, errLocalSourceChanged
	}
	target, err := b.fileOpsPolicy.Readlink(entry.SourcePath)
	if err != nil || strict && target != entry.LinkTarget {
		return entry, errLocalSourceChanged
	}
	if strict {
		after, err := ops.lstat(entry.SourcePath)
		if err != nil || validateLocalPlannedInfo(entry.Info, after) != nil || !os.SameFile(before, after) {
			return entry, errLocalSourceChanged
		}
	}
	entry.LinkTarget = target
	return entry, nil
}

// openArchiveCreationSource returns the opened source, its attributes at open
// time, and a check to run after reading. Strict compares everything with the
// planning snapshot; relaxed requires the planned kind at open and no change
// while the file is read.
func (b *Browser) openArchiveCreationSource(ctx context.Context, entry archiveCreationEntry, strict bool) (io.ReadCloser, os.FileInfo, func() error, error) {
	if entry.Source.isRemote() {
		file, err := entry.Source.Session.OpenFile(ctx, entry.Source.RemotePath, os.O_RDONLY, 0)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("open SFTP archive source: %w", redactRemoteError(err))
		}
		opened, err := file.Stat()
		if err == nil && strict {
			err = validateRemotePlannedInfo(entry.Info, opened)
		} else if err == nil {
			err = validateRemoteSourceKind(entry.Info, opened)
		}
		if err != nil {
			_ = file.Close()
			return nil, nil, nil, errRemoteSourceChanged
		}
		return file, opened, func() error {
			after, statErr := file.Stat()
			if statErr != nil {
				return fmt.Errorf("inspect SFTP archive source: %w", redactRemoteError(statErr))
			}
			if !strict {
				if sourceContentChanged(opened, after) {
					return errRemoteSourceChanged
				}
				return nil
			}
			return errors.Join(validateRemotePlannedInfo(entry.Info, after), revalidateRemotePlannedPath(ctx, entry.Source, entry.Info))
		}, nil
	}
	ops := operationFileOps{policy: b.fileOpsPolicy}
	// Relaxed mode proves that the opened handle is the entry at the path and
	// not the target of a symlink swapped in after the kind check.
	var pathInfo os.FileInfo
	if !strict {
		var err error
		pathInfo, err = ops.lstat(entry.SourcePath)
		if err != nil || validateLocalSourceIdentity(entry.Info, pathInfo) != nil {
			return nil, nil, nil, errLocalSourceChanged
		}
	}
	file, err := ops.open(entry.SourcePath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("open archive source: %w", err)
	}
	opened, err := file.Stat()
	if err == nil && strict {
		err = validateLocalPlannedInfo(entry.Info, opened)
	} else if err == nil && !os.SameFile(pathInfo, opened) {
		err = errLocalSourceChanged
	}
	if err != nil {
		_ = file.Close()
		return nil, nil, nil, errLocalSourceChanged
	}
	return file, opened, func() error {
		after, statErr := file.Stat()
		if statErr != nil {
			return errLocalSourceChanged
		}
		if !strict {
			if sourceContentChanged(opened, after) {
				return errLocalSourceChanged
			}
			return nil
		}
		return errors.Join(validateLocalPlannedInfo(entry.Info, after), revalidateLocalPlannedPath(ops, entry.SourcePath, entry.Info))
	}, nil
}

func (writer *archiveCreationWriter) regularEntry(entry archiveCreationEntry) (io.Writer, error) {
	switch writer.format.id {
	case archiveFormatZip:
		header, err := zip.FileInfoHeader(entry.Info)
		if err != nil {
			return nil, err
		}
		header.Name = entry.ArchivePath
		header.Method = zip.Deflate
		if writer.compression == archiveLevelStore {
			header.Method = zip.Store
		}
		return writer.zipWriter.CreateHeader(header)
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		header, err := tar.FileInfoHeader(entry.Info, "")
		if err != nil {
			return nil, err
		}
		header.Name = entry.ArchivePath
		if err := writer.tarWriter.WriteHeader(header); err != nil {
			return nil, err
		}
		return writer.tarWriter, nil
	case archiveFormatGzip, archiveFormatZstd:
		return writer.streamWriter, nil
	default:
		return nil, errors.New("unsupported archive creation format")
	}
}

func (writer *archiveCreationWriter) writeDirectory(entry archiveCreationEntry) error {
	switch writer.format.id {
	case archiveFormatZip:
		header, err := zip.FileInfoHeader(entry.Info)
		if err != nil {
			return err
		}
		header.Name = strings.TrimSuffix(entry.ArchivePath, "/") + "/"
		header.Method = zip.Store
		_, err = writer.zipWriter.CreateHeader(header)
		return err
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		header, err := tar.FileInfoHeader(entry.Info, "")
		if err != nil {
			return err
		}
		header.Name = entry.ArchivePath
		return writer.tarWriter.WriteHeader(header)
	default:
		return errors.New("stream archives cannot contain directories")
	}
}

func (writer *archiveCreationWriter) writeSymlink(entry archiveCreationEntry) error {
	switch writer.format.id {
	case archiveFormatZip:
		header, err := zip.FileInfoHeader(entry.Info)
		if err != nil {
			return err
		}
		header.Name = entry.ArchivePath
		header.Method = zip.Store
		header.SetMode(entry.Info.Mode() | os.ModeSymlink)
		entryWriter, err := writer.zipWriter.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = io.WriteString(entryWriter, entry.LinkTarget)
		return err
	case archiveFormatTar, archiveFormatTarGz, archiveFormatTarZst:
		header, err := tar.FileInfoHeader(entry.Info, entry.LinkTarget)
		if err != nil {
			return err
		}
		header.Name = entry.ArchivePath
		return writer.tarWriter.WriteHeader(header)
	default:
		return errors.New("stream archives cannot contain symlinks")
	}
}
