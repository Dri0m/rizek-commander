//go:build !darwin

package fsbrowser

func mountedVolumePathSet(string) (map[string]struct{}, bool, error) {
	return nil, false, nil
}
