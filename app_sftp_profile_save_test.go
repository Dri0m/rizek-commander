package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestAppSaveSFTPProfileNewPasswordFailureRollsBackProfileAndCredentials(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("new-profile", "Production")
	credentials.setErrors[sftpPasswordAccount(profile.ID)] = []error{errors.New("secret failure")}
	app := testSFTPProfileSaveApp(t, credentials)

	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  profile,
		Password: "new-secret",
	})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	if profiles := app.ListSFTPProfiles(); profiles.Error != "" || len(profiles.Profiles) != 0 {
		t.Fatalf("expected new profile rollback, got %#v", profiles)
	}
	credentials.assertMissing(t, sftpPasswordAccount(profile.ID))
	credentials.assertMissing(t, sftpKeyPassphraseAccount(profile.ID))
}

func TestAppSaveSFTPProfileExistingPasswordUpdateFailureRestoresMetadataAndCredential(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.setErrors[sftpPasswordAccount(profile.ID)] = []error{errors.New("set failed")}
	credentials.partialSetFailure[sftpPasswordAccount(profile.ID)] = true
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Edited"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  edited,
		Password: "new-secret",
	})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
}

func TestAppSaveSFTPProfileExistingPassphraseUpdateFailureRestoresMetadataAndCredential(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	profile.AuthMethod = fsbrowser.SFTPAuthPrivateKey
	profile.KeyPath = "/tmp/id_ed25519"
	credentials.items[sftpKeyPassphraseAccount(profile.ID)] = "old-passphrase"
	credentials.setErrors[sftpKeyPassphraseAccount(profile.ID)] = []error{errors.New("set failed")}
	credentials.partialSetFailure[sftpKeyPassphraseAccount(profile.ID)] = true
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Edited"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:       edited,
		KeyPassphrase: "new-passphrase",
	})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpKeyPassphraseAccount(profile.ID), "old-passphrase")
}

func TestAppSaveSFTPProfileAuthAgentDeleteFailureRestoresDeletedCredential(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	profile.AuthMethod = fsbrowser.SFTPAuthPrivateKey
	profile.KeyPath = "/tmp/id_ed25519"
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.items[sftpKeyPassphraseAccount(profile.ID)] = "old-passphrase"
	credentials.deleteErrors[sftpKeyPassphraseAccount(profile.ID)] = []error{errors.New("delete failed")}
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Agent"
	edited.AuthMethod = fsbrowser.SFTPAuthAgent
	edited.KeyPath = ""
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{Profile: edited})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
	credentials.assertValue(t, sftpKeyPassphraseAccount(profile.ID), "old-passphrase")
}

func TestAppSaveSFTPProfilePasswordToPrivateKeyDeleteFailureRestoresMetadata(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.deleteErrors[sftpPasswordAccount(profile.ID)] = []error{errors.New("delete failed")}
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Key auth"
	edited.AuthMethod = fsbrowser.SFTPAuthPrivateKey
	edited.KeyPath = "/tmp/id_ed25519"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{Profile: edited})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
}

func TestAppSaveSFTPProfilePrivateKeyToPasswordDeleteFailureRestoresMetadata(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	profile.AuthMethod = fsbrowser.SFTPAuthPrivateKey
	profile.KeyPath = "/tmp/id_ed25519"
	credentials.items[sftpKeyPassphraseAccount(profile.ID)] = "old-passphrase"
	credentials.deleteErrors[sftpKeyPassphraseAccount(profile.ID)] = []error{errors.New("delete failed")}
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Password auth"
	edited.AuthMethod = fsbrowser.SFTPAuthPassword
	edited.KeyPath = ""
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{Profile: edited})

	if result.Error == "" || !strings.Contains(result.Error, "previous profile settings were restored") {
		t.Fatalf("expected restored failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpKeyPassphraseAccount(profile.ID), "old-passphrase")
}

func TestAppSaveSFTPProfileCredentialSnapshotFailureAbortsBeforeMutation(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.getErrors[sftpPasswordAccount(profile.ID)] = []error{errors.New("get failed")}
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Edited"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  edited,
		Password: "new-secret",
	})

	if result.Error == "" || !strings.Contains(result.Error, "could not be read") {
		t.Fatalf("expected snapshot failure, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
	credentials.assertNoMutationCalls(t)
}

func TestAppSaveSFTPProfileExistingAgentMetadataEditDoesNotRequireCredentials(t *testing.T) {
	app := testSFTPProfileSaveApp(t, nil)
	profile := testAppSFTPProfile("sftp-1", "Production")
	profile.AuthMethod = fsbrowser.SFTPAuthAgent
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Edited agent"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{Profile: edited})

	if result.Error != "" {
		t.Fatalf("expected metadata-only agent edit to succeed without credential store, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Edited agent")
}

func TestAppSaveSFTPProfileReturnedFlagsReflectSuccessfulCredentialWrites(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.getErrors[sftpPasswordAccount(profile.ID)] = []error{nil, errors.New("post-save read failed")}
	app := testSFTPProfileSaveApp(t, credentials)

	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  profile,
		Password: "new-secret",
	})

	if result.Error != "" {
		t.Fatalf("save profile: %#v", result)
	}
	if !result.Profile.HasSavedPassword {
		t.Fatalf("expected returned profile to reflect successful password write, got %#v", result.Profile)
	}
}

func TestAppSaveSFTPProfileNilCredentialStoreReturnsControlledError(t *testing.T) {
	app := testSFTPProfileSaveApp(t, nil)
	profile := testAppSFTPProfile("sftp-1", "Production")

	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  profile,
		Password: "secret",
	})

	if result.Error != "SFTP profile was not saved because secure credential storage is unavailable." {
		t.Fatalf("expected controlled nil credential error, got %#v", result)
	}
	if profiles := app.ListSFTPProfiles(); profiles.Error != "" || len(profiles.Profiles) != 0 {
		t.Fatalf("expected no profile mutation, got %#v", profiles)
	}
}

func TestAppSaveSFTPProfileRollbackFailureReportsPartialState(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.setErrors[sftpPasswordAccount(profile.ID)] = []error{
		errors.New("set failed"),
		errors.New("restore failed"),
	}
	credentials.partialSetFailure[sftpPasswordAccount(profile.ID)] = true
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	edited := profile
	edited.Name = "Edited"
	result := app.SaveSFTPProfile(fsbrowser.SFTPProfileSaveRequest{
		Profile:  edited,
		Password: "new-secret",
	})

	want := "SFTP profile may be partially saved because secure credential storage failed while saving password, then rollback failed while restoring password."
	if result.Error != want {
		t.Fatalf("expected partial rollback failure message %q, got %#v", want, result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertMissing(t, sftpPasswordAccount(profile.ID))
}

func TestAppDeleteSFTPProfileRemovesCredentialsBeforeMetadata(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.items[sftpKeyPassphraseAccount(profile.ID)] = "old-passphrase"
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	result := app.DeleteSFTPProfile(profile.ID)

	if result.Error != "" {
		t.Fatalf("delete profile: %#v", result)
	}
	if profiles := app.ListSFTPProfiles(); profiles.Error != "" || len(profiles.Profiles) != 0 {
		t.Fatalf("expected deleted profile to be removed, got %#v", profiles)
	}
	credentials.assertMissing(t, sftpPasswordAccount(profile.ID))
	credentials.assertMissing(t, sftpKeyPassphraseAccount(profile.ID))
}

func TestAppDeleteSFTPProfileCredentialFailurePreservesProfileAndCredentials(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	credentials.items[sftpKeyPassphraseAccount(profile.ID)] = "old-passphrase"
	credentials.deleteErrors[sftpKeyPassphraseAccount(profile.ID)] = []error{errors.New("delete failed")}
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)

	result := app.DeleteSFTPProfile(profile.ID)

	if result.Error == "" || !strings.Contains(result.Error, "profile settings and credentials were preserved") {
		t.Fatalf("expected preserved failure message, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
	credentials.assertValue(t, sftpKeyPassphraseAccount(profile.ID), "old-passphrase")
}

func TestAppDeleteSFTPProfilePreferencesFailureRestoresCredentials(t *testing.T) {
	credentials := newScriptedCredentialStore()
	profile := testAppSFTPProfile("sftp-1", "Production")
	credentials.items[sftpPasswordAccount(profile.ID)] = "old-secret"
	app := testSFTPProfileSaveApp(t, credentials)
	saveTestSFTPProfile(t, app, profile)
	configDir := app.preferences.configDir
	if err := os.Chmod(configDir, 0500); err != nil {
		t.Fatalf("make config read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(configDir, 0700) })

	result := app.DeleteSFTPProfile(profile.ID)

	if result.Error == "" {
		t.Fatalf("expected preferences write failure, got %#v", result)
	}
	assertSavedSFTPProfileName(t, app, profile.ID, "Production")
	credentials.assertValue(t, sftpPasswordAccount(profile.ID), "old-secret")
}

func TestAppConnectSFTPSecretPreparationFailureIsValidation(t *testing.T) {
	app := testSFTPProfileSaveApp(t, nil)
	profile := testAppSFTPProfile("sftp-1", "Production")
	saveTestSFTPProfile(t, app, profile)

	result := app.ConnectSFTP(fsbrowser.SFTPConnectRequest{ProfileID: profile.ID})

	if result.Error != "SFTP password is required" {
		t.Fatalf("expected actionable password error, got %#v", result)
	}
	if result.Failure == nil ||
		result.Failure.Category != fsbrowser.OperationFailureCategoryValidation ||
		result.Failure.Code != fsbrowser.OperationFailureCodeValidationFailed ||
		result.Failure.TechnicalDetail != "SFTP password is required" {
		t.Fatalf("expected validation failure for missing local SFTP secret, got %#v", result.Failure)
	}
}

func TestAppReconnectSFTPSecretPreparationFailureIsValidation(t *testing.T) {
	result := appSFTPReconnectValidationFailure(errors.New("SFTP password is required"))

	if result.Error != "SFTP password is required" {
		t.Fatalf("expected actionable reconnect password error, got %#v", result)
	}
	if result.Failure == nil ||
		result.Failure.Category != fsbrowser.OperationFailureCategoryValidation ||
		result.Failure.Code != fsbrowser.OperationFailureCodeValidationFailed ||
		result.Failure.TechnicalDetail != "SFTP password is required" {
		t.Fatalf("expected reconnect validation failure for missing local SFTP secret, got %#v", result.Failure)
	}
}

type scriptedCredentialStore struct {
	items             map[string]string
	getErrors         map[string][]error
	setErrors         map[string][]error
	deleteErrors      map[string][]error
	partialSetFailure map[string]bool
	mutations         []string
}

func newScriptedCredentialStore() *scriptedCredentialStore {
	return &scriptedCredentialStore{
		items:             make(map[string]string),
		getErrors:         make(map[string][]error),
		setErrors:         make(map[string][]error),
		deleteErrors:      make(map[string][]error),
		partialSetFailure: make(map[string]bool),
	}
}

func (s *scriptedCredentialStore) Get(account string) (string, bool, error) {
	if err := popScriptedCredentialError(s.getErrors, account); err != nil {
		return "", false, err
	}
	value, ok := s.items[account]
	return value, ok, nil
}

func (s *scriptedCredentialStore) Set(account string, value string) error {
	s.mutations = append(s.mutations, "set:"+account)
	if err := popScriptedCredentialError(s.setErrors, account); err != nil {
		if s.partialSetFailure[account] {
			delete(s.items, account)
		}
		return err
	}
	s.items[account] = value
	return nil
}

func (s *scriptedCredentialStore) Delete(account string) error {
	s.mutations = append(s.mutations, "delete:"+account)
	if err := popScriptedCredentialError(s.deleteErrors, account); err != nil {
		return err
	}
	delete(s.items, account)
	return nil
}

func popScriptedCredentialError(errorsByAccount map[string][]error, account string) error {
	errors := errorsByAccount[account]
	if len(errors) == 0 {
		return nil
	}
	err := errors[0]
	errorsByAccount[account] = errors[1:]
	return err
}

func (s *scriptedCredentialStore) assertValue(t *testing.T, account string, want string) {
	t.Helper()
	got, ok := s.items[account]
	if !ok || got != want {
		t.Fatalf("expected credential %s to be restored, got value %q found %t", account, got, ok)
	}
}

func (s *scriptedCredentialStore) assertMissing(t *testing.T, account string) {
	t.Helper()
	if value, ok := s.items[account]; ok {
		t.Fatalf("expected credential %s to be missing, got %q", account, value)
	}
}

func (s *scriptedCredentialStore) assertNoMutationCalls(t *testing.T) {
	t.Helper()
	if len(s.mutations) != 0 {
		t.Fatalf("expected no credential mutation calls, got %#v", s.mutations)
	}
}

func testSFTPProfileSaveApp(t *testing.T, credentials credentialStore) *App {
	t.Helper()
	return &App{
		preferences: newPreferencesStore(t.TempDir()),
		credentials: credentials,
	}
}

func saveTestSFTPProfile(t *testing.T, app *App, profile fsbrowser.SFTPProfile) {
	t.Helper()
	result := app.preferences.SaveSFTPProfile(profile)
	if result.Error != "" {
		t.Fatalf("save existing profile: %v", result.Error)
	}
}

func assertSavedSFTPProfileName(t *testing.T, app *App, profileID string, want string) {
	t.Helper()
	profiles := app.ListSFTPProfiles()
	if profiles.Error != "" {
		t.Fatalf("list profiles: %v", profiles.Error)
	}
	for _, profile := range profiles.Profiles {
		if profile.ID == profileID {
			if profile.Name != want {
				t.Fatalf("expected profile name %q, got %#v", want, profile)
			}
			return
		}
	}
	t.Fatalf("profile %q not found in %#v", profileID, profiles.Profiles)
}

func testAppSFTPProfile(id string, name string) fsbrowser.SFTPProfile {
	return fsbrowser.SFTPProfile{
		ID:                id,
		Name:              name,
		Host:              "example.test",
		Port:              22,
		Username:          "tester",
		AuthMethod:        fsbrowser.SFTPAuthPassword,
		DefaultRemotePath: "/",
	}
}
