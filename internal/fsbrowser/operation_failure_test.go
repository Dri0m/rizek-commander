package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"testing"

	"github.com/pkg/sftp"
)

func TestSFTPFailureClassificationStableCodes(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code OperationFailureCode
	}{
		{"auth", errors.New("ssh: unable to authenticate, attempted methods [none password]"), OperationFailureCodeSFTPAuthFailed},
		{"host unreachable", fmt.Errorf("dial tcp: %w", syscall.EHOSTUNREACH), OperationFailureCodeSFTPHostUnreachable},
		{"host key unknown", errors.New("host key is unknown"), OperationFailureCodeSFTPHostKeyUnknown},
		{"host key changed", errors.New("host key changed for example.test"), OperationFailureCodeSFTPHostKeyChanged},
		{"timeout", context.DeadlineExceeded, OperationFailureCodeSFTPTimeout},
		{"permission sentinel", fmt.Errorf("remote denied: %w", sftp.ErrSSHFxPermissionDenied), OperationFailureCodeSFTPPermissionDenied},
		{"permission status", &sftp.StatusError{Code: uint32(sftp.ErrSSHFxPermissionDenied)}, OperationFailureCodeSFTPPermissionDenied},
		{"not found", fmt.Errorf("missing: %w", sftp.ErrSSHFxNoSuchFile), OperationFailureCodeSFTPNotFound},
		{"quota", errors.New("sftp: no space left on device quota exceeded"), OperationFailureCodeSFTPQuota},
		{"connection lost", fmt.Errorf("lost: %w", sftp.ErrSSHFxConnectionLost), OperationFailureCodeSFTPConnectionLost},
		{"session closed", fmt.Errorf("closed: %w", sftp.ErrSSHFxNoConnection), OperationFailureCodeSFTPSessionClosed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyOperationFailure(tc.err, operationFailureOptions{
				category: OperationFailureCategorySFTP,
				stage:    OperationFailureStageConnect,
			})
			if got.Category != OperationFailureCategorySFTP || got.Code != tc.code || got.Stage != OperationFailureStageConnect {
				t.Fatalf("unexpected SFTP classification for %q: %#v", tc.name, got)
			}
		})
	}
}

func TestExplicitSFTPClassificationKeepsNetworkErrorsInSFTPCategory(t *testing.T) {
	classification := classifyOperationFailure(context.DeadlineExceeded, operationFailureOptions{
		category: OperationFailureCategorySFTP,
		stage:    OperationFailureStageConnect,
	})
	if classification.Category != OperationFailureCategorySFTP || classification.Code != OperationFailureCodeSFTPTimeout {
		t.Fatalf("expected explicit SFTP context to classify timeout as SFTP timeout, got %#v", classification)
	}
}

func TestGenericNetworkFailureWithoutMountEvidenceStaysFilesystem(t *testing.T) {
	classification := classifyOperationFailure(fmt.Errorf("read failed: %w", syscall.ECONNRESET), operationFailureOptions{})
	if classification.Category != OperationFailureCategoryFilesystem || classification.Code != OperationFailureCodeNetworkUnavailable {
		t.Fatalf("expected generic network failure without mount evidence to stay filesystem, got %#v", classification)
	}
}

func TestSFTPValidationFailureClassificationStaysValidation(t *testing.T) {
	issue := NewValidationFailureIssue(errors.New("SFTP host is required"), "SFTP host is required", OperationFailureStageConnect)
	if issue.Category != OperationFailureCategoryValidation || issue.Code != OperationFailureCodeValidationFailed {
		t.Fatalf("expected validation failure to stay validation, got %#v", issue)
	}
}
