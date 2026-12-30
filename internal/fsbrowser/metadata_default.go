//go:build !darwin

package fsbrowser

func preserveExtendedMetadata(source string, target string) error {
	return nil
}
