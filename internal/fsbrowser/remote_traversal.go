package fsbrowser

import (
	"errors"
	"path"
)

const (
	remoteTraversalDefaultMaxDepth       = 256
	remoteTraversalDefaultMaxDirectories = 100_000
	remoteTraversalSafetyMessage         = "SFTP traversal stopped because the remote directory tree is cyclic or exceeds safety limits"
)

var (
	errRemoteTraversalDuplicate = errors.New("remote traversal encountered a duplicate directory")
	errRemoteTraversalDepth     = errors.New("remote traversal exceeded the maximum depth")
	errRemoteTraversalCount     = errors.New("remote traversal exceeded the maximum directory count")
)

type remoteTraversalLimits struct {
	MaxDepth       int
	MaxDirectories int
}

func (limits remoteTraversalLimits) withDefaults() remoteTraversalLimits {
	if limits.MaxDepth == 0 && limits.MaxDirectories == 0 {
		return remoteTraversalLimits{
			MaxDepth:       remoteTraversalDefaultMaxDepth,
			MaxDirectories: remoteTraversalDefaultMaxDirectories,
		}
	}
	if limits.MaxDepth < 0 {
		limits.MaxDepth = remoteTraversalDefaultMaxDepth
	}
	if limits.MaxDirectories <= 0 {
		limits.MaxDirectories = remoteTraversalDefaultMaxDirectories
	}
	return limits
}

type remoteTraversalGuard struct {
	limits remoteTraversalLimits
	seen   map[string]struct{}
	count  int
}

func newRemoteTraversalGuard(limits remoteTraversalLimits) *remoteTraversalGuard {
	return &remoteTraversalGuard{
		limits: limits.withDefaults(),
		seen:   make(map[string]struct{}),
	}
}

func (guard *remoteTraversalGuard) Enter(remotePath string, depth int) error {
	canonical := path.Clean(remotePath)
	if !path.IsAbs(canonical) {
		return errors.New("remote traversal path must be absolute")
	}
	if depth > guard.limits.MaxDepth {
		return remoteTraversalSafetyError{cause: errRemoteTraversalDepth}
	}
	if _, exists := guard.seen[canonical]; exists {
		return remoteTraversalSafetyError{cause: errRemoteTraversalDuplicate}
	}
	if guard.count >= guard.limits.MaxDirectories {
		return remoteTraversalSafetyError{cause: errRemoteTraversalCount}
	}
	guard.seen[canonical] = struct{}{}
	guard.count++
	return nil
}

type remoteTraversalSafetyError struct {
	cause error
}

func (err remoteTraversalSafetyError) Error() string {
	return remoteTraversalSafetyMessage
}

func (err remoteTraversalSafetyError) Unwrap() error {
	return err.cause
}

func isRemoteTraversalSafetyError(err error) bool {
	return errors.Is(err, errRemoteTraversalDuplicate) ||
		errors.Is(err, errRemoteTraversalDepth) ||
		errors.Is(err, errRemoteTraversalCount)
}
