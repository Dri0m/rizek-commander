package fsbrowser

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

const (
	// adaptiveResultMemoryThreshold is a per-store retained-memory ceiling. A
	// store promotes before an append or retained index makes its reservation
	// reach this value.
	adaptiveResultMemoryThreshold = int64(32 * 1024 * 1024)
	// adaptiveResultProcessMemoryBudget is shared by every memory-backed result
	// family, including unpublished ordinary-directory builders.
	adaptiveResultProcessMemoryBudget = int64(128 * 1024 * 1024)
	// ordinaryDirectoryVirtualEntryThreshold excludes the synthetic parent row.
	ordinaryDirectoryVirtualEntryThreshold = 10_000
)

type adaptiveResultMemoryStats struct {
	ReservedBytes    int64
	ReservationCount int
}

// adaptiveResultMemoryCoordinator provides deterministic retained-memory
// admission. Callers reserve owned bytes before publishing them and release the
// reservation only after the owning references have been dropped.
type adaptiveResultMemoryCoordinator struct {
	mutex         sync.Mutex
	storeLimit    int64
	processLimit  int64
	reservedBytes int64
	reservations  map[string]int64
}

// defaultAdaptiveResultMemoryCoordinator is intentionally shared across the
// generic and archive result families. Tests that require isolated admission
// replace the manager/index coordinator with a private instance.
var defaultAdaptiveResultMemoryCoordinator = newAdaptiveResultMemoryCoordinator()

func newAdaptiveResultMemoryCoordinator() *adaptiveResultMemoryCoordinator {
	return newAdaptiveResultMemoryCoordinatorWithLimits(adaptiveResultMemoryThreshold, adaptiveResultProcessMemoryBudget)
}

func newAdaptiveResultMemoryCoordinatorWithLimits(storeLimit, processLimit int64) *adaptiveResultMemoryCoordinator {
	if storeLimit <= 0 {
		storeLimit = adaptiveResultMemoryThreshold
	}
	if processLimit <= 0 {
		processLimit = adaptiveResultProcessMemoryBudget
	}
	return &adaptiveResultMemoryCoordinator{
		storeLimit: storeLimit, processLimit: processLimit,
		reservations: make(map[string]int64),
	}
}

// TryReplace atomically replaces one owner's complete reservation. Admission
// is deliberately strict: reaching either limit is a promotion trigger.
func (c *adaptiveResultMemoryCoordinator) TryReplace(owner string, projected int64) bool {
	if c == nil || strings.TrimSpace(owner) == "" || projected < 0 {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	current := c.reservations[owner]
	projectedTotal := c.reservedBytes - current + projected
	if projected >= c.storeLimit || projectedTotal >= c.processLimit {
		return false
	}
	c.reservations[owner] = projected
	c.reservedBytes = projectedTotal
	return true
}

func (c *adaptiveResultMemoryCoordinator) Release(owner string) int64 {
	if c == nil {
		return 0
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	released := c.reservations[owner]
	delete(c.reservations, owner)
	c.reservedBytes -= released
	return released
}

func (c *adaptiveResultMemoryCoordinator) Reservation(owner string) int64 {
	if c == nil {
		return 0
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.reservations[owner]
}

// Reconcile records already-published retained storage. Admission is performed
// before publication with TryReplace; rollback and post-build accounting must
// not fail merely because an injected limit changed in the meantime.
func (c *adaptiveResultMemoryCoordinator) Reconcile(owner string, retained int64) {
	if c == nil || strings.TrimSpace(owner) == "" || retained < 0 {
		return
	}
	c.mutex.Lock()
	current := c.reservations[owner]
	c.reservations[owner] = retained
	c.reservedBytes += retained - current
	c.mutex.Unlock()
}

func (c *adaptiveResultMemoryCoordinator) Stats() adaptiveResultMemoryStats {
	if c == nil {
		return adaptiveResultMemoryStats{}
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return adaptiveResultMemoryStats{ReservedBytes: c.reservedBytes, ReservationCount: len(c.reservations)}
}

func (c *adaptiveResultMemoryCoordinator) StoreLimit() int64 {
	if c == nil {
		return 0
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.storeLimit
}

func (c *adaptiveResultMemoryCoordinator) validateEmpty() error {
	stats := c.Stats()
	if stats.ReservedBytes != 0 || stats.ReservationCount != 0 {
		return fmt.Errorf("adaptive result memory leaked: %d bytes across %d reservations", stats.ReservedBytes, stats.ReservationCount)
	}
	return nil
}

// cloneFileEntryForResultStore makes every string independently owned. This
// prevents a small substring from retaining a producer's oversized buffer and
// keeps deterministic retained-byte estimates aligned with owned storage.
func cloneFileEntryForResultStore(entry FileEntry) (FileEntry, int64) {
	entry.Name = strings.Clone(entry.Name)
	entry.Extension = strings.Clone(entry.Extension)
	entry.IconKey = strings.Clone(entry.IconKey)
	entry.Kind = strings.Clone(entry.Kind)
	entry.LocationKind = strings.Clone(entry.LocationKind)
	entry.SymlinkTarget = strings.Clone(entry.SymlinkTarget)
	entry.Path = strings.Clone(entry.Path)
	entry.ParentPath = strings.Clone(entry.ParentPath)
	entry.DisplayPath = strings.Clone(entry.DisplayPath)
	entry.DisplayParentPath = strings.Clone(entry.DisplayParentPath)
	entry.MetadataError = strings.Clone(entry.MetadataError)
	return entry, retainedFileEntryBytes(entry)
}

func retainedFileEntryBytes(entry FileEntry) int64 {
	return int64(unsafe.Sizeof(entry)) + int64(
		len(entry.Name)+len(entry.Extension)+len(entry.IconKey)+len(entry.Kind)+
			len(entry.LocationKind)+len(entry.SymlinkTarget)+len(entry.Path)+
			len(entry.ParentPath)+len(entry.DisplayPath)+len(entry.DisplayParentPath)+
			len(entry.MetadataError),
	)
}
