package fsbrowser

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type mountKind string

const (
	mountKindLocal  mountKind = "local"
	mountKindSMB    mountKind = "smb"
	mountKindAFP    mountKind = "afp"
	mountKindNFS    mountKind = "nfs"
	mountKindWebDAV mountKind = "webdav"
)

func (kind mountKind) network() bool {
	switch kind {
	case mountKindSMB, mountKindAFP, mountKindNFS, mountKindWebDAV:
		return true
	default:
		return false
	}
}

func mountKindForFilesystem(filesystem string) mountKind {
	switch strings.ToLower(strings.TrimSpace(filesystem)) {
	case "smbfs":
		return mountKindSMB
	case "afpfs":
		return mountKindAFP
	case "nfs":
		return mountKindNFS
	case "webdav", "webdavfs":
		return mountKindWebDAV
	default:
		return mountKindLocal
	}
}

type mountRecord struct {
	path string
	kind mountKind
}

type mountSnapshot struct {
	records []mountRecord
}

type mountService interface {
	Snapshot(context.Context) (mountSnapshot, error)
}

// captureMountSnapshot is best-effort by contract. Discovery failure must not
// turn into an operation failure.
func (b *Browser) captureMountSnapshot(ctx context.Context) mountSnapshot {
	if b == nil || b.mountService == nil {
		return mountSnapshot{}
	}
	snapshot, err := b.mountService.Snapshot(ctx)
	if err != nil {
		return mountSnapshot{}
	}
	return snapshot.forPolicy(b.fileOpsPolicy)
}

func newMountSnapshot(records []mountRecord) mountSnapshot {
	cleaned := make([]mountRecord, 0, len(records))
	for _, record := range records {
		path := filepath.Clean(TrimPathStart(record.path))
		if !filepath.IsAbs(path) || path == string(filepath.Separator) {
			continue
		}
		record.path = path
		cleaned = append(cleaned, record)
	}
	return mountSnapshot{records: cleaned}
}

func (snapshot mountSnapshot) forPolicy(policy *FilesystemPolicy) mountSnapshot {
	if policy == nil || policy.Mode() != FilesystemModeSandbox {
		return snapshot
	}
	root := filepath.Clean(policy.SandboxRoot())
	filtered := make([]mountRecord, 0, len(snapshot.records))
	for _, record := range snapshot.records {
		if pathWithinMount(root, record.path) {
			filtered = append(filtered, record)
		}
	}
	return mountSnapshot{records: filtered}
}

func (snapshot mountSnapshot) match(path string) (mountRecord, bool) {
	cleanPath := filepath.Clean(TrimPathStart(path))
	if !filepath.IsAbs(cleanPath) {
		return mountRecord{}, false
	}
	var best mountRecord
	found := false
	for _, record := range snapshot.records {
		if pathWithinMount(record.path, cleanPath) && (!found || len(record.path) > len(best.path)) {
			best = record
			found = true
		}
	}
	return best, found
}

func pathWithinMount(mountPath string, path string) bool {
	relative, err := filepath.Rel(filepath.Clean(mountPath), filepath.Clean(path))
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// withMountFailure resolves the affected operand before applying mount-aware
// classification. PathError is authoritative. LinkError is accepted only when
// both operands resolve to the same mount. Fallback paths are used only when
// every resolved path agrees, preventing cross-mount misattribution.
func (snapshot mountSnapshot) withMountFailure(err error, options operationFailureOptions, fallbackPaths ...string) operationFailureOptions {
	record, ok := snapshot.mountForError(err, fallbackPaths...)
	if !ok {
		return options
	}
	options.mountPath = record.path
	options.mountNetwork = record.kind.network()
	return options
}

func (snapshot mountSnapshot) mountForError(err error, fallbackPaths ...string) (mountRecord, bool) {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && strings.TrimSpace(pathErr.Path) != "" {
		return snapshot.match(pathErr.Path)
	}
	var linkErr *osLinkError
	if asLinkError(err, &linkErr) {
		oldMount, oldOK := snapshot.match(linkErr.old)
		newMount, newOK := snapshot.match(linkErr.new)
		if oldOK && newOK && oldMount.path == newMount.path {
			return oldMount, true
		}
		return mountRecord{}, false
	}
	return snapshot.unambiguousMount(fallbackPaths...)
}

// os.LinkError has exported fields but using this small adapter keeps operand
// resolution isolated and easy to exercise with wrapped errors.
type osLinkError struct{ old, new string }

func asLinkError(err error, target **osLinkError) bool {
	var concrete *os.LinkError
	if !errors.As(err, &concrete) {
		return false
	}
	*target = &osLinkError{old: concrete.Old, new: concrete.New}
	return true
}

func (snapshot mountSnapshot) unambiguousMount(paths ...string) (mountRecord, bool) {
	var matched mountRecord
	found := false
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		record, ok := snapshot.match(path)
		if !ok {
			return mountRecord{}, false
		}
		if found && matched.path != record.path {
			return mountRecord{}, false
		}
		matched, found = record, true
	}
	return matched, found
}

func synchronousMountIssue(snapshot mountSnapshot, path string, target string, err error, message string, stage OperationFailureStage) OperationIssue {
	options := operationPreflightFailureOptions(err)
	options.stage = stage
	options.displayMessage = message
	options = snapshot.withMountFailure(err, options, path, target)
	return newOperationIssue(path, target, err, options)
}
