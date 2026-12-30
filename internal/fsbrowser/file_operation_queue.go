package fsbrowser

import (
	"fmt"
	"sync"
)

type fileOperationQueues struct {
	mu    sync.Mutex
	lanes map[FileOperationQueueID]*operationLane
}

type operationLane struct {
	active string
	queued []string
}

func newFileOperationQueues() *fileOperationQueues {
	return &fileOperationQueues{lanes: map[FileOperationQueueID]*operationLane{
		FileOperationQueueA: {},
		FileOperationQueueB: {},
		FileOperationQueueC: {},
	}}
}

func validFileOperationQueue(queue FileOperationQueueID) bool {
	return queue == FileOperationQueueImmediate ||
		queue == FileOperationQueueA ||
		queue == FileOperationQueueB ||
		queue == FileOperationQueueC
}

func (queues *fileOperationQueues) Admit(id string, queue FileOperationQueueID, start func(string)) (int, error) {
	if queue == FileOperationQueueImmediate {
		if start != nil {
			start(id)
		}
		return 0, nil
	}

	queues.mu.Lock()
	lane := queues.lanes[queue]
	if lane == nil {
		queues.mu.Unlock()
		return 0, fmt.Errorf("unsupported operation queue %q", queue)
	}
	if lane.active == "" {
		lane.active = id
		queues.mu.Unlock()
		if start != nil {
			start(id)
		}
		return 0, nil
	}
	lane.queued = append(lane.queued, id)
	position := len(lane.queued)
	queues.mu.Unlock()
	return position, nil
}

func (queues *fileOperationQueues) Complete(id string, queue FileOperationQueueID, start func(string)) {
	if queue == FileOperationQueueImmediate {
		return
	}

	var next string
	queues.mu.Lock()
	if lane := queues.lanes[queue]; lane != nil && lane.active == id {
		lane.active = ""
		next = advanceOperationLane(lane)
	}
	queues.mu.Unlock()
	if next != "" && start != nil {
		start(next)
	}
}

func (queues *fileOperationQueues) Remove(id string, queue FileOperationQueueID, start func(string)) bool {
	if queue == FileOperationQueueImmediate {
		return false
	}

	var next string
	removed := false
	queues.mu.Lock()
	if lane := queues.lanes[queue]; lane != nil {
		if lane.active == id {
			lane.active = ""
			next = advanceOperationLane(lane)
			removed = true
		} else {
			for index, queuedID := range lane.queued {
				if queuedID != id {
					continue
				}
				lane.queued = append(lane.queued[:index], lane.queued[index+1:]...)
				removed = true
				break
			}
		}
	}
	queues.mu.Unlock()
	if next != "" && start != nil {
		start(next)
	}
	return removed
}

func (queues *fileOperationQueues) Position(id string, queue FileOperationQueueID) (int, bool) {
	if queue == FileOperationQueueImmediate {
		return 0, false
	}
	queues.mu.Lock()
	defer queues.mu.Unlock()
	lane := queues.lanes[queue]
	if lane == nil {
		return 0, false
	}
	if lane.active == id {
		return 0, true
	}
	for index, queuedID := range lane.queued {
		if queuedID == id {
			return index + 1, true
		}
	}
	return 0, false
}

func (queues *fileOperationQueues) Reset() {
	queues.mu.Lock()
	for _, lane := range queues.lanes {
		lane.active = ""
		lane.queued = nil
	}
	queues.mu.Unlock()
}

func advanceOperationLane(lane *operationLane) string {
	if lane == nil || len(lane.queued) == 0 {
		return ""
	}
	next := lane.queued[0]
	lane.queued = lane.queued[1:]
	lane.active = next
	return next
}
