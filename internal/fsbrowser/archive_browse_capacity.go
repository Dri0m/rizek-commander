package fsbrowser

import (
	"context"
	"errors"
	"math"
	"os"
)

const archiveBrowseDefaultMinimumFreeBytes = int64(1 * 1024 * 1024 * 1024)

type archiveBrowseInsufficientSpaceError struct {
	available int64
	required  int64
}

// archiveBrowseStorageReservation protects capacity that has been admitted but
// has not yet become visible to the filesystem's free-space accounting. As a
// candidate grows, settleBytes releases the matching unrealized reservation so
// later admissions do not count the same bytes twice.
type archiveBrowseStorageReservation struct {
	browser   *Browser
	remaining int64
	consumed  int64
}

func (e *archiveBrowseInsufficientSpaceError) Error() string {
	return "not enough temporary disk space to open this archive"
}

func saturatingAddInt64(values ...int64) int64 {
	result := int64(0)
	for _, value := range values {
		if value <= 0 {
			continue
		}
		if result > math.MaxInt64-value {
			return math.MaxInt64
		}
		result += value
	}
	return result
}

func archiveBrowseCapacityFits(available int64, reserved int64, additional int64, minimumFree int64) bool {
	if available < 0 || reserved < 0 || additional < 0 || minimumFree < 0 {
		return false
	}
	if available < reserved {
		return false
	}
	available -= reserved
	if available < additional {
		return false
	}
	return available-additional > minimumFree
}

func (s *archiveBrowseTempStore) capacityPath() string {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.root != "" {
		return s.root
	}
	if s.baseRoot != "" {
		return s.baseRoot
	}
	return os.TempDir()
}

func (b *Browser) archiveBrowseAvailableSpace() (int64, bool) {
	return b.archiveBrowseAvailableSpaceAt(b.archiveBrowseTempStore.capacityPath())
}

func (b *Browser) archiveBrowseAvailableSpaceAt(path string) (int64, bool) {
	if b.archiveBrowseSpaceProbe == nil {
		return 0, false
	}
	available, err := b.archiveBrowseSpaceProbe(path)
	if err != nil || available < 0 {
		return 0, false
	}
	return available, true
}

func (b *Browser) archiveBrowseCapacitySnapshot(additional int64) (available int64, known bool, fits bool) {
	b.archiveBrowseStorageMutex.Lock()
	defer b.archiveBrowseStorageMutex.Unlock()
	available, known = b.archiveBrowseAvailableSpace()
	if !known {
		return 0, false, true
	}
	reserved := b.archiveBrowseStorageReserved
	return available, true, archiveBrowseCapacityFits(available, reserved, additional, b.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes)
}

func (b *Browser) reserveArchiveBrowseStorage(additional int64) (available int64, known bool, err error) {
	return b.reserveArchiveBrowseStorageAt(additional, b.archiveBrowseTempStore.capacityPath())
}

func (b *Browser) reserveArchiveBrowseStorageAt(additional int64, path string) (available int64, known bool, err error) {
	if additional <= 0 {
		return 0, false, nil
	}
	b.archiveBrowseStorageMutex.Lock()
	defer b.archiveBrowseStorageMutex.Unlock()
	available, known = b.archiveBrowseAvailableSpaceAt(path)
	if !known {
		return 0, false, nil
	}
	minimumFree := b.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes
	if !archiveBrowseCapacityFits(available, b.archiveBrowseStorageReserved, additional, minimumFree) {
		required := saturatingAddInt64(additional, minimumFree)
		return available, true, &archiveBrowseInsufficientSpaceError{available: available, required: required}
	}
	b.archiveBrowseStorageReserved = saturatingAddInt64(b.archiveBrowseStorageReserved, additional)
	return available, true, nil
}

func (b *Browser) releaseArchiveBrowseStorage(bytes int64) {
	if bytes <= 0 {
		return
	}
	b.archiveBrowseStorageMutex.Lock()
	b.archiveBrowseStorageReserved -= bytes
	if b.archiveBrowseStorageReserved < 0 {
		b.archiveBrowseStorageReserved = 0
	}
	b.archiveBrowseStorageMutex.Unlock()
}

func (b *Browser) beginArchiveBrowseStorageReservation(bytes int64) (*archiveBrowseStorageReservation, error) {
	return b.beginArchiveBrowseStorageReservationAt(bytes, b.archiveBrowseTempStore.capacityPath())
}

func (b *Browser) beginArchiveBrowseStorageReservationAt(bytes int64, path string) (*archiveBrowseStorageReservation, error) {
	_, known, err := b.reserveArchiveBrowseStorageAt(bytes, path)
	if err != nil {
		return nil, err
	}
	reservation := &archiveBrowseStorageReservation{browser: b}
	if known {
		reservation.remaining = bytes
	}
	return reservation, nil
}

func (r *archiveBrowseStorageReservation) settleBytes(actualBytes int64) {
	if r == nil || r.browser == nil || actualBytes <= r.consumed || r.remaining <= 0 {
		return
	}
	delta := actualBytes - r.consumed
	if delta > r.remaining {
		delta = r.remaining
	}
	r.consumed += delta
	r.remaining -= delta
	r.browser.releaseArchiveBrowseStorage(delta)
}

func (r *archiveBrowseStorageReservation) settlePath(store *archiveBrowseTempStore, path string) {
	if r == nil || store == nil || path == "" {
		return
	}
	if info, err := store.statCandidate(path); err == nil {
		r.settleBytes(info.Size())
	}
}

func (r *archiveBrowseStorageReservation) release() {
	if r == nil || r.browser == nil || r.remaining <= 0 {
		return
	}
	remaining := r.remaining
	r.remaining = 0
	r.browser.releaseArchiveBrowseStorage(remaining)
}

// archiveBrowseIndexDiskReservation is the free temporary space set aside
// before an archive's file list is written to disk. The quota is only the
// most a list may grow to: nearly all lists are far smaller, so demanding the
// whole quota up front would refuse archives that fit easily. A list that
// outgrows the reservation is still guarded as it grows: with a window each
// batch waits for free space above the minimum reserve, and in every case
// archiveIndexSpaceGuard stops the build before a batch that would be written
// with less than the reserve free.
const archiveBrowseIndexDiskReservation = int64(512 * 1024 * 1024)

func (b *Browser) archiveIndexDiskReservation() int64 {
	return min(b.archiveIndexQuota(), archiveBrowseIndexDiskReservation)
}

// archiveIndexSpaceGuard fails when the temporary volume is down to the
// minimum free reserve. It cannot pause; it is the floor under index writes
// that nothing else waits for.
func (b *Browser) archiveIndexSpaceGuard() error {
	available, known := b.archiveBrowseAvailableSpace()
	minimumFree := b.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes
	if !known || archiveBrowseCapacityFits(available, 0, 0, minimumFree) {
		return nil
	}
	return &archiveBrowseInsufficientSpaceError{available: available, required: minimumFree}
}

func (b *Browser) CheckArchiveBrowseIndexPreflight(request ArchiveBrowseIndexRequest) ArchiveBrowseIndexPreflightResult {
	result := ArchiveBrowseIndexPreflightResult{
		SourcePath:            request.SourcePath,
		WarningThresholdBytes: b.currentArchiveTemporaryPreferences().NestedArchiveWarningBytes,
		MinimumFreeBytes:      b.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes,
	}
	source, err := b.archiveBrowseSourceForPath(context.Background(), request.SourcePath, false, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.SourcePath = source.Path
	result.MaterializationNeeded = source.SessionID != ""
	if !result.MaterializationNeeded {
		return result
	}
	result.TemporaryBytesKnown = source.SizeKnown
	result.TemporaryBytes = source.Size
	result.LargePayloadWarning = source.SizeKnown && source.Size >= b.currentArchiveTemporaryPreferences().NestedArchiveWarningBytes
	if !source.SizeKnown {
		available, known := b.archiveBrowseAvailableSpace()
		result.AvailableBytes = available
		result.AvailableBytesKnown = known
		return result
	}
	additional := saturatingAddInt64(source.Size, b.archiveIndexDiskReservation())
	result.RequiredBytes = saturatingAddInt64(additional, b.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes)
	available, known, fits := b.archiveBrowseCapacitySnapshot(additional)
	result.AvailableBytes = available
	result.AvailableBytesKnown = known
	if known && !fits {
		result.ErrorCode = ArchiveBrowseIndexInsufficientSpace
		result.Error = "Not enough temporary disk space to open this archive."
	}
	return result
}

func archiveBrowseIndexFailureCode(err error) ArchiveBrowseIndexFailureCode {
	var insufficient *archiveBrowseInsufficientSpaceError
	if errors.As(err, &insufficient) {
		return ArchiveBrowseIndexInsufficientSpace
	}
	if IsVirtualResultError(err, VirtualResultDiskExhausted) {
		return ArchiveBrowseIndexDiskExhausted
	}
	return ""
}

func (op *archiveBrowseIndexOperation) reserveStorage(bytes int64) error {
	available, known, err := op.browser.reserveArchiveBrowseStorage(bytes)
	op.mutex.Lock()
	op.availableBytes = available
	op.availableBytesKnown = known
	op.requiredBytes = saturatingAddInt64(bytes, op.browser.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes)
	if err == nil && known {
		op.storageReservation = saturatingAddInt64(op.storageReservation, bytes)
	}
	op.mutex.Unlock()
	return err
}

func (op *archiveBrowseIndexOperation) markIndexStorageReservation(bytes int64) {
	op.mutex.Lock()
	if op.storageReservation >= bytes {
		op.indexReservedBytes = saturatingAddInt64(op.indexReservedBytes, bytes)
	}
	op.mutex.Unlock()
}

func (op *archiveBrowseIndexOperation) ensureIndexStorageReservation(ctx context.Context) error {
	for {
		op.mutex.Lock()
		reserved := op.indexReservedBytes
		op.mutex.Unlock()
		if reserved > 0 {
			return nil
		}
		quota := op.browser.archiveIndexDiskReservation() // disk space, not the pool charge
		available, known, err := op.browser.reserveArchiveBrowseStorage(quota)
		if err == nil {
			op.mutex.Lock()
			op.availableBytes = available
			op.availableBytesKnown = known
			if known {
				op.storageReservation = saturatingAddInt64(op.storageReservation, quota)
				op.indexReservedBytes = quota
			}
			op.mutex.Unlock()
			return nil
		}
		var insufficient *archiveBrowseInsufficientSpaceError
		if !errors.As(err, &insufficient) {
			return err
		}
		if err := op.pauseForLowSpace(ctx, available); err != nil {
			return err
		}
	}
}

func (op *archiveBrowseIndexOperation) settleIndexStorageReservation(actualBytes int64) {
	if actualBytes <= 0 {
		return
	}
	op.mutex.Lock()
	delta := actualBytes - op.indexConsumedBytes
	if delta <= 0 {
		op.mutex.Unlock()
		return
	}
	if delta > op.indexReservedBytes {
		delta = op.indexReservedBytes
	}
	op.indexConsumedBytes += delta
	op.indexReservedBytes -= delta
	if delta > op.storageReservation {
		delta = op.storageReservation
	}
	op.storageReservation -= delta
	op.mutex.Unlock()
	op.browser.releaseArchiveBrowseStorage(delta)
}

func (op *archiveBrowseIndexOperation) consumeStorageReservation(bytes int64) {
	if bytes <= 0 {
		return
	}
	op.mutex.Lock()
	consumed := bytes
	if consumed > op.storageReservation {
		consumed = op.storageReservation
	}
	op.storageReservation -= consumed
	op.mutex.Unlock()
	op.browser.releaseArchiveBrowseStorage(consumed)
}

func (op *archiveBrowseIndexOperation) releaseStorageReservation() {
	op.mutex.Lock()
	remaining := op.storageReservation
	op.storageReservation = 0
	op.indexReservedBytes = 0
	op.mutex.Unlock()
	op.browser.releaseArchiveBrowseStorage(remaining)
}

func (op *archiveBrowseIndexOperation) pauseForLowSpace(ctx context.Context, available int64) error {
	op.mutex.Lock()
	if op.canceled {
		op.mutex.Unlock()
		return errArchiveOperationCanceled
	}
	op.lowSpacePause = true
	op.pauseReason = ArchiveBrowsePauseLowSpace
	op.availableBytesKnown = true
	op.availableBytes = available
	op.status = FileOperationStatusPaused
	op.message = "Paused because temporary storage is low"
	for op.lowSpacePause && !op.canceled && ctx.Err() == nil {
		op.pauseCond.Wait()
	}
	canceled := op.canceled
	op.mutex.Unlock()
	if canceled {
		return errArchiveOperationCanceled
	}
	return ctx.Err()
}

func (op *archiveBrowseIndexOperation) waitForWriteCapacity(ctx context.Context, bytes int64) error {
	for {
		if err := op.waitIfPausedOrCanceled(ctx); err != nil {
			return err
		}
		available, known := op.browser.archiveBrowseAvailableSpace()
		if !known || archiveBrowseCapacityFits(available, 0, bytes, op.browser.currentArchiveTemporaryPreferences().MinimumFreeReserveBytes) {
			return nil
		}
		if err := op.pauseForLowSpace(ctx, available); err != nil {
			return err
		}
	}
}
