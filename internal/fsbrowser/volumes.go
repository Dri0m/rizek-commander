package fsbrowser

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type LocalVolumeProvider struct {
	VolumesPath string
}

func (p LocalVolumeProvider) ListVolumes() ([]Volume, error) {
	volumes := []Volume{rootVolume()}

	volumesPath := p.VolumesPath
	if volumesPath == "" {
		volumesPath = "/Volumes"
	}

	entries, err := os.ReadDir(volumesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return volumes, nil
		}
		return volumes, err
	}
	mountedPaths, filterMountedPaths, err := mountedVolumePathSet(volumesPath)
	if err != nil {
		return volumes, err
	}

	for _, entry := range entries {
		mountPath := filepath.Join(volumesPath, entry.Name())
		info, statErr := os.Stat(mountPath)
		if statErr != nil || !info.IsDir() {
			continue
		}
		if filterMountedPaths && !mountedVolumePathContains(mountedPaths, mountPath) {
			continue
		}
		if resolvedPath, err := filepath.EvalSymlinks(mountPath); err == nil && filepath.Clean(resolvedPath) == "/" {
			continue
		}

		volume := Volume{
			ID:        mountPath,
			Name:      volumeDisplayName(mountPath, entry.Name()),
			MountPath: mountPath,
			Kind:      volumeKind(mountPath),
		}
		fillVolumeSpace(&volume)
		volumes = append(volumes, volume)
	}

	return volumes, nil
}

func mountedVolumePathContains(mountedPaths map[string]struct{}, mountPath string) bool {
	_, ok := mountedPaths[filepath.Clean(mountPath)]
	return ok
}

func normalizeVolumes(volumes []Volume) []Volume {
	seen := make(map[string]struct{}, len(volumes)+1)
	normalized := make([]Volume, 0, len(volumes)+1)

	add := func(volume Volume) {
		volume.MountPath = filepath.Clean(volume.MountPath)
		if volume.MountPath == "." || volume.MountPath == "" {
			return
		}
		if volume.ID == "" {
			volume.ID = volume.MountPath
		}
		if strings.TrimSpace(volume.Name) == "" {
			volume.Name = volume.MountPath
		}
		if _, ok := seen[volume.MountPath]; ok {
			return
		}
		seen[volume.MountPath] = struct{}{}
		normalized = append(normalized, volume)
	}

	add(rootVolume())
	for _, volume := range volumes {
		add(volume)
	}

	sort.SliceStable(normalized, func(i, j int) bool {
		if normalized[i].MountPath == "/" || normalized[j].MountPath == "/" {
			return normalized[i].MountPath == "/" && normalized[j].MountPath != "/"
		}
		return strings.ToLower(normalized[i].Name) < strings.ToLower(normalized[j].Name)
	})

	return normalized
}

func rootVolume() Volume {
	volume := Volume{
		ID:        "/",
		Name:      volumeDisplayName("/", "/"),
		MountPath: "/",
		Kind:      volumeKind("/"),
	}
	fillVolumeSpace(&volume)
	return volume
}

func sandboxVolume(root string) Volume {
	volume := Volume{
		ID:        "sandbox:" + filepath.Clean(root),
		Name:      "Sandbox",
		MountPath: filepath.Clean(root),
	}
	fillVolumeSpace(&volume)
	return volume
}
