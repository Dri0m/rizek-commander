//go:build !darwin

package fsbrowser

import "os"

func readQuarantine(*os.File) ([]byte, error) { return nil, nil }

func writeQuarantine(*os.File, []byte) error { return nil }
