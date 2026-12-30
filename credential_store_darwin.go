//go:build darwin

package main

import (
	"errors"
	"strings"

	keychain "github.com/keybase/go-keychain"
)

type keychainCredentialStore struct{}

func newDefaultCredentialStore() credentialStore {
	return keychainCredentialStore{}
}

func (keychainCredentialStore) Get(account string) (string, bool, error) {
	account = strings.TrimSpace(account)
	data, err := keychain.GetGenericPassword(sftpCredentialService, account, "Rizek SFTP credential", "")
	if err != nil {
		if isKeychainNotFound(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if data == nil {
		// go-keychain reports a missing item as (nil, nil), not an error.
		return "", false, nil
	}
	return string(data), true, nil
}

func (keychainCredentialStore) Set(account string, value string) error {
	account = strings.TrimSpace(account)
	_ = keychain.DeleteGenericPasswordItem(sftpCredentialService, account)
	item := keychain.NewGenericPassword(sftpCredentialService, account, "Rizek SFTP credential", []byte(value), "")
	item.SetSynchronizable(keychain.SynchronizableNo)
	item.SetAccessible(keychain.AccessibleWhenUnlocked)
	return keychain.AddItem(item)
}

func (keychainCredentialStore) Delete(account string) error {
	err := keychain.DeleteGenericPasswordItem(sftpCredentialService, strings.TrimSpace(account))
	if isKeychainNotFound(err) {
		return nil
	}
	return err
}

func isKeychainNotFound(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return errors.Is(err, keychain.ErrorItemNotFound) ||
		strings.Contains(message, "item not found") ||
		strings.Contains(message, "-25300")
}
