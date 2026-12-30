//go:build !darwin

package fsbrowser

func newFileIconProvider() fileIconProvider {
	return emptyFileIconProvider{}
}
