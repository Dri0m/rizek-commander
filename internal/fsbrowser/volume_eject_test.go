package fsbrowser

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestEjectVolumeInvokesRunnerWithCleanPath(t *testing.T) {
	var gotPath string
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		VolumeEject: func(_ context.Context, mountPath string) error {
			gotPath = mountPath
			return nil
		},
	})

	result := browser.EjectVolume("/Volumes/NVME/")
	if result.Error != "" {
		t.Fatalf("unexpected eject error: %s", result.Error)
	}
	if gotPath != "/Volumes/NVME" {
		t.Fatalf("unexpected eject path: got %q", gotPath)
	}
	if result.MountPath != "/Volumes/NVME" {
		t.Fatalf("unexpected result path: got %q", result.MountPath)
	}
}

func TestEjectVolumeRejectsRootVolume(t *testing.T) {
	called := false
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		VolumeEject: func(context.Context, string) error {
			called = true
			return nil
		},
	})

	result := browser.EjectVolume("/")
	if result.Error == "" {
		t.Fatal("expected root eject to fail")
	}
	if called {
		t.Fatal("expected root eject to avoid runner")
	}
}

func TestEjectVolumeReportsRunnerFailure(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{
		VolumeProvider: fakeVolumeProvider{},
		VolumeEject: func(context.Context, string) error {
			return errors.New("diskutil failed")
		},
	})

	result := browser.EjectVolume("/Volumes/NVME")
	if result.Error == "" {
		t.Fatal("expected eject error")
	}
}

func TestEjectVolumeSandboxRejectsOutsideRootBeforeRunner(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	called := false
	browser := newSandboxBrowser(t, root)
	browser.volumeEjectRunner = func(context.Context, string) error {
		called = true
		return nil
	}

	result := browser.EjectVolume(filepath.Join(outside, "Mount"))

	if result.Error == "" {
		t.Fatalf("expected sandbox eject rejection, got %#v", result)
	}
	if called {
		t.Fatal("volume eject runner should not be called for sandbox rejection")
	}
}
