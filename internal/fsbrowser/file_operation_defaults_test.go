package fsbrowser

import (
	"path/filepath"
	"testing"
)

func TestDefaultFileOperationPreferencesWorkerCounts(t *testing.T) {
	prefs := DefaultFileOperationPreferences()
	if prefs.Local.Workers != 1 || prefs.Network.Workers != 8 || prefs.SFTP.Workers != 8 {
		t.Fatalf("worker defaults = local %d, network %d, SFTP %d", prefs.Local.Workers, prefs.Network.Workers, prefs.SFTP.Workers)
	}
}

func TestRecommendFileOperationDefaultsClassifiesEndpointTopology(t *testing.T) {
	root := t.TempDir()
	network := filepath.Join(root, "network")
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: policy,
		mountService:  &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: network, kind: mountKindSMB}})},
	})
	prefs := DefaultFileOperationPreferences()
	prefs.Local = FileOperationTopologyPreferences{Workers: 1, SpeedLimitBytes: 10}
	prefs.Network = FileOperationTopologyPreferences{Workers: 4, SpeedLimitBytes: 20}
	prefs.SFTP = FileOperationTopologyPreferences{Workers: 8, SpeedLimitBytes: 30}
	remote := encodeRemotePath("session-1", "/source")

	tests := []struct {
		name        string
		sources     []string
		destination string
		want        FileOperationTopology
		workers     int
		effective   int
	}{
		{name: "local only", sources: []string{filepath.Join(root, "source")}, destination: filepath.Join(root, "target"), want: FileOperationTopologyLocal, workers: 1, effective: 1},
		{name: "network source", sources: []string{filepath.Join(network, "source")}, destination: filepath.Join(root, "target"), want: FileOperationTopologyNetwork, workers: 4, effective: 4},
		{name: "network destination", sources: []string{filepath.Join(root, "source")}, destination: filepath.Join(network, "target"), want: FileOperationTopologyNetwork, workers: 4, effective: 4},
		{name: "sftp source", sources: []string{remote}, destination: filepath.Join(root, "target"), want: FileOperationTopologySFTP, workers: 8, effective: 8},
		{name: "sftp destination", sources: []string{filepath.Join(root, "source")}, destination: remote, want: FileOperationTopologySFTP, workers: 8, effective: 8},
		{name: "mixed local sftp", sources: []string{filepath.Join(root, "source"), remote}, destination: filepath.Join(network, "target"), want: FileOperationTopologySFTP, workers: 8, effective: 8},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			request := FileOperationDefaultsRequest{Kind: FileOperationCopy}
			for _, source := range tc.sources {
				request.Sources = append(request.Sources, FileOperationEndpointDescriptor{Path: source})
			}
			request.Destination = &FileOperationEndpointDescriptor{Path: tc.destination}
			got, err := browser.RecommendFileOperationDefaults(request, prefs)
			if err != nil {
				t.Fatal(err)
			}
			if got.Topology != tc.want || got.SelectedWorkers != tc.workers || got.EffectiveWorkers != tc.effective {
				t.Fatalf("recommendation = %#v", got)
			}
		})
	}
}

func TestRecommendFileOperationDefaultsUsesArchiveBackingEndpoint(t *testing.T) {
	root := t.TempDir()
	network := filepath.Join(root, "network")
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: policy,
		mountService:  &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: network, kind: mountKindSMB}})},
	})
	browser.archiveBrowseSessions["local-archive"] = &archiveBrowseSession{ID: "local-archive", SourcePath: filepath.Join(root, "items.zip")}
	browser.archiveBrowseSessions["network-archive"] = &archiveBrowseSession{ID: "network-archive", SourcePath: filepath.Join(network, "items.zip")}

	for _, tc := range []struct {
		name, source, destination string
		want                      FileOperationTopology
	}{
		{name: "archive local to local", source: archiveVirtualPath("local-archive", "item"), destination: filepath.Join(root, "target"), want: FileOperationTopologyLocal},
		{name: "archive smb to local", source: archiveVirtualPath("network-archive", "item"), destination: filepath.Join(root, "target"), want: FileOperationTopologyNetwork},
		{name: "archive local to sftp", source: archiveVirtualPath("local-archive", "item"), destination: encodeRemotePath("session", "/target"), want: FileOperationTopologySFTP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{
				Kind:        FileOperationCopy,
				Sources:     []FileOperationEndpointDescriptor{{Path: tc.source}},
				Destination: &FileOperationEndpointDescriptor{Path: tc.destination},
			}, DefaultFileOperationPreferences())
			if err != nil || got.Topology != tc.want {
				t.Fatalf("recommendation = %#v, err = %v", got, err)
			}
		})
	}
}

func TestRecommendArchiveExtractionDefaultsUseCopyFamilyAndFormatWorkerLimit(t *testing.T) {
	root := t.TempDir()
	network := filepath.Join(root, "network")
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy: NewNormalFilesystemPolicy(),
		mountService:  &staticMountService{snapshot: newMountSnapshot([]mountRecord{{path: network, kind: mountKindSMB}})},
	})
	browser.archiveBrowseSessions["zip"] = &archiveBrowseSession{ID: "zip", SourcePath: filepath.Join(network, "items.zip"), Format: archiveFormatInfo{id: archiveFormatZip}}
	browser.archiveBrowseSessions["tar"] = &archiveBrowseSession{ID: "tar", SourcePath: filepath.Join(root, "items.tar"), Format: archiveFormatInfo{id: archiveFormatTar}}
	prefs := DefaultFileOperationPreferences()
	prefs.Local = FileOperationTopologyPreferences{Workers: 8, SpeedLimitBytes: 10}
	prefs.Network = FileOperationTopologyPreferences{Workers: 4, SpeedLimitBytes: 20}
	prefs.CopyConflict = FileConflictOverwrite
	prefs.CopyQueue = FileOperationQueueB

	zipDefaults, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{
		Kind: FileOperationExtract, Sources: []FileOperationEndpointDescriptor{{Path: archiveVirtualPath("zip", "")}},
	}, prefs)
	if err != nil || zipDefaults.Topology != FileOperationTopologyNetwork || zipDefaults.SelectedWorkers != 4 || zipDefaults.EffectiveWorkers != 4 || zipDefaults.ConflictDefault != FileConflictOverwrite || zipDefaults.QueueDefault != FileOperationQueueB {
		t.Fatalf("ZIP extraction defaults = %#v, err = %v", zipDefaults, err)
	}

	tarDefaults, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{
		Kind: FileOperationExtract, Sources: []FileOperationEndpointDescriptor{{Path: archiveVirtualPath("tar", "")}},
	}, prefs)
	if err != nil || tarDefaults.SelectedWorkers != 8 || tarDefaults.EffectiveWorkers != 1 {
		t.Fatalf("TAR extraction defaults = %#v, err = %v", tarDefaults, err)
	}
}

func TestRecommendFileOperationDefaultsKeepsMoveSelectionAndLimitsDeleteFields(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	prefs := DefaultFileOperationPreferences()
	prefs.Local.Workers = 8
	prefs.MoveQueue = FileOperationQueueB
	prefs.DeleteQueue = FileOperationQueueC
	endpoint := FileOperationEndpointDescriptor{Path: filepath.Join(t.TempDir(), "source")}

	move, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{Kind: FileOperationMove, Sources: []FileOperationEndpointDescriptor{endpoint}}, prefs)
	if err != nil || move.SelectedWorkers != 8 || move.EffectiveWorkers != 8 || prefs.Local.Workers != 8 {
		t.Fatalf("native-capable Move changed selection: recommendation=%#v preferences=%#v err=%v", move, prefs, err)
	}
	deleted, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{Kind: FileOperationDelete, Sources: []FileOperationEndpointDescriptor{endpoint}}, prefs)
	if err != nil || deleted.QueueDefault != FileOperationQueueC || deleted.SelectedWorkers != 0 || deleted.ConflictDefault != "" || deleted.SelectedSpeedLimitBytes != 0 {
		t.Fatalf("Delete recommendation leaked unrelated defaults: %#v, err=%v", deleted, err)
	}
}

func TestRecommendFileOperationDefaultsRejectsInvalidPreferences(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	prefs := DefaultFileOperationPreferences()
	prefs.SFTP.Workers = 3
	_, err := browser.RecommendFileOperationDefaults(FileOperationDefaultsRequest{
		Kind: FileOperationCopy, Sources: []FileOperationEndpointDescriptor{{Path: filepath.Join(t.TempDir(), "source")}},
	}, prefs)
	if err == nil {
		t.Fatal("expected invalid preferences to be rejected")
	}
}
