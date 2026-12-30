package fsbrowser

import (
	"errors"
	"path/filepath"
	"testing"
)

type fakeVolumeProvider struct {
	volumes []Volume
	err     error
}

func (p fakeVolumeProvider) ListVolumes() ([]Volume, error) {
	return p.volumes, p.err
}

type countingVolumeProvider struct {
	calls   int
	volumes []Volume
	err     error
}

func (p *countingVolumeProvider) ListVolumes() ([]Volume, error) {
	p.calls++
	return p.volumes, p.err
}

func TestListVolumesNormalizesSortsAndDeduplicates(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{
		volumes: []Volume{
			{ID: "backup", Name: "Backup", MountPath: "/Volumes/Backup"},
			{ID: "root-duplicate", Name: "Duplicate root", MountPath: "/"},
			{ID: "media", Name: "Media", MountPath: "/Volumes/Media"},
			{ID: "backup-copy", Name: "Backup copy", MountPath: "/Volumes/Backup"},
		},
	})

	volumes := browser.ListVolumes()
	paths := make([]string, 0, len(volumes))
	for _, volume := range volumes {
		paths = append(paths, volume.MountPath)
	}

	want := []string{"/", "/Volumes/Backup", "/Volumes/Media"}
	if !equalStrings(paths, want) {
		t.Fatalf("unexpected normalized volumes: got %#v want %#v", paths, want)
	}
}

func TestListVolumesFallsBackToRootOnProviderError(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{err: errors.New("no volumes")})

	volumes := browser.ListVolumes()
	if len(volumes) != 1 {
		t.Fatalf("expected root fallback only, got %#v", volumes)
	}
	if volumes[0].MountPath != "/" {
		t.Fatalf("expected root fallback, got %#v", volumes[0])
	}
}

func TestListVolumesSandboxReturnsOnlyVirtualSandboxVolume(t *testing.T) {
	root := t.TempDir()
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFilesystemPolicy(t, policy)
	provider := &countingVolumeProvider{
		volumes: []Volume{
			{ID: "root", Name: "Host root", MountPath: "/"},
			{ID: "backup", Name: "Backup", MountPath: "/Volumes/Backup"},
		},
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:  policy,
		VolumeProvider: provider,
	})

	volumes := browser.ListVolumes()
	if provider.calls != 0 {
		t.Fatalf("sandbox ListVolumes should not call host provider, got %d calls", provider.calls)
	}
	if len(volumes) != 1 {
		t.Fatalf("expected one sandbox volume, got %#v", volumes)
	}
	wantRoot := filepath.Clean(root)
	if volumes[0].MountPath != wantRoot || volumes[0].ID != "sandbox:"+wantRoot || volumes[0].Name != "Sandbox" {
		t.Fatalf("unexpected sandbox volume: %#v", volumes[0])
	}
	if volumes[0].MountPath == "/" || volumes[0].MountPath == "/Volumes/Backup" {
		t.Fatalf("sandbox volume leaked host mount path: %#v", volumes[0])
	}
}

func TestMountedVolumePathContainsCleansAndMatchesExactly(t *testing.T) {
	mountedPaths := map[string]struct{}{
		"/Volumes/NVME":  {},
		"/Volumes/NVME2": {},
	}

	if !mountedVolumePathContains(mountedPaths, "/Volumes/NVME/") {
		t.Fatal("expected clean mounted path to match")
	}
	if !mountedVolumePathContains(mountedPaths, "/Volumes/NVME2") {
		t.Fatal("expected sibling mounted path to match")
	}
	if mountedVolumePathContains(mountedPaths, "/Volumes/NVME-backup") {
		t.Fatal("expected prefix sibling to be rejected")
	}
}

func TestVolumeKindIsEmptyForAMissingPath(t *testing.T) {
	if kind := volumeKind(filepath.Join(t.TempDir(), "missing")); kind != "" {
		t.Fatalf("volumeKind(missing) = %q, want empty", kind)
	}
}
