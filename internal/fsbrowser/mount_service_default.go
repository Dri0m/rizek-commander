//go:build !darwin

package fsbrowser

func platformMountRecords() ([]mountRecord, error) {
	return nil, nil
}
