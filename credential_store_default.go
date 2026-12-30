//go:build !darwin

package main

func newDefaultCredentialStore() credentialStore {
	return unavailableCredentialStore{}
}
