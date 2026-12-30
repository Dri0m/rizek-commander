package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// VirtualResultSelectionResult keeps the Wails boundary typed while returning
// the authoritative selection snapshot on stale-version conflicts.
type VirtualResultSelectionResult struct {
	Selection          VirtualResultSelectionSnapshot `json:"selection"`
	ToggledTrackedRows []uint64                       `json:"toggledTrackedRows"`
	ErrorCode          VirtualResultErrorCode         `json:"errorCode,omitempty"`
	Error              string                         `json:"error,omitempty"`
}

type FreezeOperationSelectionRequest struct {
	Token              string            `json:"token"`
	ExpectedGeneration string            `json:"expectedGeneration,omitempty"`
	ExpectedVersion    uint64            `json:"expectedVersion"`
	ExpectedOrder      uint64            `json:"expectedOrder,omitempty"`
	Sort               VirtualResultSort `json:"sort,omitempty"`
	AffectedRootPath   string            `json:"affectedRootPath,omitempty"`
	OperationKind      string            `json:"operationKind"`
}

const (
	operationSelectionKindCopy            = "copy"
	operationSelectionKindMove            = "move"
	operationSelectionKindDelete          = "delete"
	operationSelectionKindArchiveCompress = "archive-compress"
	operationSelectionKindArchiveExtract  = "archive-extract"
	operationSelectionKindNativeDrag      = "native-drag"
	operationSelectionKindMultiRename     = "multi-rename"
)

type FreezeOperationSelectionResult struct {
	Reference      *OperationSelectionRef       `json:"reference,omitempty"`
	Summary        OperationSourceSummary       `json:"summary"`
	CleanupWarning *VirtualResultCleanupWarning `json:"cleanupWarning,omitempty"`
	ErrorCode      VirtualResultErrorCode       `json:"errorCode,omitempty"`
	Error          string                       `json:"error,omitempty"`
}

func (b *Browser) CreateVirtualResultSelection(sessionID, expectedGeneration string) VirtualResultSelectionResult {
	if view := b.archiveBrowseView(strings.TrimSpace(sessionID)); view != nil {
		selection, err := b.createArchiveBrowseSelection(view, expectedGeneration)
		if err != nil {
			return virtualResultSelectionFailure(err)
		}
		return VirtualResultSelectionResult{Selection: selection, ToggledTrackedRows: []uint64{}}
	}
	if b.virtualResults == nil {
		return virtualResultSelectionFailure(&VirtualResultError{Code: VirtualResultClosed, Op: "create selection"})
	}
	selection, err := b.virtualResults.CreateSelection(sessionID, expectedGeneration)
	if err != nil {
		return virtualResultSelectionFailure(err)
	}
	return VirtualResultSelectionResult{Selection: selection, ToggledTrackedRows: []uint64{}}
}

func (b *Browser) MutateVirtualResultSelection(request VirtualResultSelectionMutation) VirtualResultSelectionResult {
	if b.archiveBrowseSelection(strings.TrimSpace(request.Token)) != nil {
		selection, toggledTrackedRows, err := b.mutateArchiveBrowseSelection(request)
		if err != nil {
			result := virtualResultSelectionFailure(err)
			result.Selection = selection
			return result
		}
		return VirtualResultSelectionResult{Selection: selection, ToggledTrackedRows: toggledTrackedRows}
	}
	if b.virtualResults == nil {
		return virtualResultSelectionFailure(&VirtualResultError{Code: VirtualResultClosed, Op: "mutate selection"})
	}
	selection, toggledTrackedRows, err := b.virtualResults.MutateSelectionDetailed(request)
	if err != nil {
		result := virtualResultSelectionFailure(err)
		// A stale mutation deliberately returns the authoritative snapshot so the
		// frontend can recover without replaying an inversion.
		result.Selection = selection
		return result
	}
	return VirtualResultSelectionResult{Selection: selection, ToggledTrackedRows: toggledTrackedRows}
}

func (b *Browser) CloseVirtualResultSelection(token string) error {
	if b.archiveBrowseSelection(strings.TrimSpace(token)) != nil {
		return b.closeArchiveBrowseSelection(strings.TrimSpace(token))
	}
	if b.virtualResults != nil {
		return b.virtualResults.CloseSelection(token)
	}
	return nil
}

func (b *Browser) FreezeOperationSelection(request FreezeOperationSelectionRequest) FreezeOperationSelectionResult {
	if b.archiveBrowseSelection(strings.TrimSpace(request.Token)) != nil {
		if strings.TrimSpace(request.OperationKind) == operationSelectionKindMultiRename {
			return freezeOperationSelectionFailure(&VirtualResultError{Code: VirtualResultStorageFailure, Op: "freeze multi-rename selection", Err: errors.New("items inside archives cannot be renamed")})
		}
		ref, summary, err := b.freezeArchiveBrowseSelection(request)
		if err != nil {
			return freezeOperationSelectionFailure(err)
		}
		return FreezeOperationSelectionResult{Reference: &ref, Summary: summary}
	}
	if b.virtualResults == nil {
		return freezeOperationSelectionFailure(&VirtualResultError{Code: VirtualResultClosed, Op: "freeze selection"})
	}
	operationKind, err := normalizeOperationSelectionKind(request.OperationKind)
	if err != nil {
		return freezeOperationSelectionFailure(err)
	}
	if operationKind == operationSelectionKindMultiRename {
		ref, summary, err := b.virtualResults.FreezeMultiRenameSelection(request)
		if err != nil {
			return freezeOperationSelectionFailure(err)
		}
		return FreezeOperationSelectionResult{Reference: &ref, Summary: summary}
	}
	ref, summary, cleanupWarning, err := b.virtualResults.FreezeSelectionWithWarning(
		strings.TrimSpace(request.Token),
		request.ExpectedVersion,
		TrimPathStart(request.AffectedRootPath),
		operationKind,
	)
	if err != nil {
		return freezeOperationSelectionFailure(err)
	}
	return FreezeOperationSelectionResult{Reference: &ref, Summary: summary, CleanupWarning: cleanupWarning}
}

func normalizeOperationSelectionKind(value string) (string, error) {
	kind := strings.TrimSpace(value)
	switch kind {
	case operationSelectionKindCopy,
		operationSelectionKindMove,
		operationSelectionKindDelete,
		operationSelectionKindArchiveCompress,
		operationSelectionKindArchiveExtract,
		operationSelectionKindNativeDrag,
		operationSelectionKindMultiRename:
		return kind, nil
	default:
		return "", &VirtualResultError{Code: VirtualResultStorageFailure, Op: "freeze selection", Err: fmt.Errorf("unsupported operation kind %q", kind)}
	}
}

func virtualResultOperationEligibleForKind(entry FileEntry, operationKind string) bool {
	if entry.IsParent || FileKind(entry.Kind) == FileKindNetworkLocation {
		return false
	}
	isArchive := LocationKind(entry.LocationKind) == LocationKindArchive || IsArchivePath(entry.Path)
	isRemote := LocationKind(entry.LocationKind) == LocationKindRemote || IsRemotePath(entry.Path)
	switch operationKind {
	case operationSelectionKindCopy:
		return true
	case operationSelectionKindMove, operationSelectionKindDelete:
		return !isArchive
	case operationSelectionKindArchiveCompress:
		// Retain remote sources so the bounded summary can drive the explicit
		// remote-archive restriction before a start consumes the reference.
		return true
	case operationSelectionKindArchiveExtract:
		if isArchive {
			return FileKind(entry.Kind) == FileKindDirectory ||
				FileKind(entry.Kind) == FileKindRegular || FileKind(entry.Kind) == FileKindSymlink
		}
		if isRemote || FileKind(entry.Kind) != FileKindRegular {
			return false
		}
		name := entry.Name
		if name == "" {
			name = entry.Path
		}
		_, err := detectArchiveFormat(name)
		return err == nil
	case operationSelectionKindNativeDrag:
		return !isArchive && !isRemote && !entry.IsSymlink &&
			(entry.IsDir || FileKind(entry.Kind) == FileKindDirectory || FileKind(entry.Kind) == FileKindRegular)
	case operationSelectionKindMultiRename:
		return !isArchive
	default:
		return false
	}
}

func (b *Browser) ReleaseOperationSelection(referenceID string) error {
	if released, err := b.releaseArchiveFrozen(strings.TrimSpace(referenceID)); released {
		return err
	}
	if b.virtualResults != nil {
		return b.virtualResults.ReleaseFrozenSelection(strings.TrimSpace(referenceID))
	}
	return nil
}

type archiveFrozenOperationProvider struct {
	frozen  *archiveBrowseFrozen
	summary OperationSourceSummary
}

func (p *archiveFrozenOperationProvider) Summary() OperationSourceSummary { return p.summary }
func (p *archiveFrozenOperationProvider) ForEach(ctx context.Context, fn func(CopySource) error) error {
	return p.frozen.forEach(func(source CopySource) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fn(source)
	})
}
func (p *archiveFrozenOperationProvider) Release() error {
	if p.frozen != nil {
		return p.frozen.release()
	}
	return nil
}

func virtualResultSelectionFailure(err error) VirtualResultSelectionResult {
	return VirtualResultSelectionResult{ToggledTrackedRows: []uint64{}, ErrorCode: virtualResultErrorCode(err), Error: err.Error()}
}

func freezeOperationSelectionFailure(err error) FreezeOperationSelectionResult {
	return FreezeOperationSelectionResult{ErrorCode: virtualResultErrorCode(err), Error: err.Error()}
}

func virtualResultErrorCode(err error) VirtualResultErrorCode {
	var resultErr *VirtualResultError
	if errors.As(err, &resultErr) {
		return resultErr.Code
	}
	return VirtualResultStorageFailure
}

type operationSourceProvider interface {
	Summary() OperationSourceSummary
	ForEach(context.Context, func(CopySource) error) error
	Release() error
}

type sliceOperationSourceProvider struct {
	mu       sync.Mutex
	sources  []CopySource
	summary  OperationSourceSummary
	consumed bool
	released bool
}

func newSliceOperationSourceProvider(sources []CopySource) (*sliceOperationSourceProvider, error) {
	if len(sources) == 0 {
		return nil, errors.New("operation selection is empty")
	}
	cloned := make([]CopySource, len(sources))
	copy(cloned, sources)
	summary := OperationSourceSummary{
		SourceCount: uint64(len(cloned)),
		Preview:     make([]CopySource, 0, min(len(cloned), fileOperationSourcePreviewLimit)),
	}
	for _, source := range cloned {
		if strings.TrimSpace(source.Path) == "" {
			return nil, errors.New("operation source path is required")
		}
		if len(summary.Preview) < fileOperationSourcePreviewLimit {
			summary.Preview = append(summary.Preview, source)
		} else {
			summary.SourcesTruncated = true
		}
		if _, _, err := decodeRemotePath(source.Path); err == nil {
			summary.Capabilities.HasRemote = true
		} else if _, ok := parseArchiveVirtualPath(source.Path); ok {
			summary.Capabilities.HasArchive = true
		} else {
			summary.Capabilities.HasLocal = true
		}
		if FileKind(source.Kind) == FileKindDirectory {
			summary.Capabilities.HasDirectories = true
		}
	}
	return &sliceOperationSourceProvider{sources: cloned, summary: summary}, nil
}

func (p *sliceOperationSourceProvider) Summary() OperationSourceSummary {
	return cloneOperationSourceSummary(p.summary)
}

func (p *sliceOperationSourceProvider) ForEach(ctx context.Context, fn func(CopySource) error) error {
	p.mu.Lock()
	if p.released {
		p.mu.Unlock()
		return errors.New("operation selection is released")
	}
	if p.consumed {
		p.mu.Unlock()
		return errors.New("operation selection is already consumed")
	}
	p.consumed = true
	sources := append([]CopySource(nil), p.sources...)
	p.mu.Unlock()

	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(source); err != nil {
			return err
		}
	}
	return nil
}

func (p *sliceOperationSourceProvider) Release() error {
	p.mu.Lock()
	p.released = true
	p.sources = nil
	p.mu.Unlock()
	return nil
}

type frozenOperationSourceProvider struct {
	frozen  *frozenOperationSelection
	summary OperationSourceSummary
}

func (p *frozenOperationSourceProvider) Summary() OperationSourceSummary { return p.summary }
func (p *frozenOperationSourceProvider) ForEach(ctx context.Context, fn func(CopySource) error) error {
	if p == nil || p.frozen == nil {
		return fmt.Errorf("operation selection is unavailable")
	}
	if err := p.frozen.forEach(func(_ uint64, entry FileEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return fn(CopySource{Path: entry.Path, Name: entry.Name, Kind: entry.Kind})
	}); err != nil {
		return fmt.Errorf("resolve operation selection: %w", err)
	}
	return nil
}
func (p *frozenOperationSourceProvider) Release() error {
	if p != nil && p.frozen != nil {
		return p.frozen.release()
	}
	return nil
}

func (m *virtualResultManager) claimFrozenSelection(reference OperationSelectionRef) (*frozenOperationSelection, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	frozen := m.frozen[reference.ID]
	if frozen == nil || frozen.ref != reference {
		return nil, &VirtualResultError{Code: VirtualResultNotFound, Op: "resolve operation selection"}
	}
	delete(m.frozen, reference.ID)
	return frozen, nil
}

// claimOperationSourceProvider validates and consumes one frozen reference for
// the operation kind that accepted ownership.
func (b *Browser) claimOperationSourceProvider(reference OperationSelectionRef, expectedKind string) (operationSourceProvider, error) {
	expectedKind, err := normalizeOperationSelectionKind(expectedKind)
	if err != nil {
		return nil, err
	}
	if frozen, ok := b.claimArchiveFrozen(reference); ok {
		if frozen.operationKind != expectedKind {
			return nil, errors.Join(fmt.Errorf("operation selection kind %q cannot be used for %q", frozen.operationKind, expectedKind), frozen.release())
		}
		if frozen.summary.SourceCount == 0 {
			return nil, errors.Join(fmt.Errorf("operation selection is empty"), frozen.release())
		}
		return &archiveFrozenOperationProvider{frozen: frozen, summary: frozen.summary}, nil
	}
	if b.virtualResults == nil {
		return nil, fmt.Errorf("operation selection is unavailable")
	}
	frozen, err := b.virtualResults.claimFrozenSelection(reference)
	if err != nil {
		return nil, fmt.Errorf("resolve operation selection: %w", err)
	}
	if frozen.summary.SourceCount == 0 {
		return nil, errors.Join(fmt.Errorf("operation selection is empty"), frozen.release())
	}
	if frozen.operationKind != expectedKind {
		return nil, errors.Join(fmt.Errorf("operation selection kind %q cannot be used for %q", frozen.operationKind, expectedKind), frozen.release())
	}
	return &frozenOperationSourceProvider{frozen: frozen, summary: frozen.summary}, nil
}

func (b *Browser) normalizeOperationSourceInput(input OperationSourceInput, expectedKind string) (operationSourceProvider, error) {
	if _, err := normalizeOperationSelectionKind(expectedKind); err != nil {
		return nil, err
	}
	hasSources := len(input.Sources) > 0
	hasReference := input.SelectionRef != nil
	if hasSources == hasReference {
		return nil, errors.New("exactly one operation source input is required")
	}
	if hasReference {
		return b.claimOperationSourceProvider(*input.SelectionRef, expectedKind)
	}
	return newSliceOperationSourceProvider(input.Sources)
}

type operationSourcePathIdentity struct {
	namespace    string
	cleanPath    string
	posix        bool
	hierarchical bool
}

func operationSourceIdentityForPath(value string) operationSourcePathIdentity {
	if sessionID, remotePath, err := decodeRemotePath(value); err == nil {
		return operationSourcePathIdentity{namespace: "remote:" + sessionID, cleanPath: path.Clean(remotePath), posix: true, hierarchical: true}
	}
	if archivePath, ok := parseArchiveVirtualPath(value); ok {
		return operationSourcePathIdentity{namespace: "archive:" + archivePath.SessionID, cleanPath: path.Clean(archivePath.EntryPath), posix: true, hierarchical: true}
	}
	trimmed := TrimPathStart(value)
	if isVirtualPathCandidate(trimmed) {
		return operationSourcePathIdentity{namespace: "virtual", cleanPath: trimmed}
	}
	return operationSourcePathIdentity{namespace: "filesystem", cleanPath: filepath.Clean(trimmed), hierarchical: true}
}

func (identity operationSourcePathIdentity) key() string {
	return identity.namespace + "\x00" + identity.cleanPath
}
