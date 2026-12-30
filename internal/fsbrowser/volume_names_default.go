//go:build !darwin

package fsbrowser

func volumeDisplayName(_ string, fallback string) string {
	return fallback
}
