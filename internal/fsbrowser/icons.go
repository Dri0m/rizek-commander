package fsbrowser

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	fileIconCacheMaxEntries = 4096
	fileIconCacheMaxBytes   = 32 * 1024 * 1024
)

type fileIconCacheEntry struct {
	key  string
	icon FileIcon
	size int
}

type openWithAffinitySnapshot map[string]string

type fileIconLRU struct {
	items      map[string]*list.Element
	lru        *list.List
	bytes      int
	maxEntries int
	maxBytes   int64
}

const (
	parentIconKey      = "parent"
	folderIconKey      = "folder"
	genericFileIconKey = "file:generic"
)

type fileIconProvider interface {
	FileIconDataURL(request FileIconRequest) (string, error)
	FileIconDataURLForExtension(extension string) (string, error)
}

type emptyFileIconProvider struct{}

func (emptyFileIconProvider) FileIconDataURL(FileIconRequest) (string, error) {
	return "", nil
}

func (emptyFileIconProvider) FileIconDataURLForExtension(string) (string, error) {
	return "", nil
}

func newFileIconLRU() *fileIconLRU {
	return newFileIconLRUWithLimits(fileIconCacheMaxEntries, fileIconCacheMaxBytes)
}

func newFileIconLRUWithLimits(maxEntries int, maxBytes int64) *fileIconLRU {
	if maxEntries <= 0 {
		maxEntries = fileIconCacheMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = fileIconCacheMaxBytes
	}
	return &fileIconLRU{items: make(map[string]*list.Element), lru: list.New(), maxEntries: maxEntries, maxBytes: maxBytes}
}

func (c *fileIconLRU) get(key string) (FileIcon, bool) {
	element, ok := c.items[key]
	if !ok {
		return FileIcon{}, false
	}
	c.lru.MoveToFront(element)
	return element.Value.(fileIconCacheEntry).icon, true
}

func (c *fileIconLRU) put(key string, icon FileIcon) []string {
	if icon.Error != "" || icon.DataURL == "" {
		return nil
	}
	size := len(icon.DataURL)
	if int64(size) > c.maxBytes {
		return nil
	}
	evicted := []string{}
	if element, ok := c.items[key]; ok {
		old := element.Value.(fileIconCacheEntry)
		c.bytes -= old.size
		element.Value = fileIconCacheEntry{key: key, icon: icon, size: size}
		c.bytes += size
		c.lru.MoveToFront(element)
	} else {
		element := c.lru.PushFront(fileIconCacheEntry{key: key, icon: icon, size: size})
		c.items[key] = element
		c.bytes += size
	}
	for len(c.items) > c.maxEntries || int64(c.bytes) > c.maxBytes {
		element := c.lru.Back()
		entry := element.Value.(fileIconCacheEntry)
		delete(c.items, entry.key)
		evicted = append(evicted, entry.key)
		c.bytes -= entry.size
		c.lru.Remove(element)
	}
	return evicted
}

func (b *Browser) clearFileIconCache() {
	b.iconCacheMutex.Lock()
	defer b.iconCacheMutex.Unlock()
	if b.fileIconLRU == nil {
		b.fileIconLRU = newFileIconLRU()
		return
	}
	b.fileIconLRU = newFileIconLRUWithLimits(b.fileIconLRU.maxEntries, b.fileIconLRU.maxBytes)
}

func (b *Browser) ClearNativeIconCache() { b.clearFileIconCache() }

func (b *Browser) ListFileIcons(requests []FileIconRequest) []FileIcon {
	if len(requests) == 0 {
		return []FileIcon{}
	}

	affinities := b.snapshotOpenWithAffinities()
	b.iconCacheMutex.Lock()
	defer b.iconCacheMutex.Unlock()

	results := make([]FileIcon, 0, len(requests))
	seen := make(map[string]struct{}, len(requests))

	for _, request := range requests {
		request.Key = normalizeIconKey(request.Key)
		if request.Key == "" {
			continue
		}
		if _, ok := seen[request.Key]; ok {
			continue
		}
		seen[request.Key] = struct{}{}

		if IsArchivePath(request.Path) {
			if icon, ok := b.fileIconLRU.get(request.Key); ok && !request.Refresh {
				results = append(results, icon)
				continue
			}
			if isArchiveFileIconKey(request.Key) {
				if dataURL, ok := b.openWithAffinityIconDataURLForExtension(request.Extension, affinities); ok {
					icon := FileIcon{Key: request.Key, DataURL: dataURL}
					b.cacheFileIcon(request.Key, icon)
					results = append(results, icon)
					continue
				}
				if dataURL, err := b.fileIconProvider.FileIconDataURLForExtension(request.Extension); err == nil && strings.TrimSpace(dataURL) != "" {
					icon := FileIcon{Key: request.Key, DataURL: dataURL}
					b.cacheFileIcon(request.Key, icon)
					results = append(results, icon)
					continue
				}
			}
			results = append(results, FileIcon{
				Key:   request.Key,
				Error: "icon skipped: archive virtual paths use fallback icons",
			})
			continue
		}
		if err := b.fileOpsPolicy.CheckRead(request.Path); err != nil {
			results = append(results, FileIcon{
				Key:   request.Key,
				Error: err.Error(),
			})
			continue
		}
		if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
			results = append(results, FileIcon{
				Key:   request.Key,
				Error: "icon denied: native host path icon lookup is disabled in filesystem sandbox",
			})
			continue
		}

		actualKey, applicationID := b.visibleFileIconIdentity(request, affinities)
		if icon, ok := b.fileIconLRU.get(actualKey); ok && !request.Refresh {
			icon.Key = request.Key
			results = append(results, icon)
			continue
		}

		icon := FileIcon{Key: request.Key}
		if applicationID != "" {
			application, installed, err := b.openWithProvider.Application(applicationID)
			if err == nil && installed && strings.TrimSpace(application.IconDataURL) != "" {
				icon.DataURL = application.IconDataURL
				b.cacheFileIcon(actualKey, FileIcon{Key: actualKey, DataURL: icon.DataURL})
				results = append(results, icon)
				continue
			}
			actualKey = ordinaryFileIconBaseKey(request)
			if cached, ok := b.fileIconLRU.get(actualKey); ok && !request.Refresh {
				cached.Key = request.Key
				results = append(results, cached)
				continue
			}
		}

		providerRequest := request
		providerRequest.Key = actualKey
		dataURL, err := b.fileIconProvider.FileIconDataURL(providerRequest)
		if err != nil {
			icon.Error = err.Error()
			results = append(results, icon)
			continue
		} else {
			icon.DataURL = dataURL
		}

		b.cacheFileIcon(actualKey, FileIcon{Key: actualKey, DataURL: icon.DataURL})
		results = append(results, icon)
	}

	return results
}

func (b *Browser) cacheFileIcon(key string, icon FileIcon) {
	b.fileIconLRU.put(key, icon)
}

func (b *Browser) openWithAffinityIconDataURLForExtension(extension string, affinities openWithAffinitySnapshot) (string, bool) {
	if len(affinities) == 0 || b.openWithProvider == nil || strings.TrimSpace(extension) == "" {
		return "", false
	}
	info, err := b.openWithProvider.ContentTypeForExtension(extension)
	contentType := strings.TrimSpace(info.Identifier)
	if err != nil || contentType == "" {
		return "", false
	}
	applicationID := affinities[contentType]
	if applicationID == "" {
		return "", false
	}
	application, installed, err := b.openWithProvider.Application(applicationID)
	if err != nil || !installed || strings.TrimSpace(application.IconDataURL) == "" {
		return "", false
	}
	return application.IconDataURL, true
}

func (b *Browser) iconKeyForEntry(entry FileEntry) string {
	baseKey := iconKeyForEntry(entry)
	if baseKey == folderIconKey && entry.IsDir && !entry.IsParent {
		return folderPathIconKey(entry.Path)
	}
	if !isFileIconKey(baseKey) || b.fileOpsPolicy.Mode() == FilesystemModeSandbox || b.openWithAffinityStore == nil || b.openWithProvider == nil {
		return baseKey
	}
	if err := b.fileOpsPolicy.CheckRead(entry.Path); err != nil {
		return baseKey
	}
	contentType, err := b.openWithContentType(entry.Path)
	if err != nil || contentType == "" {
		return baseKey
	}
	applicationID, err := b.openWithAffinityStore.OpenWithAffinity(contentType)
	if err != nil || applicationID == "" {
		return baseKey
	}
	application, installed, err := b.openWithProvider.Application(applicationID)
	if err != nil || !installed || strings.TrimSpace(application.IconDataURL) == "" {
		return baseKey
	}
	return affinityFileIconKey(baseKey, contentType, applicationID)
}

func (b *Browser) snapshotOpenWithAffinities() openWithAffinitySnapshot {
	if b.openWithAffinityStore == nil || b.openWithProvider == nil {
		return nil
	}
	affinities, err := b.openWithAffinityStore.ListOpenWithAffinities()
	if err != nil || len(affinities) == 0 {
		return nil
	}
	snapshot := make(openWithAffinitySnapshot, len(affinities))
	for _, affinity := range affinities {
		contentType := strings.TrimSpace(affinity.ContentTypeIdentifier)
		applicationID := strings.TrimSpace(affinity.ApplicationBundleIdentifier)
		if contentType == "" || applicationID == "" {
			continue
		}
		if _, exists := snapshot[contentType]; !exists {
			snapshot[contentType] = applicationID
		}
	}
	if len(snapshot) == 0 {
		return nil
	}
	return snapshot
}

func (b *Browser) snapshotOrdinaryOpenWithAffinities() openWithAffinitySnapshot {
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return nil
	}
	return b.snapshotOpenWithAffinities()
}

func (b *Browser) iconKeyForEntryWithAffinities(entry FileEntry, affinities openWithAffinitySnapshot) string {
	baseKey := iconKeyForEntry(entry)
	if baseKey == folderIconKey && entry.IsDir && !entry.IsParent {
		return folderPathIconKey(entry.Path)
	}
	if !isFileIconKey(baseKey) || len(affinities) == 0 {
		return baseKey
	}
	return affinityCandidateFileIconKey(baseKey, entry.Path)
}

func (b *Browser) visibleFileIconIdentity(request FileIconRequest, affinities openWithAffinitySnapshot) (string, string) {
	baseKey := ordinaryFileIconBaseKey(request)
	if request.IsDir || !isFileIconKey(baseKey) || len(affinities) == 0 || b.openWithProvider == nil {
		return baseKey, ""
	}
	contentType, err := b.openWithContentType(request.Path)
	if err != nil || contentType == "" {
		return baseKey, ""
	}
	applicationID := affinities[contentType]
	if applicationID == "" {
		return baseKey, ""
	}
	return affinityFileIconKey(baseKey, contentType, applicationID), applicationID
}

func ordinaryFileIconBaseKey(request FileIconRequest) string {
	if baseKey, ok := affinityCandidateFileIconBaseKey(request.Key); ok {
		return baseKey
	}
	if !isFileIconKey(request.Key) {
		return request.Key
	}
	if strings.TrimSpace(request.Extension) == "" {
		return genericFileIconKey
	}
	return "file:" + strings.ToLower(strings.TrimSpace(request.Extension))
}

func iconKeyForEntry(entry FileEntry) string {
	if entry.IsParent {
		return parentIconKey
	}
	if entry.IsDir {
		if entry.AccessDenied {
			return accessDeniedFolderIconKey(entry.Path)
		}
		return folderIconKey
	}
	if isSpecialFileKind(entry.Kind) {
		return fmt.Sprintf("filekind:%s", strings.ToLower(entry.Kind))
	}
	if strings.TrimSpace(entry.Extension) == "" {
		return genericFileIconKey
	}
	return fmt.Sprintf("file:%s", strings.ToLower(entry.Extension))
}

func accessDeniedFolderIconKey(path string) string {
	sum := sha256.Sum256([]byte(path))
	return "folder:access-denied:" + hex.EncodeToString(sum[:8])
}

func folderPathIconKey(path string) string {
	sum := sha256.Sum256([]byte(path))
	return "folder:path:" + hex.EncodeToString(sum[:8])
}

func affinityFileIconKey(baseKey string, contentType string, applicationID string) string {
	sum := sha256.Sum256([]byte(contentType + "\x00" + applicationID))
	return baseKey + ":affinity:" + hex.EncodeToString(sum[:8])
}

func affinityCandidateFileIconKey(baseKey string, path string) string {
	sum := sha256.Sum256([]byte(path))
	return baseKey + ":candidate:" + hex.EncodeToString(sum[:8])
}

func affinityCandidateFileIconBaseKey(key string) (string, bool) {
	const marker = ":candidate:"
	index := strings.LastIndex(key, marker)
	if index <= len("file:") || len(key[index+len(marker):]) != 16 {
		return "", false
	}
	baseKey := key[:index]
	if !isFileIconKey(baseKey) {
		return "", false
	}
	for _, character := range key[index+len(marker):] {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return "", false
		}
	}
	return baseKey, true
}

func archiveFileIconKey(baseKey string) string {
	if !isFileIconKey(baseKey) {
		return baseKey
	}
	return baseKey + ":archive"
}

func isArchiveFileIconKey(key string) bool {
	return isFileIconKey(key) && strings.HasSuffix(key, ":archive")
}

func isFileIconKey(key string) bool {
	return strings.HasPrefix(key, "file:")
}

func isSpecialFileKind(kind string) bool {
	switch FileKind(kind) {
	case FileKindFIFO, FileKindSocket, FileKindCharDevice, FileKindBlockDevice, FileKindIrregular:
		return true
	default:
		return false
	}
}

func normalizeIconKey(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}
