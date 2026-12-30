package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestThumbnailCachePersistsAcrossBrowserRestart(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))

	firstProvider := &recordingFileThumbnailProvider{dataURL: "first", representation: fileThumbnailRepresentationLowQuality}
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, firstProvider)
	initial := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "first-key", Path: path}})
	if len(initial) != 1 || initial[0].AssetURL == "" || initial[0].Error != "" {
		t.Fatalf("initial thumbnail failed: %#v", initial)
	}
	first.CloseAllFileThumbnails()

	secondProvider := &recordingFileThumbnailProvider{err: errors.New("provider must not run")}
	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, secondProvider)
	t.Cleanup(second.CloseAllFileThumbnails)
	restarted := second.ListFileThumbnails([]FileThumbnailRequest{{Key: "second-key", Path: path}})
	if len(restarted) != 1 || restarted[0].AssetURL != initial[0].AssetURL || restarted[0].Width != 2 || restarted[0].Height != 1 || restarted[0].Representation != fileThumbnailRepresentationLowQuality {
		t.Fatalf("expected persistent restart hit, initial=%#v restarted=%#v", initial, restarted)
	}
	if len(secondProvider.requests) != 0 {
		t.Fatalf("persistent hit invoked provider: %#v", secondProvider.requests)
	}
}

func TestThumbnailCacheUsesPrivateModesAndRemovesOwnedStagingFiles(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	staleTemp := filepath.Join(cacheRoot, ".tmp-stale")
	if err := os.WriteFile(staleTemp, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "private"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	thumbnail := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if thumbnail.AssetURL == "" {
		t.Fatalf("thumbnail generation failed: %#v", thumbnail)
	}
	rootInfo, err := os.Stat(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	if rootInfo.Mode().Perm() != 0o700 {
		t.Fatalf("cache root mode = %v", rootInfo.Mode().Perm())
	}
	if _, err := os.Stat(staleTemp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale staging file remains: %v", err)
	}
	parsed, _ := url.Parse(thumbnail.AssetURL)
	identity, _ := parseThumbnailAssetPath(parsed.Path)
	object := filepath.Join(cacheRoot, identity+"-"+parsed.Query().Get("v")+"-t.jpg")
	objectInfo, err := os.Stat(object)
	if err != nil {
		t.Fatal(err)
	}
	if objectInfo.Mode().Perm() != 0o600 {
		t.Fatalf("cache object mode = %v", objectInfo.Mode().Perm())
	}
}

func TestThumbnailCacheReturnsEveryUniqueFrontendKeyForOneIdentity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	provider := &recordingFileThumbnailProvider{dataURL: "shared"}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)
	results := browser.ListFileThumbnails([]FileThumbnailRequest{
		{Key: "left-row", Path: path},
		{Key: "right-row", Path: path},
		{Key: "left-row", Path: path},
	})
	if len(results) != 2 || results[0].Key != "left-row" || results[1].Key != "right-row" || results[0].AssetURL != results[1].AssetURL {
		t.Fatalf("unexpected per-key responses: %#v", results)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("expected one provider call, got %#v", provider.requests)
	}
}

func TestFailedThumbnailRefreshPreservesPublishedObject(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	provider := &recordingFileThumbnailProvider{dataURL: "initial"}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)
	initial := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	provider.err = errors.New("refresh unavailable")
	failed := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path, Refresh: true}})[0]
	if failed.Error == "" || failed.AssetURL != "" {
		t.Fatalf("expected clean refresh error, got %#v", failed)
	}
	assertThumbnailHTTPStatus(t, browser, initial.AssetURL, http.StatusOK)
	cached := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if cached.AssetURL != initial.AssetURL || cached.Error != "" {
		t.Fatalf("failed refresh replaced cache: %#v", cached)
	}
}

func TestListFileThumbnailsRefreshWithIdenticalContentKeepsUsageStable(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	provider := &recordingFileThumbnailProvider{dataURL: "same"}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)
	if initial := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]; initial.Error != "" {
		t.Fatalf("initial thumbnail failed: %#v", initial)
	}
	initialUsage, _ := browser.fileThumbnailCache.usage()
	for range 3 {
		if refreshed := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path, Refresh: true}})[0]; refreshed.Error != "" {
			t.Fatalf("refresh failed: %#v", refreshed)
		}
	}
	if usage, _ := browser.fileThumbnailCache.usage(); initialUsage == 0 || usage != initialUsage {
		t.Fatalf("expected usage to stay at %d after identical refreshes, got %d", initialUsage, usage)
	}
	if len(provider.requests) != 4 {
		t.Fatalf("expected every refresh to regenerate, got %d provider calls", len(provider.requests))
	}
}

func waitForThumbnailFlightWaiters(t *testing.T, cache *fileThumbnailCache, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		cache.mu.Lock()
		waiters := 0
		for _, flight := range cache.flights {
			waiters = max(waiters, flight.waiters)
		}
		cache.mu.Unlock()
		if waiters >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected a thumbnail flight with %d waiters, got %d", want, waiters)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestThumbnailCacheLockContentionFallsBackCleanly(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "first"})
	if result := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "first", Path: path}}); len(result) != 1 || result[0].AssetURL == "" {
		t.Fatalf("first cache failed: %#v", result)
	}
	secondProvider := &recordingFileThumbnailProvider{dataURL: "second"}
	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, secondProvider)
	t.Cleanup(second.CloseAllFileThumbnails)
	contended := second.ListFileThumbnails([]FileThumbnailRequest{{Key: "second", Path: path}})
	first.CloseAllFileThumbnails()
	if len(contended) != 1 || !strings.Contains(contended[0].Error, "another process") || len(secondProvider.requests) != 0 {
		t.Fatalf("lock contention was not a clean fallback: %#v calls=%#v", contended, secondProvider.requests)
	}
}

func TestThumbnailGenerationCoalescesAcrossConcurrentCallers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	provider := &blockingThumbnailProvider{started: make(chan struct{}), release: make(chan struct{})}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)

	results := make(chan []FileThumbnail, 2)
	go func() { results <- browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "left", Path: path}}) }()
	<-provider.started
	go func() { results <- browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "right", Path: path}}) }()
	waitForThumbnailFlightWaiters(t, browser.fileThumbnailCache, 2)
	close(provider.release)

	first, second := <-results, <-results
	if provider.calls.Load() != 1 {
		t.Fatalf("expected one coalesced provider call, got %d", provider.calls.Load())
	}
	if len(first) != 1 || len(second) != 1 || first[0].AssetURL == "" || first[0].AssetURL != second[0].AssetURL {
		t.Fatalf("unexpected coalesced results: first=%#v second=%#v", first, second)
	}
	if first[0].Key == second[0].Key {
		t.Fatalf("each frontend key must receive a response: first=%#v second=%#v", first, second)
	}
}

func TestThumbnailSourceChangeDuringGenerationIsNotPublished(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("old"))
	provider := &blockingThumbnailProvider{started: make(chan struct{}), release: make(chan struct{})}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)

	result := make(chan []FileThumbnail, 1)
	go func() { result <- browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}}) }()
	<-provider.started
	mustWriteFile(t, path, []byte("changed-content"))
	close(provider.release)
	thumbnails := <-result
	if len(thumbnails) != 1 || !strings.Contains(thumbnails[0].Error, "source changed") || thumbnails[0].AssetURL != "" {
		t.Fatalf("changed source was published: %#v", thumbnails)
	}
}

func TestThumbnailSourceChangeImmediatelyBeforeCommitIsNotPublished(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("old"))
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, &recordingFileThumbnailProvider{dataURL: "preview"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	commitStarted := make(chan struct{})
	continueCommit := make(chan struct{})
	var once sync.Once
	browser.fileThumbnailCache.beforeCommit = func() {
		once.Do(func() { close(commitStarted) })
		<-continueCommit
	}
	result := make(chan []FileThumbnail, 1)
	go func() {
		result <- browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})
	}()
	<-commitStarted
	mustWriteFile(t, path, []byte("replacement"))
	close(continueCommit)
	thumbnails := <-result
	if len(thumbnails) != 1 || !strings.Contains(thumbnails[0].Error, "source changed") || thumbnails[0].AssetURL != "" {
		t.Fatalf("precommit source replacement was published: %#v", thumbnails)
	}
}

func TestThumbnailCacheQuotaEvictsOldestPublishedObject(t *testing.T) {
	root := t.TempDir()
	firstPath := filepath.Join(root, "first.jpg")
	secondPath := filepath.Join(root, "second.jpg")
	mustWriteFile(t, firstPath, []byte("first"))
	mustWriteFile(t, secondPath, []byte("second"))
	jpegBytes := thumbnailJPEGForLabel("quota")
	maxBytes := int64(len(jpegBytes)*2 - 1)
	provider := &recordingFileThumbnailProvider{dataURL: "quota"}
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), maxBytes, provider)
	t.Cleanup(browser.CloseAllFileThumbnails)

	first := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "first", Path: firstPath}})[0]
	time.Sleep(time.Millisecond)
	second := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "second", Path: secondPath}})[0]
	if first.AssetURL == "" || second.AssetURL == "" {
		t.Fatalf("quota setup failed: first=%#v second=%#v", first, second)
	}
	assertThumbnailHTTPStatus(t, browser, first.AssetURL, http.StatusNotFound)
	assertThumbnailHTTPStatus(t, browser, second.AssetURL, http.StatusOK)
}

func TestThumbnailCacheClearRemovesOnlyOwnedObjectsAndRejectsInUse(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "clear"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	thumbnail := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if thumbnail.AssetURL == "" {
		t.Fatalf("thumbnail setup failed: %#v", thumbnail)
	}
	foreign := filepath.Join(cacheRoot, "not-a-thumbnail.txt")
	mustWriteFile(t, foreign, []byte("keep"))
	if err := browser.ClearThumbnailCache(); err != nil {
		t.Fatal(err)
	}
	assertThumbnailHTTPStatus(t, browser, thumbnail.AssetURL, http.StatusNotFound)
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("clear escaped owned objects: %q, %v", data, err)
	}

	cache := newFileThumbnailCache(filepath.Join(root, "second-cache"), 0)
	cache.flights["active"] = &thumbnailFlight{}
	if err := cache.clear(); err == nil || cache.initialized {
		t.Fatalf("in-use clear mutated cache: err=%v initialized=%v", err, cache.initialized)
	}
}

func TestThumbnailCacheRegeneratesCorruptObjectAfterRestart(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "valid"})
	thumbnail := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	first.CloseAllFileThumbnails()
	parsed, _ := url.Parse(thumbnail.AssetURL)
	identity, _ := parseThumbnailAssetPath(parsed.Path)
	content := parsed.Query().Get("v")
	objectPath := filepath.Join(cacheRoot, identity+"-"+content+"-t.jpg")
	if err := os.WriteFile(objectPath, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}

	provider := &recordingFileThumbnailProvider{dataURL: "recovered"}
	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, provider)
	t.Cleanup(second.CloseAllFileThumbnails)
	recovered := second.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})
	if len(recovered) != 1 || recovered[0].AssetURL == "" || recovered[0].Error != "" || len(provider.requests) != 1 {
		t.Fatalf("corrupt cache object did not regenerate: %#v calls=%#v", recovered, provider.requests)
	}
}

func TestThumbnailInventoryDoesNotReadObjectContents(t *testing.T) {
	cacheRoot := t.TempDir()
	damaged := strings.Repeat("a", 64) + "-" + strings.Repeat("b", 64) + "-t.jpg"
	mustWriteFile(t, filepath.Join(cacheRoot, damaged), []byte("damaged"))
	cache := newFileThumbnailCache(cacheRoot, 0)
	t.Cleanup(cache.close)

	if _, ok, err := cache.lookup(strings.Repeat("c", 64)); ok || err != nil {
		t.Fatalf("unexpected lookup of an absent identity: ok=%v err=%v", ok, err)
	}
	if usage, _ := cache.usage(); usage != int64(len("damaged")) {
		t.Fatalf("inventory examined unrelated object contents, usage=%d", usage)
	}
	if _, ok, err := cache.lookup(strings.Repeat("a", 64)); ok || err != nil {
		t.Fatalf("damaged object was returned: ok=%v err=%v", ok, err)
	}
	if usage, _ := cache.usage(); usage != 0 {
		t.Fatalf("damaged object is still counted: %d", usage)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, damaged)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("damaged object remains on disk: %v", err)
	}
}

func TestThumbnailCacheRegeneratesTornObjectOfTheSameSize(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "torn"})
	initial := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	first.CloseAllFileThumbnails()
	objects, err := filepath.Glob(filepath.Join(cacheRoot, "*.jpg"))
	if err != nil || len(objects) != 1 {
		t.Fatalf("expected one object, got %v, %v", objects, err)
	}
	info, err := os.Stat(objects[0])
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, objects[0], make([]byte, info.Size()))

	provider := &recordingFileThumbnailProvider{dataURL: "torn"}
	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, provider)
	t.Cleanup(second.CloseAllFileThumbnails)
	recovered := second.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if recovered.AssetURL != initial.AssetURL || len(provider.requests) != 1 {
		t.Fatalf("torn object did not regenerate: %#v calls=%#v", recovered, provider.requests)
	}
	assertThumbnailHTTPStatus(t, second, recovered.AssetURL, http.StatusOK)
}

func TestThumbnailCacheKeepsObjectAfterUnreadableAttempt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not restrict root")
	}
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "kept"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	thumbnail := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	objects, err := filepath.Glob(filepath.Join(cacheRoot, "*.jpg"))
	if err != nil || len(objects) != 1 {
		t.Fatalf("expected one object, got %v, %v", objects, err)
	}
	if err := os.Chmod(objects[0], 0); err != nil {
		t.Skipf("file modes unavailable: %v", err)
	}
	assertThumbnailHTTPStatus(t, browser, thumbnail.AssetURL, http.StatusNotFound)
	if err := os.Chmod(objects[0], 0o600); err != nil {
		t.Fatal(err)
	}
	assertThumbnailHTTPStatus(t, browser, thumbnail.AssetURL, http.StatusOK)
}

func TestThumbnailCacheCloseDuringCommitPublishesNothing(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "closing"})
	commitStarted := make(chan struct{})
	browser.fileThumbnailCache.beforeCommit = func() {
		close(commitStarted)
		<-browser.fileThumbnailCache.ctx.Done()
	}
	result := make(chan []FileThumbnail, 1)
	go func() { result <- browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}}) }()
	<-commitStarted
	browser.CloseAllFileThumbnails()
	if thumbnails := <-result; len(thumbnails) != 1 || thumbnails[0].Error == "" {
		t.Fatalf("closing cache published a thumbnail: %#v", thumbnails)
	}
	for _, pattern := range []string{"*.jpg", ".tmp-*"} {
		if left, _ := filepath.Glob(filepath.Join(cacheRoot, pattern)); len(left) != 0 {
			t.Fatalf("closing cache left files behind: %v", left)
		}
	}
}

func TestThumbnailCacheVerifiesPersistedObjectForConcurrentCallers(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "shared"})
	initial := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	first.CloseAllFileThumbnails()

	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{err: errors.New("provider must not run")})
	t.Cleanup(second.CloseAllFileThumbnails)
	results := make(chan FileThumbnail, 8)
	for range cap(results) {
		go func() {
			results <- second.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
		}()
	}
	for range cap(results) {
		if result := <-results; result.AssetURL != initial.AssetURL || result.Width != 2 || result.Height != 1 {
			t.Fatalf("persisted object was not shared: %#v", result)
		}
	}
}

func TestThumbnailCacheRemovesSupersededVersionDuringRestartInventory(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	first := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "first"})
	initial := first.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	first.CloseAllFileThumbnails()
	parsed, _ := url.Parse(initial.AssetURL)
	identity, _ := parseThumbnailAssetPath(parsed.Path)
	newData := thumbnailJPEGForLabel("new-version")
	newContent := thumbnailContentDigest(newData)
	newName := identity + "-" + newContent + "-t.jpg"
	if err := os.WriteFile(filepath.Join(cacheRoot, newName), newData, 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(cacheRoot, newName), future, future); err != nil {
		t.Fatal(err)
	}
	second := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{err: errors.New("provider must not run")})
	t.Cleanup(second.CloseAllFileThumbnails)
	current := second.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if !strings.Contains(current.AssetURL, newContent) {
		t.Fatalf("newest persisted version was not selected: %#v", current)
	}
	assertThumbnailHTTPStatus(t, second, initial.AssetURL, http.StatusNotFound)
}

func TestThumbnailAssetMiddlewareRejectsPostInventoryCorruption(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "cache")
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, cacheRoot, 0, &recordingFileThumbnailProvider{dataURL: "http"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	thumbnail := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	assertThumbnailHTTPStatus(t, browser, thumbnail.AssetURL, http.StatusOK)
	parsed, _ := url.Parse(thumbnail.AssetURL)
	identity, _ := parseThumbnailAssetPath(parsed.Path)
	content := parsed.Query().Get("v")
	objectPath := filepath.Join(cacheRoot, identity+"-"+content+"-t.jpg")
	info, err := os.Stat(objectPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(objectPath, bytes.Repeat([]byte{'x'}, int(info.Size())), 0o600); err != nil {
		t.Fatal(err)
	}
	assertThumbnailHTTPStatus(t, browser, thumbnail.AssetURL, http.StatusNotFound)

	recovered := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if recovered.Error != "" {
		t.Fatalf("damaged object did not regenerate: %#v", recovered)
	}
	assertThumbnailHTTPStatus(t, browser, recovered.AssetURL, http.StatusOK)
}

func TestThumbnailAssetMiddlewareHTTPContract(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpg")
	mustWriteFile(t, path, []byte("source"))
	browser := newThumbnailBrowserWithCache(t, filepath.Join(root, "cache"), 0, &recordingFileThumbnailProvider{dataURL: "http"})
	t.Cleanup(browser.CloseAllFileThumbnails)
	thumbnail := browser.ListFileThumbnails([]FileThumbnailRequest{{Key: "photo", Path: path}})[0]
	if thumbnail.AssetURL == "" {
		t.Fatalf("thumbnail generation failed: %#v", thumbnail)
	}

	nextCalls := 0
	handler := browser.ThumbnailAssetMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalls++
		w.WriteHeader(http.StatusTeapot)
	}))

	request := httptest.NewRequest(http.MethodGet, thumbnail.AssetURL, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/jpeg" || response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(response.Header().Get("Cache-Control"), "immutable") || response.Header().Get("ETag") == "" {
		t.Fatalf("unexpected GET response: code=%d headers=%v", response.Code, response.Header())
	}
	etag := response.Header().Get("ETag")

	head := httptest.NewRecorder()
	handler.ServeHTTP(head, httptest.NewRequest(http.MethodHead, thumbnail.AssetURL, nil))
	if head.Code != http.StatusOK || head.Body.Len() != 0 {
		t.Fatalf("unexpected HEAD response: %#v", head)
	}

	notModifiedRequest := httptest.NewRequest(http.MethodGet, thumbnail.AssetURL, nil)
	notModifiedRequest.Header.Set("If-None-Match", etag)
	notModified := httptest.NewRecorder()
	handler.ServeHTTP(notModified, notModifiedRequest)
	if notModified.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", notModified.Code)
	}

	rangeRequest := httptest.NewRequest(http.MethodGet, thumbnail.AssetURL, nil)
	rangeRequest.Header.Set("Range", "bytes=0-2")
	ranged := httptest.NewRecorder()
	handler.ServeHTTP(ranged, rangeRequest)
	if ranged.Code != http.StatusPartialContent || ranged.Body.Len() != 3 {
		t.Fatalf("unexpected range response: code=%d bytes=%d", ranged.Code, ranged.Body.Len())
	}

	for _, invalid := range []string{
		strings.Split(thumbnail.AssetURL, "?")[0],
		thumbnail.AssetURL + "&extra=1",
		thumbnail.AssetURL + "&v=" + strings.Repeat("a", 64),
		thumbnailAssetPrefix + "../bad.jpg?v=" + strings.Repeat("a", 64),
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, invalid, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("invalid URL %q returned %d", invalid, response.Code)
		}
	}
	unrelated := httptest.NewRecorder()
	handler.ServeHTTP(unrelated, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if unrelated.Code != http.StatusTeapot || nextCalls != 1 {
		t.Fatalf("unrelated request was not delegated: code=%d calls=%d", unrelated.Code, nextCalls)
	}
}

func newThumbnailBrowserWithCache(t *testing.T, cacheRoot string, maxBytes int64, provider fileThumbnailProvider) *Browser {
	t.Helper()
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:          NewNormalFilesystemPolicy(),
		thumbnailCacheRoot:     cacheRoot,
		thumbnailCacheMaxBytes: maxBytes,
	})
	browser.fileThumbnailProvider = provider
	return browser
}

func assertThumbnailHTTPStatus(t *testing.T, browser *Browser, assetURL string, want int) {
	t.Helper()
	handler := browser.ThumbnailAssetMiddleware(http.NotFoundHandler())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, assetURL, nil))
	if response.Code != want {
		t.Fatalf("asset %q returned %d, want %d", assetURL, response.Code, want)
	}
}

type blockingThumbnailProvider struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func (p *blockingThumbnailProvider) FileThumbnailData(ctx context.Context, _ FileThumbnailRequest) (fileThumbnailData, error) {
	p.calls.Add(1)
	p.once.Do(func() { close(p.started) })
	select {
	case <-ctx.Done():
		return fileThumbnailData{}, ctx.Err()
	case <-p.release:
	}
	return fileThumbnailData{JPEG: thumbnailJPEGForLabel("blocked"), Representation: fileThumbnailRepresentationThumbnail, Width: 2, Height: 1}, nil
}
