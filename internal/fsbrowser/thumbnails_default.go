//go:build !darwin

package fsbrowser

func newFileThumbnailProvider() fileThumbnailProvider {
	return emptyFileThumbnailProvider{}
}
