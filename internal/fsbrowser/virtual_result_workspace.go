package fsbrowser

import (
	"errors"
	"sync"

	bolt "go.etcd.io/bbolt"
)

type virtualResultSelectionWorkspace interface {
	AddDirectory(string) error
	HasDirectory(string) (bool, error)
	MarkSeen(string) (alreadySeen bool, err error)
	Close() error
}

type memoryVirtualResultSelectionWorkspace struct {
	directories map[string]struct{}
	seen        map[string]struct{}
	beforeUse   func()
	useOnce     sync.Once
}

func newMemoryVirtualResultSelectionWorkspace(beforeUse ...func()) *memoryVirtualResultSelectionWorkspace {
	workspace := &memoryVirtualResultSelectionWorkspace{directories: make(map[string]struct{}), seen: make(map[string]struct{})}
	if len(beforeUse) > 0 {
		workspace.beforeUse = beforeUse[0]
	}
	return workspace
}

func (w *memoryVirtualResultSelectionWorkspace) beginUse() {
	if w != nil && w.beforeUse != nil {
		w.useOnce.Do(w.beforeUse)
	}
}

func (w *memoryVirtualResultSelectionWorkspace) AddDirectory(key string) error {
	w.beginUse()
	w.directories[key] = struct{}{}
	return nil
}

func (w *memoryVirtualResultSelectionWorkspace) HasDirectory(key string) (bool, error) {
	w.beginUse()
	_, ok := w.directories[key]
	return ok, nil
}

func (w *memoryVirtualResultSelectionWorkspace) MarkSeen(key string) (bool, error) {
	w.beginUse()
	if _, ok := w.seen[key]; ok {
		return true, nil
	}
	w.seen[key] = struct{}{}
	return false, nil
}

func (w *memoryVirtualResultSelectionWorkspace) Close() error {
	w.directories = nil
	w.seen = nil
	return nil
}

type bboltVirtualResultSelectionWorkspace struct {
	db              *bolt.DB
	directoryBucket string
	seenBucket      string
	closed          bool
}

func newBboltVirtualResultSelectionWorkspace(backing *bboltVirtualResultBacking) (*bboltVirtualResultSelectionWorkspace, error) {
	token, err := randomVirtualResultToken("freeze-summary")
	if err != nil {
		return nil, err
	}
	w := &bboltVirtualResultSelectionWorkspace{
		db: backing.db, directoryBucket: "freeze-directories-" + token, seenBucket: "freeze-seen-" + token,
	}
	if err := w.db.Update(func(tx *bolt.Tx) error {
		if _, err := tx.CreateBucket([]byte(w.directoryBucket)); err != nil {
			return err
		}
		_, err := tx.CreateBucket([]byte(w.seenBucket))
		return err
	}); err != nil {
		return nil, storageError("create frozen selection workspace", err)
	}
	return w, nil
}

func (w *bboltVirtualResultSelectionWorkspace) AddDirectory(key string) error {
	return w.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(w.directoryBucket)).Put([]byte(key), []byte{1})
	})
}

func (w *bboltVirtualResultSelectionWorkspace) HasDirectory(key string) (bool, error) {
	var found bool
	err := w.db.View(func(tx *bolt.Tx) error {
		found = tx.Bucket([]byte(w.directoryBucket)).Get([]byte(key)) != nil
		return nil
	})
	return found, err
}

func (w *bboltVirtualResultSelectionWorkspace) MarkSeen(key string) (bool, error) {
	var found bool
	err := w.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(w.seenBucket))
		if bucket.Get([]byte(key)) != nil {
			found = true
			return nil
		}
		return bucket.Put([]byte(key), []byte{1})
	})
	return found, err
}

func (w *bboltVirtualResultSelectionWorkspace) Close() error {
	if w == nil || w.closed {
		return nil
	}
	w.closed = true
	return w.db.Update(func(tx *bolt.Tx) error {
		var result error
		for _, name := range []string{w.directoryBucket, w.seenBucket} {
			if tx.Bucket([]byte(name)) != nil {
				result = errors.Join(result, tx.DeleteBucket([]byte(name)))
			}
		}
		return result
	})
}

func (s *virtualResultSession) newSelectionWorkspace(projectedBytes int64) (virtualResultSelectionWorkspace, func(), error, error) {
	s.sortMutex.Lock()
	defer s.sortMutex.Unlock()
	s.dataMutex.RLock()
	backing := s.backing
	if backing.Kind() == virtualResultBackingMemory {
		current := backing.RetainedBytes()
		s.mutex.Lock()
		workspaceReserved := s.workspaceReservedBytes
		s.mutex.Unlock()
		token, err := randomVirtualResultToken("freeze-workspace")
		if err != nil {
			s.dataMutex.RUnlock()
			return nil, func() {}, nil, err
		}
		workspaceKey := s.memoryReservationKey + ":workspace:" + token
		admitted := current+workspaceReserved+projectedBytes < s.manager.memory.StoreLimit() && s.manager.memory.TryReplace(workspaceKey, projectedBytes)
		if admitted {
			s.mutex.Lock()
			s.workspaceReservedBytes += projectedBytes
			s.mutex.Unlock()
			s.dataMutex.RUnlock()
			var releaseOnce sync.Once
			return newMemoryVirtualResultSelectionWorkspace(func() {
					if s.hooks.afterWorkspaceAdmission != nil {
						s.hooks.afterWorkspaceAdmission(workspaceKey)
					}
				}), func() {
					releaseOnce.Do(func() {
						s.manager.memory.Release(workspaceKey)
						s.mutex.Lock()
						s.workspaceReservedBytes -= projectedBytes
						if s.workspaceReservedBytes < 0 {
							s.workspaceReservedBytes = 0
						}
						s.mutex.Unlock()
					})
				}, nil, nil
		}
		s.dataMutex.RUnlock()
		var cleanupErr error
		if err := s.promoteLocked(); err != nil {
			var postPublish *virtualResultPostPublishSettlementError
			if !errors.As(err, &postPublish) {
				return nil, func() {}, nil, err
			}
			cleanupErr = err
		}
		s.dataMutex.RLock()
		backing = s.backing
		if disk, ok := backing.(*bboltVirtualResultBacking); ok {
			s.dataMutex.RUnlock()
			workspace, err := newBboltVirtualResultSelectionWorkspace(disk)
			return workspace, func() {}, cleanupErr, err
		}
	}
	disk, ok := backing.(*bboltVirtualResultBacking)
	s.dataMutex.RUnlock()
	if !ok {
		return nil, func() {}, nil, storageError("create frozen selection workspace", errors.New("unsupported backing"))
	}
	workspace, err := newBboltVirtualResultSelectionWorkspace(disk)
	return workspace, func() {}, nil, err
}
