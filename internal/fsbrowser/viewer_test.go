package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenViewerCreatesUTF8SessionAndReadsRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\nbeta\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)

	if opened.Error != "" {
		t.Fatalf("expected no error, got %q", opened.Error)
	}
	if opened.SessionID == "" {
		t.Fatal("expected viewer session")
	}
	if opened.Mode != ViewerModeUTF8 {
		t.Fatalf("expected utf8 mode, got %q", opened.Mode)
	}
	if opened.TotalBytes != 11 {
		t.Fatalf("expected 11 bytes, got %d", opened.TotalBytes)
	}

	view := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeUTF8)
	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) < 2 || view.Rows[0].Text != "alpha" || view.Rows[1].Text != "beta" {
		t.Fatalf("unexpected utf8 rows: %#v", view.Rows)
	}

	browser.CloseViewer(opened.SessionID)
	closed := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeUTF8)
	if closed.ErrorCode != "session" {
		t.Fatalf("expected session error after close, got %#v", closed)
	}
}

func TestOpenViewerEmptyFileDefaultsToHex(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "empty.txt")
	mustWriteFile(t, path, nil)

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)

	if opened.Error != "" {
		t.Fatalf("expected no error, got %q", opened.Error)
	}
	if opened.Mode != ViewerModeHex {
		t.Fatalf("expected hex mode for empty file, got %q", opened.Mode)
	}

	view := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeHex)
	if view.Error != "" || view.BytesRead != 0 || len(view.Rows) != 0 {
		t.Fatalf("unexpected empty range: %#v", view)
	}
}

func TestViewerSessionPinsOpenedFileAcrossPathReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not permit replacing an open file")
	}
	root := t.TempDir()
	path := filepath.Join(root, "note.txt")
	replacement := filepath.Join(root, "replacement.txt")
	mustWriteFile(t, path, []byte("original contents\n"))
	mustWriteFile(t, replacement, []byte("replacement contents\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	original := browser.OpenViewer(path)
	if original.Error != "" {
		t.Fatalf("open original viewer: %#v", original)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}

	oldRange := browser.ReadViewerTextWindow(original.SessionID, 0, 0, 10, ViewerDefaultRange)
	if oldRange.Error != "" || len(oldRange.Rows) == 0 || oldRange.Rows[0].Text != "original contents" {
		t.Fatalf("original viewer switched objects: %#v", oldRange)
	}
	newViewer := browser.OpenViewer(path)
	if newViewer.Error != "" {
		t.Fatalf("open replacement viewer: %#v", newViewer)
	}
	newRange := browser.ReadViewerTextWindow(newViewer.SessionID, 0, 0, 10, ViewerDefaultRange)
	if newRange.Error != "" || len(newRange.Rows) == 0 || newRange.Rows[0].Text != "replacement contents" {
		t.Fatalf("replacement viewer did not use new object: %#v", newRange)
	}
}

func TestViewerSessionRejectsSourceSizeChangesAndLatchesError(t *testing.T) {
	tests := []struct {
		name     string
		original string
		changed  string
	}{
		{name: "truncate", original: "original contents\n", changed: "short\n"},
		{name: "grow", original: "short\n", changed: "substantially longer contents\n"},
		{name: "empty grows", original: "", changed: "now populated\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "note.txt")
			mustWriteFile(t, path, []byte(tc.original))
			browser := NewBrowser(fakeVolumeProvider{})
			defer browser.Close()
			opened := browser.OpenViewer(path)
			if opened.Error != "" {
				t.Fatalf("open viewer: %#v", opened)
			}
			session, ok := browser.viewerSession(opened.SessionID)
			if !ok {
				t.Fatal("viewer session is missing")
			}
			mustWriteFile(t, path, []byte(tc.changed))

			changed := browser.ReadViewerRange(opened.SessionID, 0, ViewerDefaultRange, opened.Mode)
			if changed.ErrorCode != "source_changed" || !strings.Contains(changed.Error, "refresh") || changed.BytesRead != 0 || len(changed.Rows) != 0 {
				t.Fatalf("expected frozen source error, got %#v", changed)
			}

			mustWriteFile(t, path, []byte(tc.original))
			if err := os.Chtimes(path, session.SourceInfo.ModTime(), session.SourceInfo.ModTime()); err != nil {
				t.Fatal(err)
			}
			latched := browser.ReadViewerRange(opened.SessionID, 0, ViewerDefaultRange, opened.Mode)
			if latched.ErrorCode != "source_changed" || latched.Error != changed.Error {
				t.Fatalf("expected source change to remain latched, got %#v", latched)
			}
		})
	}
}

func TestViewerSessionDetectsSameSizeModification(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	mustWriteFile(t, path, []byte("first\n"))
	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	opened := browser.OpenViewer(path)
	if opened.Error != "" {
		t.Fatalf("open viewer: %#v", opened)
	}
	session, _ := browser.viewerSession(opened.SessionID)
	mustWriteFile(t, path, []byte("other\n"))
	changedTime := session.SourceInfo.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(path, changedTime, changedTime); err != nil {
		t.Fatal(err)
	}

	view := browser.ReadViewerRange(opened.SessionID, 0, ViewerDefaultRange, opened.Mode)
	if view.ErrorCode != "source_changed" {
		t.Fatalf("expected same-size modification error, got %#v", view)
	}
}

func TestCloseViewerClosesPinnedSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	mustWriteFile(t, path, []byte("contents\n"))
	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	session, ok := browser.viewerSession(opened.SessionID)
	if !ok || session.Source == nil {
		t.Fatalf("expected pinned viewer source, got %#v", session)
	}

	if err := browser.CloseViewer(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Source.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("expected viewer source to be closed, got %v", err)
	}
}

func TestOpenViewerRejectsDirectories(t *testing.T) {
	root := t.TempDir()

	opened := NewBrowser(fakeVolumeProvider{}).OpenViewer(root)

	if opened.Error == "" {
		t.Fatal("expected directory error")
	}
	if opened.ErrorCode != "directory" {
		t.Fatalf("expected directory error code, got %q", opened.ErrorCode)
	}
	if opened.SessionID != "" {
		t.Fatalf("expected no session for directory, got %q", opened.SessionID)
	}
}

func TestOpenViewerRejectsNonRegularFiles(t *testing.T) {
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Skipf("dev null unavailable: %v", err)
	}

	opened := NewBrowser(fakeVolumeProvider{}).OpenViewer(os.DevNull)

	if opened.Error == "" {
		t.Fatal("expected non-regular file error")
	}
	if opened.ErrorCode != "non_regular" {
		t.Fatalf("expected non_regular error code, got %q", opened.ErrorCode)
	}
}

func TestOpenViewerFollowsSymlinkToRegularFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.txt")
	link := filepath.Join(root, "link.txt")
	mustWriteFile(t, target, []byte("linked"))
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(link)
	view := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeUTF8)

	if opened.Error != "" || view.Error != "" {
		t.Fatalf("expected symlink to read, opened=%#v view=%#v", opened, view)
	}
	if len(view.Rows) != 1 || view.Rows[0].Text != "linked" {
		t.Fatalf("expected symlink content, got %#v", view.Rows)
	}
}

func TestOpenViewerReportsBrokenSymlink(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "broken-link.txt")
	if err := os.Symlink("missing.txt", link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	opened := NewBrowser(fakeVolumeProvider{}).OpenViewer(link)

	if opened.Error == "" {
		t.Fatal("expected broken symlink error")
	}
	if opened.ErrorCode != "broken_symlink" {
		t.Fatalf("expected broken_symlink error code, got %q", opened.ErrorCode)
	}
	if opened.SessionID != "" || opened.TotalBytes != 0 {
		t.Fatalf("expected no broken symlink session, got %#v", opened)
	}
}

func TestOpenViewerSandboxRejectsOutsideRootAndSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	browser := newSandboxBrowser(t, root)

	outsideOpened := browser.OpenViewer(outsideFile)
	if outsideOpened.Error == "" || outsideOpened.SessionID != "" {
		t.Fatalf("expected outside viewer rejection with no session, got %#v", outsideOpened)
	}

	linkOpened := browser.OpenViewer(link)
	if linkOpened.Error == "" || linkOpened.SessionID != "" {
		t.Fatalf("expected symlink escape viewer rejection with no session, got %#v", linkOpened)
	}
}

func TestReadFileChunkSandboxRejectsOutsideRootAndSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	browser := newSandboxBrowser(t, root)

	outsideChunk := browser.ReadFileChunk(outsideFile, 0, 64)
	if outsideChunk.Error == "" {
		t.Fatalf("expected outside chunk rejection, got %#v", outsideChunk)
	}

	linkChunk := browser.ReadFileChunk(link, 0, 64)
	if linkChunk.Error == "" {
		t.Fatalf("expected symlink escape chunk rejection, got %#v", linkChunk)
	}
}

func TestReadViewerRangeRendersHexRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "binary.bin")
	mustWriteFile(t, path, []byte{0x00, 0x01, 0xB3, 0xC4, 0xDB, 0xFF, 0x0A})

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeHex)

	if opened.Mode != ViewerModeHex {
		t.Fatalf("expected binary sample to choose hex, got %q", opened.Mode)
	}
	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) != 1 {
		t.Fatalf("expected one hex row, got %#v", view.Rows)
	}
	if !strings.Contains(view.Rows[0].Hex, "00 01 b3 c4 db ff 0a") {
		t.Fatalf("unexpected hex bytes %q", view.Rows[0].Hex)
	}
	if view.Rows[0].Preview != "......." {
		t.Fatalf("unexpected preview %q", view.Rows[0].Preview)
	}
}

func TestReadViewerRangeAlignsHexOffsetAndHandlesEOF(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bytes.bin")
	mustWriteFile(t, path, []byte(strings.Repeat("x", 40)))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, 18, 16, ViewerModeHex)

	if view.Offset != 16 || len(view.Rows) != 1 || view.Rows[0].Offset != 16 {
		t.Fatalf("expected aligned middle hex row, got %#v", view)
	}

	beyond := browser.ReadViewerRange(opened.SessionID, 99, 16, ViewerModeHex)
	if beyond.BytesRead != 0 || len(beyond.Rows) != 0 || beyond.Offset != 40 {
		t.Fatalf("unexpected beyond-EOF range: %#v", beyond)
	}
}

func TestReadViewerHexWindowUsesExactRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bytes.bin")
	mustWriteFile(t, path, []byte(strings.Repeat("x", 80)))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerHexWindow(opened.SessionID, 2, 2)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.Offset != 32 || view.FirstRow != 2 || view.TotalRows != 5 {
		t.Fatalf("unexpected exact hex window metadata: %#v", view)
	}
	if len(view.Rows) != 2 || view.Rows[0].Offset != 32 || view.Rows[1].Offset != 48 {
		t.Fatalf("unexpected exact hex rows: %#v", view.Rows)
	}
}

func TestReadViewerHexWindowClampsEOFAndNegativeRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bytes.bin")
	mustWriteFile(t, path, []byte(strings.Repeat("x", 40)))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	negative := browser.ReadViewerHexWindow(opened.SessionID, -10, 1)
	beyond := browser.ReadViewerHexWindow(opened.SessionID, 99, 1)

	if negative.FirstRow != 0 || len(negative.Rows) != 1 || negative.Rows[0].Offset != 0 {
		t.Fatalf("expected negative row to clamp to start, got %#v", negative)
	}
	if beyond.FirstRow != beyond.TotalRows || beyond.Offset != 40 || len(beyond.Rows) != 0 {
		t.Fatalf("expected beyond EOF empty window, got %#v", beyond)
	}
}

func TestReadViewerRangeClampsOversizedLength(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "large.txt")
	mustWriteFile(t, path, []byte(strings.Repeat("b", ViewerMaxRange+100)))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, 0, ViewerMaxRange*4, ViewerModeUTF8)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.BytesRead > ViewerMaxRange+4 {
		t.Fatalf("expected clamped read length, got %d", view.BytesRead)
	}
}

func TestReadViewerTextWindowReturnsRowsAroundAnchor(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\nfourth\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, int64(len("first\nsecond\n")), 1, 2, 128)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) != 3 || view.Rows[0].Text != "second" || view.Rows[1].Text != "third" || view.Rows[2].Text != "fourth" {
		t.Fatalf("unexpected anchored text rows: %#v", view.Rows)
	}
}

func TestReadViewerTextWindowKeepsAnchorWithOversizedBeforeRowsAtFirstRow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, viewerMaxRows, 1, 128)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.RowCount != len(view.Rows) || len(view.Rows) == 0 {
		t.Fatalf("expected returned rows, got %#v", view)
	}
	if view.Rows[0].Offset != 0 || view.Rows[0].Text != "first" {
		t.Fatalf("expected first anchor row, got %#v", view.Rows)
	}
}

func TestReadViewerTextWindowKeepsAnchorWithOversizedBeforeRowsAtLaterRow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\n"))
	anchorOffset := int64(len("first\nsecond\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, anchorOffset, viewerMaxRows, 1, 128)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) != 3 {
		t.Fatalf("expected rows through anchor, got %#v", view.Rows)
	}
	anchor := view.Rows[len(view.Rows)-1]
	if anchor.Offset != anchorOffset || anchor.Text != "third" {
		t.Fatalf("expected third anchor row, got %#v", view.Rows)
	}
}

func TestReadViewerTextWindowKeepsAnchorWithNonPositiveAfterRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\n"))
	anchorOffset := int64(len("first\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, anchorOffset, 0, 0, 128)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.RowCount != 1 || len(view.Rows) != 1 {
		t.Fatalf("expected one anchor row, got %#v", view)
	}
	if view.Rows[0].Offset != anchorOffset || view.Rows[0].Text != "second" {
		t.Fatalf("expected second anchor row, got %#v", view.Rows)
	}
}

func TestReadViewerTextWindowHandlesFirstAndLastRowAnchors(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)

	first := browser.ReadViewerTextWindow(opened.SessionID, 0, 3, 2, 128)
	if first.Error != "" {
		t.Fatalf("expected no first-row range error, got %q", first.Error)
	}
	if len(first.Rows) < 1 || first.Rows[0].Offset != 0 || first.Rows[0].Text != "first" {
		t.Fatalf("expected first anchor row, got %#v", first.Rows)
	}

	lastOffset := int64(len("first\nsecond\n"))
	last := browser.ReadViewerTextWindow(opened.SessionID, opened.TotalBytes+100, 0, 4, 128)
	if last.Error != "" {
		t.Fatalf("expected no last-row range error, got %q", last.Error)
	}
	if last.RowCount != 1 || len(last.Rows) != 1 {
		t.Fatalf("expected one EOF-clamped anchor row, got %#v", last)
	}
	if last.Rows[0].Offset != lastOffset || last.Rows[0].Text != "third" {
		t.Fatalf("expected last anchor row, got %#v", last.Rows)
	}
}

func TestReadViewerTextWindowHandlesOneRenderedRow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "single.txt")
	mustWriteFile(t, path, []byte("single row"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, viewerMaxRows, 0, 128)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.RowCount != 1 || len(view.Rows) != 1 {
		t.Fatalf("expected one row, got %#v", view)
	}
	if view.Rows[0].Offset != 0 || view.Rows[0].Text != "single row" {
		t.Fatalf("unexpected single row: %#v", view.Rows[0])
	}
}

func TestReadViewerTextWindowEmptyFileReturnsNoRows(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "empty.txt")
	mustWriteFile(t, path, nil)

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, viewerMaxRows, 0, 0)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.Offset != 0 || view.TotalBytes != 0 || len(view.Rows) != 0 {
		t.Fatalf("unexpected empty text window: %#v", view)
	}
}

func TestReadViewerTextWindowUsesDefaultRangeForNonPositiveMaxBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 2, 0)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) != 2 || view.Rows[0].Text != "first" || view.Rows[1].Text != "second" {
		t.Fatalf("expected default range to read text rows, got %#v", view.Rows)
	}
}

func TestReadViewerTextWindowKeepsAnchorWithTinyPositiveMaxBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\n"))
	anchorOffset := int64(len("first\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, anchorOffset, viewerMaxRows, 0, 1)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.RowCount != 1 || len(view.Rows) != 1 {
		t.Fatalf("expected one anchor row, got %#v", view)
	}
	if view.Rows[0].Offset != anchorOffset || view.Rows[0].Text == "" || !strings.HasPrefix("second", view.Rows[0].Text) {
		t.Fatalf("expected partial second anchor row, got %#v", view.Rows)
	}
}

func TestReadViewerTextWindowSplitsLongLines(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "long.txt")
	mustWriteFile(t, path, []byte(strings.Repeat("a", viewerMaxTextRowBytes+20)))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 4, ViewerDefaultRange)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) < 2 || !view.Rows[0].Truncated || view.Rows[1].Offset != int64(viewerMaxTextRowBytes) {
		t.Fatalf("expected long line segments, got %#v", view.Rows)
	}
}

func TestReadViewerRangeCompletesUTF8RuneAcrossBoundary(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "utf8.txt")
	mustWriteFile(t, path, []byte("ab€cd"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, 0, 3, ViewerModeUTF8)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if len(view.Rows) != 1 || !strings.Contains(view.Rows[0].Text, "€") {
		t.Fatalf("expected completed utf8 rune, got %#v", view.Rows)
	}
	if view.Replacements != 0 {
		t.Fatalf("expected no replacement chars, got %d", view.Replacements)
	}
}

func TestReadViewerRangeKeepsLineWhenOffsetIsLineBoundary(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lines.txt")
	mustWriteFile(t, path, []byte("first\nsecond\nthird\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, int64(len("first\n")), 64, ViewerModeUTF8)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.Offset != int64(len("first\n")) {
		t.Fatalf("expected range to start at second line boundary, got %d", view.Offset)
	}
	if len(view.Rows) < 1 || view.Rows[0].Text != "second" {
		t.Fatalf("expected second line to remain visible, got %#v", view.Rows)
	}
}

func TestReadViewerRangeCanManuallyDecodeInvalidUTF8WithReplacement(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "invalid.txt")
	mustWriteFile(t, path, []byte{'a', 0xff, 'b'})

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, 0, 64, ViewerModeUTF8)

	if opened.Mode != ViewerModeHex {
		t.Fatalf("expected invalid utf8 sample to choose hex, got %q", opened.Mode)
	}
	if len(view.Rows) != 1 || view.Rows[0].Text != "a�b" {
		t.Fatalf("expected replacement text row, got %#v", view.Rows)
	}
	if view.Replacements != 1 {
		t.Fatalf("expected one replacement, got %d", view.Replacements)
	}
}

func TestReadViewerRangeNegativeOffsetUsesStart(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha"))

	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	view := browser.ReadViewerRange(opened.SessionID, -10, 2, ViewerModeUTF8)

	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if view.Offset != 0 || len(view.Rows) != 1 || !strings.HasPrefix(view.Rows[0].Text, "al") {
		t.Fatalf("expected start range, got %#v", view)
	}
}

func TestOpenViewerReportsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.txt")

	opened := NewBrowser(fakeVolumeProvider{}).OpenViewer(path)

	if opened.Error == "" {
		t.Fatal("expected missing file error")
	}
}

func TestOpenViewerToolCreatesUTF8SessionFromOutput(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(_ context.Context, tool string, path string) ([]byte, bool, error) {
		if tool != "mediainfo" {
			t.Fatalf("unexpected tool %q", tool)
		}
		if filepath.Base(path) != "alpha.txt" {
			t.Fatalf("unexpected path %q", path)
		}
		return []byte("General\nComplete name : alpha.txt\n"), false, nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error != "" {
		t.Fatalf("expected no error, got %q", opened.Error)
	}
	if opened.Mode != ViewerModeUTF8 {
		t.Fatalf("expected utf8 mode, got %q", opened.Mode)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 20, ViewerDefaultRange)
	if view.Error != "" {
		t.Fatalf("expected no range error, got %q", view.Error)
	}
	if got := renderRowsAsText(view.Rows); !strings.Contains(got, "Complete name : alpha.txt") {
		t.Fatalf("expected tool output in rows, got %q", got)
	}
}

func TestOpenViewerToolWritesFailureAsReadableText(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return []byte("stderr details"), false, exec.ErrNotFound
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "exiftool")

	if opened.Error != "" {
		t.Fatalf("expected command error to be displayed as output, got %q", opened.Error)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 20, ViewerDefaultRange)
	got := renderRowsAsText(view.Rows)
	if !strings.Contains(got, "exiftool failed: command not found") || !strings.Contains(got, "stderr details") {
		t.Fatalf("expected readable command failure, got %q", got)
	}
}

func TestOpenViewerToolRejectsInvalidPathAndTool(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})

	invalidPath := browser.OpenViewerTool(string([]byte{0}), "mediainfo")
	if invalidPath.Error == "" {
		t.Fatal("expected invalid path error")
	}

	invalidTool := browser.OpenViewerTool(filepath.Join(t.TempDir(), "alpha.txt"), "file")
	if invalidTool.Error == "" {
		t.Fatal("expected invalid tool error")
	}
}

func TestOpenViewerToolSandboxRunsRunnerAgainstPolicyCopiedTempInput(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	var runnerPath string
	browser.viewerToolRunner = func(_ context.Context, tool string, path string) ([]byte, bool, error) {
		runnerPath = path
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, false, err
		}
		return []byte("tool saw " + string(data)), false, nil
	}

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error != "" {
		t.Fatalf("expected sandbox tool viewer to open, got %#v", opened)
	}
	if runnerPath == "" || runnerPath == path {
		t.Fatalf("expected runner to receive temp input path, got %q", runnerPath)
	}
	if _, err := os.Stat(runnerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp tool input cleanup, got %v", err)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 20, ViewerDefaultRange)
	if got := renderRowsAsText(view.Rows); !strings.Contains(got, "tool saw alpha") {
		t.Fatalf("expected copied input output, got %q", got)
	}
}

func TestOpenViewerToolSandboxCopiesBoundedPrefixAndReportsNotice(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "oversized.bin")
	mustWriteSparseToolInput(t, path)
	browser := newSandboxBrowser(t, root)
	var runnerPath string
	browser.viewerToolRunner = func(_ context.Context, tool string, path string) ([]byte, bool, error) {
		runnerPath = path
		if tool != "mediainfo" {
			t.Fatalf("unexpected tool %q", tool)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, false, err
		}
		if info.Size() != ViewerToolInputMax {
			t.Fatalf("expected bounded temp input size %d, got %d", ViewerToolInputMax, info.Size())
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, false, err
		}
		defer file.Close()
		first := make([]byte, 5)
		if _, err := file.ReadAt(first, 0); err != nil {
			return nil, false, err
		}
		last := make([]byte, 1)
		if _, err := file.ReadAt(last, ViewerToolInputMax-1); err != nil {
			return nil, false, err
		}
		if string(first) != "start" || string(last) != "Z" {
			t.Fatalf("unexpected copied prefix markers first=%q last=%q", first, last)
		}
		return []byte("tool complete\n"), false, nil
	}

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error != "" {
		t.Fatalf("expected sandbox tool viewer to open, got %#v", opened)
	}
	if runnerPath == "" || runnerPath == path {
		t.Fatalf("expected runner to receive temp input path, got %q", runnerPath)
	}
	if filepath.Dir(runnerPath) != browser.toolTempRoot {
		t.Fatalf("expected input under tool temp root, got input=%q root=%q", runnerPath, browser.toolTempRoot)
	}
	if filepath.Ext(runnerPath) != ".bin" {
		t.Fatalf("expected temp input extension to be preserved, got %q", runnerPath)
	}
	if _, err := os.Stat(runnerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp tool input cleanup, got %v", err)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 20, ViewerDefaultRange)
	got := renderRowsAsText(view.Rows)
	if !strings.Contains(got, toolInputLimitNotice(ViewerToolInputMax+8)) || !strings.Contains(got, "tool complete") {
		t.Fatalf("expected limit notice and tool output, got %q", got)
	}
}

func TestOpenViewerToolNormalModePassesOriginalPathWithoutLimitNotice(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	root := t.TempDir()
	path := filepath.Join(root, "oversized.bin")
	mustWriteSparseToolInput(t, path)
	var runnerPath string
	browser.viewerToolRunner = func(_ context.Context, _ string, path string) ([]byte, bool, error) {
		runnerPath = path
		return []byte("normal mode\n"), false, nil
	}

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error != "" {
		t.Fatalf("expected normal tool viewer to open, got %#v", opened)
	}
	if runnerPath != path {
		t.Fatalf("expected original path in normal mode, got %q", runnerPath)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 20, ViewerDefaultRange)
	got := renderRowsAsText(view.Rows)
	if strings.Contains(got, "metadata tool input limited") {
		t.Fatalf("did not expect limit notice in normal mode, got %q", got)
	}
}

func TestDefaultViewerToolRunnerUsesFallbackDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a POSIX shell script executable")
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	toolDir := filepath.Join(root, "tools")
	if err := os.Mkdir(toolDir, 0o755); err != nil {
		t.Fatalf("create tool dir: %v", err)
	}
	toolPath := filepath.Join(toolDir, "mediainfo")
	mustWriteFile(t, toolPath, []byte("#!/bin/sh\nprintf 'fallback tool saw %s\\n' \"$1\"\n"))
	if err := os.Chmod(toolPath, 0o755); err != nil {
		t.Fatalf("chmod fallback tool: %v", err)
	}

	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{toolDir}
	t.Cleanup(func() {
		viewerToolFallbackDirs = originalFallbackDirs
	})
	t.Setenv("PATH", "")

	output, truncated, err := defaultViewerToolRunner(context.Background(), "mediainfo", path)

	if err != nil {
		t.Fatalf("expected fallback tool to run, got %v", err)
	}
	if truncated {
		t.Fatal("did not expect fallback tool output to be truncated")
	}
	if got := string(output); !strings.Contains(got, "fallback tool saw "+path) {
		t.Fatalf("expected fallback tool output, got %q", got)
	}
}

func TestDefaultViewerToolRunnerReportsMissingFallbackTool(t *testing.T) {
	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{t.TempDir()}
	t.Cleanup(func() {
		viewerToolFallbackDirs = originalFallbackDirs
	})
	t.Setenv("PATH", "")

	output, truncated, err := defaultViewerToolRunner(context.Background(), "mediainfo", filepath.Join(t.TempDir(), "alpha.txt"))

	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("expected command not found, got %v", err)
	}
	if truncated {
		t.Fatal("missing tool output should not be truncated")
	}
	if len(output) != 0 {
		t.Fatalf("expected no output for missing tool, got %q", output)
	}
}

func TestOpenViewerToolConcurrentSandboxCallsShareToolTempRoot(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	second := filepath.Join(root, "second.txt")
	mustWriteFile(t, first, []byte("first\n"))
	mustWriteFile(t, second, []byte("second\n"))
	browser := newSandboxBrowser(t, root)
	var mutex sync.Mutex
	var runnerPaths []string
	entered := make(chan struct{})
	release := make(chan struct{})
	var signalEntered sync.Once
	browser.viewerToolRunner = func(_ context.Context, _ string, path string) ([]byte, bool, error) {
		mutex.Lock()
		runnerPaths = append(runnerPaths, path)
		if len(runnerPaths) == 2 {
			signalEntered.Do(func() {
				close(entered)
			})
		}
		mutex.Unlock()
		<-release
		return []byte("metadata\n"), false, nil
	}

	firstC := make(chan ViewerOpenResult, 1)
	secondC := make(chan ViewerOpenResult, 1)
	go func() {
		firstC <- browser.OpenViewerTool(first, "mediainfo")
	}()
	go func() {
		secondC <- browser.OpenViewerTool(second, "exiftool")
	}()
	waitForClosedChannel(t, entered, "concurrent viewer tool runners")
	tempRoot := browser.toolTempRoot
	if tempRoot == "" {
		t.Fatal("expected shared tool temp root")
	}
	mutex.Lock()
	paths := append([]string(nil), runnerPaths...)
	mutex.Unlock()
	if len(paths) != 2 {
		t.Fatalf("expected two runner paths, got %#v", paths)
	}
	for _, path := range paths {
		if filepath.Dir(path) != tempRoot {
			t.Fatalf("expected runner path under shared root %q, got %q", tempRoot, path)
		}
	}
	close(release)

	firstOpened := <-firstC
	secondOpened := <-secondC
	if firstOpened.Error != "" || secondOpened.Error != "" {
		t.Fatalf("expected both tools to open, got first=%#v second=%#v", firstOpened, secondOpened)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected temp input cleanup for %q, got %v", path, err)
		}
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected shared tool temp root removal, got %v", err)
	}
}

func TestOpenViewerToolSandboxRejectsOutsideRootAndSymlinkEscapeBeforeRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	browser := newSandboxBrowser(t, root)
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		t.Fatal("viewer tool runner should not be called for sandbox rejections")
		return nil, false, nil
	}

	outsideOpened := browser.OpenViewerTool(outsideFile, "mediainfo")
	if outsideOpened.Error == "" || outsideOpened.SessionID != "" {
		t.Fatalf("expected outside tool rejection with no session, got %#v", outsideOpened)
	}

	linkOpened := browser.OpenViewerTool(link, "mediainfo")
	if linkOpened.Error == "" || linkOpened.SessionID != "" {
		t.Fatalf("expected symlink escape tool rejection with no session, got %#v", linkOpened)
	}
}

func TestOpenViewerToolAfterBrowserCloseRejectsWithoutRunner(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		t.Fatal("viewer tool runner should not be called after close")
		return nil, false, nil
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error == "" || !strings.Contains(opened.Error, "metadata tools are closing") {
		t.Fatalf("expected closed metadata error, got %#v", opened)
	}
	if browser.toolTempRoot != "" {
		t.Fatalf("expected no tool temp root after closed rejection, got %q", browser.toolTempRoot)
	}
}

func TestBrowserCloseCancelsBlockedViewerToolRunnerAndRemovesToolTempRoot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	entered := make(chan struct{})
	release := make(chan struct{})
	var signalEntered sync.Once
	browser.viewerToolRunner = func(ctx context.Context, _ string, _ string) ([]byte, bool, error) {
		signalEntered.Do(func() {
			close(entered)
		})
		<-ctx.Done()
		<-release
		return nil, false, ctx.Err()
	}
	resultC := make(chan ViewerOpenResult, 1)
	go func() {
		resultC <- browser.OpenViewerTool(path, "mediainfo")
	}()
	waitForClosedChannel(t, entered, "viewer tool runner")
	tempRoot := browser.toolTempRoot
	if tempRoot == "" {
		t.Fatal("expected tool temp root before close")
	}

	closeDone := closeBrowserAsync(browser)
	assertCloseStillWaiting(t, closeDone, "blocked viewer tool runner")
	close(release)
	waitForBrowserClose(t, closeDone)

	result := <-resultC
	if result.Error == "" || !strings.Contains(result.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled tool result, got %#v", result)
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tool temp root removal, got %v", err)
	}
}

func TestBrowserCloseCancelsBlockedToolInputCopyAndSkipsRunner(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	entered := make(chan struct{})
	var signalEntered sync.Once
	browser.toolInputCopyBeforeChunk = func(ctx context.Context) error {
		signalEntered.Do(func() {
			close(entered)
		})
		<-ctx.Done()
		return ctx.Err()
	}
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		t.Fatal("viewer tool runner should not be called after canceled input copy")
		return nil, false, nil
	}
	resultC := make(chan ViewerOpenResult, 1)
	go func() {
		resultC <- browser.OpenViewerTool(path, "mediainfo")
	}()
	waitForClosedChannel(t, entered, "tool input copy")
	tempRoot := browser.toolTempRoot
	if tempRoot == "" {
		t.Fatal("expected tool temp root before close")
	}

	closeDone := closeBrowserAsync(browser)
	waitForBrowserClose(t, closeDone)

	result := <-resultC
	if result.Error == "" || !strings.Contains(result.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled copy result, got %#v", result)
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tool temp root removal, got %v", err)
	}
}

func TestOpenViewerToolRemovesTempFileOnClose(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return []byte("metadata\n"), false, nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "mediainfo")
	session, ok := browser.viewerSession(opened.SessionID)
	if !ok {
		t.Fatal("expected viewer session")
	}
	if session.CleanupPath == "" {
		t.Fatal("expected cleanup path")
	}
	if _, err := os.Stat(session.CleanupPath); err != nil {
		t.Fatalf("expected temp output file to exist, got %v", err)
	}

	browser.CloseViewer(opened.SessionID)

	if _, err := os.Stat(session.CleanupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp output file removal, got %v", err)
	}
}

func TestOpenViewerToolCreatesOutputUnderToolTempRoot(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return []byte("metadata\n"), false, nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "mediainfo")
	if opened.Error != "" {
		t.Fatalf("expected tool viewer to open, got %#v", opened)
	}
	session, ok := browser.viewerSession(opened.SessionID)
	if !ok {
		t.Fatal("expected viewer session")
	}
	if browser.toolTempRoot == "" {
		t.Fatal("expected tool temp root")
	}
	if filepath.Dir(session.CleanupPath) != browser.toolTempRoot {
		t.Fatalf("expected output temp under tool temp root, got output=%q root=%q", session.CleanupPath, browser.toolTempRoot)
	}
	if _, err := os.Stat(session.CleanupPath); err != nil {
		t.Fatalf("expected temp output file to exist, got %v", err)
	}
}

func TestOpenViewerToolCapsOutputAndReportsTruncation(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return bytes.Repeat([]byte("a"), ViewerToolOutputMax+1024), false, nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "mediainfo")

	if opened.Error != "" {
		t.Fatalf("expected no error, got %q", opened.Error)
	}
	if !opened.ToolOutputTruncated {
		t.Fatal("expected truncation flag")
	}
	if opened.TotalBytes <= int64(ViewerToolOutputMax) {
		t.Fatalf("expected capped output plus truncation footer, got %d bytes", opened.TotalBytes)
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, int64(ViewerToolOutputMax), 0, 20, ViewerDefaultRange)
	if got := renderRowsAsText(view.Rows); !strings.Contains(got, "[output truncated after 4194304 bytes]") {
		t.Fatalf("expected truncation footer, got %q", got)
	}
}

func TestOpenViewerToolCapsFailureOutputAndReportsTruncation(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return bytes.Repeat([]byte("b"), ViewerToolOutputMax+1024), false, errors.New("metadata failed")
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	opened := browser.OpenViewerTool(path, "exiftool")

	if opened.Error != "" {
		t.Fatalf("expected failure to be written into viewer output, got %q", opened.Error)
	}
	if !opened.ToolOutputTruncated {
		t.Fatal("expected truncation flag")
	}
	view := browser.ReadViewerTextWindow(opened.SessionID, int64(ViewerToolOutputMax), 0, 20, ViewerDefaultRange)
	got := renderRowsAsText(view.Rows)
	if !strings.Contains(got, "[output truncated after 4194304 bytes]") {
		t.Fatalf("expected truncation footer, got %q", got)
	}
}

func TestCappedWriterKeepsLimitAndReportsTruncation(t *testing.T) {
	writer := newCappedWriter(5)

	if n, err := writer.Write([]byte("abc")); err != nil || n != 3 {
		t.Fatalf("expected first write to succeed, got n=%d err=%v", n, err)
	}
	if n, err := writer.Write([]byte("defg")); err != nil || n != 4 {
		t.Fatalf("expected second write to consume input, got n=%d err=%v", n, err)
	}

	if got := string(writer.Bytes()); got != "abcde" {
		t.Fatalf("expected capped bytes, got %q", got)
	}
	if !writer.Truncated() {
		t.Fatal("expected truncation flag")
	}
}

func TestCappedWriterBoundsConcurrentWrites(t *testing.T) {
	writer := newCappedWriter(128)
	var wait sync.WaitGroup
	for index := 0; index < 8; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if n, err := writer.Write(bytes.Repeat([]byte("x"), 64)); err != nil || n != 64 {
				t.Errorf("expected full write consumption, got n=%d err=%v", n, err)
			}
		}()
	}
	wait.Wait()

	if got := len(writer.Bytes()); got != 128 {
		t.Fatalf("expected capped length 128, got %d", got)
	}
	if !writer.Truncated() {
		t.Fatal("expected truncation flag")
	}
}

func TestCloseAllViewersClosesSessionsAndRemovesTempFiles(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.viewerToolRunner = func(context.Context, string, string) ([]byte, bool, error) {
		return []byte("metadata\n"), false, nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	fileViewer := browser.OpenViewer(path)
	toolViewer := browser.OpenViewerTool(path, "mediainfo")
	session, ok := browser.viewerSession(toolViewer.SessionID)
	if !ok {
		t.Fatal("expected tool viewer session")
	}
	cleanupPath := session.CleanupPath

	browser.closeAllViewers(false)

	if _, ok := browser.viewerSession(fileViewer.SessionID); ok {
		t.Fatal("expected file viewer session to be closed")
	}
	if _, ok := browser.viewerSession(toolViewer.SessionID); ok {
		t.Fatal("expected tool viewer session to be closed")
	}
	if _, err := os.Stat(cleanupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp output file removal, got %v", err)
	}
}

func TestDescribeFileReturnsTrimmedDescription(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileDescriptionRunner = func(_ context.Context, path string) (string, error) {
		if filepath.Base(path) != "alpha.txt" {
			t.Fatalf("unexpected path %q", path)
		}
		return "ASCII text\n", nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	description := browser.DescribeFile(path)

	if description.Error != "" {
		t.Fatalf("expected no error, got %q", description.Error)
	}
	if description.Description != "ASCII text" {
		t.Fatalf("expected trimmed description, got %q", description.Description)
	}
}

func TestDescribeFileReportsRunnerFailure(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileDescriptionRunner = func(context.Context, string) (string, error) {
		return "", errors.New("file unavailable")
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	description := browser.DescribeFile(path)

	if description.Error != "file unavailable" {
		t.Fatalf("expected runner error, got %#v", description)
	}
}

func TestDescribeFileReportsTimeout(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileDescriptionRunner = func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	description := browser.DescribeFile(path)

	if !errors.Is(errors.New(description.Error), context.DeadlineExceeded) && !strings.Contains(description.Error, context.DeadlineExceeded.Error()) {
		t.Fatalf("expected timeout error, got %#v", description)
	}
}

func TestDescribeFileReportsInvalidPath(t *testing.T) {
	description := NewBrowser(fakeVolumeProvider{}).DescribeFile(string([]byte{0}))

	if description.Error == "" {
		t.Fatal("expected invalid path error")
	}
}

func TestDescribeFileSandboxRunsRunnerAgainstPolicyCopiedTempInput(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	var runnerPath string
	browser.fileDescriptionRunner = func(_ context.Context, path string) (string, error) {
		runnerPath = path
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return "copied " + string(data), nil
	}

	description := browser.DescribeFile(path)

	if description.Error != "" {
		t.Fatalf("expected sandbox description, got %#v", description)
	}
	if runnerPath == "" || runnerPath == path {
		t.Fatalf("expected runner to receive temp input path, got %q", runnerPath)
	}
	if _, err := os.Stat(runnerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp description input cleanup, got %v", err)
	}
	if description.Description != "copied alpha" {
		t.Fatalf("unexpected description %q", description.Description)
	}
}

func TestDescribeFileSandboxCopiesBoundedPrefixAndReportsNotice(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "oversized.bin")
	mustWriteSparseToolInput(t, path)
	browser := newSandboxBrowser(t, root)
	var runnerPath string
	browser.fileDescriptionRunner = func(_ context.Context, path string) (string, error) {
		runnerPath = path
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if info.Size() != ViewerToolInputMax {
			t.Fatalf("expected bounded temp input size %d, got %d", ViewerToolInputMax, info.Size())
		}
		return "data", nil
	}

	description := browser.DescribeFile(path)

	if description.Error != "" {
		t.Fatalf("expected sandbox description, got %#v", description)
	}
	if runnerPath == "" || runnerPath == path {
		t.Fatalf("expected runner to receive temp input path, got %q", runnerPath)
	}
	if filepath.Dir(runnerPath) != browser.toolTempRoot {
		t.Fatalf("expected input under tool temp root, got input=%q root=%q", runnerPath, browser.toolTempRoot)
	}
	if _, err := os.Stat(runnerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temp description input cleanup, got %v", err)
	}
	if !strings.Contains(description.Description, toolInputLimitNotice(ViewerToolInputMax+8)) || !strings.Contains(description.Description, "data") {
		t.Fatalf("expected limit notice and description, got %q", description.Description)
	}
}

func TestDescribeFileAfterBrowserCloseRejectsWithoutRunner(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	browser.fileDescriptionRunner = func(context.Context, string) (string, error) {
		t.Fatal("description runner should not be called after close")
		return "", nil
	}
	if err := browser.Close(); err != nil {
		t.Fatalf("close browser: %v", err)
	}

	description := browser.DescribeFile(path)

	if description.Error == "" || !strings.Contains(description.Error, "metadata tools are closing") {
		t.Fatalf("expected closed metadata error, got %#v", description)
	}
	if browser.toolTempRoot != "" {
		t.Fatalf("expected no tool temp root after closed rejection, got %q", browser.toolTempRoot)
	}
}

func TestBrowserCloseCancelsBlockedDescribeFileRunner(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))
	browser := newSandboxBrowser(t, root)
	entered := make(chan struct{})
	release := make(chan struct{})
	var signalEntered sync.Once
	browser.fileDescriptionRunner = func(ctx context.Context, _ string) (string, error) {
		signalEntered.Do(func() {
			close(entered)
		})
		<-ctx.Done()
		<-release
		return "", ctx.Err()
	}
	resultC := make(chan FileDescription, 1)
	go func() {
		resultC <- browser.DescribeFile(path)
	}()
	waitForClosedChannel(t, entered, "description runner")
	tempRoot := browser.toolTempRoot
	if tempRoot == "" {
		t.Fatal("expected tool temp root before close")
	}

	closeDone := closeBrowserAsync(browser)
	assertCloseStillWaiting(t, closeDone, "blocked description runner")
	close(release)
	waitForBrowserClose(t, closeDone)

	description := <-resultC
	if description.Error == "" || !strings.Contains(description.Error, context.Canceled.Error()) {
		t.Fatalf("expected canceled description result, got %#v", description)
	}
	if _, err := os.Stat(tempRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected tool temp root removal, got %v", err)
	}
}

func TestDescribeFileSandboxRejectsOutsideRootAndSymlinkEscapeBeforeRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	browser := newSandboxBrowser(t, root)
	browser.fileDescriptionRunner = func(context.Context, string) (string, error) {
		t.Fatal("description runner should not be called for sandbox rejections")
		return "", nil
	}

	outsideDescription := browser.DescribeFile(outsideFile)
	if outsideDescription.Error == "" {
		t.Fatalf("expected outside description rejection, got %#v", outsideDescription)
	}

	linkDescription := browser.DescribeFile(link)
	if linkDescription.Error == "" {
		t.Fatalf("expected symlink escape description rejection, got %#v", linkDescription)
	}
}

func TestDescribeFileTruncatesLongOutput(t *testing.T) {
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileDescriptionRunner = func(context.Context, string) (string, error) {
		return strings.Repeat("x", fileDescriptionMax+10), nil
	}

	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	description := browser.DescribeFile(path)

	if description.Error != "" {
		t.Fatalf("expected no error, got %q", description.Error)
	}
	if len(description.Description) <= fileDescriptionMax || !strings.HasSuffix(description.Description, "…") {
		t.Fatalf("expected truncated description, got length %d", len(description.Description))
	}
}

func mustWriteSparseToolInput(t *testing.T, path string) {
	t.Helper()

	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("create sparse tool input %s: %v", path, err)
	}
	if _, err := file.WriteAt([]byte("start"), 0); err != nil {
		_ = file.Close()
		t.Fatalf("write sparse input start: %v", err)
	}
	if _, err := file.WriteAt([]byte("Z"), ViewerToolInputMax-1); err != nil {
		_ = file.Close()
		t.Fatalf("write sparse input limit marker: %v", err)
	}
	if _, err := file.WriteAt([]byte("overflow"), ViewerToolInputMax); err != nil {
		_ = file.Close()
		t.Fatalf("write sparse input overflow marker: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close sparse tool input: %v", err)
	}
}

func waitForClosedChannel(t *testing.T, channel <-chan struct{}, reason string) {
	t.Helper()
	select {
	case <-channel:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", reason)
	}
}

func TestOpenViewerDetectsTextWhenRuneStraddlesSampleBoundary(t *testing.T) {
	content := []byte(strings.Repeat("hello world\n", ViewerSampleSize/12+100))
	copy(content[ViewerSampleSize-1:], "é")
	path := filepath.Join(t.TempDir(), "straddle.txt")
	mustWriteFile(t, path, content)

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	opened := browser.OpenViewer(path)

	if opened.Error != "" || opened.Mode != ViewerModeUTF8 {
		t.Fatalf("expected utf8 mode, got mode %q error %q", opened.Mode, opened.Error)
	}
}

func TestReadViewerTextWindowDoesNotSplitRunesAtWindowEdges(t *testing.T) {
	line := strings.Repeat("€", 1000) + "\n"
	path := filepath.Join(t.TempDir(), "long-lines.txt")
	mustWriteFile(t, path, []byte(strings.Repeat(line, 100)))

	browser := NewBrowser(fakeVolumeProvider{})
	defer browser.Close()
	opened := browser.OpenViewer(path)
	// Two adjacent anchors so the window edges fall inside a three-byte rune.
	for _, anchor := range []int64{int64(len(line)) * 50, int64(len(line))*50 + 1} {
		view := browser.ReadViewerTextWindow(opened.SessionID, anchor, 200, 200, ViewerDefaultRange)
		if view.Error != "" || len(view.Rows) == 0 {
			t.Fatalf("anchor %d: unexpected window: error %q rows %d", anchor, view.Error, len(view.Rows))
		}
		if view.Replacements != 0 {
			t.Fatalf("anchor %d: expected no replacements, got %d (last row %q)", anchor, view.Replacements, view.Rows[len(view.Rows)-1].Text)
		}
	}
}
