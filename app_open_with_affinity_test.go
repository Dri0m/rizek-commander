package main

import (
	"strings"
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestAppOpenWithAffinityMethodsDelegateResultsAndErrors(t *testing.T) {
	browser := fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()})
	defer browser.Close()
	app := &App{browser: browser}

	if result := app.ListOpenWithAffinities(); result.Error == "" || !strings.Contains(result.Error, "preferences") {
		t.Fatalf("expected unavailable preference error through app wrapper, got %#v", result)
	}
	if result := app.SaveOpenWithAffinity("", ""); result.Error == "" {
		t.Fatalf("expected save validation error through app wrapper, got %#v", result)
	}
	if result := app.DeleteOpenWithAffinity(""); result.Error == "" {
		t.Fatalf("expected delete validation error through app wrapper, got %#v", result)
	}
	if result := app.ResolveOpenWithContentTypeForPath("rizek://network"); result.Error == "" {
		t.Fatalf("expected path resolve policy error through app wrapper, got %#v", result)
	}
	if result := app.ResolveOpenWithContentTypeIdentifier(" "); result.Error == "" {
		t.Fatalf("expected identifier resolve validation error through app wrapper, got %#v", result)
	}
}
