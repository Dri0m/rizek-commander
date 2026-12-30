package fsbrowser

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVideoViewerRangesAndLifecycle(t *testing.T) {
	b := imageViewerTestBrowser(t)
	path := filepath.Join(t.TempDir(), "clip.mp4")
	mustWriteFile(t, path, []byte("0123456789"))
	snapshot := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
	if snapshot.State != "ready" || snapshot.VideoURL == "" {
		t.Fatalf("video did not open: %#v", snapshot)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	var workers sync.WaitGroup
	for _, span := range []string{"0-2", "5-7", "-2", "8-"} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			req, _ := http.NewRequest(http.MethodGet, snapshot.VideoURL, nil)
			req.Header.Set("Range", "bytes="+span)
			response, err := client.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			want := map[string]string{"0-2": "012", "5-7": "567", "-2": "89", "8-": "89"}[span]
			if response.StatusCode != http.StatusPartialContent || string(body) != want || response.Header.Get("Content-Type") != "video/mp4" {
				t.Errorf("range %s: status=%d body=%q", span, response.StatusCode, body)
			}
		}()
	}
	workers.Wait()
	for _, tc := range []struct {
		method, suffix, host string
		status               int
	}{
		{http.MethodHead, "", "", 200},
		{http.MethodPost, "", "", 405},
		{http.MethodGet, "/other", "", 404},
		{http.MethodGet, "?path=/etc/passwd", "", 404},
		{http.MethodGet, "", "untrusted.example", 404},
	} {
		req, _ := http.NewRequest(tc.method, snapshot.VideoURL+tc.suffix, nil)
		if tc.host != "" {
			req.Host = tc.host
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != tc.status {
			t.Errorf("%+v: status=%d", tc, response.StatusCode)
		}
	}
	mustWriteFile(t, path, []byte("changed"))
	response, err := client.Get(snapshot.VideoURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusConflict {
		t.Fatal("changed source was served")
	}
	if err := b.CloseImageViewer(snapshot.SessionID); err != nil {
		t.Fatal(err)
	}
	if response, err := client.Get(snapshot.VideoURL); err == nil {
		_ = response.Body.Close()
		t.Fatal("closed video endpoint is still available")
	}
}

func TestVideoViewerRejectsNonlocalLinksAndPolicyEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.mp4")
	mustWriteFile(t, outside, []byte("video"))
	link := filepath.Join(root, "link.mp4")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	b := imageViewerTestBrowser(t)
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	b.fileOpsPolicy = policy
	for _, path := range []string{outside, link, "rizek://remote/session/clip.mp4", "rizek://archive/session/clip.mov", "relative.mp4"} {
		snapshot := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if snapshot.State != "error" || snapshot.VideoURL != "" {
			t.Fatalf("accepted %s: %#v", path, snapshot)
		}
	}
	local := filepath.Join(root, "mounted-video.WEBM")
	mustWriteFile(t, local, []byte("video"))
	snapshot := awaitImageViewer(t, b, b.OpenImageViewer(local).SessionID)
	if snapshot.State != "ready" || !strings.HasPrefix(snapshot.VideoURL, "http://127.0.0.1:") {
		t.Fatalf("local source: %#v", snapshot)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if snapshot := b.OpenImageViewer(local); snapshot.State != "error" {
		t.Fatal("opened after shutdown")
	}
}
