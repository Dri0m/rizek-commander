package main

import (
	"testing"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"
)

func TestAppListFileThumbnailsDelegatesPolicyResults(t *testing.T) {
	browser := fsbrowser.NewBrowserWithOptions(fsbrowser.BrowserOptions{FileOpsPolicy: fsbrowser.NewNormalFilesystemPolicy()})
	defer browser.Close()
	app := &App{browser: browser}

	thumbnails := app.ListFileThumbnails([]fsbrowser.FileThumbnailRequest{{
		Key:  "archive",
		Path: "rizek://archive/archive-1/file.jpg",
	}})

	if len(thumbnails) != 1 || thumbnails[0].Error == "" {
		t.Fatalf("expected delegated thumbnail policy error, got %#v", thumbnails)
	}
}
