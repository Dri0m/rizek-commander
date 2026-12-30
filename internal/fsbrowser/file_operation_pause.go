package fsbrowser

import (
	"context"
	"sync"
)

type operationPauseGate struct {
	mu     sync.Mutex
	cond   *sync.Cond
	paused bool
}

func newOperationPauseGate() *operationPauseGate {
	gate := &operationPauseGate{}
	gate.cond = sync.NewCond(&gate.mu)
	return gate
}

func (gate *operationPauseGate) Pause() {
	gate.mu.Lock()
	gate.paused = true
	gate.mu.Unlock()
}

func (gate *operationPauseGate) Resume() {
	gate.mu.Lock()
	wasPaused := gate.paused
	gate.paused = false
	if wasPaused {
		gate.cond.Broadcast()
	}
	gate.mu.Unlock()
}

func (gate *operationPauseGate) Wake() {
	gate.mu.Lock()
	gate.cond.Broadcast()
	gate.mu.Unlock()
}

func (gate *operationPauseGate) Wait(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	stopWake := context.AfterFunc(ctx, gate.Wake)
	defer stopWake()

	gate.mu.Lock()
	defer gate.mu.Unlock()
	for gate.paused {
		if err := ctx.Err(); err != nil {
			return err
		}
		gate.cond.Wait()
	}
	return ctx.Err()
}
