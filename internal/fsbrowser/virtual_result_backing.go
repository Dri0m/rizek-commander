package fsbrowser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	bolt "go.etcd.io/bbolt"
)

type virtualResultBackingKind string

const (
	virtualResultBackingMemory virtualResultBackingKind = "memory"
	virtualResultBackingDisk   virtualResultBackingKind = "disk"
)

type virtualResultBacking interface {
	Kind() virtualResultBackingKind
	AppendRows([]storedVirtualResultEntry) (int, error)
	ProjectedAppendBytes([]storedVirtualResultEntry) int64
	ProjectedSortBytes() int64
	Page(offset uint64, limit int) ([]VirtualResultRow, error)
	Row(rowID uint64) (FileEntry, error)
	AllRows(func(uint64, FileEntry) error) error
	BuildSort(context.Context, VirtualResultSort, virtualResultStoreHooks) error
	ImportOrder([]uint64) error
	Order() ([]uint64, error)
	RetainedBytes() int64
	SettlementUsage(virtualResultStoreHooks) (int64, int64, error)
	Close(virtualResultStoreHooks) error
	Path() string
}

type memoryVirtualResultBacking struct {
	mutex         sync.RWMutex
	chunks        [][]storedVirtualResultEntry
	rowCount      uint64
	retainedBytes int64
	order         []uint64
	closed        bool
}

func newMemoryVirtualResultBacking() *memoryVirtualResultBacking {
	return &memoryVirtualResultBacking{}
}

func (b *memoryVirtualResultBacking) Kind() virtualResultBackingKind {
	return virtualResultBackingMemory
}
func (b *memoryVirtualResultBacking) Path() string { return "" }

func (b *memoryVirtualResultBacking) ProjectedAppendBytes(rows []storedVirtualResultEntry) int64 {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	projected := b.retainedBytes
	if len(rows) > 0 {
		projected += int64(unsafe.Sizeof([]storedVirtualResultEntry{}))
		projected += int64(len(rows)) * int64(unsafe.Sizeof(storedVirtualResultEntry{}))
		for _, row := range rows {
			projected += int64(len(row.Entry.Name) + len(row.Entry.Extension) + len(row.Entry.IconKey) + len(row.Entry.Kind) + len(row.Entry.LocationKind) + len(row.Entry.SymlinkTarget) + len(row.Entry.Path) + len(row.Entry.ParentPath) + len(row.Entry.DisplayPath) + len(row.Entry.DisplayParentPath) + len(row.Entry.MetadataError))
		}
	}
	return projected
}

func (b *memoryVirtualResultBacking) ProjectedSortBytes() int64 {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	return b.retainedBytes - int64(cap(b.order))*int64(unsafe.Sizeof(uint64(0))) + int64(b.rowCount)*int64(unsafe.Sizeof(uint64(0)))
}

func (b *memoryVirtualResultBacking) AppendRows(rows []storedVirtualResultEntry) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.closed {
		return 0, &VirtualResultError{Code: VirtualResultClosed, Op: "append"}
	}
	if len(b.order) > 0 {
		return 0, storageError("append", errors.New("cannot append after publishing a sort order"))
	}
	chunk := make([]storedVirtualResultEntry, len(rows))
	for i, row := range rows {
		if row.RowID != b.rowCount+uint64(i)+1 {
			return 0, storageError("append", fmt.Errorf("non-contiguous row ID %d", row.RowID))
		}
		owned, _ := cloneFileEntryForResultStore(row.Entry)
		chunk[i] = storedVirtualResultEntry{RowID: row.RowID, Entry: owned}
	}
	// Grow the chunk directory exactly. Besides avoiding retained spare capacity,
	// this keeps ProjectedAppendBytes deterministic at admission boundaries.
	chunks := make([][]storedVirtualResultEntry, len(b.chunks)+1)
	copy(chunks, b.chunks)
	chunks[len(b.chunks)] = chunk
	b.chunks = chunks
	b.rowCount += uint64(len(chunk))
	b.retainedBytes = b.projectedRetainedBytesLocked()
	return len(chunk), nil
}

func (b *memoryVirtualResultBacking) projectedRetainedBytesLocked() int64 {
	retained := int64(cap(b.chunks)) * int64(unsafe.Sizeof([]storedVirtualResultEntry{}))
	for _, chunk := range b.chunks {
		retained += int64(cap(chunk)) * int64(unsafe.Sizeof(storedVirtualResultEntry{}))
		for _, stored := range chunk {
			retained += int64(len(stored.Entry.Name) + len(stored.Entry.Extension) + len(stored.Entry.IconKey) + len(stored.Entry.Kind) + len(stored.Entry.LocationKind) + len(stored.Entry.SymlinkTarget) + len(stored.Entry.Path) + len(stored.Entry.ParentPath) + len(stored.Entry.DisplayPath) + len(stored.Entry.DisplayParentPath) + len(stored.Entry.MetadataError))
		}
	}
	retained += int64(cap(b.order)) * int64(unsafe.Sizeof(uint64(0)))
	return retained
}

func (b *memoryVirtualResultBacking) Page(offset uint64, limit int) ([]VirtualResultRow, error) {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	if b.closed {
		return nil, &VirtualResultError{Code: VirtualResultClosed, Op: "page"}
	}
	rows := make([]VirtualResultRow, 0, limit)
	for index := offset; index < b.rowCount && len(rows) < limit; index++ {
		rowID := index + 1
		if len(b.order) > 0 {
			rowID = b.order[index]
		}
		stored, ok := b.rowLocked(rowID)
		if !ok {
			return nil, storageError("page", fmt.Errorf("row %d is missing", rowID))
		}
		rows = append(rows, VirtualResultRow{RowID: rowID, Entry: stored.Entry})
	}
	return rows, nil
}

func (b *memoryVirtualResultBacking) rowLocked(rowID uint64) (storedVirtualResultEntry, bool) {
	if rowID == 0 || rowID > b.rowCount {
		return storedVirtualResultEntry{}, false
	}
	index := rowID - 1
	for _, chunk := range b.chunks {
		if index < uint64(len(chunk)) {
			return chunk[index], true
		}
		index -= uint64(len(chunk))
	}
	return storedVirtualResultEntry{}, false
}

func (b *memoryVirtualResultBacking) Row(rowID uint64) (FileEntry, error) {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	stored, ok := b.rowLocked(rowID)
	if !ok {
		return FileEntry{}, &VirtualResultError{Code: VirtualResultNotFound, Op: "row"}
	}
	return stored.Entry, nil
}

func (b *memoryVirtualResultBacking) AllRows(fn func(uint64, FileEntry) error) error {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	for _, chunk := range b.chunks {
		for _, stored := range chunk {
			if err := fn(stored.RowID, stored.Entry); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *memoryVirtualResultBacking) BuildSort(ctx context.Context, sortValue VirtualResultSort, hooks virtualResultStoreHooks) error {
	if hooks.beforeSortBuild != nil {
		if err := hooks.beforeSortBuild(); err != nil {
			return storageError("build sort order", err)
		}
	}
	b.mutex.RLock()
	rows := make([]storedVirtualResultEntry, 0, b.rowCount)
	for _, chunk := range b.chunks {
		rows = append(rows, chunk...)
	}
	b.mutex.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	canceled := false
	comparisons := uint64(0)
	sort.Slice(rows, func(i, j int) bool {
		comparisons++
		if comparisons&1023 == 0 && ctx.Err() != nil {
			canceled = true
			return false
		}
		left, right := rows[i], rows[j]
		if left.Entry.IsParent != right.Entry.IsParent {
			return left.Entry.IsParent
		}
		if field := metadataFieldsForSort(SortColumn(sortValue.Column)); field != 0 {
			leftRank := metadataSortRank(left.Entry, field)
			rightRank := metadataSortRank(right.Entry, field)
			if leftRank != rightRank {
				return leftRank < rightRank
			}
		}
		if left.Entry.IsDir != right.Entry.IsDir {
			return left.Entry.IsDir
		}
		comparison := compareEntries(left.Entry, right.Entry, SortColumn(sortValue.Column))
		if comparison != 0 {
			if SortDirection(sortValue.Direction) == SortDescending {
				return comparison > 0
			}
			return comparison < 0
		}
		if nameComparison := strings.Compare(strings.ToLower(left.Entry.Name), strings.ToLower(right.Entry.Name)); nameComparison != 0 {
			return nameComparison < 0
		}
		if pathComparison := strings.Compare(left.Entry.Path, right.Entry.Path); pathComparison != 0 {
			return pathComparison < 0
		}
		return left.RowID < right.RowID
	})
	if canceled {
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	order := make([]uint64, len(rows))
	for i, row := range rows {
		order[i] = row.RowID
	}
	if hooks.beforeSortPublish != nil {
		if err := hooks.beforeSortPublish(); err != nil {
			return storageError("publish sort order", err)
		}
	}
	b.mutex.Lock()
	b.order = order
	b.retainedBytes = b.projectedRetainedBytesLocked()
	b.mutex.Unlock()
	return nil
}

func (b *memoryVirtualResultBacking) ImportOrder(order []uint64) error {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if len(order) != 0 && uint64(len(order)) != b.rowCount {
		return storageError("import order", errors.New("order count mismatch"))
	}
	b.order = append([]uint64(nil), order...)
	b.retainedBytes = b.projectedRetainedBytesLocked()
	return nil
}

func (b *memoryVirtualResultBacking) Order() ([]uint64, error) {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	return append([]uint64(nil), b.order...), nil
}

func (b *memoryVirtualResultBacking) RetainedBytes() int64 {
	b.mutex.RLock()
	defer b.mutex.RUnlock()
	return b.retainedBytes
}

func (b *memoryVirtualResultBacking) SettlementUsage(hooks virtualResultStoreHooks) (int64, int64, error) {
	if hooks.beforeSettlement != nil {
		if err := hooks.beforeSettlement(); err != nil {
			return 0, 0, storageError("measure memory allocation", err)
		}
	}
	return 0, 0, nil
}

func (b *memoryVirtualResultBacking) Close(hooks virtualResultStoreHooks) error {
	var result error
	if hooks.beforeClose != nil {
		if err := hooks.beforeClose(); err != nil {
			result = storageError("close memory backing", err)
		}
	}
	b.mutex.Lock()
	b.closed = true
	b.chunks = nil
	b.order = nil
	b.rowCount = 0
	b.retainedBytes = 0
	b.mutex.Unlock()
	return result
}

type bboltVirtualResultBacking struct {
	mutex        sync.Mutex
	db           *bolt.DB
	path         string
	quota        int64
	chargedBytes int64
	orderBucket  string
	dbClosed     bool
	removed      bool
	hooks        virtualResultStoreHooks
}

func openBboltVirtualResultBacking(root string, quota int64) (*bboltVirtualResultBacking, error) {
	backing, err := openBboltVirtualResultBackingWithHooks(root, quota, virtualResultStoreHooks{})
	if err == nil {
		return backing, nil
	}
	if backing != nil {
		err = joinVirtualResultErrors(err, backing.Close(virtualResultStoreHooks{}))
	}
	return nil, err
}

// openBboltVirtualResultBackingWithHooks may return a non-nil partial backing
// with an error. The caller then owns deterministic cleanup of the candidate
// path and must retain admission if that cleanup cannot complete.
func openBboltVirtualResultBackingWithHooks(root string, quota int64, hooks virtualResultStoreHooks) (*bboltVirtualResultBacking, error) {
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionDatabaseCreate, "create database"); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(root, "result-*.db")
	if err != nil {
		return nil, storageError("create database", err)
	}
	path := file.Name()
	backing := &bboltVirtualResultBacking{path: path, quota: quota, hooks: hooks}
	if err := file.Close(); err != nil {
		return backing, storageError("create database", err)
	}
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionDatabaseChmod, "secure database"); err != nil {
		return backing, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return backing, storageError("secure database", err)
	}
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionDatabaseOpen, "open database"); err != nil {
		return backing, err
	}
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return backing, storageError("open database", err)
	}
	backing.db = db
	if err := runVirtualResultPromotionHook(hooks, virtualResultPromotionDatabaseInit, "initialize database"); err != nil {
		return backing, err
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		if _, err := tx.CreateBucket(virtualResultEntriesBucket); err != nil {
			return err
		}
		_, err := tx.CreateBucket(virtualResultMetaBucket)
		return err
	}); err != nil {
		return backing, storageError("initialize database", err)
	}
	return backing, nil
}

func (b *bboltVirtualResultBacking) Kind() virtualResultBackingKind { return virtualResultBackingDisk }
func (b *bboltVirtualResultBacking) Path() string                   { return b.path }
func (b *bboltVirtualResultBacking) ProjectedAppendBytes(rows []storedVirtualResultEntry) int64 {
	b.mutex.Lock()
	charge := b.chargedBytes
	b.mutex.Unlock()
	for _, row := range rows {
		value, _ := json.Marshal(row.Entry)
		charge += int64(len(value)+48) * 3
	}
	return charge
}
func (b *bboltVirtualResultBacking) ProjectedSortBytes() int64 {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.chargedBytes
}

func (b *bboltVirtualResultBacking) AppendRows(rows []storedVirtualResultEntry) (int, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	if b.dbClosed || b.db == nil {
		return 0, &VirtualResultError{Code: VirtualResultClosed, Op: "append"}
	}
	if b.orderBucket != "" {
		return 0, storageError("append", errors.New("cannot append after publishing a sort order"))
	}
	accepted := 0
	for start := 0; start < len(rows); {
		end := start
		batchCharge := int64(0)
		for end < len(rows) && end-start < 256 {
			value, err := json.Marshal(rows[end].Entry)
			if err != nil {
				return accepted, storageError("encode entry", err)
			}
			entryCharge := int64(len(value)+48) * 3
			if b.chargedBytes+batchCharge+entryCharge > b.quota {
				break
			}
			batchCharge += entryCharge
			end++
		}
		if end == start {
			return accepted, &VirtualResultError{Code: VirtualResultQuotaExceeded, Op: "append", Err: errors.New("session result quota reached")}
		}
		err := b.db.Update(func(tx *bolt.Tx) error {
			bucket := tx.Bucket(virtualResultEntriesBucket)
			for _, row := range rows[start:end] {
				stored, err := json.Marshal(row)
				if err != nil {
					return err
				}
				if err := bucket.Put(uint64Key(row.RowID), stored); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return accepted, storageError("append", err)
		}
		accepted += end - start
		b.chargedBytes += batchCharge
		start = end
	}
	return accepted, nil
}

func (b *bboltVirtualResultBacking) Page(offset uint64, limit int) ([]VirtualResultRow, error) {
	b.mutex.Lock()
	orderBucket := b.orderBucket
	b.mutex.Unlock()
	rows := make([]VirtualResultRow, 0, limit)
	err := b.db.View(func(tx *bolt.Tx) error {
		entries := tx.Bucket(virtualResultEntriesBucket)
		if orderBucket == "" {
			cursor := entries.Cursor()
			key, value := cursor.Seek(uint64Key(offset + 1))
			for ; key != nil && len(rows) < limit; key, value = cursor.Next() {
				stored, err := decodeStoredVirtualResultEntry(value)
				if err != nil {
					return err
				}
				rows = append(rows, VirtualResultRow{RowID: stored.RowID, Entry: stored.Entry})
			}
			return nil
		}
		order := tx.Bucket([]byte(orderBucket))
		if order == nil {
			return errors.New("published order bucket is missing")
		}
		cursor := order.Cursor()
		key, value := cursor.Seek(uint64Key(offset))
		for ; key != nil && len(rows) < limit; key, value = cursor.Next() {
			if len(key) != 8 || len(value) != 8 {
				return errors.New("published order entry is invalid")
			}
			rowID := binary.BigEndian.Uint64(value)
			stored, err := decodeStoredVirtualResultEntry(entries.Get(uint64Key(rowID)))
			if err != nil {
				return err
			}
			rows = append(rows, VirtualResultRow{RowID: rowID, Entry: stored.Entry})
		}
		return nil
	})
	if err != nil {
		return nil, storageError("page", err)
	}
	return rows, nil
}

func (b *bboltVirtualResultBacking) Row(rowID uint64) (FileEntry, error) {
	var entry FileEntry
	err := b.db.View(func(tx *bolt.Tx) error {
		value := tx.Bucket(virtualResultEntriesBucket).Get(uint64Key(rowID))
		if value == nil {
			return &VirtualResultError{Code: VirtualResultNotFound, Op: "row"}
		}
		stored, err := decodeStoredVirtualResultEntry(value)
		entry = stored.Entry
		return err
	})
	return entry, err
}

func (b *bboltVirtualResultBacking) AllRows(fn func(uint64, FileEntry) error) error {
	const batchSize = 256
	var after uint64
	for {
		batch := make([]storedVirtualResultEntry, 0, batchSize)
		err := b.db.View(func(tx *bolt.Tx) error {
			cursor := tx.Bucket(virtualResultEntriesBucket).Cursor()
			key, value := cursor.Seek(uint64Key(after + 1))
			for ; key != nil && len(batch) < batchSize; key, value = cursor.Next() {
				stored, err := decodeStoredVirtualResultEntry(value)
				if err != nil {
					return err
				}
				batch = append(batch, stored)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, row := range batch {
			if err := fn(row.RowID, row.Entry); err != nil {
				return err
			}
		}
		after = batch[len(batch)-1].RowID
	}
}

func (b *bboltVirtualResultBacking) BuildSort(ctx context.Context, sortValue VirtualResultSort, hooks virtualResultStoreHooks) (resultErr error) {
	token, err := randomVirtualResultToken("order")
	if err != nil {
		return err
	}
	compositeName, orderName := "sort-build-"+token, "order-"+token
	if err := b.db.Update(func(tx *bolt.Tx) error {
		if _, err := tx.CreateBucket([]byte(compositeName)); err != nil {
			return err
		}
		_, err := tx.CreateBucket([]byte(orderName))
		return err
	}); err != nil {
		return storageError("create sort order", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			resultErr = joinVirtualResultErrors(resultErr, storageError("clean unfinished sort order", b.deleteSortBuckets(hooks, compositeName, orderName)))
		}
	}()
	if hooks.beforeSortBuild != nil {
		if err := hooks.beforeSortBuild(); err != nil {
			return storageError("build sort order", err)
		}
	}
	type compositeRow struct {
		key   []byte
		rowID uint64
	}
	batch := make([]compositeRow, 0, 256)
	flushComposite := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := b.db.Update(func(tx *bolt.Tx) error {
			bucket := tx.Bucket([]byte(compositeName))
			for _, row := range batch {
				if err := bucket.Put(row.key, uint64Key(row.rowID)); err != nil {
					return err
				}
			}
			return nil
		})
		batch = batch[:0]
		return err
	}
	if err := b.AllRows(func(rowID uint64, entry FileEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		stored := storedVirtualResultEntry{RowID: rowID, Entry: entry}
		batch = append(batch, compositeRow{key: virtualResultCompositeKey(stored, sortValue), rowID: rowID})
		if len(batch) == cap(batch) {
			return flushComposite()
		}
		return nil
	}); err != nil {
		return storageError("build sort order", err)
	}
	if err := flushComposite(); err != nil {
		return storageError("build sort order", err)
	}
	var rank uint64
	var after []byte
	for {
		if err := ctx.Err(); err != nil {
			return storageError("write sort order", err)
		}
		rowIDs := make([]uint64, 0, 256)
		var last []byte
		err = b.db.View(func(tx *bolt.Tx) error {
			cursor := tx.Bucket([]byte(compositeName)).Cursor()
			key, value := cursor.First()
			if len(after) > 0 {
				key, value = cursor.Seek(after)
				if key != nil && string(key) == string(after) {
					key, value = cursor.Next()
				}
			}
			for ; key != nil && len(rowIDs) < cap(rowIDs); key, value = cursor.Next() {
				rowIDs = append(rowIDs, binary.BigEndian.Uint64(value))
				last = append(last[:0], key...)
			}
			return nil
		})
		if err != nil {
			return storageError("read sort order", err)
		}
		if len(rowIDs) == 0 {
			break
		}
		err = b.db.Update(func(tx *bolt.Tx) error {
			order := tx.Bucket([]byte(orderName))
			for _, rowID := range rowIDs {
				if err := order.Put(uint64Key(rank), uint64Key(rowID)); err != nil {
					return err
				}
				rank++
			}
			return nil
		})
		if err != nil {
			return storageError("write sort order", err)
		}
		after = append(after[:0], last...)
	}
	if err := b.deleteSortBuckets(hooks, compositeName); err != nil {
		return storageError("remove composite sort build", err)
	}
	if hooks.beforeSortPublish != nil {
		if err := hooks.beforeSortPublish(); err != nil {
			return storageError("publish sort order", err)
		}
	}
	b.mutex.Lock()
	old := b.orderBucket
	b.orderBucket = orderName
	b.mutex.Unlock()
	cleanup = false
	if old != "" && old != orderName {
		if err := b.deleteSortBuckets(hooks, old); err != nil {
			return &virtualResultPostPublishCleanupError{err: storageError("retire previous sort order", err)}
		}
	}
	return nil
}

func (b *bboltVirtualResultBacking) ImportOrder(order []uint64) error {
	if len(order) == 0 {
		return nil
	}
	token, err := randomVirtualResultToken("import-order")
	if err != nil {
		return err
	}
	name := "order-" + token
	err = b.db.Update(func(tx *bolt.Tx) error {
		bucket, err := tx.CreateBucket([]byte(name))
		if err != nil {
			return err
		}
		for rank, rowID := range order {
			if err := bucket.Put(uint64Key(uint64(rank)), uint64Key(rowID)); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		b.mutex.Lock()
		b.orderBucket = name
		b.mutex.Unlock()
	}
	return err
}

func (b *bboltVirtualResultBacking) Order() ([]uint64, error) {
	b.mutex.Lock()
	name := b.orderBucket
	b.mutex.Unlock()
	if name == "" {
		return nil, nil
	}
	order := make([]uint64, 0)
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(name))
		if bucket == nil {
			return errors.New("published order bucket is missing")
		}
		var expectedRank uint64
		return bucket.ForEach(func(key, value []byte) error {
			if len(key) != 8 || len(value) != 8 {
				return errors.New("candidate order entry is invalid")
			}
			rank := binary.BigEndian.Uint64(key)
			if rank != expectedRank {
				return fmt.Errorf("candidate order rank %d is not contiguous", rank)
			}
			order = append(order, binary.BigEndian.Uint64(value))
			expectedRank++
			return nil
		})
	})
	return order, err
}

func updateVirtualResultRowsDigest(digest hash.Hash, stored storedVirtualResultEntry) error {
	encoded, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(encoded)))
	if _, err := digest.Write(length[:]); err != nil {
		return err
	}
	_, err = digest.Write(encoded)
	return err
}

func virtualResultRowsDigest(rows []storedVirtualResultEntry) ([]byte, error) {
	digest := sha256.New()
	for _, row := range rows {
		if err := updateVirtualResultRowsDigest(digest, row); err != nil {
			return nil, err
		}
	}
	return digest.Sum(nil), nil
}

func (b *bboltVirtualResultBacking) Validate(expectedCount uint64, expectedOrder []uint64, expectedDigest []byte) error {
	if b == nil || b.db == nil {
		return storageError("validate promotion candidate", errors.New("candidate database is unavailable"))
	}
	var count uint64
	digest := sha256.New()
	err := b.db.View(func(tx *bolt.Tx) error {
		entries := tx.Bucket(virtualResultEntriesBucket)
		meta := tx.Bucket(virtualResultMetaBucket)
		if entries == nil || meta == nil {
			return errors.New("candidate schema is incomplete")
		}
		return entries.ForEach(func(key, value []byte) error {
			if len(key) != 8 {
				return errors.New("candidate row key is invalid")
			}
			count++
			rowID := binary.BigEndian.Uint64(key)
			if rowID != count {
				return fmt.Errorf("candidate row ID %d is not contiguous", rowID)
			}
			stored, err := decodeStoredVirtualResultEntry(value)
			if err != nil {
				return err
			}
			if stored.RowID != rowID {
				return fmt.Errorf("candidate stored row ID %d does not match key %d", stored.RowID, rowID)
			}
			return updateVirtualResultRowsDigest(digest, stored)
		})
	})
	if err != nil {
		return storageError("validate promotion candidate", err)
	}
	if count != expectedCount {
		return storageError("validate promotion candidate", fmt.Errorf("candidate row count %d does not match %d", count, expectedCount))
	}
	if expectedDigest != nil && !bytes.Equal(digest.Sum(nil), expectedDigest) {
		return storageError("validate promotion candidate", errors.New("candidate row contents differ from source"))
	}
	order, err := b.Order()
	if err != nil {
		return storageError("validate promotion candidate", err)
	}
	if len(order) != len(expectedOrder) {
		return storageError("validate promotion candidate", errors.New("candidate order count mismatch"))
	}
	seen := make([]bool, expectedCount+1)
	for index, rowID := range order {
		if rowID == 0 || rowID > expectedCount || seen[rowID] {
			return storageError("validate promotion candidate", fmt.Errorf("candidate order row ID %d is invalid", rowID))
		}
		seen[rowID] = true
		if rowID != expectedOrder[index] {
			return storageError("validate promotion candidate", errors.New("candidate order differs from published order"))
		}
	}
	return nil
}

func (b *bboltVirtualResultBacking) RetainedBytes() int64 { return 0 }

func (b *bboltVirtualResultBacking) SettlementUsage(hooks virtualResultStoreHooks) (int64, int64, error) {
	if hooks.beforeSettlement != nil {
		if err := hooks.beforeSettlement(); err != nil {
			return 0, 0, storageError("measure database allocation", err)
		}
	}
	info, err := os.Stat(b.path)
	if err != nil {
		return 0, 0, storageError("measure database allocation", err)
	}
	b.mutex.Lock()
	chargedBytes := b.chargedBytes
	b.mutex.Unlock()
	canonical := chargedBytes / 3
	headroom := canonical*2 - int64(b.db.Stats().FreeAlloc)
	if headroom < 0 {
		headroom = 0
	}
	return info.Size(), headroom, nil
}

func (b *bboltVirtualResultBacking) Close(hooks virtualResultStoreHooks) error {
	b.mutex.Lock()
	storedHooks := b.hooks
	db := b.db
	dbClosed := b.dbClosed
	removed := b.removed
	b.mutex.Unlock()
	if removed {
		return nil
	}
	var result error
	if !dbClosed && hooks.beforeClose != nil {
		if err := hooks.beforeClose(); err != nil {
			result = storageError("close database", err)
		}
	}
	if !dbClosed && db != nil {
		if err := db.Close(); err != nil {
			result = joinVirtualResultErrors(result, storageError("close database", err))
			return result
		} else {
			b.mutex.Lock()
			b.dbClosed = true
			b.mutex.Unlock()
		}
	} else if !dbClosed {
		b.mutex.Lock()
		b.dbClosed = true
		b.mutex.Unlock()
	}
	if hooks.beforeRemove != nil {
		if err := hooks.beforeRemove(); err != nil {
			result = joinVirtualResultErrors(result, storageError("remove database", err))
		}
	}
	removeHooks := storedHooks
	if hooks.beforePromotion != nil {
		removeHooks = hooks
	}
	if err := runVirtualResultPromotionHook(removeHooks, virtualResultPromotionRemove, "remove database"); err != nil {
		return joinVirtualResultErrors(result, err)
	}
	if err := os.Remove(b.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		result = joinVirtualResultErrors(result, storageError("remove database", err))
	} else {
		b.mutex.Lock()
		b.removed = true
		b.mutex.Unlock()
	}
	return result
}

func (b *bboltVirtualResultBacking) Removed() bool {
	if b == nil {
		return true
	}
	b.mutex.Lock()
	defer b.mutex.Unlock()
	return b.removed
}

func (b *bboltVirtualResultBacking) deleteBuckets(names ...string) error {
	for _, name := range names {
		if name == "" {
			continue
		}
		if err := b.db.Update(func(tx *bolt.Tx) error {
			if tx.Bucket([]byte(name)) == nil {
				return nil
			}
			return tx.DeleteBucket([]byte(name))
		}); err != nil {
			return err
		}
	}
	return nil
}

func (b *bboltVirtualResultBacking) deleteSortBuckets(hooks virtualResultStoreHooks, names ...string) error {
	var injected error
	if hooks.beforeSortCleanup != nil {
		injected = hooks.beforeSortCleanup()
	}
	return errors.Join(injected, b.deleteBuckets(names...))
}

type virtualResultPostPublishCleanupError struct{ err error }

func (e *virtualResultPostPublishCleanupError) Error() string { return e.err.Error() }
func (e *virtualResultPostPublishCleanupError) Unwrap() error { return e.err }

type virtualResultPostPublishSettlementError struct{ err error }

func (e *virtualResultPostPublishSettlementError) Error() string { return e.err.Error() }
func (e *virtualResultPostPublishSettlementError) Unwrap() error { return e.err }
