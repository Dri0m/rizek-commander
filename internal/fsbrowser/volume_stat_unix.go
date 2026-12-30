//go:build !windows

package fsbrowser

import "syscall"

func fillVolumeSpace(volume *Volume) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(volume.MountPath, &stat); err != nil {
		return
	}

	blockSize := int64(stat.Bsize)
	volume.FreeBytes = int64(stat.Bavail) * blockSize
	volume.TotalBytes = int64(stat.Blocks) * blockSize
}
