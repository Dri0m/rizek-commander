package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

const maxSFTPHostKeyReplacementHistory = 20

func (s *preferencesStore) ListSFTPProfiles() fsbrowser.SFTPProfilesResult {
	if s == nil {
		return fsbrowser.SFTPProfilesResult{Profiles: []fsbrowser.SFTPProfile{}}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPProfilesResult{Profiles: []fsbrowser.SFTPProfile{}, Error: err.Error()}
	}
	return fsbrowser.SFTPProfilesResult{Profiles: normalizeSFTPProfiles(preferences.SFTPProfiles)}
}

func (s *preferencesStore) SaveSFTPProfile(profile fsbrowser.SFTPProfile) fsbrowser.SFTPProfileResult {
	normalized, err := normalizeSFTPProfileForPreferences(profile)
	if err != nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: err.Error()}
	}
	if s == nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: err.Error()}
	}
	replaced := false
	profiles := normalizeSFTPProfiles(preferences.SFTPProfiles)
	if duplicate := duplicateSFTPProfileName(profiles, normalized); duplicate != "" {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: duplicateSFTPProfileNameError(duplicate)}
	}
	for index := range profiles {
		if profiles[index].ID == normalized.ID {
			profiles[index] = normalized
			replaced = true
			break
		}
	}
	if !replaced {
		profiles = append(profiles, normalized)
	}
	preferences.SFTPProfiles = normalizeSFTPProfiles(profiles)
	if err := s.save(preferences); err != nil {
		return fsbrowser.SFTPProfileResult{Profile: normalized, Error: err.Error()}
	}
	return fsbrowser.SFTPProfileResult{Profile: normalized}
}

func (s *preferencesStore) DeleteSFTPProfile(profileID string) fsbrowser.SFTPProfileResult {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return fsbrowser.SFTPProfileResult{Error: "SFTP profile id is required"}
	}
	if s == nil {
		return fsbrowser.SFTPProfileResult{}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPProfileResult{Error: err.Error()}
	}
	profiles := normalizeSFTPProfiles(preferences.SFTPProfiles)
	next := make([]fsbrowser.SFTPProfile, 0, len(profiles))
	var removed fsbrowser.SFTPProfile
	for _, profile := range profiles {
		if profile.ID == profileID {
			removed = profile
			continue
		}
		next = append(next, profile)
	}
	preferences.SFTPProfiles = next
	if err := s.save(preferences); err != nil {
		return fsbrowser.SFTPProfileResult{Profile: removed, Error: err.Error()}
	}
	return fsbrowser.SFTPProfileResult{Profile: removed}
}

func (s *preferencesStore) MoveSFTPProfile(profileID string, delta int) fsbrowser.SFTPProfilesResult {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" || delta == 0 || s == nil {
		return s.ListSFTPProfiles()
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPProfilesResult{Profiles: []fsbrowser.SFTPProfile{}, Error: err.Error()}
	}
	profiles := normalizeSFTPProfiles(preferences.SFTPProfiles)
	index := -1
	for itemIndex, profile := range profiles {
		if profile.ID == profileID {
			index = itemIndex
			break
		}
	}
	if index >= 0 {
		target := index + delta
		if target >= 0 && target < len(profiles) {
			profiles[index], profiles[target] = profiles[target], profiles[index]
		}
	}
	preferences.SFTPProfiles = profiles
	if err := s.save(preferences); err != nil {
		return fsbrowser.SFTPProfilesResult{Profiles: profiles, Error: err.Error()}
	}
	return fsbrowser.SFTPProfilesResult{Profiles: profiles}
}

func (s *preferencesStore) LookupSFTPHostKey(host string, port int) (fsbrowser.SFTPHostKeyPin, bool) {
	if s == nil {
		return fsbrowser.SFTPHostKeyPin{}, false
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPHostKeyPin{}, false
	}
	key := sftpHostKeyPreferenceKey(host, port)
	for _, pin := range normalizeSFTPHostKeys(preferences.SFTPHostKeys) {
		if sftpHostKeyPreferenceKey(pin.Host, pin.Port) == key {
			return pin, true
		}
	}
	return fsbrowser.SFTPHostKeyPin{}, false
}

func (s *preferencesStore) SaveSFTPHostKey(pin fsbrowser.SFTPHostKeyPin) error {
	if s == nil {
		return errors.New("preferences store is unavailable")
	}
	pin.Host = strings.ToLower(strings.TrimSpace(pin.Host))
	if pin.Port <= 0 {
		pin.Port = 22
	}
	now := time.Now().UnixMilli()
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return err
	}
	key := sftpHostKeyPreferenceKey(pin.Host, pin.Port)
	pins := normalizeSFTPHostKeys(preferences.SFTPHostKeys)
	replaced := false
	for index := range pins {
		if sftpHostKeyPreferenceKey(pins[index].Host, pins[index].Port) == key {
			pins[index] = mergeSFTPHostKeyPin(pins[index], pin, now)
			replaced = true
			break
		}
	}
	if !replaced {
		pins = append(pins, mergeSFTPHostKeyPin(fsbrowser.SFTPHostKeyPin{}, pin, now))
	}
	preferences.SFTPHostKeys = normalizeSFTPHostKeys(pins)
	return s.save(preferences)
}

func (s *preferencesStore) ListSFTPKnownHosts() fsbrowser.SFTPKnownHostsResult {
	if s == nil {
		return fsbrowser.SFTPKnownHostsResult{Hosts: []fsbrowser.SFTPKnownHost{}}
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		return fsbrowser.SFTPKnownHostsResult{Hosts: []fsbrowser.SFTPKnownHost{}, Error: err.Error()}
	}
	pins := normalizeSFTPHostKeys(preferences.SFTPHostKeys)
	sort.Slice(pins, func(left, right int) bool {
		if pins[left].Host == pins[right].Host {
			return pins[left].Port < pins[right].Port
		}
		return pins[left].Host < pins[right].Host
	})
	hosts := make([]fsbrowser.SFTPKnownHost, 0, len(pins))
	for _, pin := range pins {
		// Non-nil so JSON carries [] rather than null to the Preferences window.
		history := append([]fsbrowser.SFTPHostKeyReplacement{}, pin.ReplacementHistory...)
		hosts = append(hosts, fsbrowser.SFTPKnownHost{
			Host:                pin.Host,
			Port:                pin.Port,
			Algorithm:           pin.Algorithm,
			FingerprintSHA256:   pin.FingerprintSHA256,
			FirstSeenUnixMillis: pin.FirstSeenUnixMillis,
			LastSeenUnixMillis:  pin.LastSeenUnixMillis,
			ReplacementHistory:  history,
		})
	}
	return fsbrowser.SFTPKnownHostsResult{Hosts: hosts}
}

func (s *preferencesStore) ForgetSFTPHostKey(host string, port int) fsbrowser.SFTPForgetKnownHostResult {
	host = strings.ToLower(strings.TrimSpace(host))
	result := fsbrowser.SFTPForgetKnownHostResult{Host: host, Port: port}
	if host == "" || port <= 0 {
		result.Error = "SFTP host and port are required"
		return result
	}
	if s == nil {
		return result
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	preferences, err := s.load()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	key := sftpHostKeyPreferenceKey(host, port)
	pins := normalizeSFTPHostKeys(preferences.SFTPHostKeys)
	next := make([]fsbrowser.SFTPHostKeyPin, 0, len(pins))
	for _, pin := range pins {
		if sftpHostKeyPreferenceKey(pin.Host, pin.Port) == key {
			result.Forgotten = true
			continue
		}
		next = append(next, pin)
	}
	if !result.Forgotten {
		return result
	}
	preferences.SFTPHostKeys = next
	if err := s.save(preferences); err != nil {
		result.Forgotten = false
		result.Error = err.Error()
	}
	return result
}

func normalizeSFTPProfiles(profiles []fsbrowser.SFTPProfile) []fsbrowser.SFTPProfile {
	normalized := make([]fsbrowser.SFTPProfile, 0, min(len(profiles), maxSFTPProfiles))
	seen := make(map[string]struct{}, len(profiles))
	for _, profile := range profiles {
		next, err := normalizeSFTPProfileForPreferences(profile)
		if err != nil {
			continue
		}
		if _, ok := seen[next.ID]; ok {
			continue
		}
		seen[next.ID] = struct{}{}
		next.HasSavedPassword = false
		next.HasSavedKeyPassphrase = false
		normalized = append(normalized, next)
		if len(normalized) == maxSFTPProfiles {
			break
		}
	}
	return normalized
}

func normalizeSFTPProfileForPreferences(profile fsbrowser.SFTPProfile) (fsbrowser.SFTPProfile, error) {
	profile.ID = strings.TrimSpace(profile.ID)
	if profile.ID == "" {
		profile.ID = newSFTPProfileID()
	}
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Host = strings.ToLower(strings.TrimSpace(profile.Host))
	profile.Username = strings.TrimSpace(profile.Username)
	profile.KeyPath = strings.TrimSpace(profile.KeyPath)
	profile.DefaultRemotePath = normalizeSFTPRemotePath(profile.DefaultRemotePath)
	profile.Notes = strings.TrimSpace(profile.Notes)
	if profile.Port <= 0 {
		profile.Port = 22
	}
	if profile.Name == "" {
		profile.Name = profile.Host
	}
	if profile.Host == "" {
		return profile, errors.New("SFTP host is required")
	}
	if strings.ContainsAny(profile.Host, "/?#@") {
		return profile, errors.New("SFTP host must not include URL syntax")
	}
	if profile.Username == "" {
		return profile, errors.New("SFTP username is required")
	}
	switch profile.AuthMethod {
	case "", fsbrowser.SFTPAuthPassword:
		profile.AuthMethod = fsbrowser.SFTPAuthPassword
	case fsbrowser.SFTPAuthPrivateKey:
		if profile.KeyPath == "" {
			return profile, errors.New("SFTP private key path is required")
		}
	case fsbrowser.SFTPAuthAgent:
	default:
		return profile, fmt.Errorf("unsupported SFTP auth method: %s", profile.AuthMethod)
	}
	profile.HasSavedPassword = false
	profile.HasSavedKeyPassphrase = false
	return profile, nil
}

func duplicateSFTPProfileName(profiles []fsbrowser.SFTPProfile, profile fsbrowser.SFTPProfile) string {
	name := strings.TrimSpace(profile.Name)
	if name == "" {
		return ""
	}
	for _, existing := range profiles {
		if strings.TrimSpace(existing.ID) == strings.TrimSpace(profile.ID) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(existing.Name), name) {
			return name
		}
	}
	return ""
}

func duplicateSFTPProfileNameError(name string) string {
	return fmt.Sprintf("A connection named %q already exists.", name)
}

func normalizeSFTPHostKeys(pins []fsbrowser.SFTPHostKeyPin) []fsbrowser.SFTPHostKeyPin {
	return normalizeSFTPHostKeysAt(pins, time.Now().UnixMilli())
}

func normalizeSFTPHostKeysAt(pins []fsbrowser.SFTPHostKeyPin, fallbackUnixMillis int64) []fsbrowser.SFTPHostKeyPin {
	normalized := make([]fsbrowser.SFTPHostKeyPin, 0, len(pins))
	seen := make(map[string]struct{}, len(pins))
	for _, pin := range pins {
		pin.Host = strings.ToLower(strings.TrimSpace(pin.Host))
		if pin.Host == "" || pin.Port <= 0 || pin.FingerprintSHA256 == "" || pin.AuthorizedKey == "" {
			continue
		}
		if pin.FirstSeenUnixMillis <= 0 {
			pin.FirstSeenUnixMillis = pin.LastSeenUnixMillis
		}
		if pin.FirstSeenUnixMillis <= 0 {
			pin.FirstSeenUnixMillis = fallbackUnixMillis
		}
		if pin.LastSeenUnixMillis <= 0 {
			pin.LastSeenUnixMillis = pin.FirstSeenUnixMillis
		}
		pin.ReplacementHistory = normalizeSFTPHostKeyHistory(pin.ReplacementHistory)
		if pin.PreviousFingerprint != "" {
			pin.ReplacementHistory = append(pin.ReplacementHistory, fsbrowser.SFTPHostKeyReplacement{
				FingerprintSHA256:  pin.PreviousFingerprint,
				ReplacedUnixMillis: pin.ReplacedUnixMillis,
			})
			pin.ReplacementHistory = normalizeSFTPHostKeyHistory(pin.ReplacementHistory)
		}
		pin.PreviousFingerprint = ""
		pin.ReplacedUnixMillis = 0
		key := sftpHostKeyPreferenceKey(pin.Host, pin.Port)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, pin)
	}
	return normalized
}

func mergeSFTPHostKeyPin(existing fsbrowser.SFTPHostKeyPin, next fsbrowser.SFTPHostKeyPin, now int64) fsbrowser.SFTPHostKeyPin {
	next.Host = strings.ToLower(strings.TrimSpace(next.Host))
	if next.Port <= 0 {
		next.Port = 22
	}
	next.ReplacementHistory = normalizeSFTPHostKeyHistory(next.ReplacementHistory)
	if existing.FingerprintSHA256 == "" {
		if next.FirstSeenUnixMillis <= 0 {
			next.FirstSeenUnixMillis = now
		}
		next.LastSeenUnixMillis = now
		return next
	}
	if existing.FirstSeenUnixMillis <= 0 {
		existing.FirstSeenUnixMillis = existing.LastSeenUnixMillis
	}
	if existing.FirstSeenUnixMillis <= 0 {
		existing.FirstSeenUnixMillis = now
	}
	if existing.LastSeenUnixMillis <= 0 {
		existing.LastSeenUnixMillis = existing.FirstSeenUnixMillis
	}
	existing.ReplacementHistory = normalizeSFTPHostKeyHistory(existing.ReplacementHistory)
	next.FirstSeenUnixMillis = existing.FirstSeenUnixMillis
	next.ReplacementHistory = append([]fsbrowser.SFTPHostKeyReplacement(nil), existing.ReplacementHistory...)
	if existing.FingerprintSHA256 != next.FingerprintSHA256 || existing.Algorithm != next.Algorithm {
		next.FirstSeenUnixMillis = now
		next.ReplacementHistory = append(next.ReplacementHistory, fsbrowser.SFTPHostKeyReplacement{
			Algorithm:           existing.Algorithm,
			FingerprintSHA256:   existing.FingerprintSHA256,
			FirstSeenUnixMillis: existing.FirstSeenUnixMillis,
			LastSeenUnixMillis:  existing.LastSeenUnixMillis,
			ReplacedUnixMillis:  now,
		})
		next.ReplacementHistory = normalizeSFTPHostKeyHistory(next.ReplacementHistory)
	}
	next.LastSeenUnixMillis = now
	return next
}

func normalizeSFTPHostKeyHistory(history []fsbrowser.SFTPHostKeyReplacement) []fsbrowser.SFTPHostKeyReplacement {
	normalized := make([]fsbrowser.SFTPHostKeyReplacement, 0, min(len(history), maxSFTPHostKeyReplacementHistory))
	for _, item := range history {
		item.Algorithm = strings.TrimSpace(item.Algorithm)
		item.FingerprintSHA256 = strings.TrimSpace(item.FingerprintSHA256)
		if item.FingerprintSHA256 == "" {
			continue
		}
		normalized = append(normalized, item)
	}
	if len(normalized) > maxSFTPHostKeyReplacementHistory {
		normalized = normalized[len(normalized)-maxSFTPHostKeyReplacementHistory:]
	}
	return normalized
}

func normalizeSFTPRemotePath(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "/"
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	trimmed = strings.TrimRight(trimmed, "/")
	if trimmed == "" {
		return "/"
	}
	return trimmed
}

func newSFTPProfileID() string {
	var data [12]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("sftp-%d", time.Now().UnixNano())
	}
	return "sftp-" + base64.RawURLEncoding.EncodeToString(data[:])
}

func sftpHostKeyPreferenceKey(host string, port int) string {
	return strings.ToLower(strings.TrimSpace(host)) + ":" + fmt.Sprintf("%d", port)
}
