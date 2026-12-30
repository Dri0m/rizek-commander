package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

type mountTestTimeoutError struct{}

func (mountTestTimeoutError) Error() string   { return "deadline" }
func (mountTestTimeoutError) Timeout() bool   { return true }
func (mountTestTimeoutError) Temporary() bool { return true }

func TestMountSnapshotMatchesLongestComponentBoundary(t *testing.T) {
	snapshot := newMountSnapshot([]mountRecord{
		{path: "/Volumes/NAS", kind: mountKindSMB},
		{path: "/Volumes/NAS/team", kind: mountKindNFS},
		{path: "/", kind: mountKindLocal},
	})
	if got, ok := snapshot.match("/Volumes/NAS/team/file.txt"); !ok || got.path != "/Volumes/NAS/team" {
		t.Fatalf("expected nested mount, got %#v, %v", got, ok)
	}
	if _, ok := snapshot.match("/Volumes/NAS2/file.txt"); ok {
		t.Fatal("mount prefix without a component boundary must not match")
	}
	if _, ok := snapshot.match("/tmp/file.txt"); ok {
		t.Fatal("root mount must be omitted as non-actionable context")
	}
}

func TestMountSnapshotPolicyFiltering(t *testing.T) {
	root := t.TempDir()
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	defer policy.Close()
	snapshot := newMountSnapshot([]mountRecord{
		{path: filepath.Join(root, "fake-network", "Public"), kind: mountKindSMB},
		{path: "/Volumes/Outside", kind: mountKindSMB},
	}).forPolicy(policy)
	if len(snapshot.records) != 1 || snapshot.records[0].path != filepath.Join(root, "fake-network", "Public") {
		t.Fatalf("expected only sandbox-contained mount, got %#v", snapshot.records)
	}
}

func TestMountFailureOperandResolution(t *testing.T) {
	snapshot := newMountSnapshot([]mountRecord{
		{path: "/Volumes/Source", kind: mountKindSMB},
		{path: "/Volumes/Target", kind: mountKindLocal},
	})
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"wrapped path", fmt.Errorf("copy: %w", &fs.PathError{Op: "read", Path: "/Volumes/Source/file", Err: syscall.ESTALE}), "/Volumes/Source"},
		{"same-mount link", fmt.Errorf("rename: %w", &os.LinkError{Op: "rename", Old: "/Volumes/Source/a", New: "/Volumes/Source/b", Err: syscall.ENODEV}), "/Volumes/Source"},
		{"cross-mount link", &os.LinkError{Op: "rename", Old: "/Volumes/Source/a", New: "/Volumes/Target/b", Err: syscall.ENODEV}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record, ok := snapshot.mountForError(tc.err)
			if tc.want == "" && ok {
				t.Fatalf("expected ambiguous error, got %#v", record)
			}
			if tc.want != "" && (!ok || record.path != tc.want) {
				t.Fatalf("expected %q, got %#v, %v", tc.want, record, ok)
			}
		})
	}
}

func TestMountAwareFailureMatrix(t *testing.T) {
	network := operationFailureOptions{mountPath: "/Volumes/Public", mountNetwork: true}
	local := operationFailureOptions{mountPath: "/Volumes/USB"}
	cases := []struct {
		name     string
		err      error
		options  operationFailureOptions
		category OperationFailureCategory
		code     OperationFailureCode
	}{
		{"network stale", fmt.Errorf("read: %w", syscall.ESTALE), network, OperationFailureCategoryNetworkMount, OperationFailureCodeDeviceUnavailable},
		{"local stale", fmt.Errorf("read: %w", syscall.ESTALE), local, OperationFailureCategoryFilesystem, OperationFailureCodeDeviceUnavailable},
		{"network no device", syscall.ENODEV, network, OperationFailureCategoryNetworkMount, OperationFailureCodeDeviceUnavailable},
		{"network no such device", syscall.ENXIO, network, OperationFailureCategoryNetworkMount, OperationFailureCodeDeviceUnavailable},
		{"host down", syscall.EHOSTDOWN, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"host unreachable", syscall.EHOSTUNREACH, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"network down", syscall.ENETDOWN, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"network unreachable", syscall.ENETUNREACH, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"reset", syscall.ECONNRESET, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"timeout", syscall.ETIMEDOUT, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"broken pipe", syscall.EPIPE, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"typed timeout", mountTestTimeoutError{}, network, OperationFailureCategoryNetworkMount, OperationFailureCodeNetworkUnavailable},
		{"permission", fs.ErrPermission, network, OperationFailureCategoryFilesystem, OperationFailureCodePermissionDenied},
		{"not found", fs.ErrNotExist, network, OperationFailureCategoryFilesystem, OperationFailureCodeNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyOperationFailure(tc.err, tc.options)
			if got.Category != tc.category || got.Code != tc.code || got.MountPath != tc.options.mountPath {
				t.Fatalf("unexpected classification: %#v", got)
			}
		})
	}
}

func TestMountAwareClassificationPreservesSFTP(t *testing.T) {
	mountOptions := operationFailureOptions{mountPath: "/Volumes/Public", mountNetwork: true}
	sftpOptions := mountOptions
	sftpOptions.category = OperationFailureCategorySFTP
	if got := classifyOperationFailure(syscall.EHOSTDOWN, sftpOptions); got.Category != OperationFailureCategorySFTP || got.Code != OperationFailureCodeSFTPHostUnreachable {
		t.Fatalf("SFTP precedence lost: %#v", got)
	}
}

func TestCancellationDoesNotBecomeMountFailure(t *testing.T) {
	for _, err := range []error{context.Canceled, fmt.Errorf("network request canceled: %w", context.Canceled)} {
		got := classifyOperationFailure(err, operationFailureOptions{mountPath: "/Volumes/Public", mountNetwork: true, actions: []OperationPromptActionID{OperationPromptActionRetry}})
		if got.Category != OperationFailureCategoryFilesystem || got.Code != OperationFailureCodeUnknown || got.Recoverable {
			t.Fatalf("unexpected cancellation classification: %#v", got)
		}
	}
}

func TestMountKindForFilesystem(t *testing.T) {
	cases := map[string]mountKind{
		"smbfs":    mountKindSMB,
		"AFPFS":    mountKindAFP,
		"nfs":      mountKindNFS,
		"webdav":   mountKindWebDAV,
		"webdavfs": mountKindWebDAV,
		"apfs":     mountKindLocal,
	}
	for filesystem, want := range cases {
		if got := mountKindForFilesystem(filesystem); got != want {
			t.Fatalf("filesystem %q: expected %q, got %q", filesystem, want, got)
		}
	}
}

func TestNetworkWordsDoNotEstablishNetworkMountWithoutProvenance(t *testing.T) {
	for _, err := range []error{
		errors.New("network unavailable"),
		errors.New("broken pipe"),
		errors.New("operation timed out"),
	} {
		got := classifyOperationFailure(err, operationFailureOptions{})
		if got.Category != OperationFailureCategoryFilesystem {
			t.Fatalf("message-only error must remain filesystem: %#v", got)
		}
	}
}

func TestTypedFilesystemErrorsBeatNetworkAndSFTPWordsInWrappedPaths(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code OperationFailureCode
	}{
		{"permission", &fs.PathError{Op: "open", Path: "/Volumes/network/ssh/broken pipe.txt", Err: fs.ErrPermission}, OperationFailureCodePermissionDenied},
		{"not found", &fs.PathError{Op: "open", Path: "/Volumes/network/ssh/missing.txt", Err: fs.ErrNotExist}, OperationFailureCodeNotFound},
		{"device", fmt.Errorf("network wrapper: %w", &fs.PathError{Op: "read", Path: "/Volumes/Public/file", Err: syscall.ESTALE}), OperationFailureCodeDeviceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyOperationFailure(tc.err, operationFailureOptions{mountPath: "/Volumes/Public", mountNetwork: true})
			wantCategory := OperationFailureCategoryFilesystem
			if tc.code == OperationFailureCodeDeviceUnavailable {
				wantCategory = OperationFailureCategoryNetworkMount
			}
			if got.Category != wantCategory || got.Code != tc.code {
				t.Fatalf("typed failure lost precedence: %#v", got)
			}
		})
	}
}

func TestCaptureMountSnapshotIgnoresDiscoveryFailure(t *testing.T) {
	browser := NewBrowserWithOptions(BrowserOptions{mountService: &staticMountService{err: errors.New("getfsstat failed")}})
	if got := browser.captureMountSnapshot(context.Background()); len(got.records) != 0 {
		t.Fatalf("discovery failure must produce empty best-effort snapshot: %#v", got)
	}
}
