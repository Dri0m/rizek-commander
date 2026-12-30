package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
)

type TrashPathFunc func(context.Context, string) (resultingPath string, err error)

type localDeleteHooks struct {
	beforeTrash           func(string)
	beforePermanentRemove func(string)
	remove                func(string) error
	// device and mountedPaths replace the system's answers.
	device       func(string, os.FileInfo) (uint64, bool)
	mountedPaths func() (map[string]struct{}, error)
}

type localDeleteRoot struct {
	path string
	info os.FileInfo
	// problem is set for a root that could not be inspected; it is reported
	// and left in place.
	problem string
}

type localDeletePlan struct {
	roots            []localDeleteRoot
	permanentEntries []plannedLocalEntry
	totals           FileOperationTotals
	protected        map[string]struct{}
}

const nestedMountMessage = "Another disk is mounted here; its contents were not deleted."

type sftpDeleteEntry struct {
	path       string
	endpoint   plannedCopyEndpoint
	info       os.FileInfo
	linkTarget string
	depth      int
	// problem marks an entry that could not be read. retained marks a
	// directory that still holds such an entry. Neither is removed.
	problem  string
	retained bool
}

type sftpDeletePlan struct {
	entries []sftpDeleteEntry
	totals  FileOperationTotals
}

func (b *Browser) StartDeleteOperation(request DeleteOperationRequest) (FileOperationSnapshot, error) {
	if !validFileOperationQueue(request.Queue) {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported operation queue %q", request.Queue)
	}
	if request.Mode != DeleteModeTrash && request.Mode != DeleteModePermanent {
		return FileOperationSnapshot{}, fmt.Errorf("unsupported Delete mode %q", request.Mode)
	}
	behavior, behaviorErr := normalizeFileOperationBehavior(FileOperationDelete, request.Behavior)
	if behaviorErr != nil {
		return FileOperationSnapshot{}, behaviorErr
	}
	request.Behavior = behavior
	for _, source := range request.Source.Sources {
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return FileOperationSnapshot{}, errors.New("archive Delete is not supported")
		}
	}
	return b.startFileOperation(fileOperationStart{
		Kind: FileOperationDelete, Queue: request.Queue, Behavior: request.Behavior,
		RequestedWorkers: 1, EffectiveWorkers: 1, DeleteMode: request.Mode, Source: request.Source,
		Prepare: func(ctx context.Context, session *fileOperationSession) error {
			return b.prepareDelete(ctx, session, request.Behavior)
		},
		Executor: func(ctx context.Context, session *fileOperationSession) error {
			return b.executeDelete(ctx, session)
		},
	})
}

func (b *Browser) prepareDelete(ctx context.Context, session *fileOperationSession, behavior FileOperationBehavior) error {
	if session.provider.Summary().Capabilities.HasRemote {
		return b.prepareSFTPDelete(ctx, session, behavior)
	}
	return b.prepareLocalDelete(ctx, session, behavior)
}

func (b *Browser) executeDelete(ctx context.Context, session *fileOperationSession) error {
	session.mu.Lock()
	usesSFTP := session.sftpDeletePlan != nil
	session.mu.Unlock()
	if usesSFTP {
		return b.executeSFTPDelete(ctx, session)
	}
	return b.executeLocalDelete(ctx, session)
}

func (b *Browser) prepareLocalDelete(ctx context.Context, session *fileOperationSession, behavior FileOperationBehavior) error {
	session.mu.Lock()
	mode := session.snapshotValue.DeleteMode
	session.mu.Unlock()
	plan, err := b.buildLocalDeletePlan(ctx, session.provider, mode, behavior)
	if err != nil {
		return err
	}
	session.mu.Lock()
	session.deletePlan = plan
	session.snapshotValue.Totals = plan.totals
	session.snapshotValue.Workers = []FileOperationWorkerSnapshot{{Index: 0}}
	session.snapshotValue.Revision++
	session.mu.Unlock()
	return nil
}

func (b *Browser) buildLocalDeletePlan(ctx context.Context, provider operationSourceProvider, mode DeleteMode, behavior FileOperationBehavior) (*localDeletePlan, error) {
	if provider == nil {
		return nil, errors.New("delete source selection is unavailable")
	}
	summary := provider.Summary()
	if summary.Capabilities.HasRemote {
		return nil, errors.New("SFTP Delete requires permanent mode")
	}
	if summary.Capabilities.HasArchive {
		return nil, errors.New("archive Delete is not supported")
	}

	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, _, err := decodeRemotePath(source.Path); err == nil {
			return errors.New("SFTP Delete requires permanent mode")
		}
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return errors.New("archive Delete is not supported")
		}
		cleanPath, err := cleanAbsolutePath(source.Path)
		if err != nil {
			return fmt.Errorf("resolve delete source: %w", err)
		}
		source.Path = cleanPath
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("delete source selection is empty")
	}

	protected, err := b.localDeleteProtectedPaths()
	if err != nil {
		return nil, fmt.Errorf("inspect protected delete paths: %w", err)
	}
	plan := &localDeletePlan{roots: make([]localDeleteRoot, 0, len(sources)), protected: protected}
	// leave reports a root and keeps it in place.
	leave := func(rootID int, source CopySource, problem string) {
		kind := FileKind(source.Kind)
		entry := plannedLocalEntry{
			RootID: rootID, SourcePath: source.Path, Kind: kind,
			Info:   unreadableSourceInfo(filepath.Base(source.Path), kind),
			Action: plannedSourceUnreadable, Problem: problem,
		}
		plan.roots = append(plan.roots, localDeleteRoot{path: source.Path, info: entry.Info, problem: problem})
		plan.permanentEntries = append(plan.permanentEntries, entry)
		if kind == FileKindDirectory {
			plan.totals.Dirs++
		} else {
			plan.totals.Files++
		}
	}
	// One mounted disk does not stop the other selected items.
	refuseMount := func(rootID int, source CopySource) error {
		if len(sources) == 1 || behavior.UnreadableSources == UnreadableSourcesAbort {
			return fmt.Errorf("delete denied: refusing to delete protected root: %s", source.Path)
		}
		source.Kind = string(FileKindDirectory)
		leave(rootID, source, "This is a mounted disk; it was not deleted.")
		return nil
	}
	for rootID, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, exists := protected[source.Path]; exists {
			if err := refuseMount(rootID, source); err != nil {
				return nil, err
			}
			continue
		}
		// The policy check inspects the path itself; a root that is already
		// gone is handled below like any other uninspectable root.
		checkErr := b.fileOpsPolicy.CheckDelete(source.Path)
		if checkErr != nil && !errors.Is(checkErr, fs.ErrNotExist) {
			return nil, checkErr
		}
		info, err := b.fileOpsPolicy.Lstat(source.Path)
		if err == nil && checkErr != nil {
			return nil, checkErr
		}
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, plannedCopyEndpoint{}, behavior, err) {
				return nil, fmt.Errorf("inspect delete source %s: %w", source.Path, err)
			}
			leave(rootID, source, unreadableSourceMessage(plannedCopyEndpoint{}, err))
			continue
		}
		if info.IsDir() {
			// A disk mounted under another spelling of its path, or one the
			// volume list does not have.
			parent, parentErr := b.fileOpsPolicy.Stat(filepath.Dir(source.Path))
			if parentErr == nil && b.onDifferentDevices(filepath.Dir(source.Path), parent, source.Path, info) {
				if err := refuseMount(rootID, source); err != nil {
					return nil, err
				}
				continue
			}
		}
		plan.roots = append(plan.roots, localDeleteRoot{path: source.Path, info: info})
		if mode == DeleteModePermanent {
			if _, err := b.walkLocalPermanentDeleteEntry(ctx, plan, behavior, rootID, source.Path, info, 0); err != nil {
				return nil, err
			}
			continue
		}
		if info.IsDir() {
			plan.totals.Dirs++
		} else {
			plan.totals.Files++
			if info.Mode().IsRegular() {
				plan.totals.Bytes += info.Size()
			}
		}
	}
	return plan, nil
}

// walkLocalPermanentDeleteEntry reports whether the entry stays in place
// because it, or something below it, could not be read.
func (b *Browser) walkLocalPermanentDeleteEntry(ctx context.Context, plan *localDeletePlan, behavior FileOperationBehavior, rootID int, sourcePath string, info os.FileInfo, depth int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	entry := plannedLocalEntry{
		RootID: rootID, SourcePath: sourcePath,
		Kind: fileKindForMode(info.Mode()), Info: info, Depth: depth,
	}
	keep := func(entry plannedLocalEntry, problem string) {
		entry.Action = plannedSourceUnreadable
		entry.Problem = problem
		plan.permanentEntries = append(plan.permanentEntries, entry)
		if entry.Kind == FileKindDirectory {
			plan.totals.Dirs++
		} else {
			plan.totals.Files++
		}
	}
	unreadable := func(entry plannedLocalEntry, err error) {
		keep(entry, unreadableSourceMessage(plannedCopyEndpoint{}, err))
	}
	keepMount := func(entry plannedLocalEntry) error {
		if behavior.UnreadableSources == UnreadableSourcesAbort {
			return fmt.Errorf("delete denied: another disk is mounted at %s", entry.SourcePath)
		}
		keep(entry, nestedMountMessage)
		return nil
	}
	if entry.Kind == FileKindDirectory && depth > 0 {
		root := plan.roots[len(plan.roots)-1]
		if b.onDifferentDevices(root.path, root.info, sourcePath, info) {
			return true, keepMount(entry)
		}
	}
	if entry.Kind == FileKindSymlink {
		target, err := b.fileOpsPolicy.Readlink(sourcePath)
		if err != nil {
			if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, behavior, err) {
				return false, fmt.Errorf("read delete symlink %s: %w", sourcePath, err)
			}
			unreadable(entry, err)
			return true, nil
		}
		entry.LinkTarget = target
	}
	if entry.Kind == FileKindDirectory {
		children, err := b.fileOpsPolicy.ReadDirIdentity(sourcePath, info)
		if err != nil {
			if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, behavior, err) {
				return false, fmt.Errorf("list delete directory %s: %w", sourcePath, err)
			}
			unreadable(entry, err)
			return true, nil
		}
		sort.Slice(children, func(left, right int) bool {
			return children[left].Name() < children[right].Name()
		})
		for _, child := range children {
			childPath := filepath.Join(sourcePath, child.Name())
			if _, mounted := plan.protected[childPath]; mounted {
				// Before looking at it: a server that is gone would hang here.
				if err := keepMount(plannedLocalEntry{
					RootID: rootID, SourcePath: childPath, Kind: FileKindDirectory,
					Info: unreadableSourceInfo(child.Name(), FileKindDirectory), Depth: depth + 1,
				}); err != nil {
					return false, err
				}
				entry.Action = plannedSourceRetained
				continue
			}
			childInfo, err := b.fileOpsPolicy.Lstat(childPath)
			if errors.Is(err, fs.ErrNotExist) && behavior.UnreadableSources != UnreadableSourcesAbort {
				// Already gone, which is what Delete wants.
				continue
			}
			if err != nil {
				if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, behavior, err) {
					return false, fmt.Errorf("inspect delete entry %s: %w", childPath, err)
				}
				kind := fileKindForMode(child.Type())
				unreadable(plannedLocalEntry{
					RootID: rootID, SourcePath: childPath, Kind: kind,
					Info: unreadableSourceInfo(child.Name(), kind), Depth: depth + 1,
				}, err)
				entry.Action = plannedSourceRetained
				continue
			}
			retained, err := b.walkLocalPermanentDeleteEntry(ctx, plan, behavior, rootID, childPath, childInfo, depth+1)
			if err != nil {
				return false, err
			}
			if retained {
				entry.Action = plannedSourceRetained
			}
		}
		plan.totals.Dirs++
	} else {
		plan.totals.Files++
		if entry.Kind == FileKindRegular {
			plan.totals.Bytes += info.Size()
		}
	}
	plan.permanentEntries = append(plan.permanentEntries, entry)
	return entry.Action == plannedSourceRetained, nil
}

func (b *Browser) localDeleteProtectedPaths() (map[string]struct{}, error) {
	protected := map[string]struct{}{string(filepath.Separator): {}, "/Volumes": {}}
	if b.fileOpsPolicy != nil && b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		protected[filepath.Clean(b.fileOpsPolicy.SandboxRoot())] = struct{}{}
	}
	// The volume list shows only what the user cares about. The system's list
	// also has disks mounted inside other folders.
	mounted, err := b.localMountedPaths()
	if err != nil {
		return nil, err
	}
	for path := range mounted {
		protected[path] = struct{}{}
	}
	if b.volumeProvider == nil {
		return protected, nil
	}
	volumes, err := b.volumeProvider.ListVolumes()
	if err != nil {
		return nil, err
	}
	for _, volume := range volumes {
		if path := filepath.Clean(volume.MountPath); filepath.IsAbs(path) {
			protected[path] = struct{}{}
		}
	}
	return protected, nil
}

func (b *Browser) localMountedPaths() (map[string]struct{}, error) {
	if b.localDeleteHooks.mountedPaths != nil {
		return b.localDeleteHooks.mountedPaths()
	}
	mounted, _, err := mountedVolumePathSet("/Volumes")
	return mounted, err
}

// onDifferentDevices is false when either device is unknown.
func (b *Browser) onDifferentDevices(leftPath string, left os.FileInfo, rightPath string, right os.FileInfo) bool {
	device := b.localDeleteHooks.device
	if device == nil {
		device = func(_ string, info os.FileInfo) (uint64, bool) { return fileInfoDevice(info) }
	}
	leftDevice, leftKnown := device(leftPath, left)
	rightDevice, rightKnown := device(rightPath, right)
	return leftKnown && rightKnown && leftDevice != rightDevice
}

// checkTrashFolder refuses a folder with a disk mounted somewhere inside. The
// disk would move to the Trash with it, and emptying the Trash would reach its
// files. It compares folders, not paths: one folder can be reached by several
// spellings.
func (b *Browser) checkTrashFolder(folder os.FileInfo) error {
	mounted, err := b.localMountedPaths()
	if err != nil {
		return fmt.Errorf("inspect mounted disks: %w", err)
	}
	seen := make(map[string]struct{})
	for mount := range mounted {
		for parent := filepath.Dir(mount); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
			if _, done := seen[parent]; done {
				break
			}
			seen[parent] = struct{}{}
			if _, isMount := mounted[parent]; isMount {
				// Never the folder itself, and it may be a server that hangs.
				continue
			}
			if info, err := b.fileOpsPolicy.Lstat(parent); err == nil && os.SameFile(info, folder) {
				return errors.New("Another disk is mounted inside this folder; it was not moved to Trash.")
			}
		}
	}
	return nil
}

func (b *Browser) executeLocalDelete(ctx context.Context, session *fileOperationSession) error {
	session.mu.Lock()
	plan := session.deletePlan
	session.mu.Unlock()
	if plan == nil {
		return errors.New("delete plan is unavailable")
	}
	session.mu.Lock()
	mode := session.snapshotValue.DeleteMode
	session.mu.Unlock()
	if mode == DeleteModePermanent {
		return b.executeLocalPermanentDelete(ctx, session, plan)
	}
	return b.executeLocalTrash(ctx, session, plan)
}

func (b *Browser) executeLocalTrash(ctx context.Context, session *fileOperationSession, plan *localDeletePlan) error {
	trash := b.trashPath
	if trash == nil {
		trash = nativeTrashPath
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseDeleting
	})
	for _, root := range plan.roots {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Workers[0] = FileOperationWorkerSnapshot{
				Index: 0, SourcePath: root.path,
			}
		})
		if root.problem != "" {
			session.recordLocalDeleteFailure(plannedLocalEntry{Kind: fileKindForMode(root.info.Mode())}, nil)
			session.addError(OperationIssue{
				Path: root.path, Message: root.problem,
				Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
			})
			continue
		}
		if b.localDeleteHooks.beforeTrash != nil {
			b.localDeleteHooks.beforeTrash(root.path)
		}
		err := revalidateLocalSourcePath(operationFileOps{policy: b.fileOpsPolicy}, root.path, root.info, session.behavior.StrictSourceChecks, true)
		if err == nil && root.info.IsDir() {
			err = b.checkTrashFolder(root.info)
		}
		if err != nil {
			session.update(func(snapshot *FileOperationSnapshot) {
				if root.info.IsDir() {
					snapshot.Progress.FailedDirs++
				} else {
					snapshot.Progress.FailedFiles++
				}
			})
			session.addError(OperationIssue{
				Path: root.path, Message: err.Error(),
				Stage: OperationFailureStageDelete, Severity: OperationFailureSeverityError,
			})
			continue
		}
		resultingPath, err := trash(ctx, root.path)
		if err != nil {
			session.update(func(snapshot *FileOperationSnapshot) {
				if root.info.IsDir() {
					snapshot.Progress.FailedDirs++
				} else {
					snapshot.Progress.FailedFiles++
				}
			})
			session.addError(OperationIssue{
				Path: root.path, Message: err.Error(),
				Stage: OperationFailureStageDelete, Severity: OperationFailureSeverityError,
			})
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			if root.info.IsDir() {
				snapshot.Progress.CompletedDirs++
			} else {
				snapshot.Progress.CompletedFiles++
				if root.info.Mode().IsRegular() {
					snapshot.Progress.CompletedBytes += root.info.Size()
				}
			}
			snapshot.Workers[0].TargetPath = resultingPath
		})
		if resultingPath != "" {
			session.addResultIssue(OperationIssue{
				Path: root.path, Target: resultingPath, Message: "Moved to Trash.",
				Stage: OperationFailureStageDelete, Severity: OperationFailureSeverityWarning,
			})
		}
	}
	return nil
}

func (b *Browser) executeLocalPermanentDelete(ctx context.Context, session *fileOperationSession, plan *localDeletePlan) error {
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseDeleting
	})
	ops := operationFileOps{policy: b.fileOpsPolicy}
	remove := b.localDeleteHooks.remove
	if remove == nil {
		remove = ops.remove
	}
	// Strict: the first problem stops the rest of its root. Relaxed: only the
	// directories above a kept entry stay, and they are not reported again.
	strict := session.behavior.StrictSourceChecks
	blockedRoots := make(map[int]bool)
	kept := make(map[string]struct{})
	keep := func(entry plannedLocalEntry) {
		if strict {
			blockedRoots[entry.RootID] = true
		} else {
			kept[entry.SourcePath] = struct{}{}
		}
	}
	holdsKept := func(directory string) bool {
		for path := range kept {
			if localPathInside(path, directory) {
				return true
			}
		}
		return false
	}
	for _, entry := range plan.permanentEntries {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		if entry.Action == plannedSourceUnreadable {
			session.recordLocalDeleteFailure(entry, nil)
			session.addError(OperationIssue{
				Path: entry.SourcePath, Message: entry.Problem,
				Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
			})
			continue
		}
		if blockedRoots[entry.RootID] || entry.Action == plannedSourceRetained ||
			entry.Kind == FileKindDirectory && holdsKept(entry.SourcePath) {
			// A directory above an unreadable entry cannot become empty.
			session.recordLocalDeleteFailure(entry, nil)
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Workers[0] = FileOperationWorkerSnapshot{
				Index: 0, SourcePath: entry.SourcePath,
			}
		})
		if b.localDeleteHooks.beforePermanentRemove != nil {
			b.localDeleteHooks.beforePermanentRemove(entry.SourcePath)
		}
		if err := revalidateLocalRemovalEntry(ops, entry, entry.Kind == FileKindDirectory, strict); err != nil {
			keep(entry)
			session.recordLocalDeleteFailure(entry, err)
			continue
		}
		if err := remove(entry.SourcePath); err != nil {
			keep(entry)
			session.recordLocalDeleteFailure(entry, fmt.Errorf("delete %s: %w", entry.SourcePath, err))
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			if entry.Kind == FileKindDirectory {
				snapshot.Progress.CompletedDirs++
			} else {
				snapshot.Progress.CompletedFiles++
				if entry.Kind == FileKindRegular {
					snapshot.Progress.CompletedBytes += entry.Info.Size()
				}
			}
		})
	}
	return nil
}

func (session *fileOperationSession) recordLocalDeleteFailure(entry plannedLocalEntry, err error) {
	session.update(func(snapshot *FileOperationSnapshot) {
		if entry.Kind == FileKindDirectory {
			snapshot.Progress.FailedDirs++
		} else {
			snapshot.Progress.FailedFiles++
		}
	})
	if err != nil {
		session.addError(OperationIssue{
			Path: entry.SourcePath, Message: err.Error(),
			Stage: OperationFailureStageDelete, Severity: OperationFailureSeverityError,
		})
	}
}

func (b *Browser) prepareSFTPDelete(ctx context.Context, session *fileOperationSession, behavior FileOperationBehavior) error {
	plan, err := b.buildSFTPDeletePlan(ctx, session.provider, behavior)
	if err != nil {
		return err
	}
	session.mu.Lock()
	session.sftpDeletePlan = plan
	session.snapshotValue.Totals = plan.totals
	session.snapshotValue.Workers = []FileOperationWorkerSnapshot{{Index: 0}}
	session.snapshotValue.Revision++
	session.mu.Unlock()
	return nil
}

func (b *Browser) buildSFTPDeletePlan(ctx context.Context, provider operationSourceProvider, behavior FileOperationBehavior) (*sftpDeletePlan, error) {
	if provider == nil {
		return nil, errors.New("delete source selection is unavailable")
	}
	summary := provider.Summary()
	if summary.Capabilities.HasLocal {
		return nil, errors.New("Delete cannot mix local Trash and permanent SFTP sources")
	}
	if summary.Capabilities.HasArchive {
		return nil, errors.New("archive Delete is not supported")
	}
	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, _, err := decodeRemotePath(source.Path); err != nil {
			return errors.New("Delete cannot mix local Trash and permanent SFTP sources")
		}
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("delete source selection is empty")
	}
	plan := &sftpDeletePlan{}
	for _, source := range sources {
		endpoint, display, err := b.resolveCopyEndpoint(source.Path)
		if err != nil || !endpoint.isRemote() {
			return nil, errors.New("SFTP delete source is unavailable")
		}
		if path.Clean(endpoint.RemotePath) == path.Clean(endpoint.Session.info.RootPath) {
			return nil, fmt.Errorf("delete denied: refusing to delete the SFTP session root: %s", display)
		}
		info, err := endpoint.Session.Lstat(ctx, endpoint.RemotePath)
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, endpoint, behavior, err) {
				return nil, fmt.Errorf("inspect SFTP delete source %s: %w", display, redactRemoteError(err))
			}
			plan.addUnreadable(sftpDeleteEntry{
				path: display, endpoint: endpoint,
				info: unreadableSourceInfo(path.Base(endpoint.RemotePath), FileKind(source.Kind)),
			}, unreadableSourceMessage(endpoint, err))
			continue
		}
		guard := newRemoteTraversalGuard(b.remoteTraversalLimits)
		if _, err := b.walkSFTPDeleteEntry(ctx, plan, behavior, guard, endpoint, display, info, 0); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(plan.entries, func(left, right int) bool {
		if plan.entries[left].depth != plan.entries[right].depth {
			return plan.entries[left].depth > plan.entries[right].depth
		}
		return !plan.entries[left].info.IsDir() && plan.entries[right].info.IsDir()
	})
	return plan, nil
}

func (plan *sftpDeletePlan) addUnreadable(entry sftpDeleteEntry, message string) {
	entry.problem = message
	plan.entries = append(plan.entries, entry)
	if entry.info.IsDir() {
		plan.totals.Dirs++
	} else {
		plan.totals.Files++
	}
}

// walkSFTPDeleteEntry reports whether the entry stays in place because it,
// or something below it, could not be read.
func (b *Browser) walkSFTPDeleteEntry(ctx context.Context, plan *sftpDeletePlan, behavior FileOperationBehavior, guard *remoteTraversalGuard, endpoint plannedCopyEndpoint, display string, info os.FileInfo, depth int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	entry := sftpDeleteEntry{path: display, endpoint: endpoint, info: info, depth: depth}
	if info.IsDir() {
		if err := guard.Enter(endpoint.RemotePath, depth); err != nil {
			return false, err
		}
		children, err := endpoint.Session.ReadDir(ctx, endpoint.RemotePath)
		if err != nil {
			if sourceInspectionFatal(ctx, endpoint, behavior, err) {
				return false, fmt.Errorf("read SFTP delete directory %s: %w", display, redactRemoteError(err))
			}
			plan.addUnreadable(entry, unreadableSourceMessage(endpoint, err))
			return true, nil
		}
		sort.SliceStable(children, func(left, right int) bool {
			return children[left].Name() < children[right].Name()
		})
		for _, child := range children {
			childEndpoint, err := copyEndpointProviderChild(endpoint, child.Name())
			if err != nil {
				return false, err
			}
			childDisplay := copyEndpointDisplay(childEndpoint, copyDisplayJoin(display, child.Name()))
			// The listing already describes the child. Only a directory is
			// inspected again, so a server that follows links in listings
			// cannot lead the walk through one.
			childInfo, err := child, error(nil)
			if child.IsDir() {
				childInfo, err = endpoint.Session.Lstat(ctx, childEndpoint.RemotePath)
			}
			if errors.Is(err, fs.ErrNotExist) && behavior.UnreadableSources != UnreadableSourcesAbort {
				// Already gone, which is what Delete wants.
				continue
			}
			if err != nil {
				if sourceInspectionFatal(ctx, childEndpoint, behavior, err) {
					return false, fmt.Errorf("inspect SFTP delete entry %s: %w", childDisplay, redactRemoteError(err))
				}
				plan.addUnreadable(sftpDeleteEntry{
					path: childDisplay, endpoint: childEndpoint, depth: depth + 1,
					info: unreadableSourceInfo(child.Name(), fileKindForMode(child.Mode())),
				}, unreadableSourceMessage(childEndpoint, err))
				entry.retained = true
				continue
			}
			retained, err := b.walkSFTPDeleteEntry(ctx, plan, behavior, guard, childEndpoint, childDisplay, childInfo, depth+1)
			if err != nil {
				return false, err
			}
			entry.retained = entry.retained || retained
		}
		plan.totals.Dirs++
	} else {
		plan.totals.Files++
		if info.Mode().IsRegular() {
			plan.totals.Bytes += info.Size()
		}
	}
	// Only the strict check before removal compares the link target.
	if behavior.StrictSourceChecks && fileKindForMode(info.Mode()) == FileKindSymlink {
		target, err := endpoint.Session.ReadLink(ctx, endpoint.RemotePath)
		if err != nil {
			if sourceInspectionFatal(ctx, endpoint, behavior, err) {
				return false, fmt.Errorf("read SFTP delete symlink %s: %w", display, redactRemoteError(err))
			}
			// Totals already count this entry.
			entry.problem = unreadableSourceMessage(endpoint, err)
			plan.entries = append(plan.entries, entry)
			return true, nil
		}
		entry.linkTarget = target
	}
	plan.entries = append(plan.entries, entry)
	return entry.retained, nil
}

func revalidateSFTPDeleteEntry(ctx context.Context, entry sftpDeleteEntry, directoryContentsRemoved bool) error {
	planned := plannedLocalEntry{
		Source: entry.endpoint, Info: entry.info,
		Kind: fileKindForMode(entry.info.Mode()), LinkTarget: entry.linkTarget,
	}
	return revalidateRemoteRemovalEntry(ctx, planned, directoryContentsRemoved)
}

func (b *Browser) executeSFTPDelete(ctx context.Context, session *fileOperationSession) error {
	session.mu.Lock()
	plan := session.sftpDeletePlan
	session.mu.Unlock()
	if plan == nil {
		return errors.New("SFTP delete plan is unavailable")
	}
	session.update(func(snapshot *FileOperationSnapshot) {
		snapshot.Phase = FileOperationPhaseDeleting
	})
	// Remote paths of entries that failed and therefore stay.
	var kept []string
	for index, entry := range plan.entries {
		if err := session.checkpoint(ctx); err != nil {
			return err
		}
		holdsKept := false
		if entry.info.IsDir() {
			for _, keptPath := range kept {
				holdsKept = holdsKept || remotePathInside(keptPath, entry.endpoint.RemotePath)
			}
		}
		if entry.problem != "" || entry.retained || holdsKept {
			// A directory above an entry that stays cannot become empty; only
			// that entry itself is reported.
			session.update(func(snapshot *FileOperationSnapshot) {
				if entry.info.IsDir() {
					snapshot.Progress.FailedDirs++
				} else {
					snapshot.Progress.FailedFiles++
				}
			})
			if entry.problem != "" {
				session.addError(OperationIssue{
					Path: entry.path, Message: entry.problem,
					Stage: OperationFailureStageReadSource, Severity: OperationFailureSeverityError,
				})
			}
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			snapshot.Workers[0] = FileOperationWorkerSnapshot{
				Index: 0, SourcePath: entry.path,
			}
		})
		// Relaxed: one request per entry. REMOVE takes no directory with
		// content and RMDIR takes nothing else, so nothing unplanned with
		// content can go; strict mode compares with the plan first.
		var err error
		if session.behavior.StrictSourceChecks {
			err = revalidateSFTPDeleteEntry(ctx, entry, entry.info.IsDir())
		}
		if err == nil {
			if entry.info.IsDir() {
				err = entry.endpoint.Session.RemoveDirectory(ctx, entry.endpoint.RemotePath)
			} else {
				err = entry.endpoint.Session.Remove(ctx, entry.endpoint.RemotePath)
			}
		}
		if err != nil {
			redacted := redactRemoteError(err)
			session.update(func(snapshot *FileOperationSnapshot) {
				if entry.info.IsDir() {
					snapshot.Progress.FailedDirs++
				} else {
					snapshot.Progress.FailedFiles++
				}
			})
			session.addError(OperationIssue{
				Path: entry.path, Message: redacted.Error(),
				Stage: OperationFailureStageDelete, Severity: OperationFailureSeverityError,
			})
			if !entry.endpoint.Session.filesystemAvailable() || operationFailureIsSFTPReconnectable(err) {
				session.markUnscheduledSFTPDeletes(plan.entries[index+1:])
				break
			}
			kept = append(kept, entry.endpoint.RemotePath)
			continue
		}
		session.update(func(snapshot *FileOperationSnapshot) {
			if entry.info.IsDir() {
				snapshot.Progress.CompletedDirs++
			} else {
				snapshot.Progress.CompletedFiles++
				if entry.info.Mode().IsRegular() {
					snapshot.Progress.CompletedBytes += entry.info.Size()
				}
			}
		})
	}
	return nil
}

func (session *fileOperationSession) markUnscheduledSFTPDeletes(entries []sftpDeleteEntry) {
	session.update(func(snapshot *FileOperationSnapshot) {
		for _, entry := range entries {
			if entry.info.IsDir() {
				snapshot.Progress.FailedDirs++
			} else {
				snapshot.Progress.FailedFiles++
			}
		}
	})
	if len(entries) > 0 {
		session.addIssue(OperationIssue{
			Message: fmt.Sprintf("%d remaining SFTP delete entries were not scheduled after the session became unavailable.", len(entries)),
			Stage:   OperationFailureStageDelete, Severity: OperationFailureSeverityError,
		})
	}
}
