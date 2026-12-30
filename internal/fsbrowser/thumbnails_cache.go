package fsbrowser

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	thumbnailCacheVersion       = "v1"
	thumbnailProviderVersion    = "jpeg-256-q88-v1"
	defaultThumbnailCacheBytes  = int64(512 * 1024 * 1024)
	thumbnailCacheWatermarkNum  = int64(9)
	thumbnailCacheWatermarkDen  = int64(10)
	thumbnailEncodedMaxBytes    = 8 * 1024 * 1024
	thumbnailCanonicalDimension = 256
	thumbnailTouchInterval      = time.Hour
	thumbnailAssetPrefix        = "/__rizek/thumbnails/v1/"
)

type thumbnailSourceIdentity struct {
	path      string
	size      int64
	modTimeNS int64
	stableID  string
	digest    string
}

func newThumbnailSourceIdentity(path string, info os.FileInfo) thumbnailSourceIdentity {
	cleaned := filepath.Clean(path)
	stable := thumbnailStableFileID(info)
	payload := fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%s\x00%s", thumbnailCacheVersion, cleaned, info.Size(), info.ModTime().UnixNano(), stable, thumbnailProviderVersion)
	sum := sha256.Sum256([]byte(payload))
	return thumbnailSourceIdentity{path: cleaned, size: info.Size(), modTimeNS: info.ModTime().UnixNano(), stableID: stable, digest: hex.EncodeToString(sum[:])}
}

func (i thumbnailSourceIdentity) matches(info os.FileInfo) bool {
	return info.Mode().IsRegular() && i.size == info.Size() && i.modTimeNS == info.ModTime().UnixNano() && i.stableID == thumbnailStableFileID(info)
}

// errThumbnailObjectDamaged marks an object that must be regenerated, unlike a
// read error that may be temporary.
var errThumbnailObjectDamaged = errors.New("thumbnail cache object is damaged")

type thumbnailCacheEntry struct {
	identity       string
	content        string
	name           string
	size           int64
	touched        time.Time
	width          int
	height         int
	representation string
	// verified means the object's bytes were checked in this process. Entries
	// found by the inventory start unverified and are checked on first use.
	verified bool
}

type thumbnailGeneration struct {
	data           []byte
	representation string
}

func (e thumbnailCacheEntry) assetURL() string {
	return thumbnailAssetPrefix + e.identity + ".jpg?v=" + e.content
}

type thumbnailFlight struct {
	done    chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	waiters int
	entry   thumbnailCacheEntry
	err     error
}

type fileThumbnailCache struct {
	rootPath     string
	maxBytes     int64
	clock        func() time.Time
	beforeCommit func()

	mu          sync.Mutex
	initialized bool
	initErr     error
	root        *os.Root
	lock        *os.File
	inventoried bool
	entries     map[string]thumbnailCacheEntry
	all         map[string]thumbnailCacheEntry
	totalBytes  int64
	flights     map[string]*thumbnailFlight
	closed      bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
}

func newFileThumbnailCache(rootPath string, maxBytes int64) *fileThumbnailCache {
	if maxBytes <= 0 {
		maxBytes = defaultThumbnailCacheBytes
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &fileThumbnailCache{
		rootPath: rootPath,
		maxBytes: maxBytes,
		clock:    time.Now,
		entries:  make(map[string]thumbnailCacheEntry),
		all:      make(map[string]thumbnailCacheEntry),
		flights:  make(map[string]*thumbnailFlight),
		ctx:      ctx,
		cancel:   cancel,
	}
}

func (c *fileThumbnailCache) resolveRootPath() (string, error) {
	if c.rootPath != "" {
		return filepath.Clean(c.rootPath), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("thumbnail cache directory unavailable: %w", err)
	}
	return filepath.Join(base, "rizek", "thumbnails", thumbnailCacheVersion), nil
}

func (c *fileThumbnailCache) ensureInitializedLocked() error {
	if c.initialized {
		return c.initErr
	}
	c.initialized = true
	customRoot := c.rootPath != ""
	path, err := c.resolveRootPath()
	if err != nil {
		c.initErr = err
		return err
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		c.initErr = fmt.Errorf("thumbnail cache unavailable: %w", err)
		return c.initErr
	}
	privateDirs := []string{path}
	if !customRoot {
		privateDirs = append(privateDirs, filepath.Dir(path), filepath.Dir(filepath.Dir(path)))
	}
	for _, directory := range privateDirs {
		if err := os.Chmod(directory, 0o700); err != nil {
			c.initErr = fmt.Errorf("thumbnail cache permissions unavailable: %w", err)
			return c.initErr
		}
	}
	lock, err := acquireThumbnailCacheLock(filepath.Join(path, ".lock"))
	if err != nil {
		c.initErr = fmt.Errorf("thumbnail cache is in use by another process: %w", err)
		return c.initErr
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		_ = releaseThumbnailCacheLock(lock)
		c.initErr = fmt.Errorf("thumbnail cache root unavailable: %w", err)
		return c.initErr
	}
	c.rootPath = path
	c.root = root
	c.lock = lock
	return nil
}

// ensureInventoryLocked lists the persisted objects once per process. It must
// stay metadata-only: it runs before the first thumbnail can be answered, and
// the cache can hold tens of thousands of objects.
func (c *fileThumbnailCache) ensureInventoryLocked() error {
	if err := c.ensureInitializedLocked(); err != nil {
		return err
	}
	if c.inventoried {
		return nil
	}
	entries, err := fs.ReadDir(c.root.FS(), ".")
	if err != nil {
		return fmt.Errorf("thumbnail cache inventory failed: %w", err)
	}
	for _, dirEntry := range entries {
		name := dirEntry.Name()
		if strings.HasPrefix(name, ".tmp-") {
			_ = c.root.Remove(name)
			continue
		}
		identity, content, ok := parseThumbnailObjectName(name)
		if !ok {
			continue
		}
		info, err := dirEntry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > thumbnailEncodedMaxBytes {
			_ = c.root.Remove(name)
			continue
		}
		entry := thumbnailCacheEntry{identity: identity, content: content, name: name, size: info.Size(), touched: info.ModTime(), representation: thumbnailRepresentationFromObjectName(name)}
		c.all[name] = entry
		c.totalBytes += entry.size
		current, exists := c.entries[identity]
		if !exists || entry.touched.After(current.touched) || (entry.touched.Equal(current.touched) && entry.name < current.name) {
			c.entries[identity] = entry
		}
	}
	for name, entry := range c.all {
		if current := c.entries[entry.identity]; current.name == name {
			continue
		}
		if err := c.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			continue
		}
		delete(c.all, name)
		c.totalBytes -= entry.size
	}
	c.inventoried = true
	return nil
}

func (c *fileThumbnailCache) lookup(identity string) (thumbnailCacheEntry, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return thumbnailCacheEntry{}, false, errors.New("thumbnail cache is closed")
	}
	if err := c.ensureInventoryLocked(); err != nil {
		return thumbnailCacheEntry{}, false, err
	}
	entry, ok := c.entries[identity]
	if ok && !entry.verified {
		entry, ok = c.verifyEntryLocked(entry)
	}
	if ok && c.clock().Sub(entry.touched) >= thumbnailTouchInterval {
		now := c.clock()
		if err := c.root.Chtimes(entry.name, now, now); err == nil {
			entry.touched = now
			c.entries[identity] = entry
			c.all[entry.name] = entry
		}
	}
	return entry, ok, nil
}

// verifyEntryLocked checks a persisted object on its first use and drops it
// when its content is damaged, so the caller regenerates it. The lock is
// released while the object is read and decoded.
func (c *fileThumbnailCache) verifyEntryLocked(entry thumbnailCacheEntry) (thumbnailCacheEntry, bool) {
	c.wg.Add(1)
	c.mu.Unlock()
	data, err := c.readObject(entry)
	var width, height int
	if err == nil {
		width, height, err = thumbnailJPEGDimensions(data)
	}
	c.wg.Done()
	c.mu.Lock()

	current, ok := c.entries[entry.identity]
	if !ok || c.closed {
		return thumbnailCacheEntry{}, false
	}
	if current.name != entry.name || current.verified {
		// Another caller verified or republished this identity meanwhile.
		return current, current.verified
	}
	if err != nil {
		if thumbnailObjectUnusable(err) {
			c.dropEntryLocked(current)
		}
		return thumbnailCacheEntry{}, false
	}
	current.width, current.height, current.verified = width, height, true
	c.entries[current.identity] = current
	c.all[current.name] = current
	return current, true
}

// readObject returns an object's bytes after checking them against the digest
// in its name. The full decode is only needed for objects this process has not
// verified yet. Callers hold a wait-group reference, not the lock.
func (c *fileThumbnailCache) readObject(entry thumbnailCacheEntry) ([]byte, error) {
	linkInfo, err := c.root.Lstat(entry.name)
	if err != nil {
		return nil, err
	}
	if !linkInfo.Mode().IsRegular() {
		return nil, errThumbnailObjectDamaged
	}
	file, err := c.root.Open(entry.name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, thumbnailEncodedMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != entry.size || thumbnailContentDigest(data) != entry.content {
		return nil, errThumbnailObjectDamaged
	}
	if !entry.verified {
		if err := validateThumbnailJPEG(data); err != nil {
			return nil, errors.Join(errThumbnailObjectDamaged, err)
		}
	}
	return data, nil
}

func thumbnailObjectUnusable(err error) bool {
	return errors.Is(err, errThumbnailObjectDamaged) || errors.Is(err, os.ErrNotExist)
}

func (c *fileThumbnailCache) dropEntryLocked(entry thumbnailCacheEntry) {
	if err := c.root.Remove(entry.name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	delete(c.all, entry.name)
	delete(c.entries, entry.identity)
	c.totalBytes -= entry.size
}

func (c *fileThumbnailCache) get(ctx context.Context, identity string, refresh bool, generate func(context.Context) (thumbnailGeneration, error), precommit func() error) (thumbnailCacheEntry, error) {
	if !refresh {
		if entry, ok, err := c.lookup(identity); err != nil || ok {
			return entry, err
		}
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return thumbnailCacheEntry{}, errors.New("thumbnail cache is closed")
	}
	if err := c.ensureInventoryLocked(); err != nil {
		c.mu.Unlock()
		return thumbnailCacheEntry{}, err
	}
	flight := c.flights[identity]
	if flight == nil {
		flightCtx, cancel := context.WithCancel(c.ctx)
		flight = &thumbnailFlight{done: make(chan struct{}), ctx: flightCtx, cancel: cancel}
		c.flights[identity] = flight
		c.wg.Add(1)
		go c.runFlight(identity, flight, generate, precommit)
	}
	flight.waiters++
	c.mu.Unlock()

	select {
	case <-ctx.Done():
		c.releaseFlightWaiter(identity, flight)
		return thumbnailCacheEntry{}, ctx.Err()
	case <-flight.done:
		return flight.entry, flight.err
	}
}

func (c *fileThumbnailCache) releaseFlightWaiter(identity string, flight *thumbnailFlight) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flights[identity] != flight || flight.waiters == 0 {
		return
	}
	flight.waiters--
	if flight.waiters == 0 {
		flight.cancel()
	}
}

func (c *fileThumbnailCache) runFlight(identity string, flight *thumbnailFlight, generate func(context.Context) (thumbnailGeneration, error), precommit func() error) {
	defer c.wg.Done()
	generation, err := generate(flight.ctx)
	var entry thumbnailCacheEntry
	if err == nil {
		if err = validateThumbnailJPEG(generation.data); err == nil {
			entry, err = c.publish(flight.ctx, identity, generation, precommit)
		}
	}
	c.mu.Lock()
	flight.entry, flight.err = entry, err
	delete(c.flights, identity)
	close(flight.done)
	c.mu.Unlock()
	flight.cancel()
}

func (c *fileThumbnailCache) publish(ctx context.Context, identity string, generation thumbnailGeneration, precommit func() error) (thumbnailCacheEntry, error) {
	data := generation.data
	if err := ctx.Err(); err != nil {
		return thumbnailCacheEntry{}, err
	}
	content := thumbnailContentDigest(data)
	representation := normalizeThumbnailRepresentation(generation.representation)
	name := identity + "-" + content + "-" + thumbnailRepresentationCode(representation) + ".jpg"
	tmp, tmpName, err := c.createTemp()
	if err != nil {
		return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache staging failed: %w", err)
	}
	removeTemp := true
	defer func() {
		_ = tmp.Close()
		if removeTemp {
			_ = c.root.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache staging permissions failed: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache write failed: %w", err)
	}
	// No fsync: on macOS it forces a full device flush per thumbnail. An object
	// torn by a crash fails its size or digest check and is regenerated.
	if err := tmp.Close(); err != nil {
		return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache close failed: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return thumbnailCacheEntry{}, err
	}

	if c.beforeCommit != nil {
		c.beforeCommit()
	}
	if err := ctx.Err(); err != nil {
		return thumbnailCacheEntry{}, err
	}
	if precommit != nil {
		if err := precommit(); err != nil {
			return thumbnailCacheEntry{}, err
		}
	}

	// The source check above can be slow on a network volume, so it runs before
	// the lock that every other thumbnail needs.
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return thumbnailCacheEntry{}, errors.New("thumbnail cache is closed")
	}
	if err := ctx.Err(); err != nil {
		return thumbnailCacheEntry{}, err
	}
	watermark := c.maxBytes * thumbnailCacheWatermarkNum / thumbnailCacheWatermarkDen
	if int64(len(data)) > watermark {
		return thumbnailCacheEntry{}, errors.New("thumbnail object exceeds cache watermark")
	}
	if err := c.makePublicationSpaceLocked(watermark, int64(len(data)), identity); err != nil {
		return thumbnailCacheEntry{}, err
	}
	if err := c.root.Rename(tmpName, name); err != nil {
		return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache publication failed: %w", err)
	}
	removeTemp = false
	now := c.clock()
	_ = c.root.Chtimes(name, now, now)
	width, height, _ := thumbnailJPEGDimensions(data)
	entry := thumbnailCacheEntry{identity: identity, content: content, name: name, size: int64(len(data)), touched: now, width: width, height: height, representation: representation, verified: true}
	current := c.entries[identity]
	if current.name != "" && current.name != name {
		if err := c.root.Remove(current.name); err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = c.root.Remove(name)
			return thumbnailCacheEntry{}, fmt.Errorf("thumbnail cache replacement cleanup failed: %w", err)
		}
		delete(c.all, current.name)
		c.totalBytes -= current.size
	}
	for oldName, old := range c.all {
		if old.identity != identity {
			continue
		}
		if oldName == current.name {
			continue
		}
		if oldName != name {
			if err := c.root.Remove(oldName); err != nil && !errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		delete(c.all, oldName)
		c.totalBytes -= old.size
	}
	if counted, ok := c.all[name]; ok {
		// Identical content republishes onto the same object name.
		c.totalBytes -= counted.size
	}
	c.all[name] = entry
	c.entries[identity] = entry
	c.totalBytes += entry.size
	return entry, nil
}

func (c *fileThumbnailCache) createTemp() (*os.File, string, error) {
	for range 100 {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, "", err
		}
		name := ".tmp-" + hex.EncodeToString(random[:])
		file, err := c.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return file, name, err
	}
	return nil, "", errors.New("thumbnail cache could not allocate a staging file")
}

func (c *fileThumbnailCache) makePublicationSpaceLocked(watermark int64, newSize int64, protectedIdentity string) error {
	current := c.entries[protectedIdentity]
	if c.totalBytes-current.size+newSize <= watermark {
		return nil
	}
	candidates := make([]thumbnailCacheEntry, 0, len(c.all))
	retainedBytes := c.totalBytes
	currentName := current.name
	for _, entry := range c.all {
		if entry.name == currentName {
			retainedBytes -= entry.size
			continue
		}
		candidates = append(candidates, entry)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].touched.Equal(candidates[j].touched) {
			return candidates[i].name < candidates[j].name
		}
		return candidates[i].touched.Before(candidates[j].touched)
	})
	for _, entry := range candidates {
		if retainedBytes+newSize <= watermark {
			break
		}
		if err := c.root.Remove(entry.name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("thumbnail cache eviction failed: %w", err)
		}
		delete(c.all, entry.name)
		if current, ok := c.entries[entry.identity]; ok && current.name == entry.name {
			delete(c.entries, entry.identity)
		}
		c.totalBytes -= entry.size
		retainedBytes -= entry.size
	}
	if retainedBytes+newSize > watermark {
		return errors.New("thumbnail cache quota could not be satisfied")
	}
	return nil
}

func (c *fileThumbnailCache) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, thumbnailAssetPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		identity, ok := parseThumbnailAssetPath(r.URL.Path)
		values, queryOK := r.URL.Query()["v"]
		if !ok || !queryOK || len(r.URL.Query()) != 1 || len(values) != 1 || !isThumbnailDigest(values[0]) {
			http.NotFound(w, r)
			return
		}
		content := values[0]
		c.mu.Lock()
		if c.closed || c.ensureInventoryLocked() != nil {
			c.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		entry, exists := c.entries[identity]
		if !exists || entry.content != content {
			c.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		c.wg.Add(1)
		c.mu.Unlock()
		data, err := c.readObject(entry)
		c.wg.Done()
		if err != nil {
			if thumbnailObjectUnusable(err) {
				c.dropDamagedEntry(entry)
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("ETag", `"`+content+`"`)
		http.ServeContent(w, r, entry.name, time.Time{}, bytes.NewReader(data))
	})
}

// dropDamagedEntry forgets an object that could not be served, so the next
// request for its source regenerates it instead of returning the same dead URL.
func (c *fileThumbnailCache) dropDamagedEntry(entry thumbnailCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.entries[entry.identity] != entry {
		return
	}
	c.dropEntryLocked(entry)
}

func (c *fileThumbnailCache) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.cancel()
	c.mu.Unlock()
	c.wg.Wait()
	c.mu.Lock()
	if c.root != nil {
		_ = c.root.Close()
		c.root = nil
	}
	if c.lock != nil {
		_ = releaseThumbnailCacheLock(c.lock)
		c.lock = nil
	}
	c.mu.Unlock()
}

func (c *fileThumbnailCache) usage() (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || !c.inventoried {
		return 0, false
	}
	return c.totalBytes, true
}

func (c *fileThumbnailCache) clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("thumbnail cache is closed")
	}
	if len(c.flights) != 0 {
		return errors.New("thumbnail cache has active items")
	}
	if err := c.ensureInventoryLocked(); err != nil {
		return err
	}
	var clearErr error
	for name := range c.all {
		if err := c.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			clearErr = errors.Join(clearErr, fmt.Errorf("remove thumbnail cache item: %w", err))
			continue
		}
		delete(c.all, name)
	}
	if clearErr == nil {
		clear(c.entries)
		c.totalBytes = 0
	}
	return clearErr
}

func validateThumbnailJPEG(data []byte) error {
	if len(data) == 0 || len(data) > thumbnailEncodedMaxBytes || !isJPEG(data) {
		return errors.New("thumbnail output is not a bounded jpeg")
	}
	width, height, err := thumbnailJPEGDimensions(data)
	if err != nil {
		return err
	}
	if width < 1 || height < 1 || width > thumbnailCanonicalDimension || height > thumbnailCanonicalDimension {
		return fmt.Errorf("thumbnail dimensions exceed %dx%d", thumbnailCanonicalDimension, thumbnailCanonicalDimension)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("thumbnail jpeg pixels are invalid: %w", err)
	}
	return nil
}

func thumbnailJPEGDimensions(data []byte) (int, int, error) {
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, fmt.Errorf("thumbnail jpeg metadata is invalid: %w", err)
	}
	return config.Width, config.Height, nil
}

func thumbnailContentDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func parseThumbnailObjectName(name string) (string, string, bool) {
	if len(name) != 64+1+64+1+1+4 || !strings.HasSuffix(name, ".jpg") || name[64] != '-' || name[129] != '-' {
		return "", "", false
	}
	identity, content := name[:64], name[65:129]
	code := name[130:131]
	return identity, content, isThumbnailDigest(identity) && isThumbnailDigest(content) && (code == "t" || code == "l")
}

func thumbnailRepresentationCode(representation string) string {
	if representation == fileThumbnailRepresentationLowQuality {
		return "l"
	}
	return "t"
}

func thumbnailRepresentationFromObjectName(name string) string {
	if len(name) > 130 && name[130] == 'l' {
		return fileThumbnailRepresentationLowQuality
	}
	return fileThumbnailRepresentationThumbnail
}

func normalizeThumbnailRepresentation(representation string) string {
	if representation == fileThumbnailRepresentationLowQuality {
		return representation
	}
	return fileThumbnailRepresentationThumbnail
}

func parseThumbnailAssetPath(path string) (string, bool) {
	name := strings.TrimPrefix(path, thumbnailAssetPrefix)
	if len(name) != 68 || !strings.HasSuffix(name, ".jpg") || strings.Contains(name, "/") {
		return "", false
	}
	identity := strings.TrimSuffix(name, ".jpg")
	return identity, isThumbnailDigest(identity)
}

func isThumbnailDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}
