package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// conflictSourceNewerTolerance covers FAT's two-second timestamps; a source
// within it is not newer.
const conflictSourceNewerTolerance = 2 * time.Second

// keepBothNameLimit bounds the search for a free "name (N)".
const keepBothNameLimit = 1_000_000

// keepBothCommitRetries bounds renaming again when the chosen name was taken
// between planning and commit.
const keepBothCommitRetries = 20

// conflictNames finds free names for the keep-both decision. One value serves
// a whole operation, so two of its items never get the same new name.
type conflictNames struct {
	// lstat returns nil for an existing path and fs.ErrNotExist for a free one.
	lstat func(endpoint plannedCopyEndpoint, display string) error
	// taken holds the targets planned or chosen so far. Names that any volume
	// or server could take as one count as one; that only skips a number.
	taken map[string]struct{}
	// numbers holds the next number to try for a name.
	numbers map[string]int
	// localFold returns how the volume holding a path folds names, or nil.
	localFold func(path string) func(string) string
}

func (names *conflictNames) key(endpoint plannedCopyEndpoint, display string) string {
	return sameNameCandidateKey(plannedLocalEntry{Target: endpoint, TargetPath: display})
}

type conflictTargetExists = *conflictNames

func (b *Browser) conflictTargetExists(ctx context.Context) conflictTargetExists {
	return &conflictNames{
		lstat: func(endpoint plannedCopyEndpoint, display string) error {
			_, err := b.copyEndpointLstat(ctx, endpoint, display)
			return err
		},
		taken: map[string]struct{}{}, numbers: map[string]int{}, localFold: b.localNameFold,
	}
}

func (names *conflictNames) reserve(endpoint plannedCopyEndpoint, display string) {
	names.taken[names.key(endpoint, display)] = struct{}{}
}

func conflictSourceNewer(entry plannedLocalEntry) bool {
	if entry.Info == nil || entry.TargetInfo == nil {
		return false
	}
	return entry.Info.ModTime().Sub(entry.TargetInfo.ModTime()) > conflictSourceNewerTolerance
}

// applyConflictPolicies applies the operation's one conflict decision to all
// its plans. Ask leaves them as classified until the prompt is answered.
func applyConflictPolicies(policy FileConflictPolicy, names conflictTargetExists, plans ...*fileOperationPlan) {
	if policy == FileConflictAsk {
		return
	}
	if policy == FileConflictKeepBoth {
		for _, plan := range plans {
			for _, entry := range plan.Directories {
				names.reserve(entry.Target, entry.TargetPath)
			}
			for _, entry := range plan.Transfers {
				names.reserve(entry.Target, entry.TargetPath)
			}
		}
	}
	for _, plan := range plans {
		applyConflictPolicy(plan, policy, names)
	}
	settleSameNameTargets(plans...)
}

// applyConflictPolicy decides every entry on its own, see
// applyConflictPolicies.
func applyConflictPolicy(plan *fileOperationPlan, policy FileConflictPolicy, exists conflictTargetExists) {
	switch policy {
	case FileConflictPolicy(ResolveFileConflictOverwriteNonAtomic):
		for index := range plan.Transfers {
			entry := &plan.Transfers[index]
			if entry.Action == plannedSkipOverwriteUnavailable {
				entry.Action, entry.ViaBackup = plannedOverwrite, true
			}
		}
	case FileConflictSkip:
		for index := range plan.Transfers {
			entry := &plan.Transfers[index]
			if entry.Action == plannedOverwrite || entry.Action == plannedSkipOverwriteUnavailable {
				entry.Action = plannedSkipExisting
			}
		}
	case FileConflictOverwriteOlder:
		for index := range plan.Transfers {
			entry := &plan.Transfers[index]
			if (entry.Action == plannedOverwrite || entry.Action == plannedSkipOverwriteUnavailable) &&
				!conflictSourceNewer(*entry) {
				entry.Action = plannedSkipExisting
			}
		}
	case FileConflictKeepBoth:
		applyKeepBoth(plan, exists)
	}
}

type keepBothRemap struct {
	rootID                 int
	oldDisplay, newDisplay string
	oldRemote, newRemote   string
}

// applyKeepBoth gives every incoming item that meets an existing one a new
// name. An item below a renamed folder follows that folder.
func applyKeepBoth(plan *fileOperationPlan, exists conflictTargetExists) {
	var remaps []keepBothRemap
	var fold func(string) string
	if !plan.TargetEndpoint.isRemote() {
		fold = exists.localFold(plan.TargetDirectory)
	}
	follow := func(entry *plannedLocalEntry) bool {
		for _, remap := range remaps {
			// Two roots can have one name; each keeps its own number.
			if remap.rootID != entry.RootID || !copyEndpointInside(entry.Target, entry.TargetPath, plannedCopyEndpoint{RemotePath: remap.oldRemote, Session: entry.Target.Session}, remap.oldDisplay) {
				continue
			}
			if entry.Target.isRemote() {
				entry.Target.RemotePath = remap.newRemote + strings.TrimPrefix(entry.Target.RemotePath, remap.oldRemote)
				entry.TargetPath = copyEndpointDisplay(entry.Target, "")
			} else {
				entry.TargetPath = remap.newDisplay + strings.TrimPrefix(entry.TargetPath, remap.oldDisplay)
			}
			// What could not be read stays reported as such.
			if entry.Action == plannedSkipIncompatible {
				entry.Action, entry.TargetAbsent, entry.TargetInfo = plannedTransfer, true, nil
			}
			return true
		}
		return false
	}
	rename := func(entry *plannedLocalEntry) bool {
		endpoint, display, ok := keepBothFreeName(entry.Target, entry.TargetPath, entry.Kind == FileKindDirectory, exists)
		if !ok {
			return false
		}
		if entry.Depth == 0 && plan.localFinalRoots[entry.RootID] == entry.TargetPath {
			plan.localFinalRoots[entry.RootID] = display
		}
		if entry.Kind == FileKindDirectory {
			remaps = append(remaps, keepBothRemap{
				rootID:     entry.RootID,
				oldDisplay: entry.TargetPath, newDisplay: display,
				oldRemote: entry.Target.RemotePath, newRemote: endpoint.RemotePath,
			})
		}
		entry.Target, entry.TargetPath = endpoint, display
		entry.Action, entry.TargetAbsent, entry.TargetInfo = plannedTransfer, true, nil
		entry.KeepBoth = true
		return true
	}
	// Below a renamed folder only what follows it can take a name. Unlike
	// exists.taken this decides whether to rename, so it must not fold more
	// than the volume does.
	below := make(map[string]struct{})
	belowKey := func(entry *plannedLocalEntry) string {
		key := copyEndpointKey(entry.Target, entry.TargetPath)
		if fold != nil && !entry.Target.isRemote() {
			key = fold(key)
		}
		return key
	}
	// Directories are sorted parents first, so a renamed folder is known
	// before anything below it is visited.
	for index := range plan.Directories {
		entry := &plan.Directories[index]
		if follow(entry) {
			exists.reserve(entry.Target, entry.TargetPath)
			below[belowKey(entry)] = struct{}{}
			continue
		}
		if entry.Action != plannedSkipIncompatible {
			continue
		}
		rename(entry)
	}
	for index := range plan.Transfers {
		entry := &plan.Transfers[index]
		if follow(entry) {
			if !entry.willBeWritten() {
				continue
			}
			if _, taken := below[belowKey(entry)]; taken && !rename(entry) {
				entry.Action = plannedSkipExisting
			}
			exists.reserve(entry.Target, entry.TargetPath)
			below[belowKey(entry)] = struct{}{}
			continue
		}
		switch entry.Action {
		case plannedOverwrite, plannedSkipOverwriteUnavailable, plannedSkipIncompatible:
			if !rename(entry) && entry.Action != plannedSkipIncompatible {
				// No free name: the existing item stays, the incoming one is
				// skipped. Keep both never replaces.
				entry.Action = plannedSkipExisting
			}
		}
	}
	plan.sortDirectoryMetadata()
}

// keepBothFreeName reserves and returns the first free numbered name. It
// gives up when a candidate cannot be inspected.
func keepBothFreeName(endpoint plannedCopyEndpoint, display string, directory bool, names *conflictNames) (plannedCopyEndpoint, string, bool) {
	name := filepath.Base(display)
	if endpoint.isRemote() {
		name = path.Base(endpoint.RemotePath)
	}
	nameKey := names.key(endpoint, display)
	for number := max(2, names.numbers[nameKey]); number < keepBothNameLimit; number++ {
		candidate := keepBothName(name, number, directory)
		candidateEndpoint, candidateDisplay := endpoint, filepath.Join(filepath.Dir(display), candidate)
		if endpoint.isRemote() {
			candidateEndpoint.RemotePath = path.Join(path.Dir(endpoint.RemotePath), candidate)
			candidateDisplay = copyEndpointDisplay(candidateEndpoint, "")
		}
		if _, used := names.taken[names.key(candidateEndpoint, candidateDisplay)]; used {
			continue
		}
		err := names.lstat(candidateEndpoint, candidateDisplay)
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			break
		}
		names.reserve(candidateEndpoint, candidateDisplay)
		names.numbers[nameKey] = number + 1
		return candidateEndpoint, candidateDisplay, true
	}
	return endpoint, display, false
}

// keepBothCompoundSuffixes are the multi-part extensions kept whole.
var keepBothCompoundSuffixes = []string{".tar.gz", ".tar.zst", ".tar.zstd", ".tar.bz2", ".tar.xz"}

// keepBothName returns "stem (N).ext". A folder name and a dot-file without a
// further extension have no extension to preserve.
func keepBothName(name string, number int, directory bool) string {
	stem, extension := name, ""
	if !directory {
		lower := strings.ToLower(name)
		for _, suffix := range keepBothCompoundSuffixes {
			if strings.HasSuffix(lower, suffix) && len(name) > len(suffix) {
				stem, extension = name[:len(name)-len(suffix)], name[len(name)-len(suffix):]
				break
			}
		}
		if extension == "" {
			if dot := strings.LastIndex(name, "."); dot > 0 {
				stem, extension = name[:dot], name[dot:]
			}
		}
	}
	return stem + " (" + strconv.Itoa(number) + ")" + extension
}

var keepBothNumberedStem = regexp.MustCompile(`^(.*) \((\d+)\)$`)

// keepBothNextName returns the following numbered name of one produced by
// keepBothName.
func keepBothNextName(name string, directory bool) string {
	stem, extension := name, ""
	if !directory {
		lower := strings.ToLower(name)
		for _, suffix := range keepBothCompoundSuffixes {
			if strings.HasSuffix(lower, suffix) && len(name) > len(suffix) {
				stem, extension = name[:len(name)-len(suffix)], name[len(name)-len(suffix):]
				break
			}
		}
		if extension == "" {
			if dot := strings.LastIndex(name, "."); dot > 0 {
				stem, extension = name[:dot], name[dot:]
			}
		}
	}
	if match := keepBothNumberedStem.FindStringSubmatch(stem); match != nil {
		if number, err := strconv.Atoi(match[2]); err == nil {
			return match[1] + " (" + strconv.Itoa(number+1) + ")" + extension
		}
	}
	return stem + " (2)" + extension
}

// commitKeepBothLocal commits a staged local item under its planned name, and
// under the next numbers when that name was taken after planning.
func commitKeepBothLocal(ops operationFileOps, stagedPath string, entry *plannedLocalEntry) error {
	err := ops.commitNoReplace(stagedPath, entry.TargetPath)
	for attempt := 0; entry.KeepBoth && errors.Is(err, fs.ErrExist) && attempt < keepBothCommitRetries; attempt++ {
		entry.TargetPath = filepath.Join(filepath.Dir(entry.TargetPath),
			keepBothNextName(filepath.Base(entry.TargetPath), entry.Kind == FileKindDirectory))
		err = ops.commitNoReplace(stagedPath, entry.TargetPath)
	}
	return err
}
