package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

type dockModel struct {
	Marker    string  `json:"marker"`
	Badge     string  `json:"badge"`
	Bar       string  `json:"bar"`
	Fraction  float64 `json:"fraction"`
	Neutral   bool    `json:"neutral"`
	Summary   string  `json:"summary"`
	Detail    string  `json:"detail"`
	Attention bool    `json:"attention"`
}

type dockReducer struct {
	seen         map[string]bool
	waiting      map[string]bool
	active       bool
	started      int64
	unclean      bool
	successUntil time.Time
}

func dockTerminal(s fsbrowser.FileOperationStatus) bool {
	return s == fsbrowser.FileOperationStatusCompleted || s == fsbrowser.FileOperationStatusCompletedWithErrors || s == fsbrowser.FileOperationStatusFailed || s == fsbrowser.FileOperationStatusCanceled
}

func (r *dockReducer) reduce(infos []fsbrowser.FileOperationDockInfo, now time.Time) dockModel {
	m := dockModel{}
	counts := map[string]int{}
	seen, waiting := map[string]bool{}, map[string]bool{}
	var live, advancing, paused, canceling int
	var completed, total float64
	busy := false
	decision := false
	start := int64(0)
	newTerminal, terminalUnclean := false, false
	latestFinish := int64(0)
	for _, v := range infos {
		terminal := dockTerminal(v.Status)
		if v.CreatedMillis > 0 && (!terminal || !r.seen[v.ID]) && (start == 0 || v.CreatedMillis < start) {
			start = v.CreatedMillis
		}
		if terminal {
			seen[v.ID] = true
			if !r.seen[v.ID] {
				newTerminal = true
				terminalUnclean = terminalUnclean || v.Status != fsbrowser.FileOperationStatusCompleted || v.IssueRevision > 0
				if v.FinishedMillis > latestFinish {
					latestFinish = v.FinishedMillis
				}
			}
		}
		if v.IssueRevision > v.Acknowledged {
			if v.Status == fsbrowser.FileOperationStatusFailed {
				counts["failed"]++
			} else {
				counts["warnings"]++
			}
		}
		if terminal {
			continue
		}
		live++
		switch v.Status {
		case fsbrowser.FileOperationStatusWaitingConflict:
			counts["waiting"]++
			waiting[v.ID] = true
			if !r.waiting[v.ID] {
				m.Attention = true
			}
			decision = true
		case fsbrowser.FileOperationStatusPlanning, fsbrowser.FileOperationStatusPreparing:
			counts["preparing"]++
			advancing++
			busy = true
		case fsbrowser.FileOperationStatusRunning:
			counts["running"]++
			advancing++
		case fsbrowser.FileOperationStatusPaused:
			counts["paused"]++
			paused++
		case fsbrowser.FileOperationStatusCanceling:
			counts["canceling"]++
			canceling++
		case fsbrowser.FileOperationStatusQueued:
			counts["queued"]++
		}
		measurable := v.Started && v.Phase == fsbrowser.FileOperationPhaseTransferring && v.Bytes > 0 && v.Kind != fsbrowser.FileOperationDelete
		if v.Status == fsbrowser.FileOperationStatusRunning && !measurable {
			busy = true
		}
		if measurable && (v.Status == fsbrowser.FileOperationStatusRunning || v.Status == fsbrowser.FileOperationStatusPaused || v.Status == fsbrowser.FileOperationStatusCanceling) {
			total += float64(v.Bytes)
			completed += math.Max(0, math.Min(float64(v.CompletedBytes), float64(v.Bytes)))
		}
	}
	r.seen, r.waiting = seen, waiting
	if !r.active && (live > 0 || newTerminal) {
		r.started = start
		r.unclean = false
	}
	r.unclean = r.unclean || terminalUnclean
	if live > 0 {
		r.successUntil = time.Time{}
	} else if r.active || newTerminal {
		if !r.unclean && r.started > 0 && latestFinish-r.started >= 1000 {
			r.successUntil = time.UnixMilli(latestFinish).Add(3 * time.Second)
		}
	}
	r.active = live > 0
	m.Neutral = advancing == 0 && (paused > 0 || canceling > 0)
	if busy {
		m.Bar = "busy"
	} else if total > 0 {
		m.Bar = "progress"
		m.Fraction = math.Min(.99, completed/total)
	}
	switch {
	case decision:
		m.Marker = "decision"
	case counts["failed"] > 0:
		m.Marker = "failure"
	case counts["warnings"] > 0:
		m.Marker = "warning"
	case advancing == 0 && canceling > 0:
		m.Marker = "stop"
	case advancing == 0 && paused > 0:
		m.Marker = "pause"
	case live > 1:
		m.Marker = "count"
		m.Badge = fmt.Sprint(live)
		if live > 9 {
			m.Badge = "9+"
		}
	case live == 0 && now.Before(r.successUntil):
		m.Marker = "success"
	}
	parts := []string{}
	for _, label := range []string{"running", "paused", "queued", "preparing", "waiting", "canceling", "failed", "warnings"} {
		if counts[label] > 0 {
			word := label
			if label == "warnings" && counts[label] == 1 {
				word = "warning"
			}
			parts = append(parts, fmt.Sprintf("%d %s", counts[label], word))
		}
	}
	m.Summary = strings.Join(parts, " · ")
	if m.Summary == "" {
		m.Summary = "No active operations"
	}
	if m.Bar == "progress" {
		m.Detail = fmt.Sprintf("Active transfers · %d%%", int(m.Fraction*100))
	}
	if m.Bar == "busy" {
		m.Detail = "Working · preparing or finishing"
	}
	if m.Neutral {
		m.Detail = "Progress retained · no transfers advancing"
	}
	return m
}
