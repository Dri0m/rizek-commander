//go:build darwin

package fsbrowser

import "testing"

func TestDarwinVolumeEjectPlanUnmountsNetworkFilesystems(t *testing.T) {
	records := []mountRecord{
		{path: "/Volumes/USB", kind: mountKindLocal},
		{path: "/Volumes/Public", kind: mountKindSMB},
		{path: "/Volumes/WebDAV", kind: mountKindWebDAV},
	}

	smb := darwinVolumeEjectPlanForRecords("/Volumes/Public/", records)
	if smb.command != "diskutil" || len(smb.args) != 2 || smb.args[0] != "unmount" || smb.args[1] != "/Volumes/Public" {
		t.Fatalf("unexpected SMB eject plan: %#v", smb)
	}

	webdav := darwinVolumeEjectPlanForRecords("/Volumes/WebDAV", records)
	if webdav.command != "diskutil" || len(webdav.args) != 2 || webdav.args[0] != "unmount" || webdav.args[1] != "/Volumes/WebDAV" {
		t.Fatalf("unexpected WebDAV eject plan: %#v", webdav)
	}
}

func TestDarwinVolumeEjectPlanEjectsLocalAndUnknownFilesystems(t *testing.T) {
	records := []mountRecord{
		{path: "/Volumes/USB", kind: mountKindLocal},
		{path: "/Volumes/Public", kind: mountKindSMB},
	}

	local := darwinVolumeEjectPlanForRecords("/Volumes/USB", records)
	if local.command != "diskutil" || len(local.args) != 2 || local.args[0] != "eject" || local.args[1] != "/Volumes/USB" {
		t.Fatalf("unexpected local eject plan: %#v", local)
	}

	unknown := darwinVolumeEjectPlanForRecords("/Volumes/Missing", records)
	if unknown.command != "diskutil" || len(unknown.args) != 2 || unknown.args[0] != "eject" || unknown.args[1] != "/Volumes/Missing" {
		t.Fatalf("unexpected unknown eject plan: %#v", unknown)
	}
}
