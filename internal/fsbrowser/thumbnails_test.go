package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestListFileThumbnailsDedupesAndCachesByKey(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha.jpg")
	mustWriteFile(t, alpha, []byte("alpha"))
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	thumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{
		thumbnailRequest("thumb:alpha", alpha),
		thumbnailRequest("thumb:alpha", alpha),
	})
	cached := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:alpha", alpha)})

	if len(thumbnails) != 1 {
		t.Fatalf("expected one deduped thumbnail, got %d: %#v", len(thumbnails), thumbnails)
	}
	if thumbnails[0].AssetURL == "" || thumbnails[0].Representation != fileThumbnailRepresentationThumbnail {
		t.Fatalf("unexpected thumbnail result: %#v", thumbnails[0])
	}
	if len(provider.requests) != 1 || provider.requests[0].Path != alpha {
		t.Fatalf("expected one provider request for the first path, got %#v", provider.requests)
	}
	if len(cached) != 1 || cached[0].AssetURL != thumbnails[0].AssetURL {
		t.Fatalf("expected cached thumbnail, got %#v", cached)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("expected cache hit to avoid provider call, got %d calls", len(provider.requests))
	}
}

func TestListFileThumbnailsValidatesPathBeforeServingCache(t *testing.T) {
	root := t.TempDir()
	alpha := filepath.Join(root, "alpha.jpg")
	beta := filepath.Join(root, "beta.jpg")
	mustWriteFile(t, alpha, []byte("alpha"))
	mustWriteFile(t, beta, []byte("beta"))
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	initial := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("shared", alpha)})
	virtual := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("shared", "rizek://archive/archive-1/file.jpg")})
	otherFile := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("shared", beta)})

	if len(initial) != 1 || initial[0].Error != "" || initial[0].AssetURL == "" {
		t.Fatalf("expected initial thumbnail, got %#v", initial)
	}
	if len(virtual) != 1 || virtual[0].Error == "" || virtual[0].AssetURL != "" {
		t.Fatalf("expected virtual path rejection instead of cached thumbnail, got %#v", virtual)
	}
	if len(otherFile) != 1 || otherFile[0].Error != "" || otherFile[0].AssetURL == "" {
		t.Fatalf("expected same client key to load a different validated path, got %#v", otherFile)
	}
	if len(provider.requests) != 2 || provider.requests[0].Path != alpha || provider.requests[1].Path != beta {
		t.Fatalf("expected provider calls for validated filesystem paths only, got %#v", provider.requests)
	}
}

func TestListFileThumbnailsRefreshesAndReplacesCachedThumbnail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	mustWriteFile(t, path, []byte("photo"))
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,old"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	initial := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:photo", path)})
	provider.dataURL = "data:image/png;base64,new"
	refreshed := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequestWithRefresh("thumb:photo", path)})
	cached := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:photo", path)})

	if len(provider.requests) != 2 {
		t.Fatalf("expected refresh to bypass cache once, got %d provider calls", len(provider.requests))
	}
	if initial[0].AssetURL == "" || refreshed[0].AssetURL == initial[0].AssetURL || cached[0].AssetURL != refreshed[0].AssetURL {
		t.Fatalf("unexpected thumbnail cache results: initial=%#v refreshed=%#v cached=%#v", initial, refreshed, cached)
	}
}

func TestListFileThumbnailsKeepsPathAndContentSpecificKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	mustWriteFile(t, path, []byte("photo"))
	mustChtimes(t, path, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	initial := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:photo:size-a", path)})
	mustWriteFile(t, path, []byte("photo with new content"))
	mustChtimes(t, path, time.Date(2026, 1, 1, 12, 0, 1, 0, time.UTC))
	changed := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:photo:size-b", path)})

	if len(initial) != 1 || len(changed) != 1 {
		t.Fatalf("expected thumbnail results for initial and changed content, got initial=%#v changed=%#v", initial, changed)
	}
	if len(provider.requests) != 2 {
		t.Fatalf("expected provider to receive both file identities, got %#v", provider.requests)
	}
}

func TestListFileThumbnailsRejectsVirtualPathsBeforeProvider(t *testing.T) {
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	thumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{
		thumbnailRequest("archive", "rizek://archive/archive-1/file.jpg"),
		thumbnailRequest("remote", encodeRemotePath("sftp-1", "/file.jpg")),
		thumbnailRequest("network", NetworkRootPath),
	})

	if len(thumbnails) != 3 {
		t.Fatalf("expected three virtual path rejections, got %#v", thumbnails)
	}
	for _, thumbnail := range thumbnails {
		if thumbnail.Error == "" {
			t.Fatalf("expected virtual path rejection, got %#v", thumbnails)
		}
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for virtual paths, got %#v", provider.requests)
	}
}

func TestListFileThumbnailsRejectsInvalidRequestsBeforeProvider(t *testing.T) {
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	thumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{
		{Key: "empty", Path: ""},
	})

	if len(thumbnails) != 1 {
		t.Fatalf("expected one invalid request result, got %#v", thumbnails)
	}
	for _, thumbnail := range thumbnails {
		if thumbnail.Error == "" {
			t.Fatalf("expected validation error, got %#v", thumbnails)
		}
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for invalid requests, got %#v", provider.requests)
	}
}

func TestListFileThumbnailsSkipsDirectoriesBeforeProvider(t *testing.T) {
	dir := t.TempDir()
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	thumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("dir", dir)})

	if len(thumbnails) != 1 || thumbnails[0].Error == "" {
		t.Fatalf("expected directory thumbnail rejection, got %#v", thumbnails)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called for directories, got %#v", provider.requests)
	}
}

func TestListFileThumbnailsToleratesProviderErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	mustWriteFile(t, path, []byte("photo"))
	provider := &recordingFileThumbnailProvider{err: errors.New("thumbnail unavailable")}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	thumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("thumb:photo", path)})

	if len(thumbnails) != 1 {
		t.Fatalf("expected one thumbnail result, got %#v", thumbnails)
	}
	if thumbnails[0].AssetURL != "" || thumbnails[0].Error == "" {
		t.Fatalf("expected provider error with no data URL, got %#v", thumbnails[0])
	}
}

func TestListFileThumbnailsSandboxRejectsOutsideRootAndSymlinkEscapeWithoutProvider(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	allowed := filepath.Join(root, "allowed.jpg")
	mustWriteFile(t, allowed, []byte("allowed"))
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.jpg")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.jpg")
	mustSymlink(t, outsideFile, link)
	provider := &recordingFileThumbnailProvider{dataURL: "data:image/png;base64,thumb"}
	browser := newSandboxBrowser(t, root)
	browser.fileThumbnailProvider = provider

	outsideThumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("outside", outsideFile)})
	linkThumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("link", link)})
	allowedThumbnails := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("allowed", allowed)})

	if len(outsideThumbnails) != 1 || outsideThumbnails[0].Error == "" {
		t.Fatalf("expected outside thumbnail rejection, got %#v", outsideThumbnails)
	}
	if len(linkThumbnails) != 1 || linkThumbnails[0].Error == "" {
		t.Fatalf("expected symlink escape thumbnail rejection, got %#v", linkThumbnails)
	}
	if len(allowedThumbnails) != 1 || allowedThumbnails[0].Error == "" || allowedThumbnails[0].AssetURL != "" {
		t.Fatalf("expected sandbox native thumbnail lookup denial, got %#v", allowedThumbnails)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("expected provider not to be called in sandbox mode, got %#v", provider.requests)
	}
}

type recordingFileThumbnailProvider struct {
	dataURL        string
	representation string
	err            error
	requests       []FileThumbnailRequest
}

func (p *recordingFileThumbnailProvider) FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	if err := ctx.Err(); err != nil {
		return fileThumbnailData{}, err
	}
	p.requests = append(p.requests, request)
	if p.err != nil {
		return fileThumbnailData{}, p.err
	}
	return fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel(p.dataURL),
		Representation: normalizeThumbnailRepresentation(p.representation),
		Width:          2,
		Height:         1,
	}, nil
}

func thumbnailJPEGForLabel(label string) []byte {
	seed := byte(len(label))
	if label != "" {
		seed = label[len(label)-1]
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: seed, G: seed ^ 0x55, B: seed ^ 0xaa, A: 255})
	img.Set(1, 0, color.RGBA{R: seed ^ 0xff, G: seed, B: seed ^ 0x33, A: 255})
	var output bytes.Buffer
	_ = jpeg.Encode(&output, img, &jpeg.Options{Quality: 88})
	return output.Bytes()
}

func thumbnailRequest(key string, path string) FileThumbnailRequest {
	return FileThumbnailRequest{
		Key:  key,
		Path: path,
	}
}

func thumbnailRequestWithRefresh(key string, path string) FileThumbnailRequest {
	request := thumbnailRequest(key, path)
	request.Refresh = true
	return request
}

func newThumbnailTestBrowser(t *testing.T) *Browser {
	t.Helper()
	return NewBrowserWithOptions(BrowserOptions{
		FileOpsPolicy:      NewNormalFilesystemPolicy(),
		thumbnailCacheRoot: filepath.Join(t.TempDir(), "thumbnail-cache"),
	})
}
