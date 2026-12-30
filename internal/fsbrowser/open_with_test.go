package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeOpenWithProvider struct {
	contentTypes      []string
	contentTypeByPath map[string]string
	contentTypeInfo   map[string]OpenWithContentTypeInfo
	extensionTypes    map[string]OpenWithContentTypeInfo
	contentCalls      int
	contentPaths      []string
	contentErr        error
	contentInfoErr    error
	contentErrs       []error
	contentHook       func(int, string)
	applications      []nativeOpenWithApplication
	contentApps       map[string][]nativeOpenWithApplication
	contentDefaultID  map[string]string
	applicationPaths  []string
	applicationCalls  []string
	defaultID         string
	applicationByID   map[string]nativeOpenWithApplication
	applicationErr    error
	choice            nativeOpenWithChoice
	chooseErr         error
	validated         nativeOpenWithApplication
	validatedPaths    []string
	validateErr       error
	opened            []string
	openErr           error
	chooseStarted     chan struct{}
	chooseRelease     chan struct{}
}

func (p *fakeOpenWithProvider) ContentType(path string) (string, error) {
	p.contentCalls++
	p.contentPaths = append(p.contentPaths, path)
	if p.contentHook != nil {
		p.contentHook(p.contentCalls, path)
	}
	value := ""
	if len(p.contentTypes) != 0 {
		index := min(p.contentCalls-1, len(p.contentTypes)-1)
		value = p.contentTypes[index]
	}
	if p.contentTypeByPath != nil {
		value = p.contentTypeByPath[path]
	}
	err := p.contentErr
	if len(p.contentErrs) != 0 {
		index := min(p.contentCalls-1, len(p.contentErrs)-1)
		err = p.contentErrs[index]
	}
	return value, err
}
func (p *fakeOpenWithProvider) ContentTypeInfo(identifier string) (OpenWithContentTypeInfo, error) {
	if p.contentInfoErr != nil {
		return OpenWithContentTypeInfo{Identifier: identifier, FilenameExtensions: []string{}, MIMETypes: []string{}}, p.contentInfoErr
	}
	if p.contentTypeInfo != nil {
		if info, ok := p.contentTypeInfo[identifier]; ok {
			return info, nil
		}
	}
	if identifier == "" {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New("content type identifier is required")
	}
	return OpenWithContentTypeInfo{Identifier: identifier, Description: identifier, FilenameExtensions: []string{}, MIMETypes: []string{}}, nil
}
func (p *fakeOpenWithProvider) ContentTypeForExtension(extension string) (OpenWithContentTypeInfo, error) {
	extension = strings.TrimPrefix(strings.TrimSpace(extension), ".")
	if p.extensionTypes != nil {
		if info, ok := p.extensionTypes[extension]; ok {
			return info, nil
		}
	}
	if extension == "" {
		return OpenWithContentTypeInfo{FilenameExtensions: []string{}, MIMETypes: []string{}}, errors.New("filename extension is required")
	}
	return OpenWithContentTypeInfo{Identifier: "public." + extension, PreferredFilenameExtension: extension, FilenameExtensions: []string{extension}, MIMETypes: []string{}}, nil
}
func (p *fakeOpenWithProvider) Applications(path string) ([]nativeOpenWithApplication, string, error) {
	p.applicationPaths = append(p.applicationPaths, path)
	return append([]nativeOpenWithApplication{}, p.applications...), p.defaultID, nil
}
func (p *fakeOpenWithProvider) ApplicationsForContentType(contentType string) ([]nativeOpenWithApplication, string, error) {
	if p.contentApps != nil {
		return append([]nativeOpenWithApplication{}, p.contentApps[contentType]...), p.contentDefaultID[contentType], nil
	}
	return append([]nativeOpenWithApplication{}, p.applications...), p.defaultID, nil
}
func (p *fakeOpenWithProvider) Application(id string) (nativeOpenWithApplication, bool, error) {
	p.applicationCalls = append(p.applicationCalls, id)
	if p.applicationErr != nil {
		return nativeOpenWithApplication{}, false, p.applicationErr
	}
	application, ok := p.applicationByID[id]
	return application, ok, nil
}
func (p *fakeOpenWithProvider) Open(path string, application nativeOpenWithApplication) error {
	p.opened = append(p.opened, path+"|"+application.ApplicationID)
	return p.openErr
}
func (p *fakeOpenWithProvider) Choose(string, []nativeOpenWithApplication) (nativeOpenWithChoice, error) {
	if p.chooseStarted != nil {
		close(p.chooseStarted)
		<-p.chooseRelease
	}
	return p.choice, p.chooseErr
}
func (p *fakeOpenWithProvider) ValidateApplication(path string) (nativeOpenWithApplication, error) {
	p.validatedPaths = append(p.validatedPaths, path)
	return p.validated, p.validateErr
}

type fakeOpenWithAffinityStore struct {
	applicationID string
	byContentType map[string]string
	listCalls     int
	lookups       []string
	lookupErr     error
	saveErr       error
	deleteErr     error
	saved         []OpenWithAffinity
}

func (s *fakeOpenWithAffinityStore) ListOpenWithAffinities() ([]OpenWithAffinity, error) {
	s.listCalls++
	if s.lookupErr != nil {
		return nil, s.lookupErr
	}
	if s.byContentType == nil {
		if s.applicationID == "" {
			return []OpenWithAffinity{}, nil
		}
		return []OpenWithAffinity{{ContentTypeIdentifier: "public.plain-text", ApplicationBundleIdentifier: s.applicationID}}, nil
	}
	result := make([]OpenWithAffinity, 0, len(s.byContentType))
	for contentType, applicationID := range s.byContentType {
		result = append(result, OpenWithAffinity{ContentTypeIdentifier: contentType, ApplicationBundleIdentifier: applicationID})
	}
	return result, nil
}
func (s *fakeOpenWithAffinityStore) OpenWithAffinity(contentType string) (string, error) {
	s.lookups = append(s.lookups, contentType)
	if s.byContentType != nil {
		return s.byContentType[contentType], s.lookupErr
	}
	return s.applicationID, s.lookupErr
}

func TestOpenWithContentTypeForKnownRegularEntryDoesNotRestatPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "already-listed.txt")
	provider := &fakeOpenWithProvider{contentTypeByPath: map[string]string{path: "public.plain-text"}}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy()})
	browser.openWithProvider = provider

	contentType, err := browser.openWithContentTypeForKnownEntry(path, false)
	if err != nil {
		t.Fatalf("resolve known regular entry content type: %v", err)
	}
	if contentType != "public.plain-text" {
		t.Fatalf("expected public.plain-text, got %q", contentType)
	}
	if provider.contentCalls != 1 || len(provider.contentPaths) != 1 || provider.contentPaths[0] != path {
		t.Fatalf("expected direct provider resolution for known entry, got calls=%d paths=%v", provider.contentCalls, provider.contentPaths)
	}
}

func (s *fakeOpenWithAffinityStore) SaveOpenWithAffinity(contentType string, applicationID string) error {
	s.saved = append(s.saved, OpenWithAffinity{ContentTypeIdentifier: contentType, ApplicationBundleIdentifier: applicationID})
	s.applicationID = applicationID
	if s.byContentType != nil {
		s.byContentType[contentType] = applicationID
	}
	return s.saveErr
}
func (s *fakeOpenWithAffinityStore) DeleteOpenWithAffinity(contentType string) (bool, error) {
	if s.deleteErr != nil {
		return false, s.deleteErr
	}
	if s.byContentType != nil {
		if _, ok := s.byContentType[contentType]; !ok {
			return false, nil
		}
		delete(s.byContentType, contentType)
		return true, nil
	}
	if s.applicationID == "" {
		return false, nil
	}
	s.applicationID = ""
	return true, nil
}

func openWithTestBrowser(t *testing.T) (*Browser, string, *fakeOpenWithProvider, *fakeOpenWithAffinityStore) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "document.txt")
	if err := os.WriteFile(path, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := &fakeOpenWithProvider{
		contentTypes:    []string{"public.plain-text"},
		applications:    []nativeOpenWithApplication{{ApplicationID: "system.app", Name: "System", Path: "/Applications/System.app"}},
		defaultID:       "system.app",
		applicationByID: map[string]nativeOpenWithApplication{"system.app": {ApplicationID: "system.app", Name: "System", Path: "/Applications/System.app"}},
	}
	store := &fakeOpenWithAffinityStore{}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), OpenWithAffinityStore: store})
	browser.openWithProvider = provider
	return browser, path, provider, store
}

func TestListOpenWithApplicationsInjectsExactAffinityAndDeduplicates(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	store.applicationID = "preferred.app"
	provider.applicationByID["preferred.app"] = nativeOpenWithApplication{ApplicationID: "preferred.app", Name: "Preferred", Path: "/Applications/Preferred.app"}
	provider.applications = append(provider.applications, provider.applications[0])
	result := browser.ListOpenWithApplications(path)
	if result.Error != "" || result.ContentType != "public.plain-text" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if len(result.Applications) != 2 || result.Applications[0].ApplicationID != "preferred.app" || !result.Applications[0].Default {
		t.Fatalf("expected affinity first/default and duplicate removed: %#v", result.Applications)
	}
}

func TestListOpenWithApplicationsMovesSystemDefaultFirst(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	provider.applications = []nativeOpenWithApplication{
		{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"},
		{ApplicationID: "system.app", Name: "System", Path: "/Applications/System.app"},
	}
	result := browser.ListOpenWithApplications(path)
	if result.Error != "" || len(result.Applications) != 2 || result.Applications[0].ApplicationID != "system.app" || !result.Applications[0].Default {
		t.Fatalf("expected system default first: %#v", result)
	}
}

func TestListOpenWithApplicationsUsesSymlinkTargetForTypeButOriginalForDiscovery(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	link := filepath.Join(filepath.Dir(path), "document-link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	result := browser.ListOpenWithApplications(link)
	if result.Error != "" {
		t.Fatalf("list symlink: %#v", result)
	}
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.contentPaths) != 1 || provider.contentPaths[0] != target {
		t.Fatalf("content type did not use symlink target: %#v", provider.contentPaths)
	}
	provider.contentCalls = 0
	provider.contentPaths = nil
	provider.opened = nil
	resultAction := browser.OpenFileWithApplication(link, "system.app")
	if resultAction.Error != "" || len(provider.opened) != 1 || provider.opened[0] != link+"|system.app" {
		t.Fatalf("launch did not preserve original symlink: %#v opened=%v", resultAction, provider.opened)
	}
}

func TestListOpenWithApplicationsRetainsUnavailableAffinityAndFallsBack(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	store.applicationID = "missing.app"
	result := browser.ListOpenWithApplications(path)
	if result.Warning == "" || len(result.Applications) != 1 || !result.Applications[0].Default {
		t.Fatalf("expected warning and system fallback: %#v", result)
	}
	if store.applicationID != "missing.app" {
		t.Fatal("unavailable affinity was incorrectly removed")
	}
	provider.applicationByID["missing.app"] = nativeOpenWithApplication{ApplicationID: "missing.app", Name: "Restored", Path: "/Applications/Restored.app"}
	result = browser.ListOpenWithApplications(path)
	if result.Error != "" || len(result.Applications) != 2 || result.Applications[0].ApplicationID != "missing.app" || !result.Applications[0].Default {
		t.Fatalf("reinstalled affinity was not restored: %#v", result)
	}
}

func TestOpenWithAffinityManagerListsMissingApplicationsAndMutatesCache(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	store.byContentType = map[string]string{
		"public.plain-text": "missing.app",
		"public.json":       "json.app",
	}
	provider.contentTypeInfo = map[string]OpenWithContentTypeInfo{
		"public.plain-text": {Identifier: "public.plain-text", Description: "Plain text", FilenameExtensions: []string{"txt"}, MIMETypes: []string{"text/plain"}},
		"public.json":       {Identifier: "public.json", Description: "JSON", FilenameExtensions: []string{"json"}, MIMETypes: []string{"application/json"}},
	}
	provider.applicationByID["json.app"] = nativeOpenWithApplication{ApplicationID: "json.app", Name: "JSON App", Path: "/Applications/JSON.app", IconDataURL: "json-icon"}

	list := browser.ListOpenWithAffinities()
	if list.Error != "" || len(list.Affinities) != 2 {
		t.Fatalf("unexpected affinity list: %#v", list)
	}
	if !hasAffinityDetail(list.Affinities, "public.plain-text", "missing.app", false) {
		t.Fatalf("missing app was not retained: %#v", list.Affinities)
	}
	if !hasAffinityDetail(list.Affinities, "public.json", "json.app", true) {
		t.Fatalf("installed app was not enriched: %#v", list.Affinities)
	}

	browser.cacheFileIcon("file:txt", FileIcon{Key: "file:txt", DataURL: "stale"})
	provider.applicationByID["system.app"] = nativeOpenWithApplication{ApplicationID: "system.app", Name: "System", Path: "/Applications/System.app"}
	save := browser.SaveOpenWithAffinity("public.plain-text", "system.app")
	if save.Error != "" || !save.Saved || store.byContentType["public.plain-text"] != "system.app" {
		t.Fatalf("save affinity failed: %#v store=%#v", save, store.byContentType)
	}
	if len(browser.fileIconLRU.items) != 0 {
		t.Fatalf("save did not clear icon cache: %#v", browser.fileIconLRU.items)
	}

	browser.cacheFileIcon("file:txt", FileIcon{Key: "file:txt", DataURL: "stale"})
	deleted := browser.DeleteOpenWithAffinity("public.plain-text")
	if deleted.Error != "" || !deleted.Deleted {
		t.Fatalf("delete affinity failed: %#v", deleted)
	}
	if _, ok := store.byContentType["public.plain-text"]; ok || len(browser.fileIconLRU.items) != 0 {
		t.Fatalf("delete did not update store/cache: %#v cache=%#v", store.byContentType, browser.fileIconLRU.items)
	}

	_ = path
}

func TestOpenWithAffinityManagerResolvesContentTypes(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	provider.contentTypeInfo = map[string]OpenWithContentTypeInfo{
		"public.plain-text": {Identifier: "public.plain-text", Description: "Plain text", FilenameExtensions: []string{"txt"}, MIMETypes: []string{"text/plain"}},
		"public.markdown":   {Identifier: "public.markdown", Description: "Markdown", FilenameExtensions: []string{"md"}, MIMETypes: []string{"text/markdown"}},
	}
	provider.extensionTypes = map[string]OpenWithContentTypeInfo{
		"md": {Identifier: "public.markdown", Description: "Markdown", FilenameExtensions: []string{"md"}, MIMETypes: []string{"text/markdown"}},
	}
	provider.contentApps = map[string][]nativeOpenWithApplication{
		"public.plain-text": {{ApplicationID: "system.app", Name: "System", Path: "/Applications/System.app"}},
		"public.markdown":   {{ApplicationID: "markdown.app", Name: "Markdown", Path: "/Applications/Markdown.app"}},
	}
	provider.contentDefaultID = map[string]string{"public.plain-text": "system.app", "public.markdown": "markdown.app"}

	byPath := browser.ResolveOpenWithContentTypeForPath(path)
	if byPath.Error != "" || byPath.ContentType.Identifier != "public.plain-text" || len(byPath.Applications) == 0 {
		t.Fatalf("resolve by path failed: %#v", byPath)
	}
	byExtension := browser.ResolveOpenWithContentTypeForExtension(".md")
	if byExtension.Error != "" || byExtension.ContentType.Identifier != "public.markdown" || len(byExtension.Applications) != 1 || !byExtension.Applications[0].Default {
		t.Fatalf("resolve by extension failed: %#v", byExtension)
	}
	byID := browser.ResolveOpenWithContentTypeIdentifier("public.markdown")
	if byID.Error != "" || byID.ContentType.Identifier != "public.markdown" {
		t.Fatalf("resolve by identifier failed: %#v", byID)
	}
}

func TestOpenWithAffinityManagerResolvePathAllowsSandboxMetadataRead(t *testing.T) {
	_, path, provider, _ := openWithTestBrowser(t)
	sandbox, err := NewFilesystemPolicy(FilesystemModeSandbox, filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	sandboxBrowser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: sandbox})
	sandboxBrowser.openWithProvider = provider

	result := sandboxBrowser.ResolveOpenWithContentTypeForPath(path)
	if result.Error != "" || result.ContentType.Identifier != "public.plain-text" || provider.contentCalls != 1 {
		t.Fatalf("sandbox metadata resolve failed: %#v contentCalls=%d", result, provider.contentCalls)
	}
	if list := sandboxBrowser.ListOpenWithApplications(path); list.Error == "" {
		t.Fatalf("sandbox launch listing should still be denied: %#v", list)
	}
}

func TestOpenWithAffinityManagerRejectsInvalidResolveAndMutationInputs(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	cases := []string{"rizek://network", "rizek://archive/session/root", "sftp://session/path", filepath.Dir(path), os.DevNull}
	for _, candidate := range cases {
		before := provider.contentCalls
		result := browser.ResolveOpenWithContentTypeForPath(candidate)
		if result.Error == "" || provider.contentCalls != before {
			t.Fatalf("%q reached provider: %#v contentCalls=%d before=%d", candidate, result, provider.contentCalls, before)
		}
	}
	if result := browser.ResolveOpenWithContentTypeForExtension(" "); result.Error == "" {
		t.Fatalf("blank extension accepted: %#v", result)
	}
	if result := browser.ResolveOpenWithContentTypeIdentifier(" "); result.Error == "" {
		t.Fatalf("blank identifier accepted: %#v", result)
	}
	if result := browser.SaveOpenWithAffinity("", "system.app"); result.Error == "" {
		t.Fatalf("blank content type saved: %#v", result)
	}
	if result := browser.SaveOpenWithAffinity("public.plain-text", "missing.app"); result.Error == "" {
		t.Fatalf("missing app saved: %#v", result)
	}
	store.saveErr = errors.New("preferences unwritable")
	if result := browser.SaveOpenWithAffinity("public.plain-text", "system.app"); result.Error == "" || result.Saved {
		t.Fatalf("store save error ignored: %#v", result)
	}
	store.saveErr = nil
	store.applicationID = ""
	store.deleteErr = errors.New("delete failed")
	if result := browser.DeleteOpenWithAffinity("public.plain-text"); result.Error == "" || result.Deleted {
		t.Fatalf("store delete error ignored: %#v", result)
	}
	store.deleteErr = nil
	browser.cacheFileIcon("file:txt", FileIcon{Key: "file:txt", DataURL: "stale"})
	if result := browser.DeleteOpenWithAffinity("public.unknown"); result.Error != "" || result.Deleted || len(browser.fileIconLRU.items) != 1 {
		t.Fatalf("missing delete should be a no-op without cache clear: %#v cache=%#v", result, browser.fileIconLRU.items)
	}
	store.lookupErr = errors.New("preferences corrupt")
	if result := browser.ListOpenWithAffinities(); result.Error == "" {
		t.Fatalf("list error ignored: %#v", result)
	}
}

func hasAffinityDetail(details []OpenWithAffinityDetail, contentType string, applicationID string, installed bool) bool {
	for _, detail := range details {
		if detail.ContentType.Identifier == contentType && detail.ApplicationID == applicationID && detail.Installed == installed {
			return true
		}
	}
	return false
}

func TestOpenFileWithApplicationRevalidatesAllowedApplicationAndType(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	result := browser.OpenFileWithApplication(path, "guessed.app")
	if result.Error == "" || len(provider.opened) != 0 {
		t.Fatalf("guessed id reached launch: %#v", result)
	}

	provider.contentTypes = []string{"public.plain-text", "public.jpeg"}
	provider.contentCalls = 0
	result = browser.OpenFileWithApplication(path, "system.app")
	if result.Error == "" || len(provider.opened) != 0 {
		t.Fatalf("type race reached launch: %#v", result)
	}
}

func TestOpenFileWithApplicationRejectsReplacementAndFinalTypeReadFailure(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	provider.contentHook = func(call int, currentPath string) {
		if call != 2 {
			return
		}
		replacement := currentPath + ".replacement"
		if err := os.WriteFile(replacement, []byte("replacement"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, currentPath); err != nil {
			t.Fatal(err)
		}
	}
	if result := browser.OpenFileWithApplication(path, "system.app"); result.Error == "" || len(provider.opened) != 0 {
		t.Fatalf("replacement reached launch: %#v", result)
	}

	browser, path, provider, _ = openWithTestBrowser(t)
	provider.contentErrs = []error{nil, nil, errors.New("type unavailable")}
	if result := browser.OpenFileWithApplication(path, "system.app"); result.Error == "" || len(provider.opened) != 0 {
		t.Fatalf("final type read failure reached launch: %#v", result)
	}
}

func TestOpenFileWithApplicationOpensOnceWithoutSavingAffinity(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	result := browser.OpenFileWithApplication(path, "system.app")
	if result.Error != "" || !result.Launched || result.AffinitySaved || len(provider.opened) != 1 || len(store.saved) != 0 {
		t.Fatalf("unexpected action result: %#v opened=%v saved=%v", result, provider.opened, store.saved)
	}
}

func TestOpenFileWithOtherApplicationCancelRememberAndSaveFailure(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.choice = nativeOpenWithChoice{Canceled: true}
	if result := browser.OpenFileWithOtherApplication(path); !result.Canceled || result.Launched {
		t.Fatalf("unexpected cancel: %#v", result)
	}

	provider.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validated = nativeOpenWithApplication{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"}
	store.saveErr = errors.New("disk full")
	result := browser.OpenFileWithOtherApplication(path)
	if !result.Launched || result.AffinitySaved || result.Warning == "" || len(store.saved) != 1 {
		t.Fatalf("expected opened-but-not-saved result: %#v saved=%v", result, store.saved)
	}
	store.saveErr = nil
	result = browser.OpenFileWithOtherApplication(path)
	if !result.Launched || !result.AffinitySaved || len(store.saved) != 2 || store.saved[1].ContentTypeIdentifier != "public.plain-text" {
		t.Fatalf("expected exact type affinity: %#v saved=%v", result, store.saved)
	}
}

func TestOpenFileWithOtherApplicationUsesRecommendedAppSelection(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.applications = []nativeOpenWithApplication{{ApplicationID: "vscode.app", Name: "Visual Studio Code", Path: "/Applications/Visual Studio Code.app"}}
	provider.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Visual Studio Code.app"}}
	provider.validateErr = errors.New("raw app path validation should not be used for a recommended app")

	result := browser.OpenFileWithOtherApplication(path)
	if result.Error != "" || !result.Launched || !result.AffinitySaved || result.ApplicationID != "vscode.app" {
		t.Fatalf("recommended chooser app was not used: %#v", result)
	}
	if len(provider.validatedPaths) != 0 {
		t.Fatalf("recommended chooser app unexpectedly used raw validation: %v", provider.validatedPaths)
	}
	if len(provider.opened) != 1 || provider.opened[0] != path+"|vscode.app" {
		t.Fatalf("recommended app was not opened: %v", provider.opened)
	}
	if len(store.saved) != 1 || store.saved[0].ApplicationBundleIdentifier != "vscode.app" || store.saved[0].ContentTypeIdentifier != "public.plain-text" {
		t.Fatalf("recommended app affinity was not saved: %v", store.saved)
	}
}

func TestOpenFileWithOtherApplicationUnknownTypeCannotRemember(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.contentTypes = nil
	provider.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validated = nativeOpenWithApplication{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"}
	result := browser.OpenFileWithOtherApplication(path)
	if !result.Launched || result.AffinitySaved || result.Warning == "" || len(store.saved) != 0 {
		t.Fatalf("unexpected unknown type result: %#v", result)
	}
}

func TestOpenFileWithOtherApplicationUnknownTypeRejectsReplacementAfterChooser(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	provider.contentErr = errors.New("type unavailable")
	provider.chooseStarted = make(chan struct{})
	provider.chooseRelease = make(chan struct{})
	provider.choice = nativeOpenWithChoice{Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validated = nativeOpenWithApplication{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"}
	resultChannel := make(chan OpenWithActionResult, 1)
	go func() { resultChannel <- browser.OpenFileWithOtherApplication(path) }()
	<-provider.chooseStarted
	replacement := path + ".replacement"
	if err := os.WriteFile(replacement, []byte("replacement"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	close(provider.chooseRelease)
	result := <-resultChannel
	if result.Error == "" || result.Launched || len(provider.opened) != 0 {
		t.Fatalf("unknown-type replacement reached launch: %#v opened=%v", result, provider.opened)
	}
}

func TestOpenFileWithOtherApplicationUncheckedAndMissingBundleDoNotSave(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.choice = nativeOpenWithChoice{Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validated = nativeOpenWithApplication{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"}
	if result := browser.OpenFileWithOtherApplication(path); result.Error != "" || !result.Launched || result.AffinitySaved || len(store.saved) != 0 {
		t.Fatalf("unchecked chooser changed affinity: %#v saved=%v", result, store.saved)
	}
	provider.choice.Remember = true
	provider.validated.ApplicationID = ""
	result := browser.OpenFileWithOtherApplication(path)
	if result.Error != "" || !result.Launched || result.AffinitySaved || result.Warning == "" || len(store.saved) != 0 {
		t.Fatalf("missing bundle id was remembered: %#v saved=%v", result, store.saved)
	}
}

func TestOpenFileWithOtherApplicationValidationFailureDoesNotSave(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validateErr = errors.New("invalid app")
	if result := browser.OpenFileWithOtherApplication(path); result.Error == "" || result.Launched || len(store.saved) != 0 {
		t.Fatalf("validation failure reached launch/save: %#v", result)
	}
}

func TestOpenFileWithOtherApplicationRememberSavesBeforeLaunchFailure(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	provider.choice = nativeOpenWithChoice{Remember: true, Application: nativeOpenWithApplication{Path: "/Applications/Other.app"}}
	provider.validateErr = nil
	provider.validated = nativeOpenWithApplication{ApplicationID: "other.app", Name: "Other", Path: "/Applications/Other.app"}
	provider.openErr = errors.New("launch failed")
	result := browser.OpenFileWithOtherApplication(path)
	if result.Error == "" || result.Launched || !result.AffinitySaved || len(store.saved) != 1 || store.saved[0].ContentTypeIdentifier != "public.plain-text" {
		t.Fatalf("launch failure did not keep saved affinity: %#v saved=%v", result, store.saved)
	}
}

func TestOpenFileWithOtherApplicationSerializesChooser(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	provider.chooseStarted = make(chan struct{})
	provider.chooseRelease = make(chan struct{})
	provider.choice = nativeOpenWithChoice{Canceled: true}
	var first OpenWithActionResult
	var wait sync.WaitGroup
	wait.Add(1)
	go func() { defer wait.Done(); first = browser.OpenFileWithOtherApplication(path) }()
	<-provider.chooseStarted
	second := browser.OpenFileWithOtherApplication(path)
	if second.Error == "" {
		t.Fatalf("expected concurrent chooser rejection: %#v", second)
	}
	close(provider.chooseRelease)
	wait.Wait()
	if !first.Canceled {
		t.Fatalf("first chooser did not complete: %#v", first)
	}
}

func TestOpenWithRejectsRemoteVirtualDirectorySpecialAndSandboxBeforeProvider(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	cases := []string{"rizek://network", "rizek://archive/session/root", "sftp://session/path", filepath.Dir(path), os.DevNull}
	for _, candidate := range cases {
		before := provider.contentCalls
		result := browser.ListOpenWithApplications(candidate)
		if result.Error == "" || provider.contentCalls != before {
			t.Fatalf("%q reached provider: %#v", candidate, result)
		}
		if action := browser.OpenFileWithApplication(candidate, "system.app"); action.Error == "" {
			t.Fatalf("explicit action accepted %q: %#v", candidate, action)
		}
		if action := browser.OpenFileWithOtherApplication(candidate); action.Error == "" {
			t.Fatalf("chooser accepted %q: %#v", candidate, action)
		}
	}
	sandbox, err := NewFilesystemPolicy(FilesystemModeSandbox, filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	sandboxBrowser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: sandbox})
	sandboxBrowser.openWithProvider = provider
	before := provider.contentCalls
	if result := sandboxBrowser.ListOpenWithApplications(path); result.Error == "" || provider.contentCalls != before {
		t.Fatalf("sandbox reached provider: %#v", result)
	}
}

func TestOpenFileUsesAffinityAndFallsBackWithWarning(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	store.applicationID = "system.app"
	result := browser.OpenFile(path)
	if result.Error != "" || result.Launcher != "System" || len(provider.opened) != 1 {
		t.Fatalf("affinity not used: %#v", result)
	}

	provider.openErr = errors.New("launch failed")
	browser.fileOpenRunner = func(_ context.Context, _ string) (string, error) { return "fallback", nil }
	result = browser.OpenFile(path)
	if result.Error != "" || result.Launcher != "fallback" || result.Warning == "" {
		t.Fatalf("fallback missing: %#v", result)
	}
}

func TestOpenFileAffinityReplacementAndIndeterminateLaunchDoNotFallback(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	store.applicationID = "system.app"
	fallbackCalls := 0
	browser.fileOpenRunner = func(_ context.Context, _ string) (string, error) {
		fallbackCalls++
		return "fallback", nil
	}
	provider.contentHook = func(call int, currentPath string) {
		if call != 2 {
			return
		}
		replacement := currentPath + ".replacement"
		if err := os.WriteFile(replacement, []byte("replacement"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, currentPath); err != nil {
			t.Fatal(err)
		}
	}
	result := browser.OpenFile(path)
	if result.Error == "" || fallbackCalls != 0 || len(provider.opened) != 0 {
		t.Fatalf("replacement fell through to default open: %#v fallback=%d opened=%v", result, fallbackCalls, provider.opened)
	}

	browser, path, provider, store = openWithTestBrowser(t)
	store.applicationID = "system.app"
	fallbackCalls = 0
	browser.fileOpenRunner = func(_ context.Context, _ string) (string, error) {
		fallbackCalls++
		return "fallback", nil
	}
	provider.openErr = &openWithLaunchIndeterminateError{message: "launch outcome unknown"}
	result = browser.OpenFile(path)
	if result.Error == "" || fallbackCalls != 0 || len(provider.opened) != 1 {
		t.Fatalf("indeterminate launch was retried through the default: %#v fallback=%d", result, fallbackCalls)
	}
}

func TestOpenFileMissingAffinityAndPreferenceReadErrorsFallBackAndRetain(t *testing.T) {
	browser, path, provider, store := openWithTestBrowser(t)
	browser.fileOpenRunner = func(_ context.Context, _ string) (string, error) { return "fallback", nil }
	store.applicationID = "missing.app"
	result := browser.OpenFile(path)
	if result.Error != "" || result.Launcher != "fallback" || result.Warning == "" || store.applicationID != "missing.app" {
		t.Fatalf("missing affinity did not fall back/retain: %#v", result)
	}
	store.lookupErr = errors.New("preferences corrupt")
	result = browser.OpenFile(path)
	if result.Error != "" || result.Launcher != "fallback" || result.Warning == "" || len(provider.opened) != 0 {
		t.Fatalf("preference error did not fall back: %#v", result)
	}
}

func TestOpenWithPassesAbsoluteFilesystemPathDirectlyToProvider(t *testing.T) {
	browser, path, provider, _ := openWithTestBrowser(t)
	result := browser.ListOpenWithApplications(path)
	if result.Error != "" || len(provider.applicationPaths) != 1 || provider.applicationPaths[0] != path {
		t.Fatalf("filesystem path was not passed directly: %#v paths=%v", result, provider.applicationPaths)
	}
}
