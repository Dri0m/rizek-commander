//go:build !darwin

package fsbrowser

import "context"

func defaultVolumeEjectRunner(ctx context.Context, mountPath string) error {
	return noVolumeEjectRunner(ctx, mountPath)
}
