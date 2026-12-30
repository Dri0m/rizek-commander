package main

import (
	"errors"
	"sync"
)

const sftpCredentialService = "com.rizek.sftp.credentials.v1"

type credentialStore interface {
	Get(account string) (string, bool, error)
	Set(account string, value string) error
	Delete(account string) error
}

type memoryCredentialStore struct {
	mutex sync.Mutex
	items map[string]string
}

func newMemoryCredentialStore() *memoryCredentialStore {
	return &memoryCredentialStore{items: make(map[string]string)}
}

func (s *memoryCredentialStore) Get(account string) (string, bool, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	value, ok := s.items[account]
	return value, ok, nil
}

func (s *memoryCredentialStore) Set(account string, value string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.items[account] = value
	return nil
}

func (s *memoryCredentialStore) Delete(account string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	delete(s.items, account)
	return nil
}

type unavailableCredentialStore struct{}

func (unavailableCredentialStore) Get(account string) (string, bool, error) {
	return "", false, errors.New("secure credential storage unavailable")
}

func (unavailableCredentialStore) Set(account string, value string) error {
	return errors.New("secure credential storage unavailable")
}

func (unavailableCredentialStore) Delete(account string) error {
	return errors.New("secure credential storage unavailable")
}

func sftpPasswordAccount(profileID string) string {
	return "conn:" + profileID + ":password"
}

func sftpKeyPassphraseAccount(profileID string) string {
	return "conn:" + profileID + ":key-passphrase"
}
