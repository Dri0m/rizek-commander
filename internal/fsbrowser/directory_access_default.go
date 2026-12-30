//go:build !darwin

package fsbrowser

func newDirectoryAccessProber() directoryAccessProber {
	return noOpDirectoryAccessProber{}
}
