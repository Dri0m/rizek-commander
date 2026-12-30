package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const archiveOpenMaxFilenameBytes = 240

const (
	archiveOpenRootPattern = "rizek-opened-archives-*"
	archiveOpenRootPrefix  = "rizek-opened-archives-"
	archiveOpenMarkerName  = ".rizek-archive-open-root"
	archiveOpenMarkerValue = "rizek archive open v1\n"
	archiveOpenLockName    = ".rizek-archive-open.lock"
	archiveOpenStaleAge    = 72 * time.Hour
)

type archiveOpenManager struct {
	mutex     sync.Mutex
	baseRoot  string
	root      string
	context   context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	closing   bool
	closeErr  error
	retained  int
	lock      *os.File
	retention time.Duration
}

type archiveOpenArtifact struct {
	directory   string
	partialPath string
	path        string
	file        *os.File
	identity    os.FileInfo
}

func newArchiveOpenManager(baseRoot string) *archiveOpenManager {
	return newArchiveOpenManagerWithRetention(baseRoot, int(archiveOpenStaleAge/time.Hour))
}

func newArchiveOpenManagerWithRetention(baseRoot string, retentionHours int) *archiveOpenManager {
	if retentionHours < 1 {
		retentionHours = int(archiveOpenStaleAge / time.Hour)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &archiveOpenManager{baseRoot: baseRoot, context: ctx, cancel: cancel, retention: time.Duration(retentionHours) * time.Hour}
}

func (m *archiveOpenManager) setRetentionHours(hours int) {
	if m == nil || hours < 1 {
		return
	}
	m.mutex.Lock()
	m.retention = time.Duration(hours) * time.Hour
	m.mutex.Unlock()
}

func (m *archiveOpenManager) begin() (context.Context, func(), error) {
	if m == nil {
		return nil, nil, errors.New("archive file opening is unavailable")
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.closing {
		return nil, nil, errors.New("browser is closing")
	}
	m.wg.Add(1)
	var once sync.Once
	return m.context, func() { once.Do(m.wg.Done) }, nil
}

func (m *archiveOpenManager) create(name string) (*archiveOpenArtifact, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.closing {
		return nil, errors.New("browser is closing")
	}
	if err := m.ensureRootLocked(); err != nil {
		return nil, err
	}
	directory, err := os.MkdirTemp(m.root, "open-*")
	if err != nil {
		return nil, archiveBrowseStorageError("create open directory", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(directory)
		}
	}()
	if !archiveBrowseTempRootIsDirectChild(m.root, directory) {
		return nil, errors.New("archive open temporary storage returned an unsafe directory")
	}
	if err := os.Chmod(directory, 0o700); err != nil {
		return nil, archiveBrowseStorageError("secure open directory", err)
	}
	file, err := os.CreateTemp(directory, ".partial-*")
	if err != nil {
		return nil, archiveBrowseStorageError("create open file", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, archiveBrowseStorageError("secure open file", err)
	}
	artifact := &archiveOpenArtifact{
		directory:   directory,
		partialPath: file.Name(),
		path:        filepath.Join(directory, safeArchiveOpenFilename(name)),
		file:        file,
	}
	cleanup = false
	return artifact, nil
}

func (m *archiveOpenManager) ensureRootLocked() error {
	if m.root != "" {
		return nil
	}
	baseRoot := m.baseRoot
	if baseRoot == "" {
		baseRoot = os.TempDir()
	}
	if err := cleanupStaleArchiveOpenRootsWithRetention(baseRoot, time.Now(), m.retention); err != nil {
		return err
	}
	root, err := os.MkdirTemp(baseRoot, archiveOpenRootPattern)
	if err != nil {
		return archiveBrowseStorageError("create open root", err)
	}
	if !archiveBrowseTempRootIsDirectChild(baseRoot, root) {
		_ = os.RemoveAll(root)
		return errors.New("archive open temporary storage returned an unsafe root")
	}
	if err := os.Chmod(root, 0o700); err != nil {
		_ = os.RemoveAll(root)
		return archiveBrowseStorageError("secure open root", err)
	}
	marker, err := os.OpenFile(filepath.Join(root, archiveOpenMarkerName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		_ = os.RemoveAll(root)
		return archiveBrowseStorageError("mark open root", err)
	}
	_, writeErr := marker.WriteString(archiveOpenMarkerValue)
	closeErr := marker.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.RemoveAll(root)
		return errors.Join(archiveBrowseOptionalStorageError("write open marker", writeErr), archiveBrowseOptionalStorageError("close open marker", closeErr))
	}
	lock, err := acquireArchiveOpenRootLock(filepath.Join(root, archiveOpenLockName))
	if err != nil {
		_ = os.RemoveAll(root)
		return archiveBrowseStorageError("lock open root", err)
	}
	m.root = root
	m.lock = lock
	return nil
}

func (m *archiveOpenManager) capacityPath() string {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.root != "" {
		return m.root
	}
	if m.baseRoot != "" {
		return m.baseRoot
	}
	return os.TempDir()
}

func (m *archiveOpenManager) Close() error {
	if m == nil {
		return nil
	}
	m.mutex.Lock()
	if !m.closing {
		m.closing = true
		m.cancel()
	}
	m.mutex.Unlock()
	m.wg.Wait()

	m.mutex.Lock()
	defer m.mutex.Unlock()
	if m.root == "" {
		return m.closeErr
	}
	if m.retained > 0 {
		now := time.Now()
		refreshErr := errors.Join(
			archiveBrowseOptionalStorageError("refresh retained open root", os.Chtimes(m.root, now, now)),
			archiveBrowseOptionalStorageError("refresh retained open marker", os.Chtimes(filepath.Join(m.root, archiveOpenMarkerName), now, now)),
		)
		lockErr := archiveBrowseOptionalStorageError("unlock retained open root", releaseArchiveOpenRootLock(m.lock))
		m.lock = nil
		m.root = ""
		m.closeErr = errors.Join(m.closeErr, refreshErr, lockErr)
		return m.closeErr
	}
	lockErr := archiveBrowseOptionalStorageError("unlock open root", releaseArchiveOpenRootLock(m.lock))
	m.lock = nil
	if err := os.RemoveAll(m.root); err != nil {
		m.closeErr = errors.Join(m.closeErr, lockErr, archiveBrowseStorageError("remove open root", err))
		return m.closeErr
	}
	m.root = ""
	m.closeErr = errors.Join(m.closeErr, lockErr)
	return m.closeErr
}

func (m *archiveOpenManager) retain(*archiveOpenArtifact) {
	m.mutex.Lock()
	m.retained++
	m.mutex.Unlock()
}

func cleanupStaleArchiveOpenRoots(baseRoot string, now time.Time) error {
	return cleanupStaleArchiveOpenRootsWithRetention(baseRoot, now, archiveOpenStaleAge)
}

func cleanupStaleArchiveOpenRootsWithRetention(baseRoot string, now time.Time, retention time.Duration) error {
	entries, err := os.ReadDir(baseRoot)
	if err != nil {
		return archiveBrowseStorageError("inspect stale open roots", err)
	}
	cutoff := now.Add(-retention)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), archiveOpenRootPrefix) || entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		root := filepath.Join(baseRoot, entry.Name())
		markerPath := filepath.Join(root, archiveOpenMarkerName)
		markerInfo, statErr := os.Lstat(markerPath)
		if statErr != nil || !markerInfo.Mode().IsRegular() || markerInfo.Mode().Perm() != 0o600 {
			continue
		}
		marker, readErr := os.ReadFile(markerPath)
		if readErr != nil || string(marker) != archiveOpenMarkerValue {
			continue
		}
		lock, lockErr := acquireArchiveOpenRootLock(filepath.Join(root, archiveOpenLockName))
		if lockErr != nil {
			continue
		}
		newest, measureErr := newestArchiveOpenModTime(root)
		if measureErr != nil || !newest.Before(cutoff) {
			_ = releaseArchiveOpenRootLock(lock)
			continue
		}
		_ = releaseArchiveOpenRootLock(lock)
		_ = os.RemoveAll(root)
	}
	return nil
}

func newestArchiveOpenModTime(root string) (time.Time, error) {
	newest := time.Time{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path != root && entry.Name() == archiveOpenLockName {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		if entry.Type()&os.ModeSymlink != 0 && entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	return newest, err
}

func (a *archiveOpenArtifact) publish() error {
	if a == nil || a.file == nil {
		return errors.New("archive open file is unavailable")
	}
	identity, err := a.file.Stat()
	if err != nil {
		return archiveBrowseStorageError("stat open file", err)
	}
	if err := a.file.Close(); err != nil {
		a.file = nil
		return archiveBrowseStorageError("close open file", err)
	}
	a.file = nil
	if err := os.Rename(a.partialPath, a.path); err != nil {
		return archiveBrowseStorageError("publish open file", err)
	}
	info, err := os.Lstat(a.path)
	if err != nil {
		return archiveBrowseStorageError("verify open file", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(identity, info) {
		return errors.New("archive open temporary file changed before launch")
	}
	a.identity = info
	return nil
}

func (a *archiveOpenArtifact) cleanup() error {
	if a == nil {
		return nil
	}
	var result error
	if a.file != nil {
		result = archiveBrowseOptionalStorageError("close open file", a.file.Close())
		a.file = nil
	}
	if err := os.RemoveAll(a.directory); err != nil && !errors.Is(err, os.ErrNotExist) {
		result = errors.Join(result, archiveBrowseStorageError("remove open directory", err))
	}
	return result
}

func safeArchiveOpenFilename(value string) string {
	value = strings.ToValidUTF8(value, "_")
	var builder strings.Builder
	for _, current := range value {
		if current == '/' || current == '\\' || current == ':' || current == '<' || current == '>' || current == '"' || current == '|' || current == '?' || current == '*' || unicode.IsControl(current) {
			builder.WriteByte('_')
			continue
		}
		builder.WriteRune(current)
	}
	name := strings.TrimRight(builder.String(), " .")
	if name == "" || name == "." || name == ".." {
		name = "archive-entry"
	}
	if len(name) <= archiveOpenMaxFilenameBytes {
		return name
	}
	extension := filepath.Ext(name)
	if extension != "" && len(extension) < archiveOpenMaxFilenameBytes {
		stemBytes := archiveOpenMaxFilenameBytes - len(extension)
		stem := truncateUTF8Bytes(strings.TrimSuffix(name, extension), stemBytes)
		if stem != "" {
			return stem + extension
		}
	}
	return truncateUTF8Bytes(name, archiveOpenMaxFilenameBytes)
}

func truncateUTF8Bytes(value string, maximum int) string {
	if maximum <= 0 {
		return ""
	}
	if len(value) <= maximum {
		return value
	}
	end := 0
	for end < len(value) {
		_, size := utf8.DecodeRuneInString(value[end:])
		if size <= 0 || end+size > maximum {
			break
		}
		end += size
	}
	return value[:end]
}
