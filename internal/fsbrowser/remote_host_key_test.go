package fsbrowser

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testHostKeys(t *testing.T) (ed, ec, rs ssh.Signer) {
	t.Helper()
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signers := make([]ssh.Signer, 0, 3)
	for _, key := range []any{edKey, ecKey, rsaKey} {
		signer, err := ssh.NewSignerFromKey(key)
		if err != nil {
			t.Fatal(err)
		}
		signers = append(signers, signer)
	}
	return signers[0], signers[1], signers[2]
}

// dialTestSSH connects to a server with the given keys and reports the key it
// was shown as changed, if any. The server has no SFTP, so a trusted key ends
// in a different error.
func dialTestSSH(t *testing.T, pin SFTPHostKeyPin, keys ...ssh.Signer) *SFTPHostKeyChallenge {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		config := &ssh.ServerConfig{NoClientAuth: true}
		for _, key := range keys {
			config.AddHostKey(key)
		}
		server, channels, requests, err := ssh.NewServerConn(connection, config)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for channel := range channels {
			_ = channel.Reject(ssh.Prohibited, "no SFTP here")
		}
		_ = server.Wait()
	}()
	pin.Host, pin.Port = "127.0.0.1", listener.Addr().(*net.TCPAddr).Port
	store := NewMemorySFTPHostKeyStore()
	if err := store.SaveSFTPHostKey(pin); err != nil {
		t.Fatal(err)
	}
	profile := testSFTPProfile()
	profile.Host, profile.Port = pin.Host, pin.Port
	var shown *SFTPHostKeyChallenge
	fs, err := realSFTPDialer{}.DialSFTP(context.Background(), profile, SFTPSecrets{Password: "secret"}, sftpHostKeyPolicy{
		store: store,
		challenge: func(challenge SFTPHostKeyChallenge) error {
			shown = &challenge
			return errors.New("not trusted")
		},
	})
	if err == nil {
		_ = fs.Close()
		t.Fatal("the test server has no SFTP")
	}
	if shown == nil && !strings.Contains(err.Error(), "no SFTP here") {
		t.Fatalf("connection failed before the key was accepted: %v", err)
	}
	return shown
}

func testPin(key ssh.Signer) SFTPHostKeyPin {
	return SFTPHostKeyPin{
		Algorithm: key.PublicKey().Type(), FingerprintSHA256: ssh.FingerprintSHA256(key.PublicKey()),
		AuthorizedKey: string(ssh.MarshalAuthorizedKey(key.PublicKey())),
	}
}

func TestTrustedHostKeyIsAskedForFirst(t *testing.T) {
	ed, ec, rs := testHostKeys(t)
	otherEd, _, _ := testHostKeys(t)
	for name, trusted := range map[string]ssh.Signer{"ed25519": ed, "ecdsa": ec, "rsa": rs} {
		if shown := dialTestSSH(t, testPin(trusted), ed, ec, rs); shown != nil {
			t.Errorf("trusted %s key was reported: %#v", name, shown)
		}
	}
	if shown := dialTestSSH(t, testPin(otherEd), ed, ec, rs); shown == nil || !shown.Changed || shown.Algorithm != ssh.KeyAlgoED25519 {
		t.Errorf("changed key: %#v", shown)
	}
	if shown := dialTestSSH(t, testPin(ed), ec); shown == nil || !shown.Changed || shown.Algorithm != ssh.KeyAlgoECDSA256 {
		t.Errorf("trusted key type gone: %#v", shown)
	}
}

func TestSFTPHostKeyAlgorithmsKeepTheLibraryDefaults(t *testing.T) {
	// A server key type nobody knows makes the client name all it accepts.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ed, _, _ := testHostKeys(t)
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(unknownTypeSigner{ed})
	go func() {
		if server, err := listener.Accept(); err == nil {
			defer server.Close()
			_, _, _, _ = ssh.NewServerConn(server, serverConfig)
		}
	}()
	_, err = ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
	var mismatch *ssh.AlgorithmNegotiationError
	if !errors.As(err, &mismatch) {
		t.Fatalf("negotiation error = %v", err)
	}
	store := NewMemorySFTPHostKeyStore()
	profile := testSFTPProfile()
	policy := sftpHostKeyPolicy{store: store}
	if got := sftpHostKeyAlgorithms(profile, policy); got != nil {
		t.Fatalf("without a trusted key: %q", got)
	}
	if got := sftpHostKeyAlgorithms(profile, sftpHostKeyPolicy{}); got != nil {
		t.Fatalf("without a store: %q", got)
	}
	for _, algorithm := range []string{ssh.KeyAlgoRSA, ssh.KeyAlgoED25519, ssh.CertAlgoRSAv01} {
		if err := store.SaveSFTPHostKey(SFTPHostKeyPin{Host: profile.Host, Port: profile.Port, Algorithm: algorithm, FingerprintSHA256: "SHA256:x"}); err != nil {
			t.Fatal(err)
		}
		got := sftpHostKeyAlgorithms(profile, policy)
		slices.Sort(got)
		want := slices.Clone(mismatch.SupportedAlgorithms)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %q, library %q", algorithm, got, want)
		}
	}
	for _, algorithm := range []string{"", "ssh-unknown"} {
		if err := store.SaveSFTPHostKey(SFTPHostKeyPin{Host: profile.Host, Port: profile.Port, Algorithm: algorithm, FingerprintSHA256: "SHA256:x"}); err == nil {
			if got := sftpHostKeyAlgorithms(profile, policy); got != nil {
				t.Fatalf("algorithm %q: %q", algorithm, got)
			}
		}
	}
}

type unknownTypeSigner struct{ ssh.Signer }

func (s unknownTypeSigner) PublicKey() ssh.PublicKey { return unknownTypeKey{s.Signer.PublicKey()} }

type unknownTypeKey struct{ ssh.PublicKey }

func (unknownTypeKey) Type() string { return "test-unknown" }
