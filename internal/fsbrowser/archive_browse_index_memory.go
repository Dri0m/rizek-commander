package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// memoryArchiveBrowseIndexBuilder mirrors the archive hierarchy semantics of
// the bbolt builder while deeply owning every retained string.
type memoryArchiveBrowseIndexBuilder struct {
	index       *memoryArchiveBrowseIndex
	entryCount  int
	uncommitted int
	firstError  error
	nextEntryID uint64
	// nodeBytes is the running retainedArchiveBrowseNodeBytes total of every
	// stored node, so admission checks during a build do not rescan the index.
	nodeBytes int64
	lastWins  bool
}

type memoryArchiveBrowseIndex struct {
	mutex       sync.RWMutex
	nodesByPath map[string]*archiveBrowseNode
	nodesByID   map[uint64]*archiveBrowseNode
	children    map[string][]uint64
	subtreeIDs  []uint64
	orders      map[string][]uint64
	closed      bool
}

const archiveBrowseMapEntryEstimate = int64(32)

func newMemoryArchiveBrowseIndex() (*memoryArchiveBrowseIndexBuilder, error) {
	index := &memoryArchiveBrowseIndex{
		nodesByPath: make(map[string]*archiveBrowseNode),
		nodesByID:   make(map[uint64]*archiveBrowseNode),
		children:    make(map[string][]uint64),
		orders:      make(map[string][]uint64),
	}
	builder := &memoryArchiveBrowseIndexBuilder{index: index}
	if err := builder.put(&archiveBrowseNode{Kind: FileKindDirectory, Mode: os.ModeDir | 0o755}); err != nil {
		return nil, err
	}
	return builder, nil
}

func (b *memoryArchiveBrowseIndexBuilder) add(entryPath string, kind FileKind, size int64, mode os.FileMode, modTime time.Time, linkTarget string) error {
	if b.firstError != nil {
		return b.firstError
	}
	if entryPath == "" {
		return nil
	}
	if err := validateArchiveIndexString("entry path", entryPath, false); err != nil {
		return rejectArchiveEntry(err.Error())
	}
	if err := validateArchiveIndexString("symlink target", linkTarget, true); err != nil {
		return rejectArchiveEntry(err.Error())
	}
	parts := strings.Split(entryPath, "/")
	currentPath := ""
	for partIndex, part := range parts {
		if currentPath == "" {
			currentPath = part
		} else {
			currentPath = path.Join(currentPath, part)
		}
		existing, found, err := b.get(currentPath)
		if err != nil {
			return b.fail(err)
		}
		last := partIndex == len(parts)-1
		if found {
			if last {
				if existing.Kind != FileKindDirectory && kind == FileKindDirectory {
					return rejectArchiveEntry("a folder has this path")
				}
				if existing.Kind == FileKindDirectory && kind != FileKindDirectory {
					return rejectArchiveEntry("a folder has this path")
				}
				if existing.Kind != FileKindDirectory && kind != FileKindDirectory {
					if !b.lastWins {
						return rejectArchiveEntry("duplicate path")
					}
					// TAR: a later entry replaces an earlier one. The node
					// keeps its identity; everything read from the earlier
					// header goes.
					existing.Metadata = FileEntryMetadata{}
					existing.TarOrdinal, existing.LinkOrdinal = 0, 0
				}
				existing.Kind, existing.Mode, existing.Size = kind, mode, size
				existing.ModTime, existing.LinkTarget, existing.ArchiveName = modTime, linkTarget, entryPath
				if kind == FileKindDirectory {
					existing.Mode |= os.ModeDir
					existing.Size = 0
					existing.Metadata = FileEntryMetadata{}
				}
				if err := b.put(existing); err != nil {
					return b.fail(err)
				}
			} else if existing.Kind != FileKindDirectory {
				return rejectArchiveEntry("its parent is not a folder")
			}
			continue
		}
		node := &archiveBrowseNode{Name: part, Path: currentPath, Kind: FileKindDirectory, Mode: os.ModeDir | 0o755}
		if last {
			node.ArchiveName, node.Kind, node.Mode, node.Size = entryPath, kind, mode, size
			node.ModTime, node.LinkTarget = modTime, linkTarget
			if kind == FileKindDirectory {
				node.Mode |= os.ModeDir
				node.Size = 0
			}
		}
		if err := b.put(node); err != nil {
			return b.fail(err)
		}
		b.entryCount++
	}
	return nil
}

func (b *memoryArchiveBrowseIndexBuilder) fail(err error) error {
	b.firstError = err
	return err
}

func (b *memoryArchiveBrowseIndexBuilder) get(entryPath string) (*archiveBrowseNode, bool, error) {
	node := b.index.nodesByPath[entryPath]
	if node == nil {
		return nil, false, nil
	}
	return cloneArchiveBrowseNode(node), true, nil
}

func (b *memoryArchiveBrowseIndexBuilder) put(node *archiveBrowseNode) error {
	if node.EntryID == 0 {
		b.nextEntryID++
		node.EntryID = b.nextEntryID
	}
	owned := cloneArchiveBrowseNode(node)
	b.nodeBytes += retainedArchiveBrowseNodeBytes(owned) - retainedArchiveBrowseNodeBytes(b.index.nodesByPath[owned.Path])
	b.index.nodesByPath[owned.Path] = owned
	b.index.nodesByID[owned.EntryID] = owned
	b.uncommitted++
	return nil
}

// retainedBytes is the building-time equivalent of the index recount: child
// lists and orders do not exist until buildOrders, so only nodes are retained.
func (b *memoryArchiveBrowseIndexBuilder) retainedBytes() int64 {
	return int64(unsafe.Sizeof(*b.index)) + b.nodeBytes
}

func retainedArchiveBrowseNodeBytes(node *archiveBrowseNode) int64 {
	if node == nil {
		return 0
	}
	return int64(unsafe.Sizeof(*node)) + archiveBrowseMapEntryEstimate*2 + int64(
		len(node.Name)+len(node.ArchiveName)+len(node.Path)+len(node.Kind)+len(node.LinkTarget),
	)
}

func (b *memoryArchiveBrowseIndexBuilder) setZipLocator(entryPath string, locator archiveZipLocator) error {
	node, found, err := b.get(entryPath)
	if err != nil {
		return b.fail(err)
	}
	if !found || node.Kind != FileKindRegular {
		return b.fail(fmt.Errorf("archive ZIP locator entry is missing: %s", entryPath))
	}
	node.ZipDataOffset = locator.DataOffset
	node.ZipMethod = locator.Method
	node.ZipCompressedSize = locator.CompressedSize
	node.ZipUncompressedSize = locator.UncompressedSize
	node.ZipFlags = locator.Flags
	node.ZipCRC32 = locator.CRC32
	if locator.CompressedSize > uint64(math.MaxInt64) {
		return b.fail(fmt.Errorf("archive ZIP compressed size is too large: %s", entryPath))
	}
	node.Metadata.Supported |= FileEntryMetadataCompressedSize | FileEntryMetadataCompressionRatio
	node.Metadata.Available |= FileEntryMetadataCompressedSize
	node.Metadata.CompressedSizeBytes = int64(locator.CompressedSize)
	if locator.UncompressedSize > 0 {
		node.Metadata.Available |= FileEntryMetadataCompressionRatio
	}
	if err := b.put(node); err != nil {
		return b.fail(err)
	}
	return nil
}

func (b *memoryArchiveBrowseIndexBuilder) setMetadata(entryPath string, metadata FileEntryMetadata) error {
	node, found, err := b.get(entryPath)
	if err != nil {
		return b.fail(err)
	}
	if !found {
		return b.fail(fmt.Errorf("archive metadata entry is missing: %s", entryPath))
	}
	mergeFileEntryMetadata(&node.Metadata, metadata)
	if err := b.put(node); err != nil {
		return b.fail(err)
	}
	return nil
}

func (b *memoryArchiveBrowseIndexBuilder) setLastWins() { b.lastWins = true }

func (b *memoryArchiveBrowseIndexBuilder) setTarOrdinal(entryPath string, ordinal uint64, linkOrdinal uint64) error {
	node, found, err := b.get(entryPath)
	if err != nil {
		return b.fail(err)
	}
	if !found {
		return b.fail(fmt.Errorf("archive TAR ordinal entry is missing: %s", entryPath))
	}
	node.TarOrdinal, node.LinkOrdinal = ordinal, linkOrdinal
	if err := b.put(node); err != nil {
		return b.fail(err)
	}
	return nil
}

func (b *memoryArchiveBrowseIndexBuilder) checkpoint() error {
	if b.firstError != nil {
		return b.firstError
	}
	b.uncommitted = 0
	return nil
}

func (b *memoryArchiveBrowseIndexBuilder) needsCheckpoint() bool {
	return b.uncommitted >= archiveBrowseIndexBatchSize
}

func (b *memoryArchiveBrowseIndexBuilder) finish(_ *archiveBrowseTempStore) (*archiveBrowseIndex, error) {
	if b.firstError != nil {
		b.abort(nil)
		return nil, b.firstError
	}
	b.index.buildOrders()
	return &archiveBrowseIndex{backend: b.index}, nil
}

func (b *memoryArchiveBrowseIndexBuilder) abort(_ *archiveBrowseTempStore) error {
	if b.index != nil {
		return b.index.close(nil)
	}
	return nil
}

func (i *memoryArchiveBrowseIndex) buildOrders() {
	i.children = make(map[string][]uint64)
	i.orders = make(map[string][]uint64)
	for entryPath, node := range i.nodesByPath {
		if entryPath == "" {
			continue
		}
		parent := parentPathSlash(entryPath)
		i.children[parent] = append(i.children[parent], node.EntryID)
	}
	for parent := range i.children {
		ids := i.children[parent]
		sort.Slice(ids, func(left, right int) bool {
			return bytes.Compare(memoryArchiveChildKey(i.nodesByID[ids[left]]), memoryArchiveChildKey(i.nodesByID[ids[right]])) < 0
		})
	}
	paths := make([]string, 0, len(i.nodesByPath))
	for entryPath := range i.nodesByPath {
		paths = append(paths, entryPath)
	}
	sort.Strings(paths)
	i.subtreeIDs = make([]uint64, 0, len(paths))
	for _, entryPath := range paths {
		i.subtreeIDs = append(i.subtreeIDs, i.nodesByPath[entryPath].EntryID)
	}
}

func (i *memoryArchiveBrowseIndex) retainedBytes() int64 {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	return i.retainedBytesLocked()
}

func (i *memoryArchiveBrowseIndex) retainedBytesLocked() int64 {
	retained := int64(unsafe.Sizeof(*i))
	for _, node := range i.nodesByID {
		retained += retainedArchiveBrowseNodeBytes(node)
	}
	for parent, ids := range i.children {
		retained += archiveBrowseMapEntryEstimate + int64(len(parent)) + int64(cap(ids))*int64(unsafe.Sizeof(uint64(0)))
	}
	retained += int64(cap(i.subtreeIDs)) * int64(unsafe.Sizeof(uint64(0)))
	for orderID, ids := range i.orders {
		retained += archiveBrowseMapEntryEstimate + int64(len(orderID)) + int64(cap(ids))*int64(unsafe.Sizeof(uint64(0)))
	}
	return retained
}

func (i *memoryArchiveBrowseIndex) projectedViewOrderBytes(parent, orderID string) int64 {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	projected := i.retainedBytesLocked()
	if previous, found := i.orders[orderID]; found {
		projected -= archiveBrowseMapEntryEstimate + int64(len(orderID)) + int64(cap(previous))*int64(unsafe.Sizeof(uint64(0)))
	}
	return projected + archiveBrowseMapEntryEstimate + int64(len(orderID)) + int64(len(i.children[parent]))*int64(unsafe.Sizeof(uint64(0)))
}

type memoryArchiveBrowseSnapshot struct {
	nodes  []*archiveBrowseNode
	orders map[string][]uint64
}

func (i *memoryArchiveBrowseIndex) snapshot() (memoryArchiveBrowseSnapshot, error) {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if i.closed {
		return memoryArchiveBrowseSnapshot{}, &VirtualResultError{Code: VirtualResultClosed, Op: "snapshot archive index"}
	}
	result := memoryArchiveBrowseSnapshot{
		nodes:  make([]*archiveBrowseNode, 0, len(i.nodesByID)),
		orders: make(map[string][]uint64, len(i.orders)),
	}
	for entryID := uint64(1); entryID <= uint64(len(i.nodesByID)); entryID++ {
		node := i.nodesByID[entryID]
		if node == nil {
			return memoryArchiveBrowseSnapshot{}, archiveBrowseStorageError("snapshot archive index", fmt.Errorf("entry identity %d is missing", entryID))
		}
		result.nodes = append(result.nodes, cloneArchiveBrowseNode(node))
	}
	for orderID, ids := range i.orders {
		result.orders[strings.Clone(orderID)] = append([]uint64(nil), ids...)
	}
	return result, nil
}

func memoryArchiveChildKey(node *archiveBrowseNode) []byte {
	category := byte(1)
	if node.Kind == FileKindDirectory {
		category = 0
	}
	key := []byte{category}
	key = append(key, encodeVirtualResultString(strings.ToLower(node.Name))...)
	key = append(key, encodeVirtualResultString(node.Path)...)
	return append(key, uint64Key(node.EntryID)...)
}

func cloneArchiveBrowseNode(node *archiveBrowseNode) *archiveBrowseNode {
	if node == nil {
		return nil
	}
	owned := *node
	owned.Name = strings.Clone(node.Name)
	owned.ArchiveName = strings.Clone(node.ArchiveName)
	owned.Path = strings.Clone(node.Path)
	owned.Kind = FileKind(strings.Clone(string(node.Kind)))
	owned.LinkTarget = strings.Clone(node.LinkTarget)
	return &owned
}

func (i *memoryArchiveBrowseIndex) lookup(entryPath string) (*archiveBrowseNode, bool, error) {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if i.closed {
		return nil, false, &VirtualResultError{Code: VirtualResultClosed, Op: "read archive index"}
	}
	node := i.nodesByPath[entryPath]
	return cloneArchiveBrowseNode(node), node != nil, nil
}

func (i *memoryArchiveBrowseIndex) lookupID(entryID uint64) (*archiveBrowseNode, bool, error) {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if i.closed {
		return nil, false, &VirtualResultError{Code: VirtualResultClosed, Op: "read archive index"}
	}
	node := i.nodesByID[entryID]
	return cloneArchiveBrowseNode(node), node != nil, nil
}

func (i *memoryArchiveBrowseIndex) childrenOf(parent string, visit func(*archiveBrowseNode) error) error {
	i.mutex.RLock()
	if i.closed {
		i.mutex.RUnlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "read archive index"}
	}
	nodes := make([]archiveBrowseNode, 0, len(i.children[parent]))
	for _, entryID := range i.children[parent] {
		nodes = append(nodes, *cloneArchiveBrowseNode(i.nodesByID[entryID]))
	}
	i.mutex.RUnlock()
	for nodeIndex := range nodes {
		if err := visit(&nodes[nodeIndex]); err != nil {
			return err
		}
	}
	return nil
}

func (i *memoryArchiveBrowseIndex) subtree(root string, visit func(*archiveBrowseNode) error) error {
	i.mutex.RLock()
	if i.closed {
		i.mutex.RUnlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "read archive index"}
	}
	nodes := make([]archiveBrowseNode, 0)
	below, prefix := i.subtreeIDs, ""
	if root != "" {
		// The IDs are sorted by path, so what is below the root is one range.
		if node := i.nodesByPath[root]; node != nil {
			nodes = append(nodes, *cloneArchiveBrowseNode(node))
		}
		prefix = root + "/"
		below = below[sort.Search(len(below), func(index int) bool { return i.nodesByID[below[index]].Path >= prefix }):]
	}
	for _, entryID := range below {
		node := i.nodesByID[entryID]
		if !strings.HasPrefix(node.Path, prefix) {
			break
		}
		nodes = append(nodes, *cloneArchiveBrowseNode(node))
	}
	i.mutex.RUnlock()
	for nodeIndex := range nodes {
		if err := visit(&nodes[nodeIndex]); err != nil {
			return err
		}
	}
	return nil
}

func (i *memoryArchiveBrowseIndex) directorySize(ctx context.Context, root string) (bytesTotal, files, dirs int64, err error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, 0, err
	}
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if i.closed {
		return 0, 0, 0, &VirtualResultError{Code: VirtualResultClosed, Op: "read archive directory size"}
	}
	dirs = 1
	for _, entryID := range i.subtreeIDs {
		if err := ctx.Err(); err != nil {
			return bytesTotal, files, dirs, err
		}
		node := i.nodesByID[entryID]
		if node == nil || node.Path == root || (root != "" && !strings.HasPrefix(node.Path, root+"/")) {
			continue
		}
		switch node.Kind {
		case FileKindRegular:
			bytesTotal = saturatingAddInt64(bytesTotal, node.Size)
			files = saturatingAddInt64(files, 1)
		case FileKindDirectory:
			dirs = saturatingAddInt64(dirs, 1)
		}
	}
	return bytesTotal, files, dirs, nil
}

func (i *memoryArchiveBrowseIndex) pageChildren(parent, orderID string, offset, total uint64, limit int) ([]archiveBrowseNode, error) {
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if i.closed {
		return nil, &VirtualResultError{Code: VirtualResultClosed, Op: "page archive view"}
	}
	ids := i.children[parent]
	if orderID != "" {
		var found bool
		ids, found = i.orders[orderID]
		if !found {
			return nil, archiveBrowseStorageError("page archive view", errors.New("archive view order is missing"))
		}
	}
	if total > uint64(len(ids)) {
		return nil, archiveBrowseStorageError("page archive view", errors.New("archive view order is incomplete"))
	}
	if offset >= total {
		return []archiveBrowseNode{}, nil
	}
	end := offset + uint64(limit)
	if end > total {
		end = total
	}
	rows := make([]archiveBrowseNode, 0, end-offset)
	for _, entryID := range ids[offset:end] {
		rows = append(rows, *cloneArchiveBrowseNode(i.nodesByID[entryID]))
	}
	return rows, nil
}

func (i *memoryArchiveBrowseIndex) buildViewOrder(ctx context.Context, parent, orderID, sessionID string, sortValue VirtualResultSort, skipMacOSClutter bool) error {
	i.mutex.RLock()
	if i.closed {
		i.mutex.RUnlock()
		return &VirtualResultError{Code: VirtualResultClosed, Op: "sort archive view"}
	}
	stored := make([]storedVirtualResultEntry, 0, len(i.children[parent]))
	for _, entryID := range i.children[parent] {
		if err := ctx.Err(); err != nil {
			i.mutex.RUnlock()
			return err
		}
		node := i.nodesByID[entryID]
		if skipMacOSClutter && isMacOSClutterArchiveNode(node) {
			continue
		}
		stored = append(stored, storedVirtualResultEntry{RowID: entryID, Entry: archiveFileEntry(sessionID, node)})
	}
	i.mutex.RUnlock()
	sort.Slice(stored, func(left, right int) bool {
		return bytes.Compare(virtualResultCompositeKey(stored[left], sortValue), virtualResultCompositeKey(stored[right], sortValue)) < 0
	})
	ids := make([]uint64, len(stored))
	for entryIndex := range stored {
		ids[entryIndex] = stored[entryIndex].RowID
	}
	i.mutex.Lock()
	defer i.mutex.Unlock()
	if i.closed {
		return &VirtualResultError{Code: VirtualResultClosed, Op: "publish archive sort"}
	}
	delete(i.orders, orderID)
	i.orders[strings.Clone(orderID)] = ids
	return nil
}

func (i *memoryArchiveBrowseIndex) deleteViewOrders(names ...string) error {
	i.mutex.Lock()
	defer i.mutex.Unlock()
	if i.closed {
		return nil
	}
	for _, name := range names {
		delete(i.orders, name)
	}
	return nil
}

func (i *memoryArchiveBrowseIndex) close(_ *archiveBrowseTempStore) error {
	i.mutex.Lock()
	defer i.mutex.Unlock()
	i.closed = true
	i.nodesByPath = nil
	i.nodesByID = nil
	i.children = nil
	i.subtreeIDs = nil
	i.orders = nil
	return nil
}

var _ archiveBrowseIndexBuildBackend = (*memoryArchiveBrowseIndexBuilder)(nil)
var _ archiveBrowseIndexBackend = (*memoryArchiveBrowseIndex)(nil)
