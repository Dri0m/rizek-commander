//go:build !darwin

package fsbrowser

func volumeStoresExtendedAttributes(path string) bool {
	return true
}

func volumeCaseSensitivity(path string) (sensitive bool, known bool) {
	return false, false
}
