package fsbrowser

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestNetworkPathHelpersRejectCredentialsAndNormalize(t *testing.T) {
	normalized, ok := normalizeNetworkPath(" rizek://network/ ")
	if !ok || normalized != NetworkRootPath {
		t.Fatalf("unexpected network root normalization: %q %v", normalized, ok)
	}

	smbURL, err := sanitizeSMBURL("smb://SERVER.local/Public")
	if err != nil {
		t.Fatalf("sanitize smb url: %v", err)
	}
	if smbURL != "smb://server.local/Public" {
		t.Fatalf("unexpected sanitized smb url: %q", smbURL)
	}

	if _, err := sanitizeSMBURL("smb://user:password@server.local/Public"); err == nil {
		t.Fatal("expected credentials in smb url to be rejected")
	}
	denied := networkPathDeniedError("open", "rizek://user:password@network/smb/leaky").Error()
	if strings.Contains(denied, "user") || strings.Contains(denied, "password") || strings.Contains(denied, "leaky") {
		t.Fatalf("network path denial leaked raw path: %q", denied)
	}
	if _, _, err := decodeNetworkLocationPath(encodeNetworkLocationPath(networkPathSMB, smbURL)); err != nil {
		t.Fatalf("decode encoded smb location: %v", err)
	}
}

func TestListNetworkDirectoryUsesProviderAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "Public")
	mustMkdir(t, public)
	browser := NewBrowserWithOptions(BrowserOptions{
		NetworkProvider: newStaticNetworkLocationProvider([]NetworkLocation{
			{Name: "Zeta", URL: "smb://zeta.local/Public", MountPath: public, Mounted: true},
			{Name: "Alpha", URL: "smb://alpha.local"},
			{Name: "Zeta duplicate", URL: "smb://zeta.local/Public"},
		}),
	})
	defer browser.Close()

	listing := browser.ListDirectory(NetworkRootPath, string(SortName), string(SortAscending))
	if listing.Error != "" {
		t.Fatalf("unexpected listing error: %s", listing.Error)
	}
	if listing.Path != NetworkRootPath {
		t.Fatalf("unexpected listing path: %q", listing.Path)
	}
	if got := entryNames(listing.Entries); !equalStrings(got, []string{"Alpha", "Zeta"}) {
		t.Fatalf("unexpected entries: %#v", got)
	}
	for _, entry := range listing.Entries {
		if entry.Kind != string(FileKindNetworkLocation) || !entry.IsDir {
			t.Fatalf("unexpected network entry: %#v", entry)
		}
		if !IsNetworkPath(entry.Path) {
			t.Fatalf("expected virtual entry path, got %q", entry.Path)
		}
	}
}

func TestListNetworkDirectoryRejectsNonRootAndSanitizesProviderErrors(t *testing.T) {
	nonRootProvider := &scriptedNetworkLocationProvider{
		locations: []NetworkLocation{{Name: "NAS", URL: "smb://nas.local/Public"}},
	}
	browser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: nonRootProvider})
	defer browser.Close()

	listing := browser.ListDirectory(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"), string(SortName), string(SortAscending))
	if listing.Error == "" || !strings.Contains(listing.Error, "opened by connecting") {
		t.Fatalf("expected non-root network listing error, got %#v", listing)
	}
	if nonRootProvider.listCalls != 0 {
		t.Fatalf("non-root network listing should not call provider, got %d calls", nonRootProvider.listCalls)
	}

	providerErr := &scriptedNetworkLocationProvider{
		listErr: errors.New("browse failed for smb://user:secret@nas.local/Public"),
	}
	errorBrowser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: providerErr})
	defer errorBrowser.Close()
	listing = errorBrowser.ListDirectory(NetworkRootPath, string(SortName), string(SortAscending))
	if listing.Error == "" {
		t.Fatal("expected provider listing error")
	}
	if strings.Contains(listing.Error, "user") || strings.Contains(listing.Error, "secret") || strings.Contains(listing.Error, "nas.local") {
		t.Fatalf("provider error leaked SMB details: %q", listing.Error)
	}
	if !strings.Contains(listing.Error, "smb://<redacted>") {
		t.Fatalf("expected redacted SMB URL in provider error, got %q", listing.Error)
	}
}

func TestOpenNetworkLocationValidatesReturnedMountPath(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "Public")
	mustMkdir(t, public)
	browser := NewBrowserWithOptions(BrowserOptions{
		NetworkProvider: newStaticNetworkLocationProvider([]NetworkLocation{
			{Name: "Public", URL: "smb://nas.local/Public", MountPath: public},
		}),
	})
	defer browser.Close()

	virtualPath := encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public")
	result := browser.OpenNetworkLocation(virtualPath)
	if result.Error != "" || result.MountPath != public {
		t.Fatalf("unexpected open result: %#v", result)
	}
	if len(result.MountPaths) != 1 || result.MountPaths[0] != public {
		t.Fatalf("unexpected mount paths: %#v", result.MountPaths)
	}
}

func TestOpenNetworkLocationMountedMissingCanceledAndSanitizedErrors(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "Public")
	mustMkdir(t, public)

	mountedProvider := &scriptedNetworkLocationProvider{
		locations: []NetworkLocation{{Name: "Public", URL: "smb://nas.local/Public", MountPath: public, Mounted: true}},
	}
	browser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: mountedProvider})
	defer browser.Close()
	result := browser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathMounted, public))
	if result.Error != "" || result.MountPath != public {
		t.Fatalf("unexpected mounted virtual result: %#v", result)
	}
	if mountedProvider.listCalls != 0 || mountedProvider.openCalls != 0 {
		t.Fatalf("mounted path fast path should not call provider, got list=%d open=%d", mountedProvider.listCalls, mountedProvider.openCalls)
	}

	result = browser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	if result.Error != "" || result.MountPath != public {
		t.Fatalf("unexpected already-mounted SMB result: %#v", result)
	}
	if mountedProvider.openCalls != 0 {
		t.Fatalf("already-mounted SMB location should not call opener, got %d", mountedProvider.openCalls)
	}

	missingBrowser := NewBrowserWithOptions(BrowserOptions{
		NetworkProvider: newStaticNetworkLocationProvider([]NetworkLocation{{Name: "Other", URL: "smb://other.local/Public", MountPath: public}}),
	})
	defer missingBrowser.Close()
	result = missingBrowser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://missing.local/Public"))
	if result.Error == "" || !strings.Contains(result.Error, "no longer available") {
		t.Fatalf("expected missing network location error, got %#v", result)
	}

	canceledBrowser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: &scriptedNetworkLocationProvider{
		locations:  []NetworkLocation{{Name: "Public", URL: "smb://nas.local/Public"}},
		openResult: NetworkOpenResult{Canceled: true},
	}})
	defer canceledBrowser.Close()
	result = canceledBrowser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	if !result.Canceled || result.Error != "" {
		t.Fatalf("expected canceled provider result, got %#v", result)
	}

	cancelErrBrowser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: &scriptedNetworkLocationProvider{
		locations: []NetworkLocation{{Name: "Public", URL: "smb://nas.local/Public"}},
		openErr:   errNetworkLocationCanceled,
	}})
	defer cancelErrBrowser.Close()
	result = cancelErrBrowser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	if !result.Canceled || result.Error != "" {
		t.Fatalf("expected canceled provider error, got %#v", result)
	}

	errorBrowser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: &scriptedNetworkLocationProvider{
		locations: []NetworkLocation{{Name: "Public", URL: "smb://nas.local/Public"}},
		openErr:   errors.New("mount failed for smb://user:secret@nas.local/Public"),
	}})
	defer errorBrowser.Close()
	result = errorBrowser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	if result.Error == "" {
		t.Fatal("expected sanitized provider open error")
	}
	if strings.Contains(result.Error, "user") || strings.Contains(result.Error, "secret") || strings.Contains(result.Error, "nas.local") {
		t.Fatalf("provider open error leaked SMB details: %q", result.Error)
	}
}

func TestNetworkProviderSuppressedInSandboxExceptValidatedFake(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "Public")
	mustMkdir(t, public)
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeFilesystemPolicy(t, policy)

	counting := &countingNetworkLocationProvider{}
	browser := NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:   policy,
		NetworkProvider: counting,
	})
	listing := browser.ListDirectory(NetworkRootPath, string(SortName), string(SortAscending))
	if listing.Error != "" || len(listing.Entries) != 0 {
		t.Fatalf("expected empty sandbox network listing, got %#v", listing)
	}
	if counting.listCalls != 0 {
		t.Fatalf("sandbox should not call real network provider, got %d calls", counting.listCalls)
	}

	fakeJSON := `[{"name":"Public","url":"smb://nas.local/Public","mountPath":"` + strings.ReplaceAll(public, `\`, `\\`) + `"}]`
	provider, err := NewFakeNetworkLocationProviderFromJSON(fakeJSON)
	if err != nil {
		t.Fatalf("parse fake network provider: %v", err)
	}
	if err := ValidateFakeNetworkMountPaths(policy, provider); err != nil {
		t.Fatalf("validate fake network mount paths: %v", err)
	}
	fakeBrowser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: policy, NetworkProvider: provider})
	result := fakeBrowser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	if result.Error != "" || result.MountPath != public {
		t.Fatalf("unexpected fake sandbox open result: %#v", result)
	}

	outside := t.TempDir()
	outsideProvider := newStaticNetworkLocationProvider([]NetworkLocation{{Name: "Outside", URL: "smb://nas.local/Outside", MountPath: outside}})
	if err := ValidateFakeNetworkMountPaths(policy, outsideProvider); err == nil {
		t.Fatal("expected fake network mount outside sandbox to be rejected")
	}

	if _, err := NewFakeNetworkLocationProviderFromJSON(`[{"name":"Leaky","url":"smb://user:secret@nas.local/Public","mountPath":"` + strings.ReplaceAll(public, `\`, `\\`) + `"}]`); err == nil {
		t.Fatal("expected fake network SMB URL with credentials to be rejected")
	}
}

func TestNetworkOpenCanceledWhenBrowserCloses(t *testing.T) {
	synctest.Test(t, testNetworkOpenCanceledWhenBrowserCloses)
}

func testNetworkOpenCanceledWhenBrowserCloses(t *testing.T) {
	root := t.TempDir()
	public := filepath.Join(root, "Public")
	mustMkdir(t, public)
	provider := &staticNetworkLocationProvider{
		locations:    []NetworkLocation{{Name: "Public", URL: "smb://nas.local/Public", MountPath: public}},
		openDelay:    time.Hour,
		allowSandbox: true,
	}
	browser := NewBrowserWithOptions(BrowserOptions{NetworkProvider: provider})
	defer browser.Close()

	results := make(chan NetworkOpenResult, 1)
	go func() {
		results <- browser.OpenNetworkLocation(encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public"))
	}()
	synctest.Wait()
	select {
	case result := <-results:
		t.Fatalf("network open finished before shutdown: %#v", result)
	default:
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
	synctest.Wait()

	select {
	case result := <-results:
		if !result.Canceled {
			t.Fatalf("expected canceled result, got %#v", result)
		}
	default:
		t.Fatal("shutdown did not cancel the pending network open")
	}
}

func TestVirtualNetworkPathsAreDeniedByReadAndCreateMethods(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	virtualPath := encodeNetworkLocationPath(networkPathSMB, "smb://nas.local/Public")

	if _, err := browser.NormalizeSavedPanelPath(virtualPath); err == nil {
		t.Fatal("expected saved panel path denial")
	}
	if result := browser.CreateDirectory(virtualPath, "child"); result.Error == "" {
		t.Fatal("expected create directory denial")
	}
	if result := browser.OpenViewer(virtualPath); result.Error == "" {
		t.Fatal("expected viewer denial")
	}
	if result := browser.OpenViewerTool(virtualPath, "mediainfo"); result.Error == "" {
		t.Fatal("expected viewer tool denial")
	}
	if result := browser.ReadFileChunk(virtualPath, 0, 32); result.Error == "" {
		t.Fatal("expected read chunk denial")
	}
	if result := browser.DescribeFile(virtualPath); result.Error == "" {
		t.Fatal("expected describe denial")
	}
	if result := browser.OpenFile(virtualPath); result.Error == "" {
		t.Fatal("expected open file denial")
	}
	if result := browser.OpenInEditor(virtualPath); result.Error == "" {
		t.Fatal("expected editor denial")
	}
	if result := browser.StartDirectorySizeCount(virtualPath); result.Error == "" {
		t.Fatal("expected directory size denial")
	}
	if result := browser.EjectVolume(virtualPath); result.Error == "" {
		t.Fatal("expected eject denial")
	}
	icons := browser.ListFileIcons([]FileIconRequest{{Key: "network:test", Path: virtualPath, IsDir: true}})
	if len(icons) != 1 || icons[0].Error == "" {
		t.Fatalf("expected icon denial, got %#v", icons)
	}
}

type countingNetworkLocationProvider struct {
	listCalls int
}

func (p *countingNetworkLocationProvider) ListNetworkLocations(context.Context) ([]NetworkLocation, error) {
	p.listCalls++
	return []NetworkLocation{{Name: "NAS", URL: "smb://nas.local"}}, nil
}

func (p *countingNetworkLocationProvider) OpenNetworkLocation(context.Context, NetworkLocation) (NetworkOpenResult, error) {
	return NetworkOpenResult{}, nil
}

func (p *countingNetworkLocationProvider) AllowSandboxNetwork() bool {
	return false
}

type scriptedNetworkLocationProvider struct {
	locations    []NetworkLocation
	listErr      error
	openResult   NetworkOpenResult
	openErr      error
	allowSandbox bool
	listCalls    int
	openCalls    int
}

func (p *scriptedNetworkLocationProvider) ListNetworkLocations(context.Context) ([]NetworkLocation, error) {
	p.listCalls++
	if p.listErr != nil {
		return nil, p.listErr
	}
	return append([]NetworkLocation(nil), p.locations...), nil
}

func (p *scriptedNetworkLocationProvider) OpenNetworkLocation(context.Context, NetworkLocation) (NetworkOpenResult, error) {
	p.openCalls++
	return p.openResult, p.openErr
}

func (p *scriptedNetworkLocationProvider) AllowSandboxNetwork() bool {
	return p.allowSandbox
}

func entryNames(entries []FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

func newStaticNetworkLocationProvider(locations []NetworkLocation) NetworkLocationProvider {
	return &staticNetworkLocationProvider{locations: locations, allowSandbox: true}
}
