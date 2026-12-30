package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const fileOperationConflictExampleLimit = 10

type plannedConflictAction uint8

const (
	plannedTransfer plannedConflictAction = iota
	plannedSkipExisting
	plannedOverwrite
	plannedSkipOverwriteUnavailable
	plannedSkipIncompatible
	plannedSourceUnavailable
	plannedSkipSameFile
	// plannedSkipSameName is an entry that a later one of the operation
	// replaces, see settleSameNameTargets.
	plannedSkipSameName
	plannedSourceUnreadable
	// plannedSourceRetained is a Delete directory above an unreadable entry.
	plannedSourceRetained
)

type plannedLocalEntry struct {
	RootID            int
	SourcePath        string
	ArchiveSourcePath string
	TargetPath        string
	Source            plannedCopyEndpoint
	Target            plannedCopyEndpoint
	Kind              FileKind
	Info              os.FileInfo
	LinkTarget        string
	Depth             int
	Action            plannedConflictAction
	// Problem is the reason of a plannedSourceUnreadable or plannedSkipSameName
	// entry.
	Problem string
	// TargetAbsent and TargetInfo are set by target classification.
	TargetAbsent bool
	TargetInfo   os.FileInfo
	// KeepBoth marks an item renamed by the keep-both decision; its commit
	// may move on to the next number.
	KeepBoth bool
	// ViaBackup replaces an SFTP target through a backup sibling because the
	// server has no posix-rename and the user opted in.
	ViaBackup bool
	// SameNameGroup numbers the entries of an operation that share one
	// destination name; SameName tells which source had it before this one.
	SameNameGroup int
	SameName      string
	// Native marks a Move entry that is renamed instead of copied. A native
	// directory is listed in Transfers and was not descended into.
	Native bool
}

type plannedCopyEndpoint struct {
	RemotePath string
	Session    *remoteSession
}

func (endpoint plannedCopyEndpoint) isRemote() bool {
	return endpoint.Session != nil
}

type fileOperationPlan struct {
	Directories       []plannedLocalEntry
	Transfers         []plannedLocalEntry
	DirectoryMetadata []plannedLocalEntry
	// finishLater takes over the metadata of a folder that is still written to.
	finishLater           func(plannedLocalEntry) bool
	localFinalRoots       map[int]string
	Totals                FileOperationTotals
	CreateTargetDirectory bool
	// TargetParents are the missing ancestors created before anything else.
	TargetParents   []plannedTargetParent
	TargetDirectory string
	// SourceArchive names the archive that is extracted.
	SourceArchive   string
	TargetEndpoint  plannedCopyEndpoint
	ConflictSummary *FileOperationConflictSummary
	UsesSFTP        bool
	UsesArchive     bool
	// nativeMove reports whether a Move entry can be renamed to its target.
	// It is nil for every operation other than Move.
	nativeMove func(entry plannedLocalEntry) bool
}

// addNativeMove plans the entry as a rename when the Move allows it: the
// target is absent, or it is a leaf that the conflict policy may replace.
func (plan *fileOperationPlan) addNativeMove(entry plannedLocalEntry) bool {
	if plan.nativeMove == nil ||
		(entry.Action != plannedOverwrite && (entry.Action != plannedTransfer || !entry.TargetAbsent)) {
		return false
	}
	// Only a file or symlink may take the place of an existing one, as in Copy.
	if entry.Action == plannedOverwrite && entry.Kind != FileKindRegular && entry.Kind != FileKindSymlink {
		return false
	}
	if !plan.nativeMove(entry) {
		return false
	}
	entry.Native = true
	plan.Transfers = append(plan.Transfers, entry)
	if entry.Kind == FileKindDirectory {
		plan.Totals.Dirs++
		return true
	}
	plan.Totals.Files++
	if entry.Kind == FileKindRegular {
		plan.Totals.Bytes += entry.Info.Size()
	}
	return true
}

func validFileConflictPolicy(policy FileConflictPolicy) bool {
	return policy == FileConflictAsk || policy == FileConflictSkip || policy == FileConflictOverwrite ||
		policy == FileConflictOverwriteOlder || policy == FileConflictKeepBoth
}

func validFileOperationWorkers(workers int) bool {
	return workers == 1 || workers == 2 || workers == 4 || workers == 8
}

func (b *Browser) buildLocalCopyPlan(ctx context.Context, request CopyOperationRequest, provider operationSourceProvider) (*fileOperationPlan, error) {
	if provider == nil {
		return nil, errors.New("copy source selection is unavailable")
	}
	var sources []CopySource
	if err := provider.ForEach(ctx, func(source CopySource) error {
		if _, _, err := decodeRemotePath(source.Path); err == nil {
			return errors.New("SFTP source cannot use the local copy plan")
		}
		if _, ok := parseArchiveVirtualPath(source.Path); ok {
			return errors.New("archive source cannot use the local copy plan")
		}
		cleanPath, err := cleanAbsolutePath(source.Path)
		if err != nil {
			return fmt.Errorf("resolve copy source: %w", err)
		}
		source.Path = cleanPath
		sources = append(sources, source)
		return nil
	}); err != nil {
		return nil, err
	}
	sources = collapseCopySources(sources)
	if len(sources) == 0 {
		return nil, errors.New("copy source selection is empty")
	}
	if len(sources) > 1 && !request.TargetIsDirectory {
		return nil, errors.New("multiple copy sources require Into folder target mode")
	}

	targetPath, err := cleanAbsolutePath(request.TargetPath)
	if err != nil {
		return nil, fmt.Errorf("resolve copy target: %w", err)
	}
	plan := &fileOperationPlan{TargetDirectory: targetPath}
	if request.TargetIsDirectory {
		targetInfo, statErr := b.fileOpsPolicy.Lstat(targetPath)
		switch {
		case statErr == nil && !targetInfo.IsDir():
			return nil, fmt.Errorf("copy target is not a directory: %s", targetPath)
		case statErr == nil:
		case errors.Is(statErr, fs.ErrNotExist):
			if plan.TargetParents, err = b.planTargetParents(ctx, plannedCopyEndpoint{}, filepath.Dir(targetPath)); err != nil {
				return nil, err
			}
			if err := b.checkCreateTargetFolder(plan.TargetParents, targetPath); err != nil {
				return nil, err
			}
			plan.CreateTargetDirectory = true
		default:
			return nil, fmt.Errorf("inspect copy target: %w", statErr)
		}
	} else if plan.TargetParents, err = b.planTargetParents(ctx, plannedCopyEndpoint{}, filepath.Dir(targetPath)); err != nil {
		return nil, err
	}

	for rootID, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rootTarget := targetPath
		if request.TargetIsDirectory {
			rootTarget = filepath.Join(targetPath, filepath.Base(source.Path))
		}
		info, err := b.fileOpsPolicy.Lstat(source.Path)
		if err != nil {
			if len(sources) == 1 || sourceInspectionFatal(ctx, plannedCopyEndpoint{}, request.Behavior, err) {
				return nil, fmt.Errorf("inspect copy source %s: %w", source.Path, err)
			}
			kind := FileKind(source.Kind)
			plan.addUnreadable(plannedLocalEntry{
				RootID: rootID, SourcePath: source.Path, TargetPath: rootTarget,
				Kind: kind, Info: unreadableSourceInfo(filepath.Base(source.Path), kind),
			}, unreadableSourceMessage(plannedCopyEndpoint{}, err))
			continue
		}
		if source.Path == rootTarget {
			return nil, fmt.Errorf("copy source and target are the same: %s", source.Path)
		}
		if info.IsDir() && localPathInside(rootTarget, source.Path) {
			return nil, fmt.Errorf("copy target is inside source directory: %s", source.Path)
		}
		switch localTargetAliasOfSource(b.fileOpsPolicy, info, rootTarget) {
		case localTargetAliasSame:
			return nil, fmt.Errorf("copy source and target are the same: %s", source.Path)
		case localTargetAliasInside:
			return nil, fmt.Errorf("copy target is inside source directory: %s", source.Path)
		}
		policyTarget := rootTarget
		if plan.CreateTargetDirectory {
			// The explicit Into-folder target is policy-approved above and is
			// created by the executor. Its mapped roots cannot require their
			// not-yet-created parent to exist during planning.
			policyTarget = targetPath
		}
		policyTarget = targetParentPolicyPath(plan.TargetParents, policyTarget)
		if err := b.fileOpsPolicy.CheckCopyEntry(source.Path, policyTarget); err != nil {
			return nil, err
		}
		if err := b.walkLocalCopyEntry(ctx, request, plan, rootID, source.Path, rootTarget, info, 0, false); err != nil {
			return nil, err
		}
	}

	if _, err := b.finishConflictPlans(ctx, plan); err != nil {
		return nil, err
	}
	applyConflictPolicies(request.ConflictPolicy, b.conflictTargetExists(ctx), plan)
	return plan, nil
}

func operationCopySourceLeaf(source CopySource) (string, error) {
	if _, remotePath, err := decodeRemotePath(source.Path); err == nil {
		if remotePath == "/" {
			return "", errors.New("copy source has no usable name")
		}
		leaf := path.Base(remotePath)
		child, childErr := remoteProviderChild("/", leaf)
		if childErr != nil || child != "/"+leaf {
			return "", errors.New("copy source has no usable name")
		}
		return leaf, nil
	}
	if archivePath, ok := parseArchiveVirtualPath(source.Path); ok {
		entryPath := strings.Trim(path.Clean(archivePath.EntryPath), "/")
		if entryPath == "" || entryPath == "." {
			return "", errors.New("copy source has no usable name")
		}
		leaf := path.Base(entryPath)
		child, childErr := remoteProviderChild("/", leaf)
		if childErr != nil || child != "/"+leaf {
			return "", errors.New("copy source has no usable name")
		}
		return leaf, nil
	}
	cleanPath, err := cleanAbsolutePath(source.Path)
	if err != nil {
		return "", fmt.Errorf("resolve copy source: %w", err)
	}
	leaf := filepath.Base(cleanPath)
	if leaf == "." || cleanPath == filepath.Dir(cleanPath) {
		return "", errors.New("copy source has no usable name")
	}
	return leaf, nil
}

// finishConflictPlans completes the classification once every plan of an
// operation is built, and returns the summary of all of them. It decides
// nothing: applyConflictPolicies follows, now or after the prompt.
func (b *Browser) finishConflictPlans(ctx context.Context, plans ...*fileOperationPlan) (*FileOperationConflictSummary, error) {
	if err := b.markSameNameTargets(ctx, plans...); err != nil {
		return nil, err
	}
	var summary *FileOperationConflictSummary
	for _, plan := range plans {
		slices.SortStableFunc(plan.Directories, func(left, right plannedLocalEntry) int {
			if left.Depth != right.Depth {
				return left.Depth - right.Depth
			}
			return strings.Compare(left.TargetPath, right.TargetPath)
		})
		plan.sortDirectoryMetadata()
		plan.ConflictSummary = summarizeLocalCopyConflicts(plan)
		summary = mergeFileOperationConflictSummaries(summary, plan.ConflictSummary)
	}
	return summary, nil
}

// sortDirectoryMetadata orders the final metadata pass children first.
func (plan *fileOperationPlan) sortDirectoryMetadata() {
	plan.DirectoryMetadata = slices.Clone(plan.Directories)
	slices.SortStableFunc(plan.DirectoryMetadata, func(left, right plannedLocalEntry) int {
		if left.Depth != right.Depth {
			return right.Depth - left.Depth
		}
		return strings.Compare(left.TargetPath, right.TargetPath)
	})
}

func (b *Browser) walkLocalCopyEntry(ctx context.Context, request CopyOperationRequest, plan *fileOperationPlan, rootID int, sourcePath string, targetPath string, info os.FileInfo, depth int, parentIncompatible bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if request.SkipMacOSClutter && ShouldSkipMacOSClutter(sourcePath, info, b.readClutterHeader) {
		return nil
	}
	entry := plannedLocalEntry{
		RootID:     rootID,
		SourcePath: sourcePath, TargetPath: targetPath,
		Kind: fileKindForMode(info.Mode()), Info: info, Depth: depth,
	}
	if entry.Kind == FileKindSymlink {
		linkTarget, err := b.fileOpsPolicy.Readlink(sourcePath)
		if err != nil {
			if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, request.Behavior, err) {
				return fmt.Errorf("read copy source symlink %s: %w", sourcePath, err)
			}
			plan.addUnreadable(entry, unreadableSourceMessage(plannedCopyEndpoint{}, err))
			return nil
		}
		entry.LinkTarget = linkTarget
	}
	if parentIncompatible {
		entry.Action = plannedSkipIncompatible
	} else {
		if err := classifyLocalCopyTarget(b.fileOpsPolicy, &entry); err != nil {
			return err
		}
		if plan.addNativeMove(entry) {
			return nil
		}
	}
	switch entry.Kind {
	case FileKindDirectory:
		// An unlistable directory is not created at the destination: an empty
		// folder there would look like a finished copy.
		children, err := b.fileOpsPolicy.ReadDirIdentity(sourcePath, info)
		if err != nil {
			if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, request.Behavior, err) {
				return fmt.Errorf("list copy source directory %s: %w", sourcePath, err)
			}
			plan.addUnreadable(entry, unreadableSourceMessage(plannedCopyEndpoint{}, err))
			return nil
		}
		plan.Directories = append(plan.Directories, entry)
		plan.Totals.Dirs++
		for _, child := range children {
			if err := ctx.Err(); err != nil {
				return err
			}
			childPath := filepath.Join(sourcePath, child.Name())
			childInfo, err := b.fileOpsPolicy.Lstat(childPath)
			if err != nil {
				if sourceInspectionFatal(ctx, plannedCopyEndpoint{}, request.Behavior, err) {
					return fmt.Errorf("inspect copy source %s: %w", childPath, err)
				}
				kind := fileKindForMode(child.Type())
				plan.addUnreadable(plannedLocalEntry{
					RootID: rootID, SourcePath: childPath, TargetPath: filepath.Join(targetPath, child.Name()),
					Kind: kind, Info: unreadableSourceInfo(child.Name(), kind), Depth: depth + 1,
				}, unreadableSourceMessage(plannedCopyEndpoint{}, err))
				continue
			}
			if err := b.walkLocalCopyEntry(ctx, request, plan, rootID, childPath, filepath.Join(targetPath, child.Name()), childInfo, depth+1, entry.Action == plannedSkipIncompatible); err != nil {
				return err
			}
		}
	case FileKindRegular, FileKindSymlink:
		plan.Transfers = append(plan.Transfers, entry)
		plan.Totals.Files++
		if entry.Kind == FileKindRegular {
			plan.Totals.Bytes += info.Size()
		}
	default:
		plan.Totals.Files++
		plan.Transfers = append(plan.Transfers, entry)
	}
	return nil
}

func classifyLocalCopyTarget(policy *FilesystemPolicy, entry *plannedLocalEntry) error {
	if policy == nil {
		return errors.New("filesystem policy is not configured")
	}
	if policy.mode == FilesystemModeSandbox {
		if _, err := policy.sandboxRelativePath(entry.TargetPath); err != nil {
			return fmt.Errorf("copy destination denied: %w", err)
		}
	}
	targetInfo, err := policy.Lstat(entry.TargetPath)
	if errors.Is(err, fs.ErrNotExist) {
		entry.Action = plannedTransfer
		entry.TargetAbsent = true
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect copy target %s: %w", entry.TargetPath, err)
	}
	entry.TargetInfo = targetInfo
	if entry.Info != nil && os.SameFile(entry.Info, targetInfo) {
		// A different spelling of the source itself (case, normalization or a
		// hard link). Replacing it would replace the source with a copy of itself.
		entry.Action = plannedSkipSameFile
		return nil
	}
	targetKind := fileKindForMode(targetInfo.Mode())
	if entry.Kind == FileKindDirectory && targetKind == FileKindDirectory {
		entry.Action = plannedTransfer
		return nil
	}
	if entry.Kind == FileKindDirectory || targetKind == FileKindDirectory ||
		(targetKind != FileKindRegular && targetKind != FileKindSymlink) {
		entry.Action = plannedSkipIncompatible
		return nil
	}
	entry.Action = plannedOverwrite
	return nil
}

func summarizeLocalCopyConflicts(plan *fileOperationPlan) *FileOperationConflictSummary {
	summary := &FileOperationConflictSummary{Examples: []OperationIssue{}}
	for _, entry := range append(append([]plannedLocalEntry{}, plan.Directories...), plan.Transfers...) {
		if entry.Action == plannedSourceUnreadable {
			summary.Unreadable++
		}
		if entry.Action != plannedOverwrite && entry.Action != plannedSkipOverwriteUnavailable && entry.Action != plannedSkipIncompatible {
			continue
		}
		switch entry.Action {
		case plannedOverwrite:
			summary.Overwriteable++
			if conflictSourceNewer(entry) {
				summary.SourceNewer++
			} else {
				summary.SourceNotNewer++
			}
		case plannedSkipOverwriteUnavailable:
			summary.OverwriteUnavailable++
		default:
			summary.Incompatible++
		}
		if len(summary.Examples) < fileOperationConflictExampleLimit {
			message := "Destination already exists."
			if entry.SameName != "" {
				message = entry.SameName
			}
			summary.Examples = append(summary.Examples, OperationIssue{
				Path: entry.SourcePath, Target: entry.TargetPath, Message: message,
				Stage: OperationFailureStagePrepare, Severity: OperationFailureSeverityError,
			})
		} else {
			summary.Omitted++
		}
	}
	if summary.Overwriteable == 0 && summary.OverwriteUnavailable == 0 && summary.Incompatible == 0 {
		return nil
	}
	return summary
}

type localTargetAlias uint8

const (
	localTargetAliasNone localTargetAlias = iota
	localTargetAliasSame
	localTargetAliasInside
)

// localTargetAliasOfSource reports whether targetPath, or one of its existing
// ancestors, is the source object under a different spelling. String
// comparison misses this on case- and normalization-insensitive volumes.
func localTargetAliasOfSource(policy *FilesystemPolicy, sourceInfo os.FileInfo, targetPath string) localTargetAlias {
	if policy == nil || sourceInfo == nil {
		return localTargetAliasNone
	}
	for current := targetPath; ; {
		// The target leaf is compared as an entry. Its ancestors are resolved,
		// so a symlinked ancestor that leads back into the source is caught.
		inspect := policy.Stat
		if current == targetPath {
			inspect = policy.Lstat
		}
		if info, err := inspect(current); err == nil && os.SameFile(sourceInfo, info) {
			if current == targetPath {
				return localTargetAliasSame
			}
			return localTargetAliasInside
		}
		parent := filepath.Dir(current)
		if parent == current || !sourceInfo.IsDir() {
			return localTargetAliasNone
		}
		current = parent
	}
}

// localPathsDifferOnlyBySpelling reports whether two paths name the same
// directory entry apart from letter case or Unicode normalization.
func localPathsDifferOnlyBySpelling(left string, right string) bool {
	if left == right || filepath.Dir(left) != filepath.Dir(right) {
		return false
	}
	return strings.EqualFold(norm.NFC.String(filepath.Base(left)), norm.NFC.String(filepath.Base(right)))
}

// localDirectoryHasExactEntry reports whether the directory lists an entry
// with exactly this name. On a case-sensitive volume two hard links may differ
// only by spelling; they are then separate entries, not one alias.
func localDirectoryHasExactEntry(policy *FilesystemPolicy, path string) (bool, error) {
	entries, err := policy.ReadDir(filepath.Dir(path))
	if err != nil {
		return false, err
	}
	name := filepath.Base(path)
	for _, entry := range entries {
		if entry.Name() == name {
			return true, nil
		}
	}
	return false, nil
}

func localPathInside(candidate string, directory string) bool {
	relative, err := filepath.Rel(directory, candidate)
	return err == nil && relative != "." && relative != ".." &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func cleanLocalPathEqualOrInside(candidate string, root string) bool {
	candidate, candidateErr := cleanAbsolutePath(candidate)
	root, rootErr := cleanAbsolutePath(root)
	if candidateErr != nil || rootErr != nil {
		return false
	}
	relative, err := filepath.Rel(root, candidate)
	return err == nil && (relative == "." ||
		(relative != ".." && !filepath.IsAbs(relative) &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator))))
}

func (b *Browser) readClutterHeader(path string, length int) ([]byte, error) {
	file, err := b.fileOpsPolicy.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	buffer := make([]byte, length)
	count, err := io.ReadFull(file, buffer)
	if errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	return buffer[:count], err
}
