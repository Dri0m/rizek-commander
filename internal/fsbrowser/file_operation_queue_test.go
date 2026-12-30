package fsbrowser

import (
	"slices"
	"testing"
)

func TestOperationQueueFIFOAndIndependentLanes(t *testing.T) {
	queues := newFileOperationQueues()
	var started []string
	start := func(id string) { started = append(started, id) }

	if position, err := queues.Admit("a1", FileOperationQueueA, start); err != nil || position != 0 {
		t.Fatalf("admit a1 position=%d err=%v", position, err)
	}
	if position, err := queues.Admit("a2", FileOperationQueueA, start); err != nil || position != 1 {
		t.Fatalf("admit a2 position=%d err=%v", position, err)
	}
	if position, err := queues.Admit("a3", FileOperationQueueA, start); err != nil || position != 2 {
		t.Fatalf("admit a3 position=%d err=%v", position, err)
	}
	if _, err := queues.Admit("b1", FileOperationQueueB, start); err != nil {
		t.Fatal(err)
	}
	if _, err := queues.Admit("now", FileOperationQueueImmediate, start); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(started, []string{"a1", "b1", "now"}) {
		t.Fatalf("unexpected independent starts: %#v", started)
	}

	queues.Complete("a1", FileOperationQueueA, start)
	queues.Complete("a2", FileOperationQueueA, start)
	if !slices.Equal(started, []string{"a1", "b1", "now", "a2", "a3"}) {
		t.Fatalf("lane was not FIFO: %#v", started)
	}
}

func TestOperationQueueCancelActiveAdvancesAndQueuedRemovalDoesNot(t *testing.T) {
	queues := newFileOperationQueues()
	var started []string
	start := func(id string) { started = append(started, id) }
	_, _ = queues.Admit("a1", FileOperationQueueA, start)
	_, _ = queues.Admit("a2", FileOperationQueueA, start)
	_, _ = queues.Admit("a3", FileOperationQueueA, start)

	if !queues.Remove("a2", FileOperationQueueA, start) {
		t.Fatal("queued operation was not removed")
	}
	if !slices.Equal(started, []string{"a1"}) {
		t.Fatalf("queued removal started work: %#v", started)
	}
	if !queues.Remove("a1", FileOperationQueueA, start) {
		t.Fatal("active operation was not removed")
	}
	if !slices.Equal(started, []string{"a1", "a3"}) {
		t.Fatalf("active removal did not advance: %#v", started)
	}
}

func TestOperationQueueDoesNotHoldLockDuringCallback(t *testing.T) {
	queues := newFileOperationQueues()
	called := false
	if _, err := queues.Admit("a1", FileOperationQueueA, func(id string) {
		if position, ok := queues.Position(id, FileOperationQueueA); !ok || position != 0 {
			t.Fatalf("callback could not inspect lane: position=%d ok=%v", position, ok)
		}
		called = true
	}); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("start callback was not called")
	}
}
