package fsbrowser

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// sameNameTarget is one destination name that planned entries of an operation
// share. A later entry meets the earlier one as it would an existing item, so
// the configured conflict policy decides.
type sameNameTarget struct {
	first    *plannedLocalEntry
	previous string
	// holder describes what a further entry would find there if every entry
	// replaced an older one.
	holder os.FileInfo
	// next is another target with the same candidate key.
	next *sameNameTarget
}

// sameNameListing holds the names in one target folder as listed and
// decomposed.
type sameNameListing struct {
	exact, decomposed map[string]struct{}
}

func newSameNameListing(names []string) sameNameListing {
	listing := sameNameListing{exact: make(map[string]struct{}, len(names)), decomposed: make(map[string]struct{}, len(names))}
	for _, name := range names {
		listing.exact[name] = struct{}{}
		listing.decomposed[norm.NFD.String(name)] = struct{}{}
	}
	return listing
}

// sameNameCandidateKey folds more than any one filesystem does (APFS equates
// ß and ss, HFS+ and casefolded ext4 ignore invisible characters, Windows
// servers ignore trailing dots and spaces), so equal keys only make two
// targets worth comparing.
func sameNameCandidateKey(entry plannedLocalEntry) string {
	key := norm.NFD.String(copyEndpointKey(entry.Target, entry.TargetPath))
	key = strings.Map(func(r rune) rune {
		switch {
		case r < unicode.MaxASCII:
			return r
		case unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
			return -1
		case r >= 0x2d00 && r <= 0x2d25:
			// HFS+ pairs Georgian capitals with the Mkhedruli letters.
			return r - 0x2d00 + 0x10d0
		}
		return r
	}, strings.ToLower(cases.Fold().String(key)))
	components := strings.Split(key, "/")
	for index := range components {
		components[index] = strings.TrimRight(components[index], " .")
	}
	return norm.NFC.String(strings.Join(components, "/"))
}

// markSameNameTargets finds the entries that share a destination name with an
// earlier one, over all plans of one operation, and classifies them as if the
// earlier one was already there; a folder counts as earlier than any file.
// applyConflictPolicies must follow, or two entries would be written to one
// name.
func (b *Browser) markSameNameTargets(ctx context.Context, plans ...*fileOperationPlan) error {
	targets := make(map[string]*sameNameTarget)
	listings := make(map[string]sameNameListing)
	add := func(plan *fileOperationPlan, entry *plannedLocalEntry, key string) *sameNameTarget {
		target := &sameNameTarget{first: entry, previous: plan.sourceLabel(entry), holder: entry.TargetInfo, next: targets[key]}
		targets[key] = target
		return target
	}
	find := func(entry *plannedLocalEntry, key string, fold func(string) string) *sameNameTarget {
		for target := targets[key]; target != nil; target = target.next {
			if b.sameNameTargets(ctx, listings, fold, *target.first, *entry) {
				return target
			}
		}
		return nil
	}
	folds := make([]func(string) string, len(plans))
	for planIndex, plan := range plans {
		if !plan.TargetEndpoint.isRemote() {
			folds[planIndex] = b.localNameFold(plan.TargetDirectory)
		}
		for index := range plan.Directories {
			entry := &plan.Directories[index]
			if entry.Action != plannedTransfer {
				continue
			}
			if key := sameNameCandidateKey(*entry); find(entry, key, folds[planIndex]) == nil {
				add(plan, entry, key)
			}
		}
	}
	groups := 0
	for planIndex, plan := range plans {
		for index := range plan.Transfers {
			if err := ctx.Err(); err != nil {
				return err
			}
			entry := &plan.Transfers[index]
			if !entry.willBeWritten() && entry.Action != plannedSkipOverwriteUnavailable {
				continue
			}
			if entry.Kind == FileKindDirectory || !entry.Native && entry.Kind != FileKindRegular && entry.Kind != FileKindSymlink {
				continue
			}
			key := sameNameCandidateKey(*entry)
			target := find(entry, key, folds[planIndex])
			if target == nil {
				target = add(plan, entry, key)
				if entry.TargetInfo == nil || conflictSourceNewer(*entry) {
					target.holder = entry.Info
				}
				continue
			}
			label := plan.sourceLabel(entry)
			if target.first.Kind == FileKindDirectory {
				entry.SameName = fmt.Sprintf("%s has the same destination name as the folder %s in this operation.", label, target.previous)
				entry.Action = plannedSkipIncompatible
				continue
			}
			entry.SameName = fmt.Sprintf("%s has the same destination name as %s in this operation.", label, target.previous)
			if target.first.SameNameGroup == 0 {
				groups++
				target.first.SameNameGroup = groups
			}
			entry.SameNameGroup = target.first.SameNameGroup
			if entry.TargetAbsent {
				entry.Action = plannedOverwrite
			}
			entry.TargetInfo = target.holder
			if conflictSourceNewer(*entry) {
				target.holder = entry.Info
			}
			target.previous = label
		}
	}
	return nil
}

// settleSameNameTargets runs once the policy has decided: of the entries still
// to be written to one name only the last one is, as if it had replaced the
// others. Those are not written at all, so workers need no order and a Move
// keeps their sources.
func settleSameNameTargets(plans ...*fileOperationPlan) {
	winners := make(map[int]string)
	for planIndex := len(plans) - 1; planIndex >= 0; planIndex-- {
		transfers := plans[planIndex].Transfers
		for index := len(transfers) - 1; index >= 0; index-- {
			entry := &transfers[index]
			if entry.SameNameGroup == 0 || entry.KeepBoth || !entry.willBeWritten() {
				continue
			}
			label := plans[planIndex].sourceLabel(entry)
			if winner, found := winners[entry.SameNameGroup]; found {
				entry.Action = plannedSkipSameName
				entry.Problem = fmt.Sprintf("%s was not written: %s has the same destination name and comes later in this operation.", label, winner)
				continue
			}
			winners[entry.SameNameGroup] = label
			if entry.TargetAbsent {
				entry.Action, entry.TargetInfo = plannedTransfer, nil
			}
		}
	}
}

func (entry *plannedLocalEntry) willBeWritten() bool {
	return entry.Action == plannedTransfer || entry.Action == plannedOverwrite
}

func (entry *plannedLocalEntry) incompatibleMessage() string {
	if entry.SameName != "" {
		return "Not written: " + entry.SameName
	}
	return "Destination has an incompatible type."
}

// sourceLabel names a source in a message about another one.
func (plan *fileOperationPlan) sourceLabel(entry *plannedLocalEntry) string {
	if entry.Source.isRemote() {
		return entry.Source.RemotePath
	}
	archivePath, ok := parseArchiveVirtualPath(entry.ArchiveSourcePath)
	switch {
	case !ok:
		return entry.SourcePath
	case plan.SourceArchive != "":
		return archivePath.EntryPath + " in " + plan.SourceArchive
	default:
		return archivePath.EntryPath
	}
}

// sharedTargetNames returns the candidate keys that more than one of the
// targets has.
func sharedTargetNames(targets []plannedLocalEntry) map[string]bool {
	shared := make(map[string]bool, len(targets))
	for _, target := range targets {
		key := sameNameCandidateKey(target)
		_, found := shared[key]
		shared[key] = found
	}
	return shared
}

// localNameFold returns how the volume holding path folds names, or nil when
// it does not say. Two new names are then left to the commit, which never
// replaces.
func (b *Browser) localNameFold(path string) func(string) string {
	caseSensitive, known := volumeCaseSensitivity(path)
	if b.archiveExtractionHooks.caseSensitiveVolume != nil {
		caseSensitive, known = b.archiveExtractionHooks.caseSensitiveVolume(path), true
	}
	if !known {
		return nil
	}
	return func(key string) string { return archiveCollisionKey(key, caseSensitive) }
}

// sameNameTargets compares two targets with equal candidate keys. Two that
// exist are two items only when a folder on their way lists both spellings of
// a component; a folder that cannot be listed counts as listing neither. For
// two new ones only the volume's own rule counts, which a server does not tell.
func (b *Browser) sameNameTargets(ctx context.Context, listings map[string]sameNameListing, fold func(string) string, earlier plannedLocalEntry, entry plannedLocalEntry) bool {
	earlierKey, key := copyEndpointKey(earlier.Target, earlier.TargetPath), copyEndpointKey(entry.Target, entry.TargetPath)
	if earlierKey == key {
		return true
	}
	if earlier.TargetAbsent != entry.TargetAbsent {
		return false
	}
	if entry.TargetAbsent {
		return !entry.Target.isRemote() && fold != nil && fold(earlierKey) == fold(key)
	}
	left, right := sameNameComponents(earlier), sameNameComponents(entry)
	for index := range min(len(left), len(right)) {
		if left[index] == right[index] {
			continue
		}
		names := b.sameNameDirectoryNames(ctx, listings, entry, "/"+strings.Join(right[:index], "/"))
		if sameNameBothListed(names, left[index], right[index]) {
			return false
		}
	}
	return true
}

func sameNameBothListed(listing sameNameListing, left string, right string) bool {
	if left == right {
		return false
	}
	_, leftListed := listing.exact[left]
	_, rightListed := listing.exact[right]
	if leftListed || rightListed {
		return leftListed && rightListed
	}
	// The listing may spell names in another Unicode form than the sources.
	left, right = norm.NFD.String(left), norm.NFD.String(right)
	_, leftListed = listing.decomposed[left]
	_, rightListed = listing.decomposed[right]
	return left != right && leftListed && rightListed
}

func sameNameComponents(entry plannedLocalEntry) []string {
	value := entry.Target.RemotePath
	if !entry.Target.isRemote() {
		value = filepath.ToSlash(filepath.Clean(entry.TargetPath))
	}
	return strings.Split(strings.TrimPrefix(value, "/"), "/")
}

// sameNameDirectoryNames lists a folder once per operation. The result is
// empty when it cannot be listed.
func (b *Browser) sameNameDirectoryNames(ctx context.Context, listings map[string]sameNameListing, entry plannedLocalEntry, directory string) sameNameListing {
	endpoint := entry.Target
	if endpoint.isRemote() {
		endpoint.RemotePath = directory
	}
	key := copyEndpointKey(endpoint, directory)
	if names, ok := listings[key]; ok {
		return names
	}
	var names []string
	if endpoint.isRemote() {
		if children, err := endpoint.Session.ReadDir(ctx, directory); err == nil {
			for _, child := range children {
				names = append(names, child.Name())
			}
		}
	} else if children, err := b.fileOpsPolicy.ReadDir(filepath.FromSlash(directory)); err == nil {
		for _, child := range children {
			names = append(names, child.Name())
		}
	}
	listing := newSameNameListing(names)
	listings[key] = listing
	return listing
}
