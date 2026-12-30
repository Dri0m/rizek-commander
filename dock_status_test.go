package main

import (
	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
	"math"
	"testing"
	"time"
)

func dockInfo(id string, status fsbrowser.FileOperationStatus) fsbrowser.FileOperationDockInfo {
	return fsbrowser.FileOperationDockInfo{ID: id, Kind: fsbrowser.FileOperationCopy, Status: status, Phase: fsbrowser.FileOperationPhaseTransferring, Started: true, CreatedMillis: 1000, Bytes: 100, CompletedBytes: 65}
}
func TestDockStatesAndPrecedence(t *testing.T) {
	running := dockInfo("running", fsbrowser.FileOperationStatusRunning)
	paused := dockInfo("paused", fsbrowser.FileOperationStatusPaused)
	queued := dockInfo("queued", fsbrowser.FileOperationStatusQueued)
	queued.Started = false
	planning := dockInfo("planning", fsbrowser.FileOperationStatusPlanning)
	planning.Started = false
	waiting := dockInfo("waiting", fsbrowser.FileOperationStatusWaitingConflict)
	warning := running
	warning.ID = "warning"
	warning.IssueRevision = 1
	failure := dockInfo("failure", fsbrowser.FileOperationStatusFailed)
	failure.IssueRevision = 1
	partial := dockInfo("partial", fsbrowser.FileOperationStatusCompletedWithErrors)
	partial.IssueRevision = 1
	canceling := dockInfo("canceling", fsbrowser.FileOperationStatusCanceling)
	finishing := running
	finishing.Phase = fsbrowser.FileOperationPhaseRemovingSources
	deleting := running
	deleting.Kind = fsbrowser.FileOperationDelete
	zero := running
	zero.Bytes = 0
	tests := []struct {
		name        string
		infos       []fsbrowser.FileOperationDockInfo
		marker, bar string
		neutral     bool
	}{
		{"idle", nil, "", "", false}, {"transfer", []fsbrowser.FileOperationDockInfo{running}, "", "progress", false},
		{"planning", []fsbrowser.FileOperationDockInfo{planning}, "", "busy", false},
		{"paused queue", []fsbrowser.FileOperationDockInfo{paused, queued}, "pause", "progress", true},
		{"running paused", []fsbrowser.FileOperationDockInfo{running, paused}, "count", "progress", false},
		{"decision failure", []fsbrowser.FileOperationDockInfo{waiting, failure, running}, "decision", "progress", false},
		{"failure warning", []fsbrowser.FileOperationDockInfo{failure, warning}, "failure", "progress", false},
		{"warning", []fsbrowser.FileOperationDockInfo{warning}, "warning", "progress", false},
		{"partial settled", []fsbrowser.FileOperationDockInfo{partial}, "warning", "", false},
		{"hard settled", []fsbrowser.FileOperationDockInfo{failure}, "failure", "", false},
		{"stopping", []fsbrowser.FileOperationDockInfo{canceling, queued}, "stop", "progress", true},
		{"stopping alongside running", []fsbrowser.FileOperationDockInfo{canceling, running}, "count", "progress", false},
		{"finishing", []fsbrowser.FileOperationDockInfo{finishing}, "", "busy", false},
		{"delete mixed", []fsbrowser.FileOperationDockInfo{deleting, paused}, "count", "busy", false},
		{"zero bytes", []fsbrowser.FileOperationDockInfo{zero}, "", "busy", false},
		{"handoff no clock", []fsbrowser.FileOperationDockInfo{queued}, "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := dockReducer{}
			m := r.reduce(tt.infos, time.UnixMilli(3000))
			if m.Marker != tt.marker || m.Bar != tt.bar || m.Neutral != tt.neutral {
				t.Fatalf("%+v", m)
			}
		})
	}
}
func TestDockWeightedProgressAndCounts(t *testing.T) {
	a, b := dockInfo("a", fsbrowser.FileOperationStatusRunning), dockInfo("b", fsbrowser.FileOperationStatusRunning)
	a.Bytes = 1000
	a.CompletedBytes = 900
	b.Bytes = 100
	b.CompletedBytes = 10
	infos := []fsbrowser.FileOperationDockInfo{a, b}
	for _, id := range []string{"q1", "q2", "q3"} {
		q := dockInfo(id, fsbrowser.FileOperationStatusQueued)
		q.Started = false
		q.Bytes = 999999
		infos = append(infos, q)
	}
	r := dockReducer{}
	m := r.reduce(infos, time.UnixMilli(3000))
	if math.Abs(m.Fraction-910.0/1100) > 1e-9 || m.Badge != "5" || m.Summary != "2 running · 3 queued" {
		t.Fatalf("%+v", m)
	}
	a.CompletedBytes = 2000
	b.CompletedBytes = 1000
	m = r.reduce([]fsbrowser.FileOperationDockInfo{a, b}, time.UnixMilli(3000))
	if m.Fraction != .99 {
		t.Fatal(m.Fraction)
	}
	a.CompletedBytes = -2
	b.CompletedBytes = -1
	m = r.reduce([]fsbrowser.FileOperationDockInfo{a, b}, time.UnixMilli(3000))
	if m.Fraction != 0 {
		t.Fatal(m.Fraction)
	}
	for i := 0; i < 12; i++ {
		infos = append(infos, dockInfo(string(rune('c'+i)), fsbrowser.FileOperationStatusRunning))
	}
	if r.reduce(infos, time.Now()).Badge != "9+" {
		t.Fatal("count not bounded")
	}
}
func TestDockAttentionAcknowledgmentAndSuccessTiming(t *testing.T) {
	r := dockReducer{}
	v := dockInfo("a", fsbrowser.FileOperationStatusWaitingConflict)
	if !r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(1000)).Attention {
		t.Fatal("missing attention")
	}
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(2000)).Attention {
		t.Fatal("repeated attention")
	}
	v.Status = fsbrowser.FileOperationStatusRunning
	r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(2500))
	v.Status = fsbrowser.FileOperationStatusCompleted
	v.FinishedMillis = 3000
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(3000)).Marker != "success" {
		t.Fatal("missing completion")
	}
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(6000)).Marker != "" {
		t.Fatal("success did not expire")
	}
	v.Status = fsbrowser.FileOperationStatusFailed
	v.IssueRevision = 2
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(7000)).Marker != "failure" {
		t.Fatal("missing failure")
	}
	v.Acknowledged = 1
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(7000)).Marker != "failure" {
		t.Fatal("stale ack cleared failure")
	}
	v.Acknowledged = 2
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(7000)).Marker != "" {
		t.Fatal("ack not cleared")
	}
	r = dockReducer{}
	v.Status = fsbrowser.FileOperationStatusCompleted
	v.IssueRevision = 0
	v.CreatedMillis = 2900
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(3000)).Marker != "" {
		t.Fatal("short operation flashed")
	}
	r = dockReducer{}
	v.Status = fsbrowser.FileOperationStatusCanceled
	v.CreatedMillis = 1000
	if r.reduce([]fsbrowser.FileOperationDockInfo{v}, time.UnixMilli(3000)).Marker != "" {
		t.Fatal("cancellation is not success")
	}
}
