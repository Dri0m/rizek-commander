//go:build !darwin

package fsbrowser

import (
	"context"
	"errors"
)

func nativeTrashPath(context.Context, string) (string, error) {
	return "", errors.New("moving items to Trash is unsupported on this platform")
}
