package fsbrowser

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestListFileIconsDedupesAndCachesFileKeys(t *testing.T) {
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,abc"}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileIconProvider = provider

	icons := browser.ListFileIcons([]FileIconRequest{
		{Key: "file:txt", Path: "/tmp/a.txt", Extension: "txt"},
		{Key: "FILE:TXT", Path: "/tmp/b.txt", Extension: "txt"},
		{Key: "file:md", Path: "/tmp/readme.md", Extension: "md"},
	})

	if len(icons) != 2 {
		t.Fatalf("expected 2 deduped icons, got %d: %#v", len(icons), icons)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected 2 provider calls, got %d", len(provider.requests))
	}
	if icons[0].DataURL != provider.dataURL || icons[1].DataURL != provider.dataURL {
		t.Fatalf("expected provider data URLs, got %#v", icons)
	}

	cached := browser.ListFileIcons([]FileIconRequest{
		{Key: "file:txt", Path: "/tmp/c.txt", Extension: "txt"},
		{Key: "file:md", Path: "/tmp/notes.md", Extension: "md"},
	})
	if len(cached) != 2 {
		t.Fatalf("expected 2 cached icons, got %d", len(cached))
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected cached icons to avoid provider calls, got %d calls", len(provider.requests))
	}
}

func TestFileIconCacheEvictsByEntryCountAndTouchesHits(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	for index := 0; index < fileIconCacheMaxEntries; index++ {
		key := fmt.Sprintf("file:%d", index)
		browser.cacheFileIcon(key, FileIcon{Key: key, DataURL: "data:image/png;base64,x"})
	}
	if _, ok := browser.fileIconLRU.get("file:0"); !ok {
		t.Fatal("expected oldest entry before touch")
	}
	browser.cacheFileIcon("file:overflow", FileIcon{Key: "file:overflow", DataURL: "data:image/png;base64,x"})
	if _, ok := browser.fileIconLRU.items["file:1"]; ok {
		t.Fatal("expected untouched least-recent entry eviction")
	}
	if _, ok := browser.fileIconLRU.items["file:0"]; !ok {
		t.Fatal("touched entry was evicted")
	}
	if len(browser.fileIconLRU.items) != fileIconCacheMaxEntries {
		t.Fatalf("unexpected cache size: %d", len(browser.fileIconLRU.items))
	}
}

func TestFileIconCacheRejectsEmptyErrorAndOversizedValues(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	browser.cacheFileIcon("empty", FileIcon{Key: "empty"})
	browser.cacheFileIcon("error", FileIcon{Key: "error", DataURL: "value", Error: "failed"})
	browser.cacheFileIcon("large", FileIcon{Key: "large", DataURL: strings.Repeat("x", fileIconCacheMaxBytes+1)})
	if len(browser.fileIconLRU.items) != 0 || browser.fileIconLRU.bytes != 0 {
		t.Fatalf("invalid icons were cached: %#v", browser.fileIconLRU.items)
	}
}

func TestListFileIconsCachesPathSpecificFolderIconsSeparately(t *testing.T) {
	firstDir := t.TempDir()
	secondDir := t.TempDir()
	firstKey := folderPathIconKey(firstDir)
	secondKey := folderPathIconKey(secondDir)
	provider := &recordingFileIconProvider{dataURLByKey: map[string]string{
		firstKey:  "data:image/png;base64,first-folder",
		secondKey: "data:image/png;base64,second-folder",
	}}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileIconProvider = provider

	icons := browser.ListFileIcons([]FileIconRequest{
		{Key: firstKey, Path: firstDir, IsDir: true},
		{Key: secondKey, Path: secondDir, IsDir: true},
	})

	if len(icons) != 2 {
		t.Fatalf("expected two folder icons, got %d: %#v", len(icons), icons)
	}
	if icons[0].DataURL != "data:image/png;base64,first-folder" || icons[1].DataURL != "data:image/png;base64,second-folder" {
		t.Fatalf("expected path-specific folder icons, got %#v", icons)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected provider to receive both folder paths, got %#v", provider.requests)
	}

	cached := browser.ListFileIcons([]FileIconRequest{
		{Key: firstKey, Path: firstDir, IsDir: true},
		{Key: secondKey, Path: secondDir, IsDir: true},
	})
	if len(cached) != 2 || cached[0].DataURL != "data:image/png;base64,first-folder" || cached[1].DataURL != "data:image/png;base64,second-folder" {
		t.Fatalf("expected cached path-specific folder icons, got %#v", cached)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected cached folder icons to avoid provider calls, got %#v", provider.requests)
	}

	provider.dataURLByKey[firstKey] = "data:image/png;base64,first-folder-refreshed"
	refreshed := browser.ListFileIcons([]FileIconRequest{{Key: firstKey, Path: firstDir, IsDir: true, Refresh: true}})
	if len(refreshed) != 1 || refreshed[0].DataURL != "data:image/png;base64,first-folder-refreshed" {
		t.Fatalf("expected refresh to replace only requested folder key, got %#v", refreshed)
	}
	secondCached := browser.ListFileIcons([]FileIconRequest{{Key: secondKey, Path: secondDir, IsDir: true}})
	if len(secondCached) != 1 || secondCached[0].DataURL != "data:image/png;base64,second-folder" {
		t.Fatalf("expected second folder cache to remain unchanged, got %#v", secondCached)
	}
	if len(provider.requests) != 3 {
		t.Fatalf("expected one provider call for refreshed folder key, got %#v", provider.requests)
	}
}

func TestListFileIconsRefreshesAndReplacesCachedIcon(t *testing.T) {
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,old"}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileIconProvider = provider

	initial := browser.ListFileIcons([]FileIconRequest{{Key: "file:toml", Path: "/tmp/old.toml", Extension: "toml"}})
	provider.dataURL = "data:image/png;base64,new"
	refreshed := browser.ListFileIcons([]FileIconRequest{{Key: "file:toml", Path: "/tmp/current.toml", Extension: "toml", Refresh: true}})
	cached := browser.ListFileIcons([]FileIconRequest{{Key: "file:toml", Path: "/tmp/later.toml", Extension: "toml"}})

	if len(provider.requests) != 2 {
		t.Fatalf("expected refresh to bypass the cache once, got %d provider calls", len(provider.requests))
	}
	if initial[0].DataURL != "data:image/png;base64,old" || refreshed[0].DataURL != "data:image/png;base64,new" {
		t.Fatalf("unexpected initial/refreshed icons: %#v %#v", initial, refreshed)
	}
	if cached[0].DataURL != "data:image/png;base64,new" {
		t.Fatalf("expected refreshed icon to replace the cached value, got %#v", cached)
	}
}

func TestListFileIconsUsesOpenWithAffinityApplicationIcon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	mustWriteFile(t, path, []byte("{}"))
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		contentTypes: []string{"public.json"},
		applicationByID: map[string]nativeOpenWithApplication{
			"affinity.app": {
				ApplicationID: "affinity.app",
				Name:          "Affinity App",
				IconDataURL:   "data:image/png;base64,affinity",
			},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"public.json": "affinity.app"}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith

	icons := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: path, Extension: "json"}})

	if len(icons) != 1 || icons[0].DataURL != "data:image/png;base64,affinity" || icons[0].Error != "" {
		t.Fatalf("expected affinity icon, got %#v", icons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("native file icon provider should not be called when affinity icon is available, got %#v", provider.requests)
	}
	if openWith.contentCalls != 1 || store.listCalls != 1 || len(store.lookups) != 0 {
		t.Fatalf("expected one batch affinity snapshot and one exact content type lookup, contentCalls=%d listCalls=%d lookups=%v", openWith.contentCalls, store.listCalls, store.lookups)
	}
}

func TestListFileIconsUsesSavedAffinityIconForArchiveExtension(t *testing.T) {
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		extensionTypes: map[string]OpenWithContentTypeInfo{
			"json": {Identifier: "public.json"},
		},
		applicationByID: map[string]nativeOpenWithApplication{
			"affinity.app": {
				ApplicationID: "affinity.app",
				Name:          "Affinity App",
				IconDataURL:   "data:image/png;base64,affinity",
			},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"public.json": "affinity.app"}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith
	request := FileIconRequest{
		Key:       "file:json:archive",
		Path:      archiveVirtualPath("archive-1", "file.json"),
		Extension: "json",
	}

	icons := browser.ListFileIcons([]FileIconRequest{request})
	cached := browser.ListFileIcons([]FileIconRequest{request})

	if len(icons) != 1 || icons[0].DataURL != "data:image/png;base64,affinity" || icons[0].Error != "" {
		t.Fatalf("expected archive affinity icon, got %#v", icons)
	}
	if len(cached) != 1 || cached[0].DataURL != icons[0].DataURL {
		t.Fatalf("expected cached archive affinity icon, got %#v", cached)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("native path icon provider should not receive archive virtual paths, got %#v", provider.requests)
	}
	if len(provider.extensionRequests) != 0 {
		t.Fatalf("extension fallback should not run when an archive affinity icon is available, got %v", provider.extensionRequests)
	}
	if store.listCalls != 2 || len(store.lookups) != 0 {
		t.Fatalf("expected one affinity snapshot per request batch without per-entry lookups, listCalls=%d lookups=%v", store.listCalls, store.lookups)
	}
}

func TestListFileIconsUsesSavedAffinityIconForArchiveExtensionInSandbox(t *testing.T) {
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		extensionTypes: map[string]OpenWithContentTypeInfo{
			"json": {Identifier: "public.json"},
		},
		applicationByID: map[string]nativeOpenWithApplication{
			"affinity.app": {
				ApplicationID: "affinity.app",
				Name:          "Affinity App",
				IconDataURL:   "data:image/png;base64,affinity",
			},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"public.json": "affinity.app"}}
	policy, err := NewSandboxFilesystemPolicy(t.TempDir())
	if err != nil {
		t.Fatalf("create sandbox policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:         policy,
		OpenWithAffinityStore: store,
	})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith
	request := FileIconRequest{
		Key:       "file:json:archive",
		Path:      archiveVirtualPath("archive-1", "file.json"),
		Extension: "json",
	}

	icons := browser.ListFileIcons([]FileIconRequest{request})

	if len(icons) != 1 || icons[0].DataURL != "data:image/png;base64,affinity" || icons[0].Error != "" {
		t.Fatalf("expected sandboxed archive affinity icon, got %#v", icons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("native path icon provider should not receive archive virtual paths, got %#v", provider.requests)
	}
	if len(provider.extensionRequests) != 0 {
		t.Fatalf("extension fallback should not run when a sandboxed archive affinity icon is available, got %v", provider.extensionRequests)
	}
	if store.listCalls != 1 || len(store.lookups) != 0 {
		t.Fatalf("expected one affinity snapshot without per-entry lookups, listCalls=%d lookups=%v", store.listCalls, store.lookups)
	}
	if len(openWith.contentPaths) != 0 || openWith.contentCalls != 0 {
		t.Fatalf("archive icon resolution should not inspect native paths, paths=%v calls=%d", openWith.contentPaths, openWith.contentCalls)
	}
}

func TestListFileIconsUsesExtensionIconForArchiveWithoutSavedAffinityInSandbox(t *testing.T) {
	provider := &recordingFileIconProvider{extensionDataURL: "data:image/png;base64,extension"}
	openWith := &fakeOpenWithProvider{
		extensionTypes: map[string]OpenWithContentTypeInfo{
			"json": {Identifier: "public.json"},
		},
		applicationByID: map[string]nativeOpenWithApplication{},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{}}
	policy, err := NewSandboxFilesystemPolicy(t.TempDir())
	if err != nil {
		t.Fatalf("create sandbox policy: %v", err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, OpenWithAffinityStore: store})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith

	icons := browser.ListFileIcons([]FileIconRequest{{
		Key:       "file:json:archive",
		Path:      archiveVirtualPath("archive-1", "file.json"),
		Extension: "json",
	}})

	if len(icons) != 1 || icons[0].DataURL != "data:image/png;base64,extension" || icons[0].Error != "" {
		t.Fatalf("expected extension-derived archive icon, got %#v", icons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("native path icon provider should not receive archive virtual paths, got %#v", provider.requests)
	}
	if len(provider.extensionRequests) != 1 || provider.extensionRequests[0] != "json" {
		t.Fatalf("expected one extension-only icon request, got %v", provider.extensionRequests)
	}
	if store.listCalls != 1 || len(store.lookups) != 0 {
		t.Fatalf("expected one affinity snapshot without per-entry lookups, listCalls=%d lookups=%v", store.listCalls, store.lookups)
	}
}

func TestListFileIconsKeepsGenericArchiveFallbackWhenExtensionIconUnavailable(t *testing.T) {
	provider := &recordingFileIconProvider{extensionErr: errors.New("extension icon unavailable")}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	browser.fileIconProvider = provider

	icons := browser.ListFileIcons([]FileIconRequest{{
		Key:       "file:toml:archive",
		Path:      archiveVirtualPath("archive-1", "config.toml"),
		Extension: "toml",
	}})

	if len(icons) != 1 || icons[0].DataURL != "" || icons[0].Error == "" {
		t.Fatalf("expected generic archive fallback, got %#v", icons)
	}
	if len(provider.requests) != 0 || len(provider.extensionRequests) != 1 || provider.extensionRequests[0] != "toml" {
		t.Fatalf("unexpected archive icon requests: paths=%#v extensions=%v", provider.requests, provider.extensionRequests)
	}
}

func TestListDirectoryUsesPurePathDistinctAffinityCandidateKeys(t *testing.T) {
	dir := t.TempDir()
	alphaPath := filepath.Join(dir, "alpha.conf")
	betaPath := filepath.Join(dir, "beta.conf")
	gammaPath := filepath.Join(dir, "gamma.conf")
	mustWriteFile(t, alphaPath, []byte("alpha"))
	mustWriteFile(t, betaPath, []byte("beta"))
	mustWriteFile(t, gammaPath, []byte("gamma"))
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		contentTypeByPath: map[string]string{
			alphaPath: "com.example.alpha",
			betaPath:  "com.example.beta",
			gammaPath: "com.example.gamma",
		},
		applicationByID: map[string]nativeOpenWithApplication{
			"alpha.app": {ApplicationID: "alpha.app", Name: "Alpha", IconDataURL: "data:image/png;base64,alpha"},
			"beta.app":  {ApplicationID: "beta.app", Name: "Beta", IconDataURL: "data:image/png;base64,beta"},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{
		"com.example.alpha": "alpha.app",
		"com.example.beta":  "beta.app",
	}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith

	listing := browser.ListDirectory(dir, "name", "asc")
	if store.listCalls != 1 {
		t.Fatalf("expected one affinity snapshot for the directory listing, got %d", store.listCalls)
	}
	if len(store.lookups) != 0 {
		t.Fatalf("expected listing to use its affinity snapshot, got per-entry lookups %v", store.lookups)
	}
	if openWith.contentCalls != 0 || len(openWith.applicationCalls) != 0 {
		t.Fatalf("directory listing performed path-dependent affinity work: content=%d applications=%v", openWith.contentCalls, openWith.applicationCalls)
	}
	alpha := entryByName(t, listing, "alpha.conf")
	beta := entryByName(t, listing, "beta.conf")
	gamma := entryByName(t, listing, "gamma.conf")

	if alpha.IconKey == beta.IconKey || alpha.IconKey == gamma.IconKey || beta.IconKey == gamma.IconKey {
		t.Fatalf("expected affinity-specific files to have distinct icon keys, got alpha=%q beta=%q gamma=%q", alpha.IconKey, beta.IconKey, gamma.IconKey)
	}
	if !strings.HasPrefix(alpha.IconKey, "file:conf:candidate:") || !strings.HasPrefix(beta.IconKey, "file:conf:candidate:") {
		t.Fatalf("expected affinity candidate keys, got alpha=%q beta=%q", alpha.IconKey, beta.IconKey)
	}
	if !strings.HasPrefix(gamma.IconKey, "file:conf:candidate:") {
		t.Fatalf("expected all regular files to use cheap candidates while any affinity exists, got %q", gamma.IconKey)
	}
	for _, key := range []string{alpha.IconKey, beta.IconKey, gamma.IconKey} {
		if strings.Contains(key, dir) || strings.Contains(key, "alpha.conf") || strings.Contains(key, "beta.conf") || strings.Contains(key, "gamma.conf") {
			t.Fatalf("candidate key exposed raw path text: %q", key)
		}
	}

	icons := browser.ListFileIcons([]FileIconRequest{
		{Key: alpha.IconKey, Path: alphaPath, Extension: "conf"},
		{Key: beta.IconKey, Path: betaPath, Extension: "conf"},
		{Key: gamma.IconKey, Path: gammaPath, Extension: "conf"},
	})
	iconsByKey := map[string]FileIcon{}
	for _, icon := range icons {
		iconsByKey[icon.Key] = icon
	}
	if iconsByKey[alpha.IconKey].DataURL != "data:image/png;base64,alpha" {
		t.Fatalf("expected alpha affinity icon, got %#v", iconsByKey[alpha.IconKey])
	}
	if iconsByKey[beta.IconKey].DataURL != "data:image/png;base64,beta" {
		t.Fatalf("expected beta affinity icon, got %#v", iconsByKey[beta.IconKey])
	}
	if iconsByKey[gamma.IconKey].DataURL != "data:image/png;base64,native" {
		t.Fatalf("expected gamma native icon, got %#v", iconsByKey[gamma.IconKey])
	}
	if len(provider.requests) != 1 || provider.requests[0].Path != gammaPath {
		t.Fatalf("expected native provider only for no-affinity file, got %#v", provider.requests)
	}
	if store.listCalls != 2 || len(store.lookups) != 0 || openWith.contentCalls != 3 {
		t.Fatalf("expected one listing and one visible-batch snapshot with exact lookup only for visible requests, listCalls=%d lookups=%v contentCalls=%d", store.listCalls, store.lookups, openWith.contentCalls)
	}
}

func TestAffinityCandidateFileIconKeysAreDeterministicAndPathDistinct(t *testing.T) {
	first := affinityCandidateFileIconKey("file:txt", "/mounted/share/alpha.txt")
	if again := affinityCandidateFileIconKey("file:txt", "/mounted/share/alpha.txt"); again != first {
		t.Fatalf("candidate key is not deterministic: first=%q again=%q", first, again)
	}
	second := affinityCandidateFileIconKey("file:txt", "/mounted/share/beta.txt")
	if first == second {
		t.Fatalf("path-distinct files shared a candidate key: %q", first)
	}
	if strings.Contains(first, "/mounted/share") || strings.Contains(first, "alpha.txt") {
		t.Fatalf("candidate key exposed raw path text: %q", first)
	}
	if base, ok := affinityCandidateFileIconBaseKey(first); !ok || base != "file:txt" {
		t.Fatalf("candidate key did not recover its ordinary base: base=%q ok=%v", base, ok)
	}
}

func TestListFileIconsReusesResolvedActualAffinityAndFallbackIcons(t *testing.T) {
	dir := t.TempDir()
	alphaPath := filepath.Join(dir, "alpha.conf")
	betaPath := filepath.Join(dir, "beta.conf")
	gammaPath := filepath.Join(dir, "gamma.conf")
	deltaPath := filepath.Join(dir, "delta.conf")
	for _, path := range []string{alphaPath, betaPath, gammaPath, deltaPath} {
		mustWriteFile(t, path, []byte(path))
	}
	openWith := &fakeOpenWithProvider{
		contentTypeByPath: map[string]string{
			alphaPath: "com.example.shared",
			betaPath:  "com.example.shared",
			gammaPath: "com.example.unmatched",
			deltaPath: "com.example.unmatched",
		},
		applicationByID: map[string]nativeOpenWithApplication{
			"shared.app": {ApplicationID: "shared.app", IconDataURL: "data:image/png;base64,shared"},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"com.example.shared": "shared.app"}}
	native := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.openWithProvider = openWith
	browser.fileIconProvider = native

	requests := []FileIconRequest{
		{Key: affinityCandidateFileIconKey("file:conf", alphaPath), Path: alphaPath, Extension: "conf"},
		{Key: affinityCandidateFileIconKey("file:conf", betaPath), Path: betaPath, Extension: "conf"},
		{Key: affinityCandidateFileIconKey("file:conf", gammaPath), Path: gammaPath, Extension: "conf"},
		{Key: affinityCandidateFileIconKey("file:conf", deltaPath), Path: deltaPath, Extension: "conf"},
	}
	icons := browser.ListFileIcons(requests)
	if len(icons) != 4 {
		t.Fatalf("expected four request-key aliases, got %#v", icons)
	}
	for index, icon := range icons {
		if icon.Key != requests[index].Key {
			t.Fatalf("result %d lost its request alias: got=%q want=%q", index, icon.Key, requests[index].Key)
		}
	}
	if icons[0].DataURL != "data:image/png;base64,shared" || icons[1].DataURL != icons[0].DataURL {
		t.Fatalf("expected shared affinity icon, got %#v", icons[:2])
	}
	if icons[2].DataURL != "data:image/png;base64,native" || icons[3].DataURL != icons[2].DataURL {
		t.Fatalf("expected shared ordinary fallback icon, got %#v", icons[2:])
	}
	if store.listCalls != 1 || len(store.lookups) != 0 || openWith.contentCalls != 4 {
		t.Fatalf("expected one snapshot and one exact type call per visible candidate, listCalls=%d lookups=%v contentCalls=%d", store.listCalls, store.lookups, openWith.contentCalls)
	}
	if len(openWith.applicationCalls) != 1 || len(native.requests) != 1 {
		t.Fatalf("actual-icon cache was not reused: applicationCalls=%v nativeRequests=%#v", openWith.applicationCalls, native.requests)
	}
	if len(browser.fileIconLRU.items) != 2 {
		t.Fatalf("expected only actual affinity and ordinary cache identities, got keys=%v", browser.fileIconLRU.items)
	}
}

func TestListDirectorySkipsContentTypesWhenAffinitySnapshotIsEmpty(t *testing.T) {
	dir := t.TempDir()
	mustWriteFile(t, filepath.Join(dir, "alpha.txt"), []byte("alpha"))
	mustWriteFile(t, filepath.Join(dir, "beta.json"), []byte("beta"))
	openWith := &fakeOpenWithProvider{contentTypes: []string{"public.plain-text"}}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.openWithProvider = openWith

	listing := browser.ListDirectory(dir, "name", "asc")
	if listing.Error != "" {
		t.Fatalf("expected directory listing, got error %q", listing.Error)
	}
	if store.listCalls != 1 {
		t.Fatalf("expected one affinity snapshot for the directory listing, got %d", store.listCalls)
	}
	if len(store.lookups) != 0 {
		t.Fatalf("expected no per-entry affinity lookups, got %v", store.lookups)
	}
	if openWith.contentCalls != 0 {
		t.Fatalf("expected empty affinities to skip content-type resolution, got %d calls", openWith.contentCalls)
	}
	if entryByName(t, listing, "alpha.txt").IconKey != "file:txt" {
		t.Fatalf("expected generic extension icon key for alpha.txt")
	}
	if entryByName(t, listing, "beta.json").IconKey != "file:json" {
		t.Fatalf("expected generic extension icon key for beta.json")
	}
}

func TestListDirectoryWithManyFilesPerformsNoExactAffinityProviderCalls(t *testing.T) {
	dir := t.TempDir()
	for index := 0; index < 3000; index++ {
		mustWriteFile(t, filepath.Join(dir, fmt.Sprintf("entry-%04d.txt", index)), []byte("x"))
	}
	openWith := &fakeOpenWithProvider{}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"public.plain-text": "text.app"}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.openWithProvider = openWith

	listing := browser.ListDirectory(dir, "name", "asc")
	if listing.Error != "" || listing.FileCount != 3000 {
		t.Fatalf("expected 3000-file listing, count=%d error=%q", listing.FileCount, listing.Error)
	}
	if store.listCalls != 1 || len(store.lookups) != 0 {
		t.Fatalf("expected one affinity snapshot and no per-file store lookup, listCalls=%d lookups=%v", store.listCalls, store.lookups)
	}
	if openWith.contentCalls != 0 || len(openWith.applicationCalls) != 0 {
		t.Fatalf("listing performed exact affinity provider calls: content=%d applications=%v", openWith.contentCalls, openWith.applicationCalls)
	}
}

func TestListFileIconsFallsBackWhenOpenWithAffinityIconUnavailable(t *testing.T) {
	tests := []struct {
		name           string
		contentTypes   []string
		applicationID  string
		applications   map[string]nativeOpenWithApplication
		lookupErr      error
		applicationErr error
	}{
		{name: "no affinity", contentTypes: []string{"public.json"}},
		{name: "unknown content type", contentTypes: []string{""}, applicationID: "affinity.app"},
		{name: "content type error", contentTypes: []string{"public.json"}, applicationID: "affinity.app", lookupErr: errors.New("preference unreadable")},
		{name: "missing application", contentTypes: []string{"public.json"}, applicationID: "missing.app"},
		{name: "application lookup error", contentTypes: []string{"public.json"}, applicationID: "affinity.app", applicationErr: errors.New("app lookup failed")},
		{name: "empty application icon", contentTypes: []string{"public.json"}, applicationID: "affinity.app", applications: map[string]nativeOpenWithApplication{
			"affinity.app": {ApplicationID: "affinity.app", Name: "Affinity App"},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app.json")
			mustWriteFile(t, path, []byte("{}"))
			provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
			applications := tt.applications
			if applications == nil {
				applications = map[string]nativeOpenWithApplication{}
			}
			openWith := &fakeOpenWithProvider{
				contentTypes:    tt.contentTypes,
				applicationByID: applications,
				applicationErr:  tt.applicationErr,
			}
			affinities := map[string]string{}
			if tt.applicationID != "" {
				affinities["public.json"] = tt.applicationID
			}
			store := &fakeOpenWithAffinityStore{byContentType: affinities, lookupErr: tt.lookupErr}
			browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
			browser.fileIconProvider = provider
			browser.openWithProvider = openWith

			icons := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: path, Extension: "json"}})

			if len(icons) != 1 || icons[0].DataURL != "data:image/png;base64,native" || icons[0].Error != "" {
				t.Fatalf("expected native fallback icon, got %#v", icons)
			}
			if len(provider.requests) != 1 {
				t.Fatalf("expected native file icon provider fallback, got %#v", provider.requests)
			}
		})
	}
}

func TestListFileIconsRefreshesCachedNativeIconAfterOpenWithAffinitySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	mustWriteFile(t, path, []byte("{}"))
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		contentTypes: []string{"public.json"},
		applicationByID: map[string]nativeOpenWithApplication{
			"affinity.app": {
				ApplicationID: "affinity.app",
				Name:          "Affinity App",
				IconDataURL:   "data:image/png;base64,affinity",
			},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.fileIconProvider = provider
	browser.openWithProvider = openWith

	initial := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: path, Extension: "json"}})
	store.byContentType["public.json"] = "affinity.app"
	refreshed := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: path, Extension: "json", Refresh: true}})
	cached := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: path, Extension: "json"}})

	if initial[0].DataURL != "data:image/png;base64,native" {
		t.Fatalf("expected initial native icon, got %#v", initial)
	}
	if refreshed[0].DataURL != "data:image/png;base64,affinity" {
		t.Fatalf("expected refreshed affinity icon, got %#v", refreshed)
	}
	if cached[0].DataURL != "data:image/png;base64,affinity" {
		t.Fatalf("expected affinity icon to replace cached native icon, got %#v", cached)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("expected native provider only before affinity was saved, got %#v", provider.requests)
	}
}

func TestListFileIconsRefreshBypassesResolvedActualAffinityCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	mustWriteFile(t, path, []byte("{}"))
	request := FileIconRequest{
		Key:       affinityCandidateFileIconKey("file:json", path),
		Path:      path,
		Extension: "json",
	}
	openWith := &fakeOpenWithProvider{
		contentTypeByPath: map[string]string{path: "public.json"},
		applicationByID: map[string]nativeOpenWithApplication{
			"affinity.app": {ApplicationID: "affinity.app", IconDataURL: "data:image/png;base64,old"},
		},
	}
	store := &fakeOpenWithAffinityStore{byContentType: map[string]string{"public.json": "affinity.app"}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.openWithProvider = openWith

	initial := browser.ListFileIcons([]FileIconRequest{request})
	openWith.applicationByID["affinity.app"] = nativeOpenWithApplication{
		ApplicationID: "affinity.app",
		IconDataURL:   "data:image/png;base64,new",
	}
	request.Refresh = true
	refreshed := browser.ListFileIcons([]FileIconRequest{request})
	request.Refresh = false
	cached := browser.ListFileIcons([]FileIconRequest{request})

	if initial[0].DataURL != "data:image/png;base64,old" || refreshed[0].DataURL != "data:image/png;base64,new" || cached[0].DataURL != "data:image/png;base64,new" {
		t.Fatalf("refresh did not replace the resolved actual affinity cache: initial=%#v refreshed=%#v cached=%#v", initial, refreshed, cached)
	}
	if len(openWith.applicationCalls) != 2 {
		t.Fatalf("expected initial and refresh application resolutions with cached reuse afterward, calls=%v", openWith.applicationCalls)
	}
}

func TestOpenFileWithOtherApplicationSavedAffinityClearsCachedFileIcons(t *testing.T) {
	browser, path, openWith, store := openWithTestBrowser(t)
	fileIcons := &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	browser.fileIconProvider = fileIcons
	store.byContentType = map[string]string{}
	openWith.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Affinity.app"}}
	openWith.validated = nativeOpenWithApplication{ApplicationID: "affinity.app", Name: "Affinity", Path: "/Applications/Affinity.app"}
	openWith.applicationByID["affinity.app"] = nativeOpenWithApplication{
		ApplicationID: "affinity.app",
		Name:          "Affinity",
		IconDataURL:   "data:image/png;base64,affinity",
	}

	initial := browser.ListFileIcons([]FileIconRequest{{Key: "file:txt", Path: path, Extension: "txt"}})
	action := browser.OpenFileWithOtherApplication(path)
	afterSave := browser.ListFileIcons([]FileIconRequest{{Key: "file:txt", Path: path, Extension: "txt"}})

	if initial[0].DataURL != "data:image/png;base64,native" {
		t.Fatalf("expected initial native icon, got %#v", initial)
	}
	if !action.AffinitySaved {
		t.Fatalf("expected affinity save to succeed: %#v", action)
	}
	if afterSave[0].DataURL != "data:image/png;base64,affinity" {
		t.Fatalf("expected saved affinity to clear cached native icon, got %#v", afterSave)
	}
	if len(fileIcons.requests) != 1 {
		t.Fatalf("expected native provider only before affinity save, got %#v", fileIcons.requests)
	}
}

func TestListFileIconsPolicyRejectionsDoNotUseOpenWithAffinity(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:         NewNormalFilesystemPolicy(),
		OpenWithAffinityStore: &fakeOpenWithAffinityStore{applicationID: "affinity.app"},
	})
	browser.fileIconProvider = &recordingFileIconProvider{dataURL: "data:image/png;base64,native"}
	openWith := &fakeOpenWithProvider{
		contentTypes:    []string{"public.json"},
		applicationByID: map[string]nativeOpenWithApplication{"affinity.app": {ApplicationID: "affinity.app", IconDataURL: "data:image/png;base64,affinity"}},
	}
	browser.openWithProvider = openWith

	icons := browser.ListFileIcons([]FileIconRequest{{Key: "file:json", Path: "rizek://archive/archive-1/file.json", Extension: "json"}})

	if len(icons) != 1 || icons[0].Error == "" {
		t.Fatalf("expected archive icon rejection, got %#v", icons)
	}
	if openWith.contentCalls != 0 {
		t.Fatalf("policy rejection should not call Open With provider, got %d calls", openWith.contentCalls)
	}
}

func TestListFileIconsKeepsPathSpecificAccessDeniedFolderKeys(t *testing.T) {
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,abc"}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileIconProvider = provider

	firstPath := "/tmp/denied-a"
	secondPath := "/tmp/denied-b"
	firstKey := accessDeniedFolderIconKey(firstPath)
	secondKey := accessDeniedFolderIconKey(secondPath)

	icons := browser.ListFileIcons([]FileIconRequest{
		{Key: firstKey, Path: firstPath, IsDir: true},
		{Key: secondKey, Path: secondPath, IsDir: true},
	})

	if len(icons) != 2 {
		t.Fatalf("expected 2 path-specific icons, got %d: %#v", len(icons), icons)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected provider to receive both denied folder paths, got %#v", provider.requests)
	}
	if provider.requests[0].Path != firstPath || provider.requests[1].Path != secondPath {
		t.Fatalf("unexpected provider request paths: %#v", provider.requests)
	}
}

func TestPackageIconKeyKeepsVirtualDirectoriesShared(t *testing.T) {
	remote := FileEntry{
		Path:         encodeRemotePath("session-1", "/docs"),
		IsDir:        true,
		Kind:         string(FileKindDirectory),
		LocationKind: string(LocationKindRemote),
	}
	archive := FileEntry{
		Path:         archiveVirtualPath("archive-1", "docs"),
		IsDir:        true,
		Kind:         string(FileKindDirectory),
		LocationKind: string(LocationKindArchive),
	}

	if got := iconKeyForEntry(remote); got != folderIconKey {
		t.Fatalf("expected remote directory helper key %q, got %q", folderIconKey, got)
	}
	if got := iconKeyForEntry(archive); got != folderIconKey {
		t.Fatalf("expected archive directory helper key %q, got %q", folderIconKey, got)
	}
}

func TestArchiveFileEntryUsesArchiveScopedFileIconKey(t *testing.T) {
	entry := archiveFileEntry("archive-1", &archiveBrowseNode{
		Name: "report.JSON",
		Path: "report.JSON",
		Kind: FileKindRegular,
	})

	if entry.IconKey != "file:json:archive" {
		t.Fatalf("expected archive-scoped extension icon key, got %q", entry.IconKey)
	}
}

func TestListFileIconsToleratesProviderErrors(t *testing.T) {
	provider := &recordingFileIconProvider{err: errors.New("icon unavailable")}
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileIconProvider = provider

	icons := browser.ListFileIcons([]FileIconRequest{{Key: "file:bin", Path: "/tmp/a.bin", Extension: "bin"}})

	if len(icons) != 1 {
		t.Fatalf("expected one icon result, got %d", len(icons))
	}
	if icons[0].Key != "file:bin" {
		t.Fatalf("expected normalized key file:bin, got %q", icons[0].Key)
	}
	if icons[0].DataURL != "" {
		t.Fatalf("expected empty data URL on provider error, got %q", icons[0].DataURL)
	}
	if icons[0].Error == "" {
		t.Fatal("expected provider error to be returned")
	}

	provider.err = nil
	provider.dataURL = "data:image/png;base64,recovered"
	recovered := browser.ListFileIcons([]FileIconRequest{{Key: "file:bin", Path: "/tmp/a.bin", Extension: "bin"}})
	if len(recovered) != 1 || recovered[0].DataURL != "data:image/png;base64,recovered" || recovered[0].Error != "" {
		t.Fatalf("expected provider recovery because errors are not cached, got %#v", recovered)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected provider to be called again after an error, got %#v", provider.requests)
	}
}

func TestListFileIconsSandboxRejectsOutsideRootAndSymlinkEscapeWithoutCachingDenial(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	allowed := filepath.Join(root, "allowed.txt")
	mustWriteFile(t, allowed, []byte("allowed"))
	allowedDir := filepath.Join(root, "allowed-dir")
	mustMkdir(t, allowedDir)
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	outsideDir := filepath.Join(outside, "outside-dir")
	mustMkdir(t, outsideDir)
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	dirLink := filepath.Join(root, "outside-dir-link")
	mustSymlink(t, outsideDir, dirLink)
	provider := &recordingFileIconProvider{dataURL: "data:image/png;base64,abc"}
	browser := newSandboxBrowser(t, root)
	browser.fileIconProvider = provider
	openWith := &fakeOpenWithProvider{contentTypes: []string{"public.plain-text"}}
	browser.openWithProvider = openWith
	browser.openWithAffinityStore = &fakeOpenWithAffinityStore{applicationID: "affinity.app"}

	outsideIcons := browser.ListFileIcons([]FileIconRequest{{Key: "file:txt", Path: outsideFile, Extension: "txt"}})
	if len(outsideIcons) != 1 || outsideIcons[0].Error == "" {
		t.Fatalf("expected outside icon rejection, got %#v", outsideIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for outside path, got %#v", provider.requests)
	}
	if openWith.contentCalls != 0 {
		t.Fatalf("expected Open With provider not to be called for outside path, got %d calls", openWith.contentCalls)
	}

	outsideDirIcons := browser.ListFileIcons([]FileIconRequest{{Key: folderPathIconKey(outsideDir), Path: outsideDir, IsDir: true}})
	if len(outsideDirIcons) != 1 || outsideDirIcons[0].Error == "" {
		t.Fatalf("expected outside folder icon rejection, got %#v", outsideDirIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for outside folder path, got %#v", provider.requests)
	}

	linkIcons := browser.ListFileIcons([]FileIconRequest{{Key: "file:txt", Path: link, Extension: "txt"}})
	if len(linkIcons) != 1 || linkIcons[0].Error == "" {
		t.Fatalf("expected symlink escape icon rejection, got %#v", linkIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for symlink escape, got %#v", provider.requests)
	}
	if openWith.contentCalls != 0 {
		t.Fatalf("expected Open With provider not to be called for symlink escape, got %d calls", openWith.contentCalls)
	}

	dirLinkIcons := browser.ListFileIcons([]FileIconRequest{{Key: folderPathIconKey(dirLink), Path: dirLink, IsDir: true}})
	if len(dirLinkIcons) != 1 || dirLinkIcons[0].Error == "" {
		t.Fatalf("expected symlink escape folder icon rejection, got %#v", dirLinkIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for symlink escape folder, got %#v", provider.requests)
	}

	allowedIcons := browser.ListFileIcons([]FileIconRequest{{Key: "file:txt", Path: allowed, Extension: "txt"}})
	if len(allowedIcons) != 1 || allowedIcons[0].Error == "" || allowedIcons[0].DataURL != "" {
		t.Fatalf("expected sandbox native icon lookup to stay disabled for allowed paths, got %#v", allowedIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called in sandbox mode, got %d provider calls", len(provider.requests))
	}
	if openWith.contentCalls != 0 {
		t.Fatalf("expected Open With provider not to be called in sandbox mode, got %d calls", openWith.contentCalls)
	}

	allowedDirIcons := browser.ListFileIcons([]FileIconRequest{{Key: folderPathIconKey(allowedDir), Path: allowedDir, IsDir: true}})
	if len(allowedDirIcons) != 1 || allowedDirIcons[0].Error == "" || allowedDirIcons[0].DataURL != "" {
		t.Fatalf("expected sandbox native folder icon lookup to stay disabled for allowed paths, got %#v", allowedDirIcons)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called in sandbox mode for folder, got %d provider calls", len(provider.requests))
	}
}

type recordingFileIconProvider struct {
	dataURL           string
	dataURLByKey      map[string]string
	err               error
	requests          []FileIconRequest
	extensionDataURL  string
	extensionErr      error
	extensionRequests []string
}

func (p *recordingFileIconProvider) FileIconDataURLForExtension(extension string) (string, error) {
	p.extensionRequests = append(p.extensionRequests, extension)
	if p.extensionErr != nil {
		return "", p.extensionErr
	}
	return p.extensionDataURL, nil
}

func (p *recordingFileIconProvider) FileIconDataURL(request FileIconRequest) (string, error) {
	p.requests = append(p.requests, request)
	if p.err != nil {
		return "", p.err
	}
	if p.dataURLByKey != nil {
		return p.dataURLByKey[request.Key], nil
	}
	return p.dataURL, nil
}
