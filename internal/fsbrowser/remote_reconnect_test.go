package fsbrowser

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pkg/sftp"
)

func TestReconnectSFTPSessionSwapsTransportInPlace(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "alpha.txt"), []byte("alpha"))
	dialer := &scriptedRemoteDialer{root: root, failReadDirErr: fmt.Errorf("read sftp://tester:secret@example.test/: %w", sftp.ErrSSHFxConnectionLost)}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect: %#v", connect)
	}
	if lost := browser.ListRemoteDirectory(connect.Path, "name", "asc"); lost.Error == "" {
		t.Fatalf("expected lost connection listing failure, got %#v", lost)
	}

	result := browser.ReconnectSFTPSession(context.Background(), SFTPReconnectSessionRequest{SessionID: connect.Session.SessionID}, SFTPSecrets{Password: "secret"})
	if result.Error != "" || result.Challenge != nil {
		t.Fatalf("reconnect failed: %#v", result)
	}
	if result.Session.SessionID != connect.Session.SessionID || result.Path != connect.Path || dialer.dials != 2 {
		t.Fatalf("reconnect did not keep session identity: dials=%d result=%#v", dialer.dials, result)
	}
	if sessions := browser.ListSFTPSessions().Sessions; len(sessions) != 1 {
		t.Fatalf("reconnect should not register another session: %#v", sessions)
	}
	listing := browser.ListRemoteDirectory(connect.Path, "name", "asc")
	if listing.Error != "" || len(listing.Entries) == 0 {
		t.Fatalf("listing after reconnect failed: %#v", listing)
	}
}

func TestReconnectSFTPSessionReturnsChallengeAndRejectsUnknownSession(t *testing.T) {
	dialer := &scriptedRemoteDialer{root: t.TempDir(), challengeReconnect: true}
	browser := NewBrowserWithOptions(BrowserOptions{FileOpsPolicy: NewNormalFilesystemPolicy(), RemoteDialer: dialer, SFTPHostKeyStore: NewMemorySFTPHostKeyStore()})
	defer browser.Close()
	connect := browser.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if connect.Error != "" {
		t.Fatalf("connect: %#v", connect)
	}
	sessionID := connect.Session.SessionID
	challenged := browser.ReconnectSFTPSession(context.Background(), SFTPReconnectSessionRequest{SessionID: sessionID}, SFTPSecrets{Password: "secret"})
	if challenged.Challenge == nil || challenged.Challenge.ChallengeID == "" {
		t.Fatalf("expected host key challenge, got %#v", challenged)
	}
	trusted := browser.ReconnectSFTPSession(context.Background(), SFTPReconnectSessionRequest{SessionID: sessionID, ChallengeID: challenged.Challenge.ChallengeID, TrustDecision: SFTPTrustOnce}, SFTPSecrets{Password: "secret"})
	if trusted.Error != "" || trusted.Session.SessionID != sessionID {
		t.Fatalf("trusted reconnect failed: %#v", trusted)
	}

	missing := browser.ReconnectSFTPSession(context.Background(), SFTPReconnectSessionRequest{SessionID: "sftp-missing"}, SFTPSecrets{Password: "secret"})
	if missing.Error == "" || !strings.Contains(missing.Error, "no longer available") {
		t.Fatalf("expected unknown session failure, got %#v", missing)
	}
	if _, err := browser.SFTPSessionProfile("sftp-missing"); err == nil {
		t.Fatal("expected profile lookup failure for unknown session")
	}
}
