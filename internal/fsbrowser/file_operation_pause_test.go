package fsbrowser

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestOperationPauseImmediateAndRepeatedTransitions(t *testing.T) {
	gate := newOperationPauseGate()
	if err := gate.Wait(context.Background()); err != nil {
		t.Fatalf("running gate: %v", err)
	}
	gate.Pause()
	gate.Pause()
	gate.Resume()
	gate.Resume()
	if err := gate.Wait(context.Background()); err != nil {
		t.Fatalf("resumed gate: %v", err)
	}
}

func TestOperationPauseResumeWakesAllWaiters(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := newOperationPauseGate()
		gate.Pause()
		defer gate.Resume()
		const waiterCount = 4
		done := make(chan error, waiterCount)
		for range waiterCount {
			go func() { done <- gate.Wait(context.Background()) }()
		}
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("waiter passed paused gate: %v", err)
		default:
		}
		gate.Resume()
		synctest.Wait()
		for range waiterCount {
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("resumed waiter: %v", err)
				}
			default:
				t.Fatal("resume did not wake every waiter")
			}
		}
	})
}

func TestOperationPauseCancellationWakesWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := newOperationPauseGate()
		gate.Pause()
		defer gate.Resume()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- gate.Wait(ctx) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("waiter passed paused gate before cancellation: %v", err)
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected context cancellation, got %v", err)
			}
		default:
			t.Fatal("cancellation did not wake paused waiter")
		}
	})
}
