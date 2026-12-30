//go:build !darwin

package fsbrowser

import "errors"

func fileManagerMoveNoReplace(string, string) error {
	return errors.New("exclusive rename is unsupported")
}
