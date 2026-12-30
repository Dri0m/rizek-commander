package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	directorySizeCountSnapshotEvent = "rizek:directory-size-count-snapshot"
	sftpPrivateKeyMaxBytes          = 1024 * 1024
)

// App struct
type App struct {
	dockMutex                 sync.Mutex
	dock                      *dockController
	ctx                       context.Context
	browser                   *fsbrowser.Browser
	preferences               *preferencesStore
	lastPanelPaths            *lastPanelPathsStore
	credentials               credentialStore
	nativeDragOutMonitorReady bool
	nativeDragOutInstallError string
	effectiveResourceLimits   fsbrowser.ResourceLimitPreferences
	effectiveArchiveTemporary fsbrowser.ArchiveTemporaryStoragePreferences
	startupPreferencesWarning string
	preferencesStateMutex     sync.RWMutex
}

// NewApp creates a new App application struct
func NewApp() *App {
	config, configErr := loadAppConfigFromEnvAndArgs(os.Environ(), os.Args[1:])
	adaptiveResultOverrides, adaptiveResultOverridesErr := loadE2EAdaptiveResultOverrides(os.Environ(), config.fsMode)
	if configErr == nil && adaptiveResultOverridesErr != nil {
		configErr = adaptiveResultOverridesErr
	}
	policy, policyErr := config.filesystemPolicy()
	networkProvider, networkProviderErr := config.networkLocationProvider(policy)
	remoteDialer, remoteDialerErr := config.remoteDialer(policy)
	// The read-only policy covers local files only, so SFTP and network
	// locations are switched off with it.
	failClosed := func(err error) {
		policy = fsbrowser.NewReadonlyFilesystemPolicy(err)
		networkProvider = fsbrowser.NewUnavailableNetworkLocationProvider()
		remoteDialer = fsbrowser.NewUnavailableRemoteDialer()
	}
	if configErr != nil {
		if policy != nil {
			_ = policy.Close()
		}
		failClosed(configErr)
	} else if policyErr != nil {
		failClosed(policyErr)
	} else if networkProviderErr != nil {
		failClosed(networkProviderErr)
	} else if remoteDialerErr != nil {
		failClosed(remoteDialerErr)
	}

	preferences := newPreferencesStore(config.configDir)
	effectiveResourceLimits, effectiveArchiveTemporary, privateTemporaryRoot, startupPreferencesWarning := loadStartupBrowserLimits(preferences)
	browserOptions := fsbrowser.BrowserOptions{
		DefaultPath:           config.startPath,
		FileOpsPolicy:         policy,
		NetworkProvider:       networkProvider,
		RemoteDialer:          remoteDialer,
		SFTPHostKeyStore:      preferences,
		OpenWithAffinityStore: preferences,
		StartupLimits:         fsbrowser.BrowserStartupLimits{Resources: effectiveResourceLimits, ArchiveTemporary: effectiveArchiveTemporary, PrivateTemporaryRoot: privateTemporaryRoot},
	}
	configureE2ETrash(&browserOptions, config.fsSandboxRoot)
	startupFailed := configErr != nil || policyErr != nil || networkProviderErr != nil || remoteDialerErr != nil
	if err := configureE2EIsolation(&browserOptions, os.Getenv("RIZEK_E2E_STATE_DIR")); err != nil && !startupFailed && policy != nil {
		_ = policy.Close()
		failClosed(err)
		browserOptions.FileOpsPolicy = policy
		browserOptions.NetworkProvider = networkProvider
		browserOptions.RemoteDialer = remoteDialer
	}
	browser, browserErr := newBrowserWithE2EAdaptiveResultOverrides(browserOptions, adaptiveResultOverrides)
	if browserErr != nil {
		if policy != nil {
			_ = policy.Close()
		}
		failClosed(browserErr)
		browserOptions.FileOpsPolicy = policy
		browserOptions.NetworkProvider = networkProvider
		browserOptions.RemoteDialer = remoteDialer
		browser = fsbrowser.NewBrowserWithOptions(browserOptions)
	}
	return &App{
		browser:                   browser,
		preferences:               preferences,
		lastPanelPaths:            newLastPanelPathsStore(config.configDir, config.lastPanelPathsEnabled()),
		credentials:               newAppCredentialStore(),
		effectiveResourceLimits:   effectiveResourceLimits,
		effectiveArchiveTemporary: effectiveArchiveTemporary,
		startupPreferencesWarning: startupPreferencesWarning,
	}
}

func loadStartupBrowserLimits(preferences *preferencesStore) (fsbrowser.ResourceLimitPreferences, fsbrowser.ArchiveTemporaryStoragePreferences, string, string) {
	loaded := preferences.LoadPreferencesSnapshot()
	resources := loaded.Preferences.ResourceLimits
	archive := loaded.Preferences.ArchiveTemporaryStorage
	warning := loaded.Error
	privateRoot := ""
	if warning == "" && archive.TemporaryBase != "" {
		var err error
		privateRoot, err = fsbrowser.ValidatePrivateTemporaryBase(archive.TemporaryBase, archive.MinimumFreeReserveBytes)
		if err != nil {
			warning = fmt.Sprintf("temporary-storage preference unavailable; using the system default for this run: %v", err)
			archive.TemporaryBase = ""
		}
	}
	return resources, archive, privateRoot, warning
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.startupPreferencesWarning != "" {
		wailsRuntime.LogWarningf(ctx, "%s", a.startupPreferencesWarning)
	}
	a.browser.SetDirectorySizeCountSnapshotEmitter(func(snapshot fsbrowser.DirectorySizeCountSnapshot) {
		wailsRuntime.EventsEmit(ctx, directorySizeCountSnapshotEvent, snapshot)
	})
	if nativeDragOutPlatformSupported() {
		if err := installNativeDragOutMonitor(); err != nil {
			a.nativeDragOutMonitorReady = false
			a.nativeDragOutInstallError = err.Error()
			wailsRuntime.LogErrorf(ctx, "install native drag-out monitor: %v", err)
		} else {
			a.nativeDragOutMonitorReady = true
			a.nativeDragOutInstallError = ""
		}
	}
	a.startVolumeMonitoring(ctx)
}

func (a *App) shutdown(ctx context.Context) {
	a.stopDock()
	uninstallNativeDragOutMonitor()
	closeBrowserForShutdown(a.browser, func(err error) {
		wailsRuntime.LogErrorf(ctx, "close browser: %v", err)
	})
}

func closeBrowserForShutdown(closer interface{ Close() error }, report func(error)) {
	if err := closer.Close(); err != nil && report != nil {
		report(err)
	}
}

func (a *App) startVolumeMonitoring(ctx context.Context) {
	err := a.browser.StartVolumeChangeMonitoring(ctx, func(event fsbrowser.VolumeChangeEvent) {
		wailsRuntime.EventsEmit(ctx, "rizek:volumes-changed", event)
	})
	if err != nil {
		wailsRuntime.LogErrorf(ctx, "start volume monitoring: %v", err)
	}
}

func (a *App) OpenDirectory(request fsbrowser.DirectoryOpenRequest) fsbrowser.DirectoryOpenResult {
	return a.browser.OpenDirectory(request)
}

func (a *App) CancelDirectoryOpen(requestID string) {
	a.browser.CancelDirectoryOpen(requestID)
}

func (a *App) StartFlatView(request fsbrowser.FlatViewRequest) fsbrowser.FlatViewSnapshot {
	return a.browser.StartFlatView(request)
}

func (a *App) GetFlatViewSnapshot(operationID string) fsbrowser.FlatViewSnapshot {
	return a.browser.GetFlatViewSnapshot(operationID)
}

func (a *App) GetVirtualResultDescriptor(sessionID string) (fsbrowser.VirtualResultDescriptor, error) {
	return a.browser.GetVirtualResultDescriptor(sessionID)
}

func (a *App) GetVirtualResultPage(request fsbrowser.VirtualResultPageRequest) (fsbrowser.VirtualResultPage, error) {
	return a.browser.GetVirtualResultPage(request)
}

func (a *App) SortVirtualResult(sessionID string, expectedGeneration string, expectedOrder uint64, sort fsbrowser.VirtualResultSort) (fsbrowser.VirtualResultDescriptor, error) {
	return a.browser.SortVirtualResult(sessionID, expectedGeneration, expectedOrder, sort)
}

func (a *App) CloseVirtualResultSession(sessionID string) error {
	return a.browser.CloseVirtualResultSession(sessionID)
}

func (a *App) CancelFlatView(operationID string) fsbrowser.FlatViewSnapshot {
	return a.browser.CancelFlatView(operationID)
}

func (a *App) CloseFlatView(operationID string) error {
	return a.browser.CloseFlatView(operationID)
}

func (a *App) StartFileSearch(request fsbrowser.FileSearchRequest) fsbrowser.FileSearchSnapshot {
	return a.browser.StartFileSearch(request)
}

func (a *App) GetFileSearchSnapshot(searchID string) fsbrowser.FileSearchSnapshot {
	return a.browser.GetFileSearchSnapshot(searchID)
}

func (a *App) StopFileSearch(searchID string) fsbrowser.FileSearchSnapshot {
	return a.browser.StopFileSearch(searchID)
}

func (a *App) PauseFileSearch(searchID string) fsbrowser.FileSearchSnapshot {
	return a.browser.PauseFileSearch(searchID)
}

func (a *App) ResumeFileSearch(searchID string) fsbrowser.FileSearchSnapshot {
	return a.browser.ResumeFileSearch(searchID)
}

func (a *App) AnswerFileSearchError(searchID string, promptID string, action string) fsbrowser.FileSearchSnapshot {
	return a.browser.AnswerFileSearchError(searchID, promptID, action)
}

func (a *App) CloseFileSearch(searchID string) error {
	return a.browser.CloseFileSearch(searchID)
}

func (a *App) CloseAllFileSearches() error {
	return a.browser.CloseAllFileSearches()
}

func (a *App) ReclaimArchiveBrowseSessionForPath(path string) bool {
	return a.browser.ReclaimArchiveBrowseSessionForPath(path)
}

// OpenNetworkLocation opens a virtual Network row and returns the mounted path.
func (a *App) OpenNetworkLocation(path string) fsbrowser.NetworkOpenResult {
	return a.browser.OpenNetworkLocation(path)
}

func (a *App) withSFTPSecretFlags(profiles []fsbrowser.SFTPProfile) []fsbrowser.SFTPProfile {
	next := make([]fsbrowser.SFTPProfile, len(profiles))
	copy(next, profiles)
	if a.credentials == nil {
		return next
	}
	for index := range next {
		profileID := next[index].ID
		if profileID == "" {
			continue
		}
		if _, ok, err := a.credentials.Get(sftpPasswordAccount(profileID)); err == nil && ok {
			next[index].HasSavedPassword = true
		}
		if _, ok, err := a.credentials.Get(sftpKeyPassphraseAccount(profileID)); err == nil && ok {
			next[index].HasSavedKeyPassphrase = true
		}
	}
	return next
}

func (a *App) sftpProfileByID(profileID string) (fsbrowser.SFTPProfile, string) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return fsbrowser.SFTPProfile{}, "SFTP profile id is required"
	}
	if a.preferences == nil {
		return fsbrowser.SFTPProfile{}, "SFTP profiles are unavailable"
	}
	result := a.preferences.ListSFTPProfiles()
	if result.Error != "" {
		return fsbrowser.SFTPProfile{}, result.Error
	}
	for _, profile := range result.Profiles {
		if profile.ID == profileID {
			return profile, ""
		}
	}
	return fsbrowser.SFTPProfile{}, "SFTP profile not found"
}

func (a *App) sftpSecrets(profile fsbrowser.SFTPProfile, request fsbrowser.SFTPConnectRequest) (fsbrowser.SFTPSecrets, error) {
	var secrets fsbrowser.SFTPSecrets
	switch profile.AuthMethod {
	case fsbrowser.SFTPAuthPassword:
		password := request.Password
		if password == "" && a.credentials != nil {
			stored, ok, err := a.credentials.Get(sftpPasswordAccount(profile.ID))
			if err != nil {
				return secrets, err
			}
			if ok {
				password = stored
			}
		}
		if password == "" {
			return secrets, errors.New("SFTP password is required")
		}
		secrets.Password = password
	case fsbrowser.SFTPAuthPrivateKey:
		if a.browser == nil {
			return secrets, errors.New("filesystem browser is unavailable")
		}
		keyData, err := a.browser.ReadPolicyFile(profile.KeyPath, sftpPrivateKeyMaxBytes)
		if err != nil {
			return secrets, fmt.Errorf("read private key: %w", err)
		}
		if len(keyData) > sftpPrivateKeyMaxBytes {
			return secrets, fmt.Errorf("private key is larger than %d bytes", sftpPrivateKeyMaxBytes)
		}
		secrets.KeyData = keyData
		passphrase := request.KeyPassphrase
		if passphrase == "" && a.credentials != nil {
			stored, ok, err := a.credentials.Get(sftpKeyPassphraseAccount(profile.ID))
			if err != nil {
				return secrets, err
			}
			if ok {
				passphrase = stored
			}
		}
		secrets.KeyPassphrase = passphrase
	case fsbrowser.SFTPAuthAgent:
	default:
		return secrets, fmt.Errorf("unsupported SFTP auth method: %s", profile.AuthMethod)
	}
	return secrets, nil
}

func (a *App) ListSFTPProfiles() fsbrowser.SFTPProfilesResult {
	if a.preferences == nil {
		return fsbrowser.SFTPProfilesResult{Profiles: []fsbrowser.SFTPProfile{}}
	}
	result := a.preferences.ListSFTPProfiles()
	result.Profiles = a.withSFTPSecretFlags(result.Profiles)
	return result
}

func (a *App) ListSFTPKnownHosts() fsbrowser.SFTPKnownHostsResult {
	if a.preferences == nil {
		return fsbrowser.SFTPKnownHostsResult{Hosts: []fsbrowser.SFTPKnownHost{}}
	}
	return a.preferences.ListSFTPKnownHosts()
}

func (a *App) ForgetSFTPHostKey(host string, port int) fsbrowser.SFTPForgetKnownHostResult {
	if a.preferences == nil {
		return fsbrowser.SFTPForgetKnownHostResult{Host: strings.ToLower(strings.TrimSpace(host)), Port: port}
	}
	result := a.preferences.ForgetSFTPHostKey(host, port)
	if result.Forgotten && result.Error == "" && a.browser != nil {
		a.browser.RecordSFTPHostKeyAudit("sftp-host-key-forgotten", result.Host, result.Port, "")
	}
	return result
}

func (a *App) SaveSFTPProfile(request fsbrowser.SFTPProfileSaveRequest) fsbrowser.SFTPProfileResult {
	if a.preferences == nil {
		return fsbrowser.SFTPProfileResult{Profile: request.Profile}
	}
	normalized, err := normalizeSFTPProfileForPreferences(request.Profile)
	if err != nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: err.Error()}
	}
	profiles := a.preferences.ListSFTPProfiles()
	if profiles.Error != "" {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: profiles.Error}
	}
	previous, hadPrevious := sftpProfileByNormalizedID(profiles.Profiles, normalized.ID)
	operations := planSFTPProfileCredentialOperations(request, normalized, previous, hadPrevious)
	if len(operations) > 0 && a.credentials == nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: "SFTP profile was not saved because secure credential storage is unavailable."}
	}
	snapshots, snapshotErr := a.snapshotSFTPProfileCredentials(operations)
	if snapshotErr != "" {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: snapshotErr}
	}

	result := a.preferences.SaveSFTPProfile(normalized)
	if result.Error != "" {
		return result
	}
	profileID := result.Profile.ID
	for _, operation := range operations {
		if err := a.applySFTPProfileCredentialOperation(operation); err != nil {
			rollbackFailures := a.rollbackSFTPProfileSave(profileID, previous, hadPrevious, snapshots)
			result.Error = sftpProfileCredentialFailureMessage(operation, rollbackFailures)
			return result
		}
	}
	result.Profile = applySFTPProfileCredentialFlags(a.withSFTPSecretFlags([]fsbrowser.SFTPProfile{result.Profile})[0], operations)
	return result
}

func (a *App) DeleteSFTPProfile(profileID string) fsbrowser.SFTPProfileResult {
	if a.preferences == nil {
		return fsbrowser.SFTPProfileResult{}
	}
	profile, errText := a.sftpProfileByID(profileID)
	if errText != "" {
		return fsbrowser.SFTPProfileResult{Error: errText}
	}
	var snapshots map[string]sftpCredentialSnapshot
	if a.credentials != nil {
		operations := sftpProfileDeleteCredentialOperations(profile.ID)
		var snapshotErr string
		snapshots, snapshotErr = a.snapshotSFTPProfileCredentialsForDelete(operations)
		if snapshotErr != "" {
			return fsbrowser.SFTPProfileResult{Profile: profile, Error: snapshotErr}
		}
		for _, operation := range operations {
			if err := a.applySFTPProfileCredentialOperation(operation); err != nil {
				rollbackFailures := a.rollbackSFTPProfileDeleteCredentials(snapshots)
				return fsbrowser.SFTPProfileResult{Profile: profile, Error: sftpProfileDeleteCredentialFailureMessage(operation, rollbackFailures)}
			}
		}
	}
	result := a.preferences.DeleteSFTPProfile(profile.ID)
	if result.Error != "" {
		// The profile stays, so its credentials go back, best effort.
		a.rollbackSFTPProfileDeleteCredentials(snapshots)
	}
	return result
}

func (a *App) MoveSFTPProfile(profileID string, delta int) fsbrowser.SFTPProfilesResult {
	if a.preferences == nil {
		return fsbrowser.SFTPProfilesResult{Profiles: []fsbrowser.SFTPProfile{}}
	}
	result := a.preferences.MoveSFTPProfile(profileID, delta)
	result.Profiles = a.withSFTPSecretFlags(result.Profiles)
	return result
}

func (a *App) ConnectSFTP(request fsbrowser.SFTPConnectRequest) fsbrowser.SFTPConnectResult {
	profile, resultErr := a.sftpProfileByID(request.ProfileID)
	if resultErr != "" {
		return appSFTPConnectValidationFailure(errors.New(resultErr))
	}
	secrets, err := a.sftpSecrets(profile, request)
	if err != nil {
		return appSFTPConnectValidationFailure(err)
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.browser.OpenSFTPSession(ctx, profile, secrets, request)
}

func (a *App) ReconnectSFTPOperation(request fsbrowser.SFTPReconnectOperationRequest) fsbrowser.SFTPReconnectOperationResult {
	profile, err := a.browser.SFTPReconnectOperationProfile(request)
	if err != nil {
		return appSFTPReconnectFailure(err)
	}
	connectRequest := fsbrowser.SFTPConnectRequest{
		ProfileID:     profile.ID,
		Password:      request.Password,
		KeyPassphrase: request.KeyPassphrase,
		ChallengeID:   request.ChallengeID,
		TrustDecision: request.TrustDecision,
	}
	secrets, err := a.sftpSecrets(profile, connectRequest)
	if err != nil {
		return appSFTPReconnectValidationFailure(err)
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	result := a.browser.ReconnectSFTPOperation(ctx, request, secrets)
	if result.Error != "" || result.Challenge != nil {
		return result
	}
	if err := a.saveSFTPReconnectCredentials(profile, request.Password, request.SavePassword, request.KeyPassphrase, request.SavePassphrase); err != nil {
		result.Error = err.Error()
		result.Failure = appSFTPReconnectFailure(err).Failure
	}
	return result
}

func (a *App) ReconnectSFTPSession(request fsbrowser.SFTPReconnectSessionRequest) fsbrowser.SFTPConnectResult {
	profile, err := a.browser.SFTPSessionProfile(request.SessionID)
	if err != nil {
		return appSFTPConnectValidationFailure(err)
	}
	secrets, err := a.sftpSecrets(profile, fsbrowser.SFTPConnectRequest{
		ProfileID:     profile.ID,
		Password:      request.Password,
		KeyPassphrase: request.KeyPassphrase,
		ChallengeID:   request.ChallengeID,
		TrustDecision: request.TrustDecision,
	})
	if err != nil {
		return appSFTPConnectValidationFailure(err)
	}
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	result := a.browser.ReconnectSFTPSession(ctx, request, secrets)
	if result.Error != "" || result.Challenge != nil {
		return result
	}
	if err := a.saveSFTPReconnectCredentials(profile, request.Password, request.SavePassword, request.KeyPassphrase, request.SavePassphrase); err != nil {
		result.Error = err.Error()
		result.Failure = appSFTPReconnectFailure(err).Failure
	}
	return result
}

// saveSFTPReconnectCredentials stores credentials the user typed for a
// successful reconnect when they asked to save them.
func (a *App) saveSFTPReconnectCredentials(profile fsbrowser.SFTPProfile, password string, savePassword bool, passphrase string, savePassphrase bool) error {
	if a.credentials == nil {
		return nil
	}
	if savePassword && password != "" {
		if err := a.ensureSFTPReconnectProfileStillMatches(profile); err != nil {
			return err
		}
		if err := a.credentials.Set(sftpPasswordAccount(profile.ID), password); err != nil {
			return err
		}
	}
	if savePassphrase && passphrase != "" {
		if err := a.ensureSFTPReconnectProfileStillMatches(profile); err != nil {
			return err
		}
		if err := a.credentials.Set(sftpKeyPassphraseAccount(profile.ID), passphrase); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) ensureSFTPReconnectProfileStillMatches(profile fsbrowser.SFTPProfile) error {
	current, errText := a.sftpProfileByID(profile.ID)
	if errText != "" {
		return errors.New("SFTP credentials were not saved because the profile is no longer available")
	}
	if current.Host != profile.Host ||
		current.Port != profile.Port ||
		current.Username != profile.Username ||
		current.AuthMethod != profile.AuthMethod ||
		current.KeyPath != profile.KeyPath {
		return errors.New("SFTP credentials were not saved because the profile changed since this session opened")
	}
	return nil
}

func appSFTPReconnectFailure(err error) fsbrowser.SFTPReconnectOperationResult {
	message := fsbrowser.RedactRemoteError(err).Error()
	issue := fsbrowser.NewSFTPFailureIssue(err, message, fsbrowser.OperationFailureStageConnect)
	return fsbrowser.SFTPReconnectOperationResult{
		Error:   message,
		Failure: &issue,
	}
}

func appSFTPReconnectValidationFailure(err error) fsbrowser.SFTPReconnectOperationResult {
	message := err.Error()
	issue := fsbrowser.NewValidationFailureIssue(err, message, fsbrowser.OperationFailureStageConnect)
	return fsbrowser.SFTPReconnectOperationResult{Error: message, Failure: &issue}
}

func appSFTPConnectValidationFailure(err error) fsbrowser.SFTPConnectResult {
	message := err.Error()
	issue := fsbrowser.NewValidationFailureIssue(err, message, fsbrowser.OperationFailureStageConnect)
	return fsbrowser.SFTPConnectResult{Error: message, Failure: &issue}
}

func (a *App) TestSFTPConnection(request fsbrowser.SFTPConnectRequest) fsbrowser.SFTPConnectResult {
	result := a.ConnectSFTP(request)
	if result.Session.SessionID != "" {
		_ = a.browser.DisconnectSFTPSession(result.Session.SessionID)
	}
	return result
}

func (a *App) DisconnectSFTP(sessionID string) fsbrowser.SFTPDisconnectResult {
	return a.browser.DisconnectSFTPSession(sessionID)
}

func (a *App) ListSFTPSessions() fsbrowser.SFTPSessionsResult {
	return a.browser.ListSFTPSessions()
}

func (a *App) StartArchiveBrowseIndexOperation(request fsbrowser.ArchiveBrowseIndexRequest) fsbrowser.ArchiveBrowseIndexSnapshot {
	return a.browser.StartArchiveBrowseIndexOperation(request)
}

func (a *App) CheckArchiveBrowseIndexPreflight(request fsbrowser.ArchiveBrowseIndexRequest) fsbrowser.ArchiveBrowseIndexPreflightResult {
	return a.browser.CheckArchiveBrowseIndexPreflight(request)
}

func (a *App) OpenArchiveBrowseDirectory(request fsbrowser.ArchiveBrowseDirectoryRequest) fsbrowser.ArchiveBrowseDirectoryResult {
	return a.browser.OpenArchiveBrowseDirectory(request)
}

func (a *App) StartArchiveOpenOperation(path string) fsbrowser.ArchiveOpenSnapshot {
	return a.browser.StartArchiveOpenOperation(path)
}

func (a *App) GetArchiveOpenOperationSnapshot(operationID string) fsbrowser.ArchiveOpenSnapshot {
	return a.browser.GetArchiveOpenOperationSnapshot(operationID)
}

func (a *App) CancelArchiveOpenOperation(operationID string) fsbrowser.ArchiveOpenSnapshot {
	return a.browser.CancelArchiveOpenOperation(operationID)
}

func (a *App) CloseArchiveOpenOperation(operationID string) {
	a.browser.CloseArchiveOpenOperation(operationID)
}

func (a *App) GetArchiveBrowseIndexSnapshot(operationID string) fsbrowser.ArchiveBrowseIndexSnapshot {
	return a.browser.GetArchiveBrowseIndexSnapshot(operationID)
}

func (a *App) PauseArchiveBrowseIndexOperation(operationID string) fsbrowser.ArchiveBrowseIndexSnapshot {
	return a.browser.PauseArchiveBrowseIndexOperation(operationID)
}

func (a *App) ResumeArchiveBrowseIndexOperation(operationID string) fsbrowser.ArchiveBrowseIndexSnapshot {
	return a.browser.ResumeArchiveBrowseIndexOperation(operationID)
}

func (a *App) CancelArchiveBrowseIndexOperation(operationID string) fsbrowser.ArchiveBrowseIndexSnapshot {
	return a.browser.CancelArchiveBrowseIndexOperation(operationID)
}

func (a *App) CloseArchiveBrowseIndexOperation(operationID string) {
	a.browser.CloseArchiveBrowseIndexOperation(operationID)
}

func (a *App) CloseArchiveBrowseSession(sessionID string) error {
	return a.browser.CloseArchiveBrowseSession(sessionID)
}

// ListFileIcons returns native icon data for display keys used by file rows.
func (a *App) ListFileIcons(requests []fsbrowser.FileIconRequest) []fsbrowser.FileIcon {
	return a.browser.ListFileIcons(requests)
}

// ListFileThumbnails returns native thumbnail data for file-tile display keys.
func (a *App) ListFileThumbnails(requests []fsbrowser.FileThumbnailRequest) []fsbrowser.FileThumbnail {
	return a.browser.ListFileThumbnails(requests)
}

// ListVolumes returns local volumes and mounted volumes visible to the app.
func (a *App) ListVolumes() []fsbrowser.Volume {
	return a.browser.ListVolumes()
}

// DescribeFile returns a best-effort file utility description for a path.
func (a *App) DescribeFile(path string) fsbrowser.FileDescription {
	return a.browser.DescribeFile(path)
}

// OpenImageViewer starts cancellable, read-only image preparation.
func (a *App) OpenImageViewer(path string) fsbrowser.ImageViewerSnapshot {
	return a.browser.OpenImageViewer(path)
}

// PrefetchImageViewer prepares the likely-next images for OpenImageViewer.
func (a *App) PrefetchImageViewer(paths []string) {
	a.browser.PrefetchImageViewer(paths)
}

func (a *App) CancelImageViewerPrefetch() {
	a.browser.CancelImageViewerPrefetch()
}

func (a *App) GetImageViewerSnapshot(sessionID string) fsbrowser.ImageViewerSnapshot {
	return a.browser.GetImageViewerSnapshot(sessionID)
}

func (a *App) CloseImageViewer(sessionID string) error {
	return a.browser.CloseImageViewer(sessionID)
}

func (a *App) SetImageViewerNativeInput(enabled bool) bool {
	return fsbrowser.SetImageViewerNativeInput(enabled)
}

// OpenViewer creates a lightweight read-only viewer session for a regular file.
func (a *App) OpenViewer(path string) fsbrowser.ViewerOpenResult {
	return a.browser.OpenViewer(path)
}

// OpenViewerTool runs an allowlisted metadata tool and opens its output as UTF-8 viewer text.
func (a *App) OpenViewerTool(path string, tool string) fsbrowser.ViewerOpenResult {
	return a.browser.OpenViewerTool(path, tool)
}

// ReadViewerRange returns display-ready rows for a bounded file range.
func (a *App) ReadViewerRange(sessionID string, offset int64, length int, mode string) fsbrowser.ViewerRange {
	return a.browser.ReadViewerRange(sessionID, offset, length, mode)
}

// ReadViewerHexWindow returns exact fixed-size hex rows by row index.
func (a *App) ReadViewerHexWindow(sessionID string, firstRow int64, rowCount int) fsbrowser.ViewerRange {
	return a.browser.ReadViewerHexWindow(sessionID, firstRow, rowCount)
}

// ReadViewerTextWindow returns UTF-8 display rows around a byte anchor.
func (a *App) ReadViewerTextWindow(sessionID string, anchorOffset int64, beforeRows int, afterRows int, maxBytes int) fsbrowser.ViewerRange {
	return a.browser.ReadViewerTextWindow(sessionID, anchorOffset, beforeRows, afterRows, maxBytes)
}

// ReadViewerSyntaxWindow returns UTF-8 display rows with syntax spans around a byte anchor.
func (a *App) ReadViewerSyntaxWindow(sessionID string, anchorOffset int64, beforeRows int, afterRows int, maxBytes int) fsbrowser.ViewerRange {
	return a.browser.ReadViewerSyntaxWindow(sessionID, anchorOffset, beforeRows, afterRows, maxBytes)
}

// CloseViewer releases a read-only viewer session.
func (a *App) CloseViewer(sessionID string) error {
	return a.browser.CloseViewer(sessionID)
}

// ReadFileChunk returns a small display-ready chunk for the built-in viewer.
func (a *App) ReadFileChunk(path string, offset int64, length int) fsbrowser.FileChunk {
	return a.browser.ReadFileChunk(path, offset, length)
}

// OpenInEditor opens a regular file in the configured external editor.
func (a *App) OpenInEditor(path string) fsbrowser.OpenEditorResult {
	return a.browser.OpenInEditor(path)
}

// OpenFile opens a regular local, remote, or browsed archive file with its associated application.
func (a *App) OpenFile(path string) fsbrowser.OpenFileResult {
	return a.browser.OpenFile(path)
}

func (a *App) ListOpenWithApplications(path string) fsbrowser.OpenWithApplicationsResult {
	return a.browser.ListOpenWithApplications(path)
}

func (a *App) ListOpenWithAffinities() fsbrowser.OpenWithAffinitiesResult {
	return a.browser.ListOpenWithAffinities()
}

func (a *App) ResolveOpenWithContentTypeForPath(path string) fsbrowser.OpenWithContentTypeResult {
	return a.browser.ResolveOpenWithContentTypeForPath(path)
}

func (a *App) ResolveOpenWithContentTypeForExtension(extension string) fsbrowser.OpenWithContentTypeResult {
	return a.browser.ResolveOpenWithContentTypeForExtension(extension)
}

func (a *App) ResolveOpenWithContentTypeIdentifier(identifier string) fsbrowser.OpenWithContentTypeResult {
	return a.browser.ResolveOpenWithContentTypeIdentifier(identifier)
}

func (a *App) SaveOpenWithAffinity(contentType string, applicationID string) fsbrowser.OpenWithAffinityMutationResult {
	return a.browser.SaveOpenWithAffinity(contentType, applicationID)
}

func (a *App) DeleteOpenWithAffinity(contentType string) fsbrowser.OpenWithAffinityMutationResult {
	return a.browser.DeleteOpenWithAffinity(contentType)
}

func (a *App) OpenFileWithApplication(path string, applicationID string) fsbrowser.OpenWithActionResult {
	return a.browser.OpenFileWithApplication(path, applicationID)
}

func (a *App) OpenFileWithOtherApplication(path string) fsbrowser.OpenWithActionResult {
	return a.browser.OpenFileWithOtherApplication(path)
}

// EjectVolume asks the operating system to eject a mounted volume.
func (a *App) EjectVolume(mountPath string) fsbrowser.EjectVolumeResult {
	return a.browser.EjectVolume(mountPath)
}

// CreateDirectory creates one directory below an existing parent directory.
func (a *App) CreateDirectory(parentPath string, name string) fsbrowser.CreateDirectoryResult {
	return a.browser.CreateDirectory(parentPath, name)
}

// RenamePath renames a file or directory within its current parent directory.
func (a *App) RenamePath(path string, newName string) fsbrowser.RenameResult {
	return a.browser.RenamePath(path, newName)
}

func (a *App) StartMoveOperation(request fsbrowser.MoveOperationRequest) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.StartMoveOperation(request)
}

func (a *App) StartDeleteOperation(request fsbrowser.DeleteOperationRequest) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.StartDeleteOperation(request)
}

func (a *App) CreateMultiRenameSession(request fsbrowser.MultiRenameCreateRequest) fsbrowser.MultiRenameSnapshot {
	return a.browser.CreateMultiRenameSession(request)
}

func (a *App) UpdateMultiRenamePreview(request fsbrowser.MultiRenameUpdatePreviewRequest) fsbrowser.MultiRenameSnapshot {
	return a.browser.UpdateMultiRenamePreview(request)
}

func (a *App) StartMultiRenameOperation(request fsbrowser.MultiRenameStartRequest) fsbrowser.MultiRenameSnapshot {
	return a.browser.StartMultiRenameOperation(request)
}

func (a *App) GetMultiRenameSnapshot(sessionID string) fsbrowser.MultiRenameSnapshot {
	return a.browser.GetMultiRenameSnapshot(sessionID)
}

func (a *App) CancelMultiRenameOperation(sessionID string) fsbrowser.MultiRenameSnapshot {
	return a.browser.CancelMultiRenameOperation(sessionID)
}

func (a *App) CloseMultiRenameSession(sessionID string) {
	a.browser.CloseMultiRenameSession(sessionID)
}

func (a *App) StartDirectorySizeCount(path string) fsbrowser.DirectorySizeCountSnapshot {
	return a.browser.StartDirectorySizeCount(path)
}

func (a *App) GetDirectorySizeCountSnapshot(sessionID string) fsbrowser.DirectorySizeCountSnapshot {
	return a.browser.GetDirectorySizeCountSnapshot(sessionID)
}

func (a *App) CancelDirectorySizeCount(sessionID string) fsbrowser.DirectorySizeCountSnapshot {
	return a.browser.CancelDirectorySizeCount(sessionID)
}

func (a *App) CloseDirectorySizeCount(sessionID string) {
	a.browser.CloseDirectorySizeCount(sessionID)
}

func (a *App) ListPathFavorites() fsbrowser.PathFavoritesResult {
	if a.preferences == nil {
		return fsbrowser.PathFavoritesResult{}
	}
	result := a.preferences.ListPathFavorites()
	paths, err := a.normalizePathFavoritesForPolicy(result.Paths)
	result.Paths = paths
	result.Error = joinResultErrors(result.Error, err)
	return result
}

func (a *App) SavePathFavorites(paths []string) fsbrowser.PathFavoritesResult {
	normalized, validationErr := a.normalizePathFavoritesForPolicy(paths)
	if a.preferences == nil {
		return fsbrowser.PathFavoritesResult{
			Paths: normalized,
			Error: joinResultErrors("", validationErr),
		}
	}
	result := a.preferences.SavePathFavorites(normalized)
	result.Error = joinResultErrors(result.Error, validationErr)
	return result
}

func (a *App) LoadPanelSortPreferences() fsbrowser.PanelSortPreferencesResult {
	if a.preferences != nil {
		if err := a.preferences.MigrateLegacyWorkspaceState(a.lastPanelPaths); err != nil {
			return fsbrowser.PanelSortPreferencesResult{Preferences: defaultPanelSortPreferences(), Error: err.Error()}
		}
	}
	result := a.lastPanelPaths.LoadPanelSort()
	if result.Error != "" || a.preferences == nil {
		return result
	}
	loaded := a.preferences.LoadPreferencesSnapshot()
	if loaded.Error != "" {
		result.Error = loaded.Error
		return result
	}
	if loaded.Preferences.StartupWorkspace.ViewSort == fsbrowser.ViewSortFixed {
		result.Preferences = fsbrowser.PanelSortPreferences{
			Left:  loaded.Preferences.StartupWorkspace.FixedLeftSort,
			Right: loaded.Preferences.StartupWorkspace.FixedRightSort,
		}
	}
	return result
}

func (a *App) SavePanelSortPreferences(sort fsbrowser.PanelSortPreferences) fsbrowser.PanelSortPreferencesResult {
	return a.lastPanelPaths.SavePanelSort(sort)
}

func (a *App) LoadFileTableColumnPreferences() fsbrowser.FileTableColumnPreferencesResult {
	if a.preferences == nil {
		return fsbrowser.FileTableColumnPreferencesResult{Preferences: defaultFileTableColumnPreferences()}
	}
	return a.preferences.LoadFileTableColumnPreferences()
}

func (a *App) SaveFileTableColumnPreferences(columns fsbrowser.FileTableColumnPreferences) fsbrowser.FileTableColumnPreferencesResult {
	if a.preferences == nil {
		return fsbrowser.FileTableColumnPreferencesResult{Preferences: normalizeFileTableColumnPreferences(columns)}
	}
	return a.preferences.SaveFileTableColumnPreferences(columns)
}

func (a *App) LoadMultiRenamePreferences() fsbrowser.MultiRenamePreferencesResult {
	if a.preferences == nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: fsbrowser.MultiRenamePreferences{Presets: []fsbrowser.MultiRenamePreset{}, LastUsed: fsbrowser.DefaultMultiRenameOptions()}}
	}
	return a.preferences.LoadMultiRenamePreferences()
}

func (a *App) SaveMultiRenamePreferences(preferences fsbrowser.MultiRenamePreferences) fsbrowser.MultiRenamePreferencesResult {
	if a.preferences == nil {
		return fsbrowser.MultiRenamePreferencesResult{Preferences: preferences}
	}
	return a.preferences.SaveMultiRenamePreferences(preferences)
}

func (a *App) LoadUIStatePreferences() fsbrowser.UIStatePreferencesResult {
	if a.preferences != nil {
		if err := a.preferences.MigrateLegacyWorkspaceState(a.lastPanelPaths); err != nil {
			return fsbrowser.UIStatePreferencesResult{Preferences: defaultUIStatePreferences(), Error: err.Error()}
		}
	}
	result := a.lastPanelPaths.LoadUIState()
	if result.Error != "" {
		return result
	}
	normalized, err := a.normalizeUIStatePreferencesForPolicy(result.Preferences)
	if a.preferences != nil {
		loaded := a.preferences.LoadPreferencesSnapshot()
		if loaded.Error != "" {
			result.Error = joinResultErrors(result.Error, errors.New(loaded.Error))
		} else {
			policy := loaded.Preferences.StartupWorkspace
			switch policy.ActivePanel {
			case fsbrowser.ActivePanelLeft:
				normalized.ActivePanel = "left"
			case fsbrowser.ActivePanelRight:
				normalized.ActivePanel = "right"
			}
			if policy.ViewSort == fsbrowser.ViewSortFixed {
				normalized.PanelViewMode.Left = policy.FixedLeftView
				normalized.PanelViewMode.Right = policy.FixedRightView
			}
			if !policy.RememberHistory {
				normalized.PanelPathHistory = fsbrowser.PanelPathHistoryPreferences{Left: []string{}, Right: []string{}}
			}
			switch policy.FramePolicy {
			case fsbrowser.MainFrameDefault:
				normalized.MainWindow = fsbrowser.MainWindowPreferences{}
			case fsbrowser.MainFrameFixed:
				normalized.MainWindow = policy.FixedFrame
			}
		}
	}
	result.Preferences = normalized
	result.Error = joinResultErrors(result.Error, err)
	return result
}

func (a *App) SaveUIStatePreferences(preferences fsbrowser.UIStatePreferences) fsbrowser.UIStatePreferencesResult {
	normalized, validationErr := a.normalizeUIStatePreferencesForPolicy(preferences)
	if a.preferences != nil {
		loaded := a.preferences.LoadPreferencesSnapshot()
		if loaded.Error != "" {
			validationErr = errors.Join(validationErr, errors.New(loaded.Error))
		} else if !loaded.Preferences.StartupWorkspace.RememberHistory {
			current := a.lastPanelPaths.LoadUIState()
			if current.Error != "" {
				validationErr = errors.Join(validationErr, errors.New(current.Error))
			} else {
				normalized.PanelPathHistory = current.Preferences.PanelPathHistory
			}
		}
	}
	result := a.lastPanelPaths.SaveUIState(normalized)
	result.Error = joinResultErrors(result.Error, validationErr)
	return result
}

func (a *App) LoadFileOperationPreferences() fsbrowser.FileOperationPreferencesResult {
	if a.preferences == nil {
		return fsbrowser.FileOperationPreferencesResult{Preferences: fsbrowser.DefaultFileOperationPreferences()}
	}
	return a.preferences.LoadFileOperationPreferences()
}

func (a *App) SaveFileOperationPreferences(preferences fsbrowser.FileOperationPreferences) fsbrowser.FileOperationPreferencesResult {
	if a.preferences == nil {
		if err := fsbrowser.ValidateFileOperationPreferences(preferences); err != nil {
			return fsbrowser.FileOperationPreferencesResult{Preferences: preferences, Error: err.Error()}
		}
		return fsbrowser.FileOperationPreferencesResult{Preferences: preferences}
	}
	return a.preferences.SaveFileOperationPreferences(preferences)
}

func (a *App) LoadPreferencesSnapshot() fsbrowser.PreferencesSnapshotResult {
	if a.preferences == nil {
		return a.decoratePreferencesSnapshotResult(fsbrowser.PreferencesSnapshotResult{Preferences: defaultPreferencesSnapshot()})
	}
	return a.decoratePreferencesSnapshotResult(a.preferences.LoadPreferencesSnapshot())
}

func (a *App) SavePreferencesSnapshot(preferences fsbrowser.PreferencesSnapshot) fsbrowser.PreferencesSnapshotResult {
	if a.preferences == nil {
		if err := validatePreferencesSnapshot(preferences); err != nil {
			return a.decoratePreferencesSnapshotResult(fsbrowser.PreferencesSnapshotResult{Preferences: preferences, Error: err.Error()})
		}
		a.applyDockActivityPreference(preferences.PanelsDisplay.DockActivityEnabled)
		return a.decoratePreferencesSnapshotResult(fsbrowser.PreferencesSnapshotResult{Preferences: preferences})
	}
	if preferences.ArchiveTemporaryStorage.TemporaryBase != "" {
		if _, err := fsbrowser.ValidatePrivateTemporaryBase(preferences.ArchiveTemporaryStorage.TemporaryBase, preferences.ArchiveTemporaryStorage.MinimumFreeReserveBytes); err != nil {
			return a.decoratePreferencesSnapshotResult(fsbrowser.PreferencesSnapshotResult{Preferences: preferences, Error: err.Error()})
		}
	}
	result := a.preferences.SavePreferencesSnapshot(preferences)
	if result.Error == "" {
		a.applyDockActivityPreference(result.Preferences.PanelsDisplay.DockActivityEnabled)
	}
	if result.Error == "" && a.browser != nil {
		if err := a.browser.UpdateNewSessionResourceLimits(result.Preferences.ResourceLimits, result.Preferences.ArchiveTemporaryStorage); err != nil {
			result.Error = err.Error()
		} else {
			a.preferencesStateMutex.Lock()
			a.effectiveResourceLimits.SearchEstimatedBudgetBytes = result.Preferences.ResourceLimits.SearchEstimatedBudgetBytes
			a.effectiveResourceLimits.FlatViewEstimatedBudgetBytes = result.Preferences.ResourceLimits.FlatViewEstimatedBudgetBytes
			a.effectiveResourceLimits.SearchRetainedWarnings = result.Preferences.ResourceLimits.SearchRetainedWarnings
			a.effectiveResourceLimits.FlatViewRetainedWarnings = result.Preferences.ResourceLimits.FlatViewRetainedWarnings
			a.effectiveResourceLimits.ImageViewerPreviewBytes = result.Preferences.ResourceLimits.ImageViewerPreviewBytes
			a.effectiveResourceLimits.ImageViewerTextureBytes = result.Preferences.ResourceLimits.ImageViewerTextureBytes
			a.effectiveResourceLimits.ImageViewerPreloadNext = result.Preferences.ResourceLimits.ImageViewerPreloadNext
			a.effectiveResourceLimits.ImageViewerPreloadCount = result.Preferences.ResourceLimits.ImageViewerPreloadCount
			a.effectiveArchiveTemporary.NestedArchiveWarningBytes = result.Preferences.ArchiveTemporaryStorage.NestedArchiveWarningBytes
			a.effectiveArchiveTemporary.MinimumFreeReserveBytes = result.Preferences.ArchiveTemporaryStorage.MinimumFreeReserveBytes
			a.effectiveArchiveTemporary.NativeOpenMaxEntryBytes = result.Preferences.ArchiveTemporaryStorage.NativeOpenMaxEntryBytes
			a.effectiveArchiveTemporary.ViewerMaxEntryBytes = result.Preferences.ArchiveTemporaryStorage.ViewerMaxEntryBytes
			a.effectiveArchiveTemporary.StaleOpenRetentionHours = result.Preferences.ArchiveTemporaryStorage.StaleOpenRetentionHours
			a.effectiveArchiveTemporary.IndexEntryPromptThreshold = result.Preferences.ArchiveTemporaryStorage.IndexEntryPromptThreshold
			a.effectiveArchiveTemporary.CompressedWorkRatio = result.Preferences.ArchiveTemporaryStorage.CompressedWorkRatio
			a.preferencesStateMutex.Unlock()
		}
	}
	return a.decoratePreferencesSnapshotResult(result)
}

func (a *App) decoratePreferencesSnapshotResult(result fsbrowser.PreferencesSnapshotResult) fsbrowser.PreferencesSnapshotResult {
	a.preferencesStateMutex.RLock()
	result.EffectiveResourceLimits = a.effectiveResourceLimits
	result.EffectiveArchiveTemporaryStorage = a.effectiveArchiveTemporary
	result.StartupWarning = a.startupPreferencesWarning
	a.preferencesStateMutex.RUnlock()
	if a.browser != nil {
		result.Usage = a.browser.ResourceUsageSnapshot()
	}
	return result
}

func (a *App) ClearThumbnailCache() fsbrowser.CacheClearResult {
	result := fsbrowser.CacheClearResult{}
	if a.browser == nil {
		result.ThumbnailCleared = true
		return result
	}
	if err := a.browser.ClearThumbnailCache(); err != nil {
		result.Error = err.Error()
		return result
	}
	result.ThumbnailCleared = true
	return result
}

func (a *App) ClearNativeIconCache() fsbrowser.CacheClearResult {
	result := fsbrowser.CacheClearResult{}
	if a.browser != nil {
		a.browser.ClearNativeIconCache()
	}
	result.BackendIconCleared = true
	return result
}

func (a *App) ClearPanelHistory() fsbrowser.UIStatePreferencesResult {
	loaded := a.lastPanelPaths.LoadUIState()
	if loaded.Error != "" {
		return loaded
	}
	loaded.Preferences.PanelPathHistory = fsbrowser.PanelPathHistoryPreferences{Left: []string{}, Right: []string{}}
	return a.lastPanelPaths.SaveUIState(loaded.Preferences)
}

func (a *App) ClearSavedMainWindowFrame() fsbrowser.UIStatePreferencesResult {
	loaded := a.lastPanelPaths.LoadUIState()
	if loaded.Error != "" {
		return loaded
	}
	loaded.Preferences.MainWindow = fsbrowser.MainWindowPreferences{}
	return a.lastPanelPaths.SaveUIState(loaded.Preferences)
}

func (a *App) RecommendFileOperationDefaults(request fsbrowser.FileOperationDefaultsRequest) (fsbrowser.FileOperationDefaultsRecommendation, error) {
	preferences := fsbrowser.DefaultFileOperationPreferences()
	if a.preferences != nil {
		loaded := a.preferences.LoadFileOperationPreferences()
		if loaded.Error != "" {
			return fsbrowser.FileOperationDefaultsRecommendation{}, errors.New(loaded.Error)
		}
		preferences = loaded.Preferences
	}
	return a.browser.RecommendFileOperationDefaults(request, preferences)
}

func (a *App) LoadLastPanelPaths() fsbrowser.LastPanelPathsResult {
	result := a.lastPanelPaths.Load()
	if result.Error != "" || !a.lastPanelPaths.enabled {
		return result
	}

	paths := result.Paths
	if a.preferences != nil {
		loaded := a.preferences.LoadPreferencesSnapshot()
		if loaded.Error != "" {
			return fsbrowser.LastPanelPathsResult{Error: loaded.Error}
		}
		paths = fsbrowser.ResolveStartupPanelPaths(false, loaded.Preferences.StartupWorkspace, paths)
		if loaded.Preferences.StartupWorkspace.StartupPanels == fsbrowser.StartupPanelsFixed {
			left, leftErr := a.normalizeFixedStartupPanelPath("left", paths.LeftPath)
			right, rightErr := a.normalizeFixedStartupPanelPath("right", paths.RightPath)
			return fsbrowser.LastPanelPathsResult{
				Paths: fsbrowser.LastPanelPaths{LeftPath: left, RightPath: right},
				Error: joinResultErrors("", errors.Join(leftErr, rightErr)),
			}
		}
	}
	normalized, err := a.normalizeLoadedLastPanelPaths(paths)
	if err != nil {
		return fsbrowser.LastPanelPathsResult{
			Paths: normalized,
			Error: err.Error(),
		}
	}
	return fsbrowser.LastPanelPathsResult{Paths: normalized}
}

func (a *App) normalizeFixedStartupPanelPath(side string, path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("fixed %s panel path is empty; using application default", side)
	}
	if a.browser == nil {
		return "", fmt.Errorf("fixed %s panel path unavailable; using application default", side)
	}
	normalized, err := a.browser.NormalizeSavedPanelPath(path)
	if err != nil {
		return "", fmt.Errorf("fixed %s panel path unavailable; using application default", side)
	}
	return normalized, nil
}

func (a *App) SaveLastPanelPaths(paths fsbrowser.LastPanelPaths) fsbrowser.LastPanelPathsResult {
	if !a.lastPanelPaths.enabled {
		return a.lastPanelPaths.Save(paths)
	}

	normalized, err := a.normalizeLastPanelPaths(paths)
	if err != nil {
		return fsbrowser.LastPanelPathsResult{
			Paths: normalized,
			Error: err.Error(),
		}
	}
	return a.lastPanelPaths.Save(normalized)
}

func (a *App) normalizeLoadedLastPanelPaths(paths fsbrowser.LastPanelPaths) (fsbrowser.LastPanelPaths, error) {
	var validationErr error
	normalized := normalizeLastPanelPaths(paths)

	leftPath, err := a.normalizePassiveSavedPanelPath(normalized.LeftPath)
	if err != nil {
		validationErr = errors.Join(validationErr, fmt.Errorf("left panel path ignored: %w", err))
	}

	rightPath, err := a.normalizePassiveSavedPanelPath(normalized.RightPath)
	if err != nil {
		validationErr = errors.Join(validationErr, fmt.Errorf("right panel path ignored: %w", err))
	}

	return fsbrowser.LastPanelPaths{LeftPath: leftPath, RightPath: rightPath}, validationErr
}

func (a *App) normalizeLastPanelPaths(paths fsbrowser.LastPanelPaths) (fsbrowser.LastPanelPaths, error) {
	normalized := normalizeLastPanelPaths(paths)
	var validationErr error

	leftPath, err := a.normalizePassiveSavedPanelPath(normalized.LeftPath)
	if err != nil {
		validationErr = errors.Join(validationErr, err)
	}

	rightPath, err := a.normalizePassiveSavedPanelPath(normalized.RightPath)
	if err != nil {
		validationErr = errors.Join(validationErr, err)
	}

	return fsbrowser.LastPanelPaths{LeftPath: leftPath, RightPath: rightPath}, validationErr
}

func (a *App) normalizeUIStatePreferencesForPolicy(preferences fsbrowser.UIStatePreferences) (fsbrowser.UIStatePreferences, error) {
	normalized := normalizeUIStatePreferences(preferences)
	left, leftErr := a.normalizePanelPathHistoryForPolicy(normalized.PanelPathHistory.Left)
	right, rightErr := a.normalizePanelPathHistoryForPolicy(normalized.PanelPathHistory.Right)
	normalized.PanelPathHistory = fsbrowser.PanelPathHistoryPreferences{
		Left:  left,
		Right: right,
	}
	return normalized, errors.Join(leftErr, rightErr)
}

func (a *App) normalizePanelPathHistoryForPolicy(paths []string) ([]string, error) {
	normalized := normalizePanelPathHistory(paths)
	if len(normalized) == 0 {
		return []string{}, nil
	}
	if a.browser == nil {
		return []string{}, errors.New("panel path history validation failed: browser is not configured")
	}

	validPaths := make([]string, 0, len(normalized))
	seen := make(map[string]struct{}, len(normalized))
	var validationErr error
	for _, path := range normalized {
		normalizedPath, err := a.normalizePassiveSavedPanelPath(path)
		if err != nil {
			validationErr = errors.Join(validationErr, fmt.Errorf("panel path history entry ignored: %s: %w", path, err))
			continue
		}
		if normalizedPath == "" {
			continue
		}
		if _, exists := seen[normalizedPath]; exists {
			continue
		}
		seen[normalizedPath] = struct{}{}
		validPaths = append(validPaths, normalizedPath)
	}
	return validPaths, validationErr
}

func (a *App) normalizePassiveSavedPanelPath(path string) (string, error) {
	if a.browser == nil {
		return "", errors.New("saved panel path validation failed: browser is not configured")
	}
	normalizedPath, err := a.browser.NormalizeSavedPanelPath(path)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return normalizedPath, err
}

func (a *App) normalizePathFavoritesForPolicy(paths []string) ([]string, error) {
	normalized := normalizePathFavorites(paths)
	if len(normalized) == 0 {
		return []string{}, nil
	}
	if a.browser == nil {
		return []string{}, errors.New("path favorites validation failed: browser is not configured")
	}

	validPaths := make([]string, 0, len(normalized))
	seen := make(map[string]struct{}, len(normalized))
	var validationErr error
	for _, path := range normalized {
		normalizedPath, err := a.browser.NormalizeSavedPanelPath(path)
		if err != nil && errors.Is(err, fs.ErrNotExist) && filepath.IsAbs(path) {
			// A favorite on an unplugged or unmounted volume stays saved;
			// policy-denied and virtual paths never report not-exist.
			normalizedPath, err = filepath.Clean(path), nil
		}
		if err != nil {
			validationErr = errors.Join(validationErr, fmt.Errorf("path favorite ignored: %s: %w", path, err))
			continue
		}
		if normalizedPath == "" {
			continue
		}
		if _, exists := seen[normalizedPath]; exists {
			continue
		}
		seen[normalizedPath] = struct{}{}
		validPaths = append(validPaths, normalizedPath)
	}
	return validPaths, validationErr
}

func joinResultErrors(existing string, next error) string {
	if next == nil {
		return existing
	}
	if existing == "" {
		return next.Error()
	}
	return errors.Join(errors.New(existing), next).Error()
}

func (a *App) MacOSClutterPatterns() []string {
	return fsbrowser.MacOSClutterPatterns()
}

func (a *App) CreateVirtualResultSelection(sessionID string, expectedGeneration string) fsbrowser.VirtualResultSelectionResult {
	return a.browser.CreateVirtualResultSelection(sessionID, expectedGeneration)
}

func (a *App) MutateVirtualResultSelection(request fsbrowser.VirtualResultSelectionMutation) fsbrowser.VirtualResultSelectionResult {
	return a.browser.MutateVirtualResultSelection(request)
}

func (a *App) CloseVirtualResultSelection(token string) error {
	return a.browser.CloseVirtualResultSelection(token)
}

func (a *App) FreezeOperationSelection(request fsbrowser.FreezeOperationSelectionRequest) fsbrowser.FreezeOperationSelectionResult {
	return a.browser.FreezeOperationSelection(request)
}

func (a *App) ReleaseOperationSelection(referenceID string) error {
	return a.browser.ReleaseOperationSelection(referenceID)
}

func (a *App) StartCopyOperation(request fsbrowser.CopyOperationRequest) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.StartCopyOperation(request)
}

func (a *App) StartArchiveExtraction(request fsbrowser.ArchiveExtractionRequest) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.StartArchiveExtraction(request)
}

func (a *App) StartArchiveCreation(request fsbrowser.ArchiveCreationRequest) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.StartArchiveCreation(request)
}

func (a *App) GetFileOperationSnapshot(operationID string) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.GetFileOperationSnapshot(operationID)
}

func (a *App) SetFileOperationSpeedLimit(operationID string, bytesPerSecond int64) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.SetFileOperationSpeedLimit(operationID, bytesPerSecond)
}

func (a *App) ResolveFileOperationConflicts(operationID string, resolution fsbrowser.FileConflictResolution) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.ResolveFileOperationConflicts(operationID, resolution)
}

func (a *App) PauseFileOperation(operationID string) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.PauseFileOperation(operationID)
}

func (a *App) ResumeFileOperation(operationID string) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.ResumeFileOperation(operationID)
}

func (a *App) CancelFileOperation(operationID string) (fsbrowser.FileOperationSnapshot, error) {
	return a.browser.CancelFileOperation(operationID)
}

func (a *App) CloseFileOperation(operationID string) error {
	return a.browser.CloseFileOperation(operationID)
}

func (a *App) ArchiveFormatCapabilities() []fsbrowser.ArchiveFormatCapability {
	return fsbrowser.ArchiveFormatCapabilities()
}

func (a *App) ListOperationAudits() []fsbrowser.OperationAuditEntry {
	return a.browser.ListOperationAudits()
}
