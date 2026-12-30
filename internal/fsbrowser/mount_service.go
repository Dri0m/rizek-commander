package fsbrowser

import (
	"context"
	"errors"
)

type platformMountService struct {
	discover func() ([]mountRecord, error)
}

func newMountService() mountService {
	return &platformMountService{discover: platformMountRecords}
}

func (service *platformMountService) Snapshot(context.Context) (mountSnapshot, error) {
	if service == nil || service.discover == nil {
		return mountSnapshot{}, errors.New("mount discovery is unavailable")
	}
	records, err := service.discover()
	if err != nil {
		return mountSnapshot{}, err
	}
	return newMountSnapshot(records), nil
}

// staticMountService supplies deterministic mount transitions to unit and
// sandbox-backed integration tests without relying on host mount state.
type staticMountService struct {
	snapshot mountSnapshot
	err      error
}

func (service *staticMountService) Snapshot(context.Context) (mountSnapshot, error) {
	if service == nil {
		return mountSnapshot{}, nil
	}
	return service.snapshot, service.err
}
