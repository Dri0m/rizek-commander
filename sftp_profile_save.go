package main

import (
	"fmt"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

type sftpCredentialOperationKind string

const (
	sftpCredentialSet    sftpCredentialOperationKind = "set"
	sftpCredentialDelete sftpCredentialOperationKind = "delete"
)

type sftpCredentialOperation struct {
	account string
	label   string
	kind    sftpCredentialOperationKind
	value   string
}

type sftpCredentialSnapshot struct {
	account string
	label   string
	value   string
	exists  bool
}

func sftpProfileByNormalizedID(profiles []fsbrowser.SFTPProfile, profileID string) (fsbrowser.SFTPProfile, bool) {
	for _, profile := range profiles {
		if profile.ID == profileID {
			return profile, true
		}
	}
	return fsbrowser.SFTPProfile{}, false
}

func planSFTPProfileCredentialOperations(request fsbrowser.SFTPProfileSaveRequest, profile fsbrowser.SFTPProfile, previous fsbrowser.SFTPProfile, hadPrevious bool) []sftpCredentialOperation {
	passwordAccount := sftpPasswordAccount(profile.ID)
	passphraseAccount := sftpKeyPassphraseAccount(profile.ID)
	operations := make([]sftpCredentialOperation, 0, 2)

	if profile.AuthMethod == fsbrowser.SFTPAuthPassword {
		if request.ClearPassword {
			operations = append(operations, sftpCredentialOperation{account: passwordAccount, label: "saved password", kind: sftpCredentialDelete})
		} else if request.Password != "" {
			operations = append(operations, sftpCredentialOperation{account: passwordAccount, label: "password", kind: sftpCredentialSet, value: request.Password})
		}
	} else if request.ClearPassword || (hadPrevious && (previous.AuthMethod == fsbrowser.SFTPAuthPassword || (profile.AuthMethod == fsbrowser.SFTPAuthAgent && previous.AuthMethod != fsbrowser.SFTPAuthAgent))) {
		operations = append(operations, sftpCredentialOperation{account: passwordAccount, label: "saved password", kind: sftpCredentialDelete})
	}

	if profile.AuthMethod == fsbrowser.SFTPAuthPrivateKey {
		if request.ClearKeyPassphrase {
			operations = append(operations, sftpCredentialOperation{account: passphraseAccount, label: "saved key passphrase", kind: sftpCredentialDelete})
		} else if request.KeyPassphrase != "" {
			operations = append(operations, sftpCredentialOperation{account: passphraseAccount, label: "key passphrase", kind: sftpCredentialSet, value: request.KeyPassphrase})
		}
	} else if request.ClearKeyPassphrase || (hadPrevious && (previous.AuthMethod == fsbrowser.SFTPAuthPrivateKey || (profile.AuthMethod == fsbrowser.SFTPAuthAgent && previous.AuthMethod != fsbrowser.SFTPAuthAgent))) {
		operations = append(operations, sftpCredentialOperation{account: passphraseAccount, label: "saved key passphrase", kind: sftpCredentialDelete})
	}

	return dedupeSFTPProfileCredentialOperations(operations)
}

func sftpProfileDeleteCredentialOperations(profileID string) []sftpCredentialOperation {
	return []sftpCredentialOperation{
		{account: sftpPasswordAccount(profileID), label: "saved password", kind: sftpCredentialDelete},
		{account: sftpKeyPassphraseAccount(profileID), label: "saved key passphrase", kind: sftpCredentialDelete},
	}
}

func dedupeSFTPProfileCredentialOperations(operations []sftpCredentialOperation) []sftpCredentialOperation {
	next := make([]sftpCredentialOperation, 0, len(operations))
	seen := make(map[string]int, len(operations))
	for _, operation := range operations {
		if index, ok := seen[operation.account]; ok {
			// Delete wins over set for malformed requests that ask for both.
			if operation.kind == sftpCredentialDelete {
				next[index] = operation
			}
			continue
		}
		seen[operation.account] = len(next)
		next = append(next, operation)
	}
	return next
}

func (a *App) snapshotSFTPProfileCredentials(operations []sftpCredentialOperation) (map[string]sftpCredentialSnapshot, string) {
	snapshots := make(map[string]sftpCredentialSnapshot, len(operations))
	for _, operation := range operations {
		if _, ok := snapshots[operation.account]; ok {
			continue
		}
		value, exists, err := a.credentials.Get(operation.account)
		if err != nil {
			return nil, fmt.Sprintf("SFTP profile was not saved because existing %s could not be read from secure credential storage.", operation.label)
		}
		snapshots[operation.account] = sftpCredentialSnapshot{
			account: operation.account,
			label:   operation.label,
			value:   value,
			exists:  exists,
		}
	}
	return snapshots, ""
}

func (a *App) snapshotSFTPProfileCredentialsForDelete(operations []sftpCredentialOperation) (map[string]sftpCredentialSnapshot, string) {
	snapshots, errText := a.snapshotSFTPProfileCredentials(operations)
	if errText != "" {
		return nil, "SFTP profile was not deleted because existing credentials could not be read from secure credential storage."
	}
	return snapshots, ""
}

func (a *App) applySFTPProfileCredentialOperation(operation sftpCredentialOperation) error {
	switch operation.kind {
	case sftpCredentialSet:
		return a.credentials.Set(operation.account, operation.value)
	case sftpCredentialDelete:
		return a.credentials.Delete(operation.account)
	default:
		return nil
	}
}

func (a *App) rollbackSFTPProfileSave(profileID string, previous fsbrowser.SFTPProfile, hadPrevious bool, snapshots map[string]sftpCredentialSnapshot) []string {
	failures := make([]string, 0, 2)
	if a.credentials != nil {
		for _, snapshot := range snapshots {
			if snapshot.exists {
				if err := a.credentials.Set(snapshot.account, snapshot.value); err != nil {
					failures = append(failures, "restoring "+snapshot.label)
				}
			} else if err := a.credentials.Delete(snapshot.account); err != nil {
				failures = append(failures, "removing "+snapshot.label)
			}
		}
		if !hadPrevious {
			failures = append(failures, a.removeNewSFTPProfileCredentials(profileID, snapshots)...)
		}
	}
	if hadPrevious {
		if result := a.preferences.SaveSFTPProfile(previous); result.Error != "" {
			failures = append(failures, "restoring profile metadata")
		}
	} else if result := a.preferences.DeleteSFTPProfile(profileID); result.Error != "" {
		failures = append(failures, "removing new profile metadata")
	}
	return failures
}

func (a *App) rollbackSFTPProfileDeleteCredentials(snapshots map[string]sftpCredentialSnapshot) []string {
	failures := make([]string, 0, len(snapshots))
	if a.credentials == nil {
		return failures
	}
	for _, snapshot := range snapshots {
		if snapshot.exists {
			if err := a.credentials.Set(snapshot.account, snapshot.value); err != nil {
				failures = append(failures, "restoring "+snapshot.label)
			}
		} else if err := a.credentials.Delete(snapshot.account); err != nil {
			failures = append(failures, "removing "+snapshot.label)
		}
	}
	return failures
}

func (a *App) removeNewSFTPProfileCredentials(profileID string, snapshots map[string]sftpCredentialSnapshot) []string {
	failures := []string{}
	for _, cleanup := range []sftpCredentialSnapshot{
		{account: sftpPasswordAccount(profileID), label: "saved password"},
		{account: sftpKeyPassphraseAccount(profileID), label: "saved key passphrase"},
	} {
		if _, ok := snapshots[cleanup.account]; ok {
			continue
		}
		if err := a.credentials.Delete(cleanup.account); err != nil {
			failures = append(failures, "removing "+cleanup.label)
		}
	}
	return failures
}

func sftpProfileCredentialFailureMessage(operation sftpCredentialOperation, rollbackFailures []string) string {
	action := "saving"
	if operation.kind == sftpCredentialDelete {
		action = "removing"
	}
	if len(rollbackFailures) == 0 {
		return fmt.Sprintf("SFTP profile was not saved because secure credential storage failed while %s %s; previous profile settings were restored.", action, operation.label)
	}
	return fmt.Sprintf("SFTP profile may be partially saved because secure credential storage failed while %s %s, then rollback failed while %s.", action, operation.label, rollbackFailures[0])
}

func sftpProfileDeleteCredentialFailureMessage(operation sftpCredentialOperation, rollbackFailures []string) string {
	if len(rollbackFailures) == 0 {
		return fmt.Sprintf("SFTP profile was not deleted because secure credential storage failed while removing %s; profile settings and credentials were preserved.", operation.label)
	}
	return fmt.Sprintf("SFTP profile may be partially deleted because secure credential storage failed while removing %s, then rollback failed while %s.", operation.label, rollbackFailures[0])
}

func applySFTPProfileCredentialFlags(profile fsbrowser.SFTPProfile, operations []sftpCredentialOperation) fsbrowser.SFTPProfile {
	for _, operation := range operations {
		switch operation.account {
		case sftpPasswordAccount(profile.ID):
			profile.HasSavedPassword = operation.kind == sftpCredentialSet
		case sftpKeyPassphraseAccount(profile.ID):
			profile.HasSavedKeyPassphrase = operation.kind == sftpCredentialSet
		}
	}
	return profile
}
