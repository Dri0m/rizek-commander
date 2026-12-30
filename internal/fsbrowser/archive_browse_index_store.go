package fsbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

const (
	archiveBrowseMaxPathBytes   = 8 * 1024
	archiveBrowseIndexQuota     = int64(2 * 1024 * 1024 * 1024)
	archiveBrowseIndexPoolQuota = int64(8 * 1024 * 1024 * 1024)
	archiveBrowseIndexBatchSize = 256
)

var (
	archiveIndexEntriesBucket      = []byte("entries")
	archiveIndexChildrenBucket     = []byte("children")
	archiveIndexEntryIDsBucket     = []byte("entry-ids")
	archiveIndexNameOrderBucket    = []byte("name-order")
	archiveIndexNamePositionBucket = []byte("name-position")
	archiveIndexMetadataBucket     = []byte("metadata")
	archiveIndexSchemaVersionKey   = []byte("schema-version")
	archiveIndexSchemaVersion      = []byte("2")
)

// archiveBrowseIndexBackend is the backing-independent, immutable archive
// hierarchy contract. Alternate view orders are addressed by logical IDs; a
// caller must not depend on how a backing persists them.
type archiveBrowseIndexBackend interface {
	lookup(string) (*archiveBrowseNode, bool, error)
	lookupID(uint64) (*archiveBrowseNode, bool, error)
	childrenOf(string, func(*archiveBrowseNode) error) error
	subtree(string, func(*archiveBrowseNode) error) error
	directorySize(context.Context, string) (int64, int64, int64, error)
	pageChildren(string, string, uint64, uint64, int) ([]archiveBrowseNode, error)
	buildViewOrder(context.Context, string, string, string, VirtualResultSort, bool) error
	deleteViewOrders(...string) error
	close(*archiveBrowseTempStore) error
}

// archiveBrowseIndex is the stable, session-owned archive hierarchy. Keeping
// callers behind this facade lets the adaptive builder choose the memory or
// bbolt backing without exposing bbolt transactions to views or consumers.
type archiveBrowseIndex struct {
	mutex          sync.RWMutex
	backend        archiveBrowseIndexBackend
	path           string
	size           int64
	closed         bool
	adaptive       *adaptiveArchiveBrowseIndexState
	reservedCharge int64
	// rejected lists the archive entries the index leaves out.
	rejected archiveIndexRejections
}

// archiveBrowseIndexBuildBackend captures the behavior shared by the bbolt
// builder, the memory builder and the adaptive builder that wraps them.
type archiveBrowseIndexBuildBackend interface {
	add(string, FileKind, int64, os.FileMode, time.Time, string) error
	setZipLocator(string, archiveZipLocator) error
	// setTarOrdinal records the entry's own header ordinal and, for a hard
	// link, the ordinal of the header that carries its content.
	setTarOrdinal(string, uint64, uint64) error
	// setLastWins makes a later non-directory entry replace an earlier one
	// at the same path (TAR) instead of being rejected (ZIP).
	setLastWins()
	get(string) (*archiveBrowseNode, bool, error)
	setMetadata(string, FileEntryMetadata) error
	checkpoint() error
	needsCheckpoint() bool
	finish(*archiveBrowseTempStore) (*archiveBrowseIndex, error)
	abort(*archiveBrowseTempStore) error
}

type boltArchiveBrowseIndex struct {
	spaceGuard func() error
	db         *bolt.DB
	path       string
	size       int64
	quota      int64
}

type archiveBrowseIndexFactory func(*archiveBrowseTempStore) (*archiveBrowseIndexBuilder, error)

type archiveBrowseIndexHooks struct {
	beforePromotion func(virtualResultPromotionStage) error
}

type archiveBrowseIndexBuilder struct {
	index       *boltArchiveBrowseIndex
	tx          *bolt.Tx
	entries     *bolt.Bucket
	children    *bolt.Bucket
	entryCount  int
	uncommitted int
	firstError  error
	nextEntryID uint64
	hooks       archiveBrowseIndexHooks
	quota       int64
	lastWins    bool
}

// setSpaceGuard installs a check that runs before every batch written to the
// index file, while it is built and while its name order is written. An
// error from it stops the build.
func (b *archiveBrowseIndexBuilder) setSpaceGuard(guard func() error) {
	b.index.spaceGuard = guard
}

type archiveZipLocator struct {
	DataOffset       int64
	Method           uint16
	CompressedSize   uint64
	UncompressedSize uint64
	Flags            uint16
	CRC32            uint32
}

func newArchiveBrowseIndex(store *archiveBrowseTempStore) (*archiveBrowseIndexBuilder, error) {
	return newArchiveBrowseIndexWithHooks(store, archiveBrowseIndexHooks{})
}

func newArchiveBrowseIndexWithHooks(store *archiveBrowseTempStore, hooks archiveBrowseIndexHooks) (*archiveBrowseIndexBuilder, error) {
	return newArchiveBrowseIndexWithHooksAndQuota(store, hooks, archiveBrowseIndexQuota)
}

func newArchiveBrowseIndexWithHooksAndQuota(store *archiveBrowseTempStore, hooks archiveBrowseIndexHooks, quota int64) (*archiveBrowseIndexBuilder, error) {
	if quota <= 0 {
		quota = archiveBrowseIndexQuota
	}
	databasePath, err := store.createIndexPath()
	if err != nil {
		return nil, err
	}
	db, err := bolt.Open(databasePath, 0o600, &bolt.Options{Timeout: time.Second, MaxSize: int(quota)})
	if err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, nil, nil, archiveBrowseStorageError("open index", err))
	}
	index := &boltArchiveBrowseIndex{db: db, path: databasePath, quota: quota}
	tx, err := db.Begin(true)
	if err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, nil, archiveBrowseStorageError("begin index", err))
	}
	entries, err := tx.CreateBucket(archiveIndexEntriesBucket)
	if err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	children, err := tx.CreateBucket(archiveIndexChildrenBucket)
	if err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	if _, err := tx.CreateBucket(archiveIndexEntryIDsBucket); err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	if _, err := tx.CreateBucket(archiveIndexNameOrderBucket); err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	if _, err := tx.CreateBucket(archiveIndexNamePositionBucket); err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	metadata, err := tx.CreateBucket(archiveIndexMetadataBucket)
	if err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	if err := metadata.Put(archiveIndexSchemaVersionKey, archiveIndexSchemaVersion); err != nil {
		return nil, cleanupFailedArchiveBrowseIndexInitialization(store, databasePath, db, tx, archiveBrowseStorageError("initialize index", err))
	}
	builder := &archiveBrowseIndexBuilder{index: index, tx: tx, entries: entries, children: children, hooks: hooks, quota: quota}
	if err := builder.put(&archiveBrowseNode{Kind: FileKindDirectory, Mode: os.ModeDir | 0o755}); err != nil {
		cleanupErr := builder.abort(store)
		result := errors.Join(err, cleanupErr)
		if cleanupErr != nil {
			candidate := failedArchiveBrowseBuilderIndex(builder)
			result = newArchiveBrowseCleanupOwnershipError(result, func() error { return candidate.close(store) })
		}
		return nil, result
	}
	return builder, nil
}

func cleanupFailedArchiveBrowseIndexInitialization(store *archiveBrowseTempStore, databasePath string, db *bolt.DB, tx *bolt.Tx, primary error) error {
	result := primary
	if tx != nil {
		result = errors.Join(result, archiveBrowseOptionalStorageError("rollback index", tx.Rollback()))
	}
	closeFailed := false
	if db != nil {
		if err := db.Close(); err != nil {
			closeFailed = true
			result = errors.Join(result, archiveBrowseStorageError("close index", err))
		} else {
			db = nil
		}
	}
	removeErr := store.removeCandidate(databasePath)
	result = errors.Join(result, removeErr)
	if !closeFailed && removeErr == nil {
		return result
	}
	candidate := &archiveBrowseIndex{backend: &boltArchiveBrowseIndex{db: db, path: databasePath}, path: databasePath, closed: true}
	return newArchiveBrowseCleanupOwnershipError(result, func() error { return candidate.close(store) })
}

func (b *Browser) newArchiveBrowseIndex(ctx context.Context, progress *archiveBrowseIndexOperation) (archiveBrowseIndexBuildBackend, error) {
	if b.archiveBrowseIndexFactory != nil {
		return b.archiveBrowseIndexFactory(b.archiveBrowseTempStore)
	}
	return newAdaptiveArchiveBrowseIndexBuilder(b, ctx, progress)
}

func (b *archiveBrowseIndexBuilder) add(entryPath string, kind FileKind, size int64, mode os.FileMode, modTime time.Time, linkTarget string) error {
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
	for i, part := range parts {
		if currentPath == "" {
			currentPath = part
		} else {
			currentPath = path.Join(currentPath, part)
		}
		existing, found, err := b.get(currentPath)
		if err != nil {
			b.firstError = err
			return err
		}
		last := i == len(parts)-1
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
		node := &archiveBrowseNode{Name: part, ArchiveName: "", Path: currentPath, Kind: FileKindDirectory, Mode: os.ModeDir | 0o755}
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

func (b *archiveBrowseIndexBuilder) fail(err error) error { b.firstError = err; return err }

func (b *archiveBrowseIndexBuilder) setZipLocator(entryPath string, locator archiveZipLocator) error {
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

func (b *archiveBrowseIndexBuilder) setMetadata(entryPath string, metadata FileEntryMetadata) error {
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

func (b *archiveBrowseIndexBuilder) setLastWins() { b.lastWins = true }

func (b *archiveBrowseIndexBuilder) setTarOrdinal(entryPath string, ordinal uint64, linkOrdinal uint64) error {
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

func (b *archiveBrowseIndexBuilder) get(entryPath string) (*archiveBrowseNode, bool, error) {
	value := b.entries.Get(archiveIndexEntryKey(entryPath))
	if value == nil {
		return nil, false, nil
	}
	var node archiveBrowseNode
	if err := json.Unmarshal(value, &node); err != nil {
		return nil, false, archiveBrowseStorageError("decode index entry", err)
	}
	return &node, true, nil
}

func (b *archiveBrowseIndexBuilder) put(node *archiveBrowseNode) error {
	if node.EntryID == 0 {
		b.nextEntryID++
		node.EntryID = b.nextEntryID
	} else if node.EntryID > b.nextEntryID {
		b.nextEntryID = node.EntryID
	}
	encoded, err := json.Marshal(node)
	if err != nil {
		return archiveBrowseStorageError("encode index entry", err)
	}
	if err := b.entries.Put(archiveIndexEntryKey(node.Path), encoded); err != nil {
		return archiveBrowseStorageError("write index entry", err)
	}
	if err := b.tx.Bucket(archiveIndexEntryIDsBucket).Put(uint64Key(node.EntryID), []byte(node.Path)); err != nil {
		return archiveBrowseStorageError("write entry identity", err)
	}
	b.uncommitted++
	if node.Path != "" {
		key := archiveIndexChildKey(parentPathSlash(node.Path), node)
		if err := b.children.Put(key, []byte(node.Path)); err != nil {
			return archiveBrowseStorageError("write child index", err)
		}
	}
	if int64(b.tx.Size()) > b.quota {
		return archiveBrowseQuotaError("write index")
	}
	return nil
}

func (b *archiveBrowseIndexBuilder) importSnapshot(snapshot memoryArchiveBrowseSnapshot) error {
	for nodeIndex, node := range snapshot.nodes {
		if nodeIndex == 0 {
			root, found, err := b.get("")
			if err != nil {
				return err
			}
			if !found || root.EntryID != node.EntryID {
				return archiveBrowseStorageError("import archive index", errors.New("archive root identity changed"))
			}
			continue
		}
		if err := b.put(node); err != nil {
			return err
		}
		b.entryCount++
		if b.needsCheckpoint() {
			if err := b.checkpoint(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (i *boltArchiveBrowseIndex) lookupID(entryID uint64) (*archiveBrowseNode, bool, error) {
	var node archiveBrowseNode
	found := false
	err := i.db.View(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		ids, entries := tx.Bucket(archiveIndexEntryIDsBucket), tx.Bucket(archiveIndexEntriesBucket)
		if ids == nil || entries == nil {
			return errors.New("archive index schema is incomplete")
		}
		entryPath := ids.Get(uint64Key(entryID))
		if entryPath == nil {
			return nil
		}
		value := entries.Get(archiveIndexEntryKey(string(entryPath)))
		if value == nil {
			return errors.New("archive index identity points to a missing entry")
		}
		found = true
		return json.Unmarshal(value, &node)
	})
	if err != nil {
		return nil, false, archiveBrowseStorageError("read index identity", err)
	}
	return &node, found, nil
}

func (i *boltArchiveBrowseIndex) directorySize(ctx context.Context, root string) (bytesTotal, files, dirs int64, resultErr error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, 0, err
	}
	dirs = 1
	resultErr = i.db.View(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		entries := tx.Bucket(archiveIndexEntriesBucket)
		prefix := archiveIndexEntryKey(root)
		if root != "" {
			prefix = archiveIndexEntryKey(root + "/")
		}
		cursor := entries.Cursor()
		for key, value := cursor.Seek(prefix); key != nil && bytes.HasPrefix(key, prefix); key, value = cursor.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			var node archiveBrowseNode
			if err := json.Unmarshal(value, &node); err != nil {
				return err
			}
			if node.Path == root {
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
		return nil
	})
	if resultErr != nil && !errors.Is(resultErr, context.Canceled) {
		resultErr = archiveBrowseStorageError("read archive directory size", resultErr)
	}
	return bytesTotal, files, dirs, resultErr
}

func (b *archiveBrowseIndexBuilder) finish(store *archiveBrowseTempStore) (*archiveBrowseIndex, error) {
	if b.firstError != nil {
		return nil, b.finishFailure(store, b.firstError, false)
	}
	if err := b.tx.Commit(); err != nil {
		b.tx = nil
		return nil, b.finishFailure(store, archiveBrowseStorageError("commit index", err), true)
	}
	b.tx = nil
	if err := b.index.buildPermanentNameOrder(); err != nil {
		return nil, b.finishFailure(store, err, true)
	}
	info, err := store.statCandidate(b.index.path)
	if err != nil {
		return nil, b.finishFailure(store, err, true)
	}
	if info.Size() > b.quota {
		return nil, b.finishFailure(store, archiveBrowseQuotaError("finalize index"), true)
	}
	b.index.size = info.Size()
	return &archiveBrowseIndex{backend: b.index, path: b.index.path, size: b.index.size}, nil
}

func (b *archiveBrowseIndexBuilder) finishFailure(store *archiveBrowseTempStore, primary error, afterTx bool) error {
	var cleanupErr error
	if afterTx {
		cleanupErr = b.abortAfterTxWithError(store)
	} else {
		cleanupErr = b.abortWithError(store)
	}
	result := errors.Join(primary, cleanupErr)
	if cleanupErr == nil {
		return result
	}
	candidate := failedArchiveBrowseBuilderIndex(b)
	return newArchiveBrowseCleanupOwnershipError(result, func() error { return candidate.close(store) })
}

func (i *boltArchiveBrowseIndex) buildPermanentNameOrder() error {
	type rankRecord struct {
		parent, entryPath string
		rank, entryID     uint64
	}
	const batchSize = 256
	var after []byte
	lastParent := ""
	var rank uint64
	for {
		if i.spaceGuard != nil {
			if err := i.spaceGuard(); err != nil {
				return err
			}
		}
		records := make([]rankRecord, 0, batchSize)
		keys := make([][]byte, 0, batchSize)
		err := i.db.View(func(tx *bolt.Tx) error {
			children, entries := tx.Bucket(archiveIndexChildrenBucket), tx.Bucket(archiveIndexEntriesBucket)
			if err := validateArchiveIndexSchema(tx); err != nil {
				return err
			}
			cursor := children.Cursor()
			var key, value []byte
			if after == nil {
				key, value = cursor.First()
			} else {
				key, value = cursor.Seek(after)
				if key != nil && string(key) == string(after) {
					key, value = cursor.Next()
				}
			}
			for ; key != nil && len(records) < batchSize; key, value = cursor.Next() {
				separator := strings.IndexByte(string(key), 0)
				if separator < 0 {
					return errors.New("archive child key is malformed")
				}
				parent := string(key[:separator])
				if len(records) == 0 && after == nil {
					lastParent, rank = parent, 0
				}
				if parent != lastParent {
					lastParent, rank = parent, 0
				}
				var node archiveBrowseNode
				if err := json.Unmarshal(entries.Get(archiveIndexEntryKey(string(value))), &node); err != nil {
					return err
				}
				records = append(records, rankRecord{parent: parent, entryPath: string(value), rank: rank, entryID: node.EntryID})
				keys = append(keys, append([]byte(nil), key...))
				rank++
			}
			return nil
		})
		if err != nil {
			return archiveBrowseStorageError("build name order", err)
		}
		if len(records) == 0 {
			return nil
		}
		if err := i.db.Update(func(tx *bolt.Tx) error {
			order, positions := tx.Bucket(archiveIndexNameOrderBucket), tx.Bucket(archiveIndexNamePositionBucket)
			for _, record := range records {
				if err := order.Put(archiveIndexRankKey(record.parent, record.rank), uint64Key(record.entryID)); err != nil {
					return err
				}
				if err := positions.Put(archiveIndexEntryKey(record.entryPath), uint64Key(record.rank)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return archiveBrowseStorageError("write name order", err)
		}
		after = keys[len(keys)-1]
	}
}

func archiveIndexRankKey(parent string, rank uint64) []byte {
	key := archiveIndexChildPrefix(parent)
	return append(key, uint64Key(rank)...)
}

func (b *archiveBrowseIndexBuilder) checkpoint() error {
	if b.firstError != nil {
		return b.firstError
	}
	if guard := b.index.spaceGuard; guard != nil {
		if err := guard(); err != nil {
			return err
		}
	}
	if err := b.tx.Commit(); err != nil {
		// A failed commit has already rolled the transaction back.
		b.tx = nil
		return archiveBrowseStorageError("commit index batch", err)
	}
	tx, err := b.index.db.Begin(true)
	if err != nil {
		b.tx = nil
		return archiveBrowseStorageError("begin index batch", err)
	}
	b.tx = tx
	b.entries = tx.Bucket(archiveIndexEntriesBucket)
	b.children = tx.Bucket(archiveIndexChildrenBucket)
	if b.entries == nil || b.children == nil {
		_ = tx.Rollback()
		b.tx = nil
		return archiveBrowseStorageError("begin index batch", errors.New("archive index schema is incomplete"))
	}
	b.uncommitted = 0
	return nil
}

func (b *archiveBrowseIndexBuilder) needsCheckpoint() bool {
	return b.uncommitted >= archiveBrowseIndexBatchSize
}

func (b *archiveBrowseIndexBuilder) abort(store *archiveBrowseTempStore) error {
	return b.abortWithError(store)
}

func (b *archiveBrowseIndexBuilder) abortWithError(store *archiveBrowseTempStore) error {
	var result error
	if b.tx != nil {
		result = errors.Join(result, b.tx.Rollback())
		b.tx = nil
	}
	result = errors.Join(result, b.abortAfterTxWithError(store))
	return result
}

func (b *archiveBrowseIndexBuilder) abortAfterTxWithError(store *archiveBrowseTempStore) error {
	var result error
	if b.index != nil && b.index.db != nil {
		if err := b.index.db.Close(); err != nil {
			result = errors.Join(result, archiveBrowseStorageError("close index", err))
		} else {
			b.index.db = nil
		}
	}
	if b.index != nil {
		result = errors.Join(result, store.removeCandidate(b.index.path))
	}
	return result
}

func (i *boltArchiveBrowseIndex) lookup(entryPath string) (*archiveBrowseNode, bool, error) {
	var node archiveBrowseNode
	found := false
	err := i.db.View(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		value := tx.Bucket(archiveIndexEntriesBucket).Get(archiveIndexEntryKey(entryPath))
		if value == nil {
			return nil
		}
		found = true
		return json.Unmarshal(value, &node)
	})
	if err != nil {
		return nil, false, archiveBrowseStorageError("read index entry", err)
	}
	return &node, found, nil
}

func (i *boltArchiveBrowseIndex) childrenOf(parent string, visit func(*archiveBrowseNode) error) error {
	const batchSize = 256
	prefix := archiveIndexChildPrefix(parent)
	var after []byte
	for {
		batch := make([]archiveBrowseNode, 0, batchSize)
		keys := make([][]byte, 0, batchSize)
		err := i.db.View(func(tx *bolt.Tx) error {
			if err := validateArchiveIndexSchema(tx); err != nil {
				return err
			}
			entries, children := tx.Bucket(archiveIndexEntriesBucket), tx.Bucket(archiveIndexChildrenBucket)
			cursor := children.Cursor()
			key, value := cursor.Seek(prefix)
			if after != nil {
				key, value = cursor.Seek(after)
				if key != nil && string(key) == string(after) {
					key, value = cursor.Next()
				}
			}
			for ; key != nil && strings.HasPrefix(string(key), string(prefix)) && len(batch) < batchSize; key, value = cursor.Next() {
				var node archiveBrowseNode
				if err := json.Unmarshal(entries.Get(archiveIndexEntryKey(string(value))), &node); err != nil {
					return err
				}
				batch = append(batch, node)
				keys = append(keys, append([]byte(nil), key...))
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for index := range batch {
			if err := visit(&batch[index]); err != nil {
				return err
			}
		}
		after = keys[len(keys)-1]
	}
}

func (i *boltArchiveBrowseIndex) subtree(root string, visit func(*archiveBrowseNode) error) error {
	const batchSize = 256
	prefix := archiveIndexEntryKey(root)
	if root != "" {
		prefix = archiveIndexEntryKey(root + "/")
		node, found, err := i.lookup(root)
		if err != nil {
			return err
		}
		if found {
			if err := visit(node); err != nil {
				return err
			}
		}
	}
	var after []byte
	for {
		batch := make([]archiveBrowseNode, 0, batchSize)
		keys := make([][]byte, 0, batchSize)
		err := i.db.View(func(tx *bolt.Tx) error {
			if err := validateArchiveIndexSchema(tx); err != nil {
				return err
			}
			cursor := tx.Bucket(archiveIndexEntriesBucket).Cursor()
			key, value := cursor.Seek(prefix)
			if after != nil {
				key, value = cursor.Seek(after)
				if key != nil && bytes.Equal(key, after) {
					key, value = cursor.Next()
				}
			}
			for ; key != nil && (root == "" || bytes.HasPrefix(key, prefix)) && len(batch) < batchSize; key, value = cursor.Next() {
				var node archiveBrowseNode
				if err := json.Unmarshal(value, &node); err != nil {
					return err
				}
				batch = append(batch, node)
				keys = append(keys, append([]byte(nil), key...))
			}
			return nil
		})
		if err != nil {
			return archiveBrowseStorageError("iterate index subtree", err)
		}
		if len(batch) == 0 {
			return nil
		}
		for index := range batch {
			if root != "" && batch[index].Path == root {
				continue
			}
			if err := visit(&batch[index]); err != nil {
				return err
			}
		}
		after = keys[len(keys)-1]
	}
}

func (i *boltArchiveBrowseIndex) pageChildren(parent, orderID string, offset, total uint64, limit int) ([]archiveBrowseNode, error) {
	rows := make([]archiveBrowseNode, 0, limit)
	err := i.db.View(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		ids, entries := tx.Bucket(archiveIndexEntryIDsBucket), tx.Bucket(archiveIndexEntriesBucket)
		for index := 0; index < limit && offset+uint64(index) < total; index++ {
			position := offset + uint64(index)
			var idBytes []byte
			if orderID == "" {
				idBytes = tx.Bucket(archiveIndexNameOrderBucket).Get(archiveIndexRankKey(parent, position))
			} else {
				bucket := tx.Bucket([]byte(orderID))
				if bucket == nil {
					return errors.New("archive view order is missing")
				}
				idBytes = bucket.Get(uint64Key(position))
			}
			if len(idBytes) != 8 {
				return errors.New("archive view order is incomplete")
			}
			entryPath := ids.Get(idBytes)
			if entryPath == nil {
				return errors.New("archive view order points to a missing identity")
			}
			value := entries.Get(archiveIndexEntryKey(string(entryPath)))
			if value == nil {
				return errors.New("archive view order points to a missing entry")
			}
			var node archiveBrowseNode
			if err := json.Unmarshal(value, &node); err != nil {
				return err
			}
			rows = append(rows, node)
		}
		return nil
	})
	if err != nil {
		return nil, archiveBrowseStorageError("page archive view", err)
	}
	return rows, nil
}

func (i *boltArchiveBrowseIndex) buildViewOrder(ctx context.Context, parent, orderID, sessionID string, sortValue VirtualResultSort, skipMacOSClutter bool) (resultErr error) {
	buildBucket := "archive-sort-build-" + orderID
	if err := i.db.Update(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		if _, err := tx.CreateBucket([]byte(buildBucket)); err != nil {
			return err
		}
		_, err := tx.CreateBucket([]byte(orderID))
		return err
	}); err != nil {
		return archiveBrowseStorageError("create archive sort", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			if err := i.deleteViewOrders(buildBucket, orderID); err != nil {
				resultErr = errors.Join(resultErr, archiveBrowseStorageError("remove archive sort candidate", err))
			}
		}
	}()

	batch := make([]storedVirtualResultEntry, 0, archiveBrowseIndexBatchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := i.db.Update(func(tx *bolt.Tx) error {
			bucket := tx.Bucket([]byte(buildBucket))
			for _, stored := range batch {
				if err := bucket.Put(virtualResultCompositeKey(stored, sortValue), uint64Key(stored.RowID)); err != nil {
					return err
				}
			}
			return nil
		})
		batch = batch[:0]
		return err
	}
	if err := i.childrenOf(parent, func(node *archiveBrowseNode) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if skipMacOSClutter && isMacOSClutterArchiveNode(node) {
			return nil
		}
		batch = append(batch, storedVirtualResultEntry{RowID: node.EntryID, Entry: archiveFileEntry(sessionID, node)})
		if len(batch) == archiveBrowseIndexBatchSize {
			if err := flush(); err != nil {
				return archiveBrowseStorageError("write archive sort", err)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return archiveBrowseStorageError("write archive sort", err)
	}

	var rank uint64
	var after []byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		keys := make([][]byte, 0, archiveBrowseIndexBatchSize)
		ids := make([][]byte, 0, archiveBrowseIndexBatchSize)
		err := i.db.View(func(tx *bolt.Tx) error {
			cursor := tx.Bucket([]byte(buildBucket)).Cursor()
			var key, value []byte
			if after == nil {
				key, value = cursor.First()
			} else {
				key, value = cursor.Seek(after)
				if key != nil && bytes.Equal(key, after) {
					key, value = cursor.Next()
				}
			}
			for ; key != nil && len(ids) < archiveBrowseIndexBatchSize; key, value = cursor.Next() {
				keys = append(keys, append([]byte(nil), key...))
				ids = append(ids, append([]byte(nil), value...))
			}
			return nil
		})
		if err != nil {
			return archiveBrowseStorageError("read archive sort", err)
		}
		if len(ids) == 0 {
			break
		}
		if err := i.db.Update(func(tx *bolt.Tx) error {
			bucket := tx.Bucket([]byte(orderID))
			for _, id := range ids {
				if err := bucket.Put(uint64Key(rank), id); err != nil {
					return err
				}
				rank++
			}
			return nil
		}); err != nil {
			return archiveBrowseStorageError("write archive sort", err)
		}
		after = keys[len(keys)-1]
	}
	if err := i.deleteViewOrders(buildBucket); err != nil {
		return archiveBrowseStorageError("remove archive sort build", err)
	}
	cleanup = false
	return nil
}

func (i *boltArchiveBrowseIndex) importViewOrder(orderID string, ids []uint64) error {
	return i.db.Update(func(tx *bolt.Tx) error {
		if err := validateArchiveIndexSchema(tx); err != nil {
			return err
		}
		if tx.Bucket([]byte(orderID)) != nil {
			if err := tx.DeleteBucket([]byte(orderID)); err != nil {
				return err
			}
		}
		order, err := tx.CreateBucket([]byte(orderID))
		if err != nil {
			return err
		}
		identities := tx.Bucket(archiveIndexEntryIDsBucket)
		for rank, entryID := range ids {
			if identities.Get(uint64Key(entryID)) == nil {
				return fmt.Errorf("archive view order points to missing identity %d", entryID)
			}
			if err := order.Put(uint64Key(uint64(rank)), uint64Key(entryID)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (i *boltArchiveBrowseIndex) deleteViewOrders(names ...string) error {
	return i.db.Update(func(tx *bolt.Tx) error {
		for _, name := range names {
			if name != "" && tx.Bucket([]byte(name)) != nil {
				if err := tx.DeleteBucket([]byte(name)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (i *boltArchiveBrowseIndex) close(store *archiveBrowseTempStore) error {
	if i == nil {
		return nil
	}
	var result error
	if i.db != nil {
		result = i.db.Close()
		if result != nil {
			return archiveBrowseStorageError("close index", result)
		}
		i.db = nil
	}
	if err := store.removeCandidate(i.path); err != nil && !errors.Is(err, os.ErrNotExist) && result == nil {
		result = archiveBrowseStorageError("remove index", err)
	}
	return result
}

func (i *archiveBrowseIndex) lookup(entryPath string) (*archiveBrowseNode, bool, error) {
	backend, release, err := i.acquireBackend("read archive index")
	if err != nil {
		return nil, false, err
	}
	defer release()
	return backend.lookup(entryPath)
}

func (i *archiveBrowseIndex) lookupID(entryID uint64) (*archiveBrowseNode, bool, error) {
	backend, release, err := i.acquireBackend("read archive index")
	if err != nil {
		return nil, false, err
	}
	defer release()
	return backend.lookupID(entryID)
}

func (i *archiveBrowseIndex) childrenOf(parent string, visit func(*archiveBrowseNode) error) error {
	backend, release, err := i.acquireBackend("read archive index")
	if err != nil {
		return err
	}
	defer release()
	return backend.childrenOf(parent, visit)
}

func (i *archiveBrowseIndex) subtree(root string, visit func(*archiveBrowseNode) error) error {
	backend, release, err := i.acquireBackend("read archive index")
	if err != nil {
		return err
	}
	defer release()
	return backend.subtree(root, visit)
}

func (i *archiveBrowseIndex) directorySize(ctx context.Context, root string) (int64, int64, int64, error) {
	backend, release, err := i.acquireBackend("read archive directory size")
	if err != nil {
		return 0, 0, 0, err
	}
	defer release()
	return backend.directorySize(ctx, root)
}

func (i *archiveBrowseIndex) pageChildren(parent, orderID string, offset, total uint64, limit int) ([]archiveBrowseNode, error) {
	backend, release, err := i.acquireBackend("page archive view")
	if err != nil {
		return nil, err
	}
	defer release()
	return backend.pageChildren(parent, orderID, offset, total, limit)
}

func (i *archiveBrowseIndex) buildViewOrder(ctx context.Context, parent, orderID, sessionID string, sortValue VirtualResultSort, skipMacOSClutter bool) error {
	backend, release, err := i.acquireBackend("sort archive view")
	if err != nil {
		return err
	}
	defer release()
	return backend.buildViewOrder(ctx, parent, orderID, sessionID, sortValue, skipMacOSClutter)
}

func (i *archiveBrowseIndex) deleteViewOrders(names ...string) error {
	backend, release, err := i.acquireBackend("remove archive view order")
	if err != nil {
		if IsVirtualResultError(err, VirtualResultClosed) {
			return nil
		}
		return err
	}
	defer release()
	err = backend.deleteViewOrders(names...)
	if memory, ok := backend.(*memoryArchiveBrowseIndex); ok && i.adaptive != nil && i.adaptive.coordinator != nil {
		i.adaptive.coordinator.Reconcile(i.adaptive.owner, memory.retainedBytes())
	}
	return err
}

func (i *archiveBrowseIndex) close(store *archiveBrowseTempStore) error {
	if i == nil {
		return nil
	}
	i.mutex.Lock()
	defer i.mutex.Unlock()
	if i.closed {
		if i.backend == nil {
			return nil
		}
		err := i.backend.close(store)
		if err == nil {
			i.backend = nil
		}
		return err
	}
	i.closed = true
	backend := i.backend
	adaptive := i.adaptive
	i.adaptive = nil
	if backend == nil {
		if adaptive != nil {
			adaptive.releaseMemory()
		}
		return nil
	}
	err := backend.close(store)
	if err == nil {
		i.backend = nil
	}
	if adaptive != nil {
		adaptive.releaseMemory()
	}
	return err
}

// acquireBackend pins the currently published backing for one complete index
// operation. Close (and later promotion publication) takes the exclusive side
// of this gate, so a backing cannot be retired while a reader or view-order
// mutation still uses it.
func (i *archiveBrowseIndex) acquireBackend(operation string) (archiveBrowseIndexBackend, func(), error) {
	if i == nil {
		return nil, nil, &VirtualResultError{Code: VirtualResultClosed, Op: operation}
	}
	i.mutex.RLock()
	if i.closed || i.backend == nil {
		i.mutex.RUnlock()
		return nil, nil, &VirtualResultError{Code: VirtualResultClosed, Op: operation}
	}
	return i.backend, i.mutex.RUnlock, nil
}

func (i *archiveBrowseIndex) backingKind() virtualResultBackingKind {
	if i == nil {
		return ""
	}
	i.mutex.RLock()
	defer i.mutex.RUnlock()
	if _, ok := i.backend.(*memoryArchiveBrowseIndex); ok {
		return virtualResultBackingMemory
	}
	if _, ok := i.backend.(*boltArchiveBrowseIndex); ok {
		return virtualResultBackingDisk
	}
	return ""
}

func validateArchiveIndexSchema(tx *bolt.Tx) error {
	metadata := tx.Bucket(archiveIndexMetadataBucket)
	if metadata == nil || !bytes.Equal(metadata.Get(archiveIndexSchemaVersionKey), archiveIndexSchemaVersion) {
		return errors.New("archive index schema is missing or unsupported")
	}
	for _, name := range [][]byte{archiveIndexEntriesBucket, archiveIndexChildrenBucket, archiveIndexEntryIDsBucket, archiveIndexNameOrderBucket, archiveIndexNamePositionBucket} {
		if tx.Bucket(name) == nil {
			return errors.New("archive index schema is incomplete")
		}
	}
	return nil
}

func archiveIndexChildPrefix(parent string) []byte { return append([]byte(parent), 0) }
func archiveIndexEntryKey(entryPath string) []byte { return append([]byte{1}, []byte(entryPath)...) }
func archiveIndexChildKey(parent string, node *archiveBrowseNode) []byte {
	key := archiveIndexChildPrefix(parent)
	category := byte(1)
	if node.Kind == FileKindDirectory {
		category = 0
	}
	key = append(key, category)
	key = append(key, encodeVirtualResultString(strings.ToLower(node.Name))...)
	key = append(key, encodeVirtualResultString(node.Path)...)
	return append(key, uint64Key(node.EntryID)...)
}

func validateArchiveIndexString(label, value string, allowEmpty bool) error {
	if value == "" && allowEmpty {
		return nil
	}
	if strings.IndexByte(value, 0) >= 0 {
		return fmt.Errorf("archive %s contains NUL", label)
	}
	if len([]byte(value)) > archiveBrowseMaxPathBytes {
		return fmt.Errorf("archive %s exceeds %d bytes", label, archiveBrowseMaxPathBytes)
	}
	return nil
}
