package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestSFTPKnownHostsMigrateLegacyTimestampsAndHistory(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"version":1,"sftpHostKeys":[{"host":"Example.test","port":22,"algorithm":"ssh-ed25519","fingerprintSha256":"SHA256:current","authorizedKey":"ssh-ed25519 current","replacedUnixMillis":3000,"previousFingerprint":"SHA256:previous"}]}`
	if err := os.WriteFile(filepath.Join(dir, preferencesFileName), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	result := newPreferencesStore(dir).ListSFTPKnownHosts()
	if result.Error != "" || len(result.Hosts) != 1 {
		t.Fatalf("migrated hosts = %#v", result)
	}
	host := result.Hosts[0]
	if host.Host != "example.test" || host.FirstSeenUnixMillis <= 0 || host.LastSeenUnixMillis != host.FirstSeenUnixMillis {
		t.Fatalf("migrated timestamps = %#v", host)
	}
	if len(host.ReplacementHistory) != 1 || host.ReplacementHistory[0].FingerprintSHA256 != "SHA256:previous" || host.ReplacementHistory[0].ReplacedUnixMillis != 3000 {
		t.Fatalf("migrated history = %#v", host.ReplacementHistory)
	}
}

func TestSFTPKnownHostsRepeatedSeenReplacementBoundAndForgetExact(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	first := testSFTPHostKeyPin("example.test", 22, 0)
	if err := store.SaveSFTPHostKey(first); err != nil {
		t.Fatal(err)
	}
	initial, ok := store.LookupSFTPHostKey(first.Host, first.Port)
	if !ok || initial.FirstSeenUnixMillis <= 0 {
		t.Fatalf("initial pin = %#v, %v", initial, ok)
	}
	initial.LastSeenUnixMillis = 1
	if err := store.SaveSFTPHostKey(initial); err != nil {
		t.Fatal(err)
	}
	repeated, _ := store.LookupSFTPHostKey(first.Host, first.Port)
	if repeated.FirstSeenUnixMillis != initial.FirstSeenUnixMillis || repeated.LastSeenUnixMillis <= 1 || len(repeated.ReplacementHistory) != 0 {
		t.Fatalf("repeated verification = %#v", repeated)
	}

	for index := 1; index <= maxSFTPHostKeyReplacementHistory+2; index++ {
		if err := store.SaveSFTPHostKey(testSFTPHostKeyPin(first.Host, first.Port, index)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveSFTPHostKey(testSFTPHostKeyPin("example.test.other", 22, 1)); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSFTPHostKey(testSFTPHostKeyPin("example.test", 2222, 1)); err != nil {
		t.Fatal(err)
	}
	current, _ := store.LookupSFTPHostKey(first.Host, first.Port)
	if len(current.ReplacementHistory) != maxSFTPHostKeyReplacementHistory {
		t.Fatalf("history length = %d", len(current.ReplacementHistory))
	}
	if current.ReplacementHistory[0].FingerprintSHA256 != "SHA256:key-2" || current.ReplacementHistory[19].FingerprintSHA256 != "SHA256:key-21" {
		t.Fatalf("history order/bound = %#v", current.ReplacementHistory)
	}

	forgotten := store.ForgetSFTPHostKey(" EXAMPLE.TEST ", 22)
	if forgotten.Error != "" || !forgotten.Forgotten {
		t.Fatalf("forget = %#v", forgotten)
	}
	if _, ok := store.LookupSFTPHostKey("example.test", 22); ok {
		t.Fatal("forgotten current key remains")
	}
	if _, ok := store.LookupSFTPHostKey("example.test.other", 22); !ok {
		t.Fatal("similarly named host was removed")
	}
	if _, ok := store.LookupSFTPHostKey("example.test", 2222); !ok {
		t.Fatal("different port was removed")
	}
}

func TestSFTPReplacementAtomicFailurePreservesTrustedKey(t *testing.T) {
	dir := t.TempDir()
	store := newPreferencesStore(dir)
	pin := testSFTPHostKeyPin("atomic.test", 22, 1)
	if err := store.SaveSFTPHostKey(pin); err != nil {
		t.Fatal(err)
	}
	store.beforeCommit = func() {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
	}
	replacement := testSFTPHostKeyPin(pin.Host, pin.Port, 2)
	err := store.SaveSFTPHostKey(replacement)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store.beforeCommit = nil
	if err == nil {
		t.Fatal("replacement unexpectedly succeeded")
	}
	if saved, ok := store.LookupSFTPHostKey(pin.Host, pin.Port); !ok || saved.FingerprintSHA256 != pin.FingerprintSHA256 {
		t.Fatalf("failed forget changed trusted key = %#v, %v", saved, ok)
	}
}

func TestSFTPKnownHostsConcurrentReadConnectForgetAndNoSecrets(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	const count = 24
	var wait sync.WaitGroup
	for index := 0; index < count; index++ {
		wait.Add(3)
		go func(index int) {
			defer wait.Done()
			_ = store.SaveSFTPHostKey(testSFTPHostKeyPin("race.test", 22, index))
		}(index)
		go func() {
			defer wait.Done()
			_ = store.ListSFTPKnownHosts()
		}()
		go func() {
			defer wait.Done()
			_ = store.ForgetSFTPHostKey("other.test", 22)
		}()
	}
	wait.Wait()

	path, err := store.preferencesPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"password-value", "passphrase-value", "PRIVATE KEY"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("serialized preferences contain %q", secret)
		}
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
}

func TestAppForgetSFTPHostKeyAuditsFingerprintFreeEvent(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	pin := testSFTPHostKeyPin("audit.test", 22, 1)
	if err := store.SaveSFTPHostKey(pin); err != nil {
		t.Fatal(err)
	}
	browser := fsbrowser.NewBrowser(nil)
	defer browser.Close()
	app := &App{preferences: store, browser: browser}
	if result := app.ForgetSFTPHostKey(pin.Host, pin.Port); result.Error != "" || !result.Forgotten {
		t.Fatalf("forget = %#v", result)
	}
	audits := browser.ListOperationAudits()
	if len(audits) != 1 || audits[0].Kind != "sftp-host-key-forgotten" || audits[0].TargetPath != "audit.test:22" || audits[0].Message != "" {
		t.Fatalf("forget audit = %#v", audits)
	}
}

func testSFTPHostKeyPin(host string, port int, generation int) fsbrowser.SFTPHostKeyPin {
	return fsbrowser.SFTPHostKeyPin{
		Host:               host,
		Port:               port,
		Algorithm:          "ssh-ed25519",
		FingerprintSHA256:  fmt.Sprintf("SHA256:key-%d", generation),
		AuthorizedKey:      fmt.Sprintf("ssh-ed25519 public-key-%d", generation),
		LastSeenUnixMillis: time.Now().Add(-time.Hour).UnixMilli(),
	}
}

func TestSFTPKnownHostsWithoutReplacementHistoryEncodeEmptyArray(t *testing.T) {
	store := newPreferencesStore(t.TempDir())
	if err := store.SaveSFTPHostKey(testSFTPHostKeyPin("example.test", 22, 0)); err != nil {
		t.Fatal(err)
	}
	result := store.ListSFTPKnownHosts()
	if result.Error != "" || len(result.Hosts) != 1 {
		t.Fatalf("known hosts = %#v", result)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	// The Preferences window reads replacementHistory.length; null breaks its render.
	if !strings.Contains(string(encoded), `"replacementHistory":[]`) {
		t.Fatalf("known hosts JSON = %s", encoded)
	}
}
