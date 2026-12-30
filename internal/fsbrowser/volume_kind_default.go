//go:build !darwin

package fsbrowser

func volumeKind(string) string {
	return ""
}
