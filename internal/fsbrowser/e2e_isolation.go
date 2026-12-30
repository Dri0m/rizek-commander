//go:build rizek_e2e

package fsbrowser

// SetE2EThumbnailCacheRoot points the thumbnail cache at a harness-owned
// directory so Playwright runs never share or prune the user's real cache.
// It is available only to the tagged Playwright harness.
func SetE2EThumbnailCacheRoot(options *BrowserOptions, root string) {
	if options != nil {
		options.thumbnailCacheRoot = root
	}
}
