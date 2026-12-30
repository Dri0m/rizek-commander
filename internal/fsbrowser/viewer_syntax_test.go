package fsbrowser

import (
	"path/filepath"
	"strings"
	"testing"
)

func openSyntaxViewer(t *testing.T, name string, content string) (*Browser, ViewerOpenResult) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	mustWriteFile(t, path, []byte(content))
	browser := NewBrowser(fakeVolumeProvider{})
	opened := browser.OpenViewer(path)
	if opened.Error != "" {
		t.Fatalf("open %s: %s", name, opened.Error)
	}
	t.Cleanup(func() { _ = browser.CloseViewer(opened.SessionID) })
	return browser, opened
}

func spanText(row ViewerRow, class string) []string {
	utf16 := make([]rune, 0, len(row.Text))
	for _, char := range row.Text {
		utf16 = append(utf16, char)
		if char >= 0x10000 {
			utf16 = append(utf16, 0)
		}
	}
	var parts []string
	for _, span := range row.Spans {
		if span.Class != class {
			continue
		}
		var part strings.Builder
		for _, char := range utf16[span.Start:span.End] {
			if char != 0 {
				part.WriteRune(char)
			}
		}
		parts = append(parts, part.String())
	}
	return parts
}

func TestOpenViewerDetectsSyntaxLanguage(t *testing.T) {
	for _, test := range []struct {
		name     string
		content  string
		mode     string
		language string
	}{
		{name: "main.go", content: "package main\n", mode: ViewerModeSyntax, language: "Go"},
		{name: "fix.patch", content: "--- a\n+++ b\n", mode: ViewerModeSyntax, language: "Diff"},
		{name: "run", content: "#!/bin/sh\necho hi\n", mode: ViewerModeSyntax, language: "Bash"},
		{name: "notes.txt", content: "plain words\n", mode: ViewerModeUTF8},
		{name: "unknown.zzz", content: "plain words\n", mode: ViewerModeUTF8},
	} {
		_, opened := openSyntaxViewer(t, test.name, test.content)
		if opened.Mode != test.mode || opened.Language != test.language {
			t.Fatalf("%s: got mode %q language %q, want %q %q", test.name, opened.Mode, opened.Language, test.mode, test.language)
		}
	}
}

func TestReadViewerSyntaxWindowAddsSpans(t *testing.T) {
	browser, opened := openSyntaxViewer(t, "main.go", "package main\n// note\nvar s = \"x\" + 42\n")

	plain := browser.ReadViewerTextWindow(opened.SessionID, 0, 0, 10, 4096)
	if plain.Mode != ViewerModeUTF8 || len(plain.Rows) != 3 || plain.Rows[0].Spans != nil {
		t.Fatalf("plain text window should not carry spans: %#v", plain)
	}

	view := browser.ReadViewerSyntaxWindow(opened.SessionID, 0, 0, 10, 4096)
	if view.Error != "" || view.Mode != ViewerModeSyntax || len(view.Rows) != 3 {
		t.Fatalf("unexpected syntax window: %#v", view)
	}
	if got := spanText(view.Rows[0], "keyword"); len(got) != 1 || got[0] != "package" {
		t.Fatalf("expected package keyword, got %#v", view.Rows[0].Spans)
	}
	if got := spanText(view.Rows[1], "comment"); len(got) != 1 || got[0] != "// note" {
		t.Fatalf("expected comment row, got %#v", view.Rows[1].Spans)
	}
	if got := spanText(view.Rows[2], "string"); len(got) != 1 || got[0] != `"x"` {
		t.Fatalf("expected string span, got %#v", view.Rows[2].Spans)
	}
	if got := spanText(view.Rows[2], "number"); len(got) != 1 || got[0] != "42" {
		t.Fatalf("expected number span, got %#v", view.Rows[2].Spans)
	}
}

func TestReadViewerSyntaxWindowUsesUTF16Offsets(t *testing.T) {
	browser, opened := openSyntaxViewer(t, "main.go", "var s = \"😀é\" // ok\n")

	view := browser.ReadViewerSyntaxWindow(opened.SessionID, 0, 0, 10, 4096)
	row := view.Rows[0]
	if got := spanText(row, "comment"); len(got) != 1 || got[0] != "// ok" {
		t.Fatalf("expected comment after astral char, got %#v", row.Spans)
	}
	last := row.Spans[len(row.Spans)-1]
	if last.End != len("var s = \"")+2+1+len("\" // ok") {
		t.Fatalf("expected UTF-16 end offset, got %#v", row.Spans)
	}
}

func TestReadViewerSyntaxWindowResolvesBlockCommentAboveWindow(t *testing.T) {
	var content strings.Builder
	content.WriteString("package main\n/*\n")
	for range 50 {
		content.WriteString("still inside the comment\n")
	}
	content.WriteString("*/\nvar after = 1\n")
	text := content.String()
	browser, opened := openSyntaxViewer(t, "main.go", text)

	anchor := int64(strings.LastIndex(text, "still inside"))
	view := browser.ReadViewerSyntaxWindow(opened.SessionID, anchor, 0, 3, 4096)
	if len(view.Rows) == 0 || view.Rows[0].Text != "still inside the comment" {
		t.Fatalf("unexpected rows: %#v", view.Rows)
	}
	if got := spanText(view.Rows[0], "comment"); len(got) != 1 || got[0] != "still inside the comment" {
		t.Fatalf("expected comment from lookback, got %#v", view.Rows[0].Spans)
	}
	if got := spanText(view.Rows[2], "keyword"); len(got) != 1 || got[0] != "var" {
		t.Fatalf("expected code after comment, got %#v", view.Rows[2])
	}
}

func TestReadViewerSyntaxWindowLexesSmallFilesOnce(t *testing.T) {
	// The comment opens far beyond the windowed lookback.
	filler := strings.Repeat("still inside the comment\n", 2*viewerSyntaxLookbackBytes/25)
	text := "package main\n/*\n" + filler + "*/\nvar after = 1\n"
	browser, opened := openSyntaxViewer(t, "main.go", text)

	anchor := int64(strings.LastIndex(text, "still inside"))
	view := browser.ReadViewerSyntaxWindow(opened.SessionID, anchor, 0, 3, 4096)
	if got := spanText(view.Rows[0], "comment"); len(got) != 1 || got[0] != "still inside the comment" {
		t.Fatalf("expected whole-file comment state, got %#v", view.Rows[0])
	}
	if got := spanText(view.Rows[2], "keyword"); len(got) != 1 || got[0] != "var" {
		t.Fatalf("expected code after comment, got %#v", view.Rows[2])
	}
	session := browser.viewerSessions[opened.SessionID]
	if session.Syntax == nil || len(session.Syntax.classes) != len(text) {
		t.Fatalf("expected cached whole-file classes, got %#v", session.Syntax)
	}
}

func TestReadViewerSyntaxWindowLexesLargeFilesPerWindow(t *testing.T) {
	prefix := strings.Repeat("var a = 1\n", viewerSyntaxWholeFileMax/10+1)
	text := prefix + "/*\nstill inside the comment\n*/\nvar after = 1\n"
	browser, opened := openSyntaxViewer(t, "main.go", text)
	if session := browser.viewerSessions[opened.SessionID]; session.Syntax != nil {
		t.Fatalf("large files should not cache whole-file classes")
	}

	anchor := int64(strings.LastIndex(text, "still inside"))
	view := browser.ReadViewerSyntaxWindow(opened.SessionID, anchor, 1, 3, 4096)
	if len(view.Rows) != 4 || view.Rows[1].Text != "still inside the comment" {
		t.Fatalf("unexpected rows: %#v", view.Rows)
	}
	if got := spanText(view.Rows[1], "comment"); len(got) != 1 || got[0] != "still inside the comment" {
		t.Fatalf("expected comment from lookback, got %#v", view.Rows[1])
	}
	if got := spanText(view.Rows[3], "keyword"); len(got) != 1 || got[0] != "var" {
		t.Fatalf("expected code after comment, got %#v", view.Rows[3])
	}
}

func TestReadViewerSyntaxWindowLeavesReplacedRowsPlain(t *testing.T) {
	// Invalid UTF-8 past the open sample keeps the session in text mode.
	prefix := strings.Repeat("var a = 1\n", ViewerSampleSize/10+1)
	browser, opened := openSyntaxViewer(t, "main.go", prefix+"var b = \"\xff\"\nvar c = 3\n")
	if opened.Mode != ViewerModeSyntax {
		t.Fatalf("expected syntax mode, got %#v", opened)
	}

	view := browser.ReadViewerSyntaxWindow(opened.SessionID, int64(len(prefix)), 1, 2, 4096)
	if len(view.Rows) != 3 || view.Rows[1].Text != "var b = \"\uFFFD\"" {
		t.Fatalf("unexpected rows: %#v", view.Rows)
	}
	if view.Rows[1].Spans != nil {
		t.Fatalf("expected replaced row without spans, got %#v", view.Rows[1].Spans)
	}
	if spanText(view.Rows[0], "keyword") == nil || spanText(view.Rows[2], "keyword") == nil {
		t.Fatalf("expected valid rows to keep spans: %#v", view.Rows)
	}
}

func TestReadViewerSyntaxWindowMarksDiffAndMarkdown(t *testing.T) {
	browser, opened := openSyntaxViewer(t, "fix.patch", "--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n")
	view := browser.ReadViewerSyntaxWindow(opened.SessionID, 0, 0, 10, 4096)
	if got := spanText(view.Rows[3], "deleted"); len(got) != 1 || got[0] != "-old" {
		t.Fatalf("expected deleted line, got %#v", view.Rows[3])
	}
	if got := spanText(view.Rows[4], "inserted"); len(got) != 1 || got[0] != "+new" {
		t.Fatalf("expected inserted line, got %#v", view.Rows[4])
	}

	browser, opened = openSyntaxViewer(t, "README.md", "# Title\n\nsome *soft* and **loud** text\n")
	view = browser.ReadViewerSyntaxWindow(opened.SessionID, 0, 0, 10, 4096)
	if got := spanText(view.Rows[0], "heading"); len(got) != 1 || got[0] != "# Title" {
		t.Fatalf("expected heading, got %#v", view.Rows[0])
	}
	if got := spanText(view.Rows[2], "emph"); len(got) != 1 || got[0] != "*soft*" {
		t.Fatalf("expected emphasis, got %#v", view.Rows[2])
	}
	if got := spanText(view.Rows[2], "strong"); len(got) != 1 || got[0] != "**loud**" {
		t.Fatalf("expected strong, got %#v", view.Rows[2])
	}
	if view.Rows[2].Text != "some *soft* and **loud** text" {
		t.Fatalf("syntax mode must not alter text, got %q", view.Rows[2].Text)
	}
}
