package fsbrowser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestImageViewerDecoderProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg != imageViewerHelperFlag {
			continue
		}
		if os.Getenv("RIZEK_IMAGE_TEST_BLOCK") == "1" {
			if loader, err := readImageViewerLoader(os.Stdin); loader == "" || err != nil {
				os.Exit(0)
			}
			fmt.Println(`{"width":1200,"height":800,"ready":false}`)
			<-time.NewTimer(time.Hour).C
			os.Exit(0)
		}
		_, err := RunImageViewerDecoder(os.Args[i:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func imageViewerTestBrowser(t *testing.T) *Browser {
	t.Helper()
	b := NewBrowser(fakeVolumeProvider{})
	b.imageViewerCommand = func(ctx context.Context, args ...string) (*exec.Cmd, error) {
		return exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestImageViewerDecoderProcess$", "--"}, args...)...), nil
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func imageViewerTestPNG(t *testing.T, path string) []byte {
	t.Helper()
	return imageViewerTestSizedPNG(t, path, 1200, 800, 255)
}

// An opaque PNG is encoded without an alpha channel.
func imageViewerTestSizedPNG(t *testing.T, path string, width, height int, alpha uint8) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			im.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: alpha})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, im); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, path, buffer.Bytes())
	return buffer.Bytes()
}

func awaitImageViewer(t *testing.T, b *Browser, id string) ImageViewerSnapshot {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.NewTimer(40 * time.Second)
	defer timeout.Stop()
	for {
		snapshot := b.GetImageViewerSnapshot(id)
		if snapshot.State == "ready" || snapshot.State == "error" {
			return snapshot
		}
		select {
		case <-ticker.C:
		case <-timeout.C:
			t.Fatalf("image viewer did not finish: %#v", snapshot)
		}
	}
}

func TestImageViewerLoaderSignaturesAndBudgets(t *testing.T) {
	for _, tc := range []struct{ name, header, loader string }{
		{"x.jpg", "\xff\xd8\xff", "jpegload"},
		{"x.txt", "\x89PNG\r\n\x1a\n", "pngload"},
		{"x.gif", "GIF89a", "gifload"},
		{"x.ARW", "II*\x00", "dcrawload"},
		{"x.tiff", "MM\x00*", "tiffload"},
		{"x.tiff", "II+\x00", "tiffload"},
		{"x.webp", "RIFF1234WEBP", "webpload"},
		{"x.jxl", "\xff\x0a", "jxlload"},
		{"x.jxl", "\x00\x00\x00\x0cJXL \r\n\x87\n", "jxlload"},
		{"x.heic", "\x00\x00\x00\x18ftypheic0000", "heifload"},
		{"x.avif", "\x00\x00\x00\x18ftypavif0000", "heifload"},
	} {
		loader, err := imageViewerLoader(tc.name, []byte(tc.header))
		if err != nil || loader != tc.loader {
			t.Errorf("%s: loader=%s err=%v", tc.name, loader, err)
		}
	}
	for _, input := range []string{"", "<svg/>", "%PDF", "GIF88a", "\x00\x00\x00\x18ftypisom0000"} {
		if _, err := imageViewerLoader("fake.png", []byte(input)); err == nil {
			t.Errorf("accepted unsupported content %q", input)
		}
	}
	for _, size := range [][2]int{{0, 1}, {-1, 1}, {1000001, 1}, {100000, 10001}} {
		if validateImageViewerDimensions(size[0], size[1], "pngload") == nil {
			t.Errorf("accepted invalid dimensions %v", size)
		}
	}
	if err := validateImageViewerDimensions(100000, 10000, "pngload"); err != nil {
		t.Fatal(err)
	}
	if validateImageViewerDimensions(20000, 20000, "dcrawload") == nil {
		t.Fatal("RAW working-memory pixel bound missing")
	}
}

func TestImageViewerRejectsPolicyEscapeLinksAndMalformedSources(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.png")
	imageViewerTestPNG(t, outside)
	if err := os.Symlink(outside, filepath.Join(root, "escape.png")); err != nil {
		t.Fatal(err)
	}
	policy, err := NewSandboxFilesystemPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	b := imageViewerTestBrowser(t)
	b.fileOpsPolicy = policy
	mustWriteFile(t, filepath.Join(root, "fake.png"), []byte("not an image"))
	for _, path := range []string{outside, filepath.Join(root, "escape.png"), root, filepath.Join(root, "missing.png"), filepath.Join(root, "fake.png")} {
		opened := b.OpenImageViewer(path)
		result := awaitImageViewer(t, b, opened.SessionID)
		if result.State != "error" || result.Error == "" {
			t.Fatalf("accepted invalid source %s: %#v", path, result)
		}
		_ = b.CloseImageViewer(opened.SessionID)
	}
	_ = b.Close()
	if result := b.OpenImageViewer(outside); result.State != "error" || result.SessionID != "" {
		t.Fatalf("opened during shutdown: %#v", result)
	}
}

func TestImageAssetRejectsInvalidCoordinates(t *testing.T) {
	snapshot := ImageViewerSnapshot{Width: 1200, Height: 800, MaxLevel: 11, PreviewURL: "preview", TileBaseURL: "tiles", Format: "png"}
	for _, path := range []string{"tiles/11/3_0.png", "tiles/11/0_2.png", "tiles/12/0_0.png", "tiles/-1/0_0.png", "tiles/011/0_0.png", "tiles/11/-1_0.png", "tiles/11/0_0.png.extra", "tiles/11/0_0.jpg", "tiles/11/../source", "source", "animation.gif", "preview.jpg"} {
		if asset, _ := imageViewerAsset(snapshot, strings.Split(path, "/")); asset != "" {
			t.Errorf("accepted %q as %q", path, asset)
		}
	}
	if asset, contentType := imageViewerAsset(snapshot, []string{"tiles", "11", "2_1.png"}); asset != filepath.Join("tiles_files", "11", "2_1.png") || contentType != "image/png" {
		t.Fatal(asset, contentType)
	}
	snapshot.Format = "jpg"
	for _, path := range []string{"tiles/11/2_1.png", "preview.png"} {
		if asset, _ := imageViewerAsset(snapshot, strings.Split(path, "/")); asset != "" {
			t.Errorf("accepted %q as %q", path, asset)
		}
	}
	if asset, contentType := imageViewerAsset(snapshot, []string{"tiles", "11", "2_1.jpg"}); asset != filepath.Join("tiles_files", "11", "2_1.jpg") || contentType != "image/jpeg" {
		t.Fatal(asset, contentType)
	}
	if asset, contentType := imageViewerAsset(snapshot, []string{"preview.jpg"}); asset != "preview.jpg" || contentType != "image/jpeg" {
		t.Fatal(asset, contentType)
	}
}

func TestImageViewerPreviewLevel(t *testing.T) {
	for _, tc := range []struct{ width, height, maxLevel, previewLevel int }{
		{1200, 800, 11, 11}, {4096, 100, 12, 12}, {4097, 100, 13, 12}, {6000, 4000, 13, 12}, {100000, 10000, 17, 12},
	} {
		if maxLevel, previewLevel := imageViewerMaxLevel(tc.width, tc.height), imageViewerPreviewLevel(tc.width, tc.height); maxLevel != tc.maxLevel || previewLevel != tc.previewLevel {
			t.Errorf("%dx%d: levels %d/%d", tc.width, tc.height, maxLevel, previewLevel)
		}
	}
}

func TestImageViewerLanesAdmitLargeSourcesAlone(t *testing.T) {
	defer func(count int) { imageViewerLaneCount = count }(imageViewerLaneCount)
	imageViewerLaneCount = 2
	var lanes imageViewerLanes
	ctx := context.Background()
	if lanes.acquire(ctx, 1) != nil || lanes.acquire(ctx, 1) != nil {
		t.Fatal("two decoders did not share the lanes")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if lanes.acquire(cancelled, 1) == nil {
		t.Fatal("a cancelled decoder took a busy lane")
	}
	large := make(chan error, 1)
	go func() { large <- lanes.acquire(ctx, 2) }()
	lanes.release(1)
	select {
	case <-large:
		t.Fatal("a large source started beside another decoder")
	case <-time.After(20 * time.Millisecond):
	}
	lanes.release(1)
	if err := <-large; err != nil {
		t.Fatal(err)
	}
}

func TestImageViewerNativePNGAndAssetLifecycle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	path := filepath.Join(t.TempDir(), "pixels.png")
	original := imageViewerTestPNG(t, path)
	b := imageViewerTestBrowser(t)
	opened := b.OpenImageViewer(path)
	if opened.State != "loading" || opened.SessionID == "" {
		t.Fatal(opened)
	}
	ready := awaitImageViewer(t, b, opened.SessionID)
	// A preview within the preview size is the full image, so no tiles exist.
	if ready.State != "ready" || ready.Width != 1200 || ready.Height != 800 || ready.Format != "jpg" || ready.PreviewLevel != ready.MaxLevel || ready.TileBaseURL != "" {
		t.Fatalf("decode: %#v", ready)
	}
	handler := b.ImageViewerAssetMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", ready.PreviewURL, nil))
	if response.Code != 200 || response.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("preview: %d %s", response.Code, response.Body.String())
	}
	if preview, err := jpeg.Decode(response.Body); err != nil || preview.Bounds().Dx() != 1200 || preview.Bounds().Dy() != 800 {
		t.Fatal(err)
	}
	base := imageViewerAssetPrefix + ready.SessionID + "/"
	for _, tc := range []struct {
		method, url string
		code        int
	}{
		{"POST", ready.PreviewURL, 405}, {"GET", imageViewerAssetPrefix + "wrong/preview.jpg", 404},
		{"GET", base + "preview.png", 404}, {"GET", base + "tiles/11/0_0.jpg", 404}, {"GET", "/index.html", 204},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.url, nil))
		if response.Code != tc.code {
			t.Errorf("%s: %d", tc.url, response.Code)
		}
	}
	b.imageViewerMutex.Lock()
	root := b.imageViewerCurrent.root
	b.imageViewerMutex.Unlock()
	if err := b.CloseImageViewer(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := b.CloseImageViewer(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("cache remains: %v", err)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", ready.PreviewURL, nil))
	if response.Code != 404 {
		t.Fatal("closed session served an image")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("source changed")
	}
}

func TestImageViewerReplacementAndShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pixels.png")
	imageViewerTestPNG(t, path)
	b := imageViewerTestBrowser(t)
	first := b.OpenImageViewer(path)
	second := b.OpenImageViewer(path)
	if b.GetImageViewerSnapshot(first.SessionID).State != "error" {
		t.Fatal("old session remained active")
	}
	if err := b.CloseImageViewer(first.SessionID); err != nil {
		t.Fatal(err)
	}
	if b.GetImageViewerSnapshot(second.SessionID).State == "error" {
		t.Fatal("closing obsolete session closed its replacement")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if b.GetImageViewerSnapshot(second.SessionID).State != "error" {
		t.Fatal("session survived shutdown")
	}
}

func TestImageViewerPrefetchPromotesExactPathAfterReady(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	dir := t.TempDir()
	first, next := filepath.Join(dir, "first.png"), filepath.Join(dir, "next.png")
	imageViewerTestPNG(t, first)
	imageViewerTestSizedPNG(t, next, 5000, 400, 255)
	b := imageViewerTestBrowser(t)
	current := awaitImageViewer(t, b, b.OpenImageViewer(first).SessionID)
	b.PrefetchImageViewer([]string{next})
	standbys := imageViewerTestStandbys(b)
	if len(standbys) != 1 || standbys[0].path != next {
		t.Fatal("prefetch did not start a standby session")
	}
	standby := standbys[0]
	deadline := time.Now().Add(40 * time.Second)
	for {
		b.imageViewerMutex.Lock()
		state := standby.snapshot
		b.imageViewerMutex.Unlock()
		if state.State == "ready" {
			break
		}
		if state.State == "error" || time.Now().After(deadline) {
			t.Fatalf("standby did not finish: %#v", state)
		}
		time.Sleep(5 * time.Millisecond)
	}
	handler := b.ImageViewerAssetMiddleware(http.NotFoundHandler())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", imageViewerAssetPrefix+standby.id+"/preview.jpg", nil))
	if response.Code != 404 {
		t.Fatal("standby assets were served before promotion")
	}
	b.PrefetchImageViewer([]string{next})
	if repeated := imageViewerTestStandbys(b); len(repeated) != 1 || repeated[0] != standby {
		t.Fatal("repeated prefetch restarted the standby session")
	}
	if err := b.CloseImageViewer(current.SessionID); err != nil {
		t.Fatal(err)
	}
	opened := b.OpenImageViewer(next)
	if opened.SessionID != standby.id || opened.State != "ready" || opened.TileBaseURL == "" {
		t.Fatalf("open did not promote the ready standby: %#v", opened)
	}
	b.imageViewerMutex.Lock()
	promoted := b.imageViewerCurrent == standby && len(b.imageViewerStandby) == 0
	b.imageViewerMutex.Unlock()
	if !promoted {
		t.Fatal("standby slot was not transferred to the current session")
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", opened.TileBaseURL+"13/9_0.jpg", nil))
	if response.Code != 200 {
		t.Fatalf("promoted tile: %d", response.Code)
	}
	b.PrefetchImageViewer([]string{next})
	if len(imageViewerTestStandbys(b)) != 0 {
		t.Fatal("prefetch duplicated the current image")
	}

	b.PrefetchImageViewer([]string{first})
	stale := imageViewerTestStandbys(b)[0]
	deadline = time.Now().Add(40 * time.Second)
	for {
		b.imageViewerMutex.Lock()
		staged := stale.unchanged != nil || stale.snapshot.State == "error"
		b.imageViewerMutex.Unlock()
		if staged {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("standby did not stage its source")
		}
		time.Sleep(5 * time.Millisecond)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(first, future, future); err != nil {
		t.Fatal(err)
	}
	reopened := b.OpenImageViewer(first)
	if reopened.SessionID == stale.id || stale.ctx.Err() == nil {
		t.Fatal("a standby whose local source changed was promoted")
	}
}

func TestImageViewerPrefetchCancellationAndShutdown(t *testing.T) {
	dir := t.TempDir()
	first, other := filepath.Join(dir, "first.png"), filepath.Join(dir, "other.png")
	imageViewerTestPNG(t, first)
	imageViewerTestPNG(t, other)
	b := imageViewerTestBrowser(t)
	standby := func() *imageViewerSession {
		if standbys := imageViewerTestStandbys(b); len(standbys) > 0 {
			return standbys[0]
		}
		return nil
	}
	b.PrefetchImageViewer([]string{filepath.Join(dir, "clip.mp4")})
	if standby() != nil {
		t.Fatal("video was prefetched")
	}
	b.PrefetchImageViewer([]string{first})
	replaced := standby()
	b.PrefetchImageViewer([]string{other})
	if replaced.ctx.Err() == nil || standby() == nil || standby().path != other {
		t.Fatal("a new prefetch target did not replace the old standby")
	}
	mismatched := standby()
	opened := b.OpenImageViewer(first)
	if opened.SessionID == mismatched.id || mismatched.ctx.Err() == nil || standby() != nil {
		t.Fatal("opening a different image kept or promoted the standby")
	}
	<-mismatched.done
	corrupt := filepath.Join(dir, "corrupt.png")
	mustWriteFile(t, corrupt, []byte("not an image"))
	b.PrefetchImageViewer([]string{corrupt})
	failed := standby()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.imageViewerMutex.Lock()
		state := failed.snapshot.State
		b.imageViewerMutex.Unlock()
		if state == "error" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("corrupt standby did not fail")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if reopened := b.OpenImageViewer(corrupt); reopened.SessionID == failed.id {
		t.Fatal("an errored standby was promoted")
	}
	b.PrefetchImageViewer([]string{other})
	cancelled := standby()
	b.CancelImageViewerPrefetch()
	if cancelled.ctx.Err() == nil || standby() != nil {
		t.Fatal("explicit cancellation kept the standby")
	}
	<-cancelled.done
	b.PrefetchImageViewer([]string{other})
	pending := standby()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-pending.done:
	default:
		t.Fatal("Close returned before the standby session finished")
	}
	b.PrefetchImageViewer([]string{other})
	if standby() != nil {
		t.Fatal("prefetch started after shutdown")
	}
	for _, session := range []*imageViewerSession{replaced, mismatched, cancelled, pending} {
		if session.root == "" {
			continue
		}
		if _, err := os.Stat(session.root); !os.IsNotExist(err) {
			t.Fatalf("standby cache remains: %v", err)
		}
	}
}

func imageViewerTestStandbys(b *Browser) []*imageViewerSession {
	b.imageViewerMutex.Lock()
	defer b.imageViewerMutex.Unlock()
	return slices.Clone(b.imageViewerStandby)
}

func awaitImageViewerSessionState(t *testing.T, b *Browser, session *imageViewerSession, state string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		b.imageViewerMutex.Lock()
		current := session.snapshot.State
		b.imageViewerMutex.Unlock()
		if current == state {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s stayed %q, want %q", session.path, current, state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestImageViewerPrefetchQueuesNearestFirst(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	defer func(count int) { imageViewerLaneCount = count }(imageViewerLaneCount)
	imageViewerLaneCount = 2
	dir := t.TempDir()
	paths := make([]string, 5)
	for i := range paths {
		paths[i] = filepath.Join(dir, fmt.Sprintf("%d.png", i))
		imageViewerTestPNG(t, paths[i])
	}
	b := imageViewerTestBrowser(t)
	b.imageViewerCommand = func(ctx context.Context, args ...string) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestImageViewerDecoderProcess$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "RIZEK_IMAGE_TEST_BLOCK=1")
		return cmd, nil
	}
	waiting := func(session *imageViewerSession) bool {
		b.imageViewerMutex.Lock()
		defer b.imageViewerMutex.Unlock()
		return session.root == "" && session.snapshot.State == "loading"
	}
	b.PrefetchImageViewer(append(slices.Clone(paths), paths[0], filepath.Join(dir, "clip.mov")))
	standbys := imageViewerTestStandbys(b)
	if len(standbys) != imageViewerMaxStandby {
		t.Fatalf("standbys = %d, want the %d nearest images", len(standbys), imageViewerMaxStandby)
	}
	for i, standby := range standbys {
		if standby.path != paths[i] {
			t.Fatalf("standby %d = %s", i, standby.path)
		}
	}
	// Blocked decoders keep both lanes busy with the nearest standbys.
	awaitImageViewerSessionState(t, b, standbys[0], "preview")
	awaitImageViewerSessionState(t, b, standbys[1], "preview")
	if !waiting(standbys[2]) || !waiting(standbys[3]) {
		t.Fatal("a farther standby started while every lane was busy")
	}

	b.PrefetchImageViewer([]string{paths[1], paths[2]})
	kept := imageViewerTestStandbys(b)
	if len(kept) != 2 || kept[0] != standbys[1] || kept[1] != standbys[2] {
		t.Fatal("prefetch did not keep the still-wanted standbys in order")
	}
	if standbys[0].ctx.Err() == nil || standbys[3].ctx.Err() == nil {
		t.Fatal("prefetch kept standbys that are no longer wanted")
	}
	// The dropped standby's lane passes to the next one.
	awaitImageViewerSessionState(t, b, standbys[2], "preview")

	// Opening a queued standby promotes it while it is still loading and drops
	// the skipped one ahead of it, so promotion is not delayed behind it.
	b.PrefetchImageViewer([]string{paths[1], paths[2], paths[3]})
	queued := imageViewerTestStandbys(b)[2]
	if !waiting(queued) {
		t.Fatal("a standby started while every lane was busy")
	}
	opened := b.OpenImageViewer(paths[3])
	if opened.SessionID != queued.id || opened.State != "loading" {
		t.Fatalf("open did not promote the loading standby: %#v", opened)
	}
	if standbys[1].ctx.Err() == nil || standbys[2].ctx.Err() == nil || len(imageViewerTestStandbys(b)) != 0 {
		t.Fatal("promotion kept a skipped standby")
	}
	deadline := time.Now().Add(20 * time.Second)
	for b.GetImageViewerSnapshot(opened.SessionID).State != "preview" {
		if time.Now().After(deadline) {
			t.Fatal("promoted standby did not progress once the skipped ones stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// New standbys decode beside the current image in the free lane, survive
	// a reorder, and the ones after a promoted standby stay queued.
	b.PrefetchImageViewer([]string{paths[0], paths[1]})
	later := imageViewerTestStandbys(b)
	b.PrefetchImageViewer([]string{paths[1], paths[0]})
	b.PrefetchImageViewer([]string{paths[0], paths[1]})
	if again := imageViewerTestStandbys(b); len(later) != 2 || len(again) != 2 || again[0] != later[0] || again[1] != later[1] {
		t.Fatal("reordering restarted kept standbys")
	}
	awaitImageViewerSessionState(t, b, later[0], "preview")
	if !waiting(later[1]) {
		t.Fatal("a standby started while the current image and a nearer standby held every lane")
	}
	promoted := b.OpenImageViewer(paths[0])
	if promoted.SessionID != later[0].id {
		t.Fatalf("open did not promote the standby: %#v", promoted)
	}
	if rest := imageViewerTestStandbys(b); len(rest) != 1 || rest[0] != later[1] {
		t.Fatal("promotion dropped the standby queued after it")
	}
	// The replaced current image releases its lane to the queued standby.
	awaitImageViewerSessionState(t, b, later[1], "preview")
	standbys = append(standbys, queued)
	standbys = append(standbys, later...)
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	for _, standby := range standbys {
		if standby.root == "" {
			continue
		}
		if _, err := os.Stat(standby.root); !os.IsNotExist(err) {
			t.Fatalf("standby cache remains: %v", err)
		}
	}
}

func TestImageViewerNativeTiledFormats(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	dir := t.TempDir()
	b := imageViewerTestBrowser(t)
	handler := b.ImageViewerAssetMiddleware(http.NotFoundHandler())
	read := func(url, contentType string) image.Image {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", url, nil))
		if response.Code != 200 || response.Header().Get("Content-Type") != contentType {
			t.Fatalf("asset %s: %d %s", url, response.Code, response.Header().Get("Content-Type"))
		}
		im, _, err := image.Decode(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	for _, tc := range []struct {
		alpha               uint8
		format, contentType string
	}{{255, "jpg", "image/jpeg"}, {128, "png", "image/png"}} {
		path := filepath.Join(dir, tc.format+".png")
		imageViewerTestSizedPNG(t, path, 5000, 400, tc.alpha)
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" || ready.Format != tc.format || ready.MaxLevel != 13 || ready.PreviewLevel != 12 || ready.TileBaseURL == "" {
			t.Fatalf("decode: %#v", ready)
		}
		// The preview is exactly pyramid level 12, half the source size.
		if preview := read(ready.PreviewURL, tc.contentType); preview.Bounds().Dx() != 2500 || preview.Bounds().Dy() != 200 {
			t.Fatalf("preview bounds %v", preview.Bounds())
		}
		tile := read(ready.TileBaseURL+"13/9_0."+tc.format, tc.contentType)
		if tile.Bounds().Dx() > 514 || tile.Bounds().Dy() != 400 {
			t.Fatalf("tile bounds %v", tile.Bounds())
		}
		if _, _, _, a := tile.At(10, 10).RGBA(); a>>8 != uint32(tc.alpha) {
			t.Fatalf("tile alpha = %d, want %d", a>>8, tc.alpha)
		}
	}
}

func TestImageViewerSourcesRemoteAndArchive(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	root := t.TempDir()
	imagePath := filepath.Join(root, "image.png")
	data := imageViewerTestPNG(t, imagePath)
	b := imageViewerTestBrowser(t)
	archivePath := filepath.Join(root, "images.zip")
	createZipWithBytes(t, archivePath, map[string][]byte{"inside.png": data})
	opened := b.OpenArchiveBrowseSession(archivePath)
	if opened.Error != "" {
		t.Fatal(opened.Error)
	}
	entry := entryByName(t, archiveDirectoryListingForTest(t, b, opened.Path, VirtualResultSort{}), "inside.png")
	imageSession := awaitImageViewer(t, b, b.OpenImageViewer(entry.Path).SessionID)
	if imageSession.State != "ready" {
		t.Fatal(imageSession)
	}
	if err := b.CloseArchiveBrowseSession(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	// The owned decoded image survives closing the source archive browser.
	response := httptest.NewRecorder()
	b.ImageViewerAssetMiddleware(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", imageSession.PreviewURL, nil))
	if response.Code != 200 {
		t.Fatal(response.Code)
	}
	b.remoteDialer = NewLocalRemoteDialer(root)
	remote := b.OpenSFTPSession(context.Background(), testSFTPProfile(), SFTPSecrets{Password: "secret"}, SFTPConnectRequest{})
	if remote.Error != "" {
		t.Fatal(remote.Error)
	}
	remotePath := encodeRemotePath(remote.Session.SessionID, "/image.png")
	source, err := b.openImageViewerSource(context.Background(), remotePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(imagePath, 3); err != nil {
		t.Fatal(err)
	}
	if err := source.revalidate(); err == nil {
		t.Fatal("remote source mutation was missed")
	}
	_ = source.close()
	mustWriteFile(t, imagePath, data)
	imageSession = awaitImageViewer(t, b, b.OpenImageViewer(remotePath).SessionID)
	if imageSession.State != "ready" {
		t.Fatal(imageSession)
	}
	if result := b.DisconnectSFTPSession(remote.Session.SessionID); result.Error != "" {
		t.Fatal(result.Error)
	}
	if current := b.GetImageViewerSnapshot(imageSession.SessionID); current.State != "ready" {
		t.Fatal("staged image was invalidated by disconnect")
	}
	failed := awaitImageViewer(t, b, b.OpenImageViewer(remotePath).SessionID)
	if failed.State != "error" {
		t.Fatal("disconnected source accepted")
	}
}

func TestImageViewerExactCleanupDiskBudgetAndSourceIdentity(t *testing.T) {
	root := t.TempDir()
	owned := filepath.Join(root, "owned")
	if err := os.Mkdir(owned, 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	mustWriteFile(t, outside, []byte("preserve"))
	if err := os.Symlink(outside, filepath.Join(owned, "link")); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(owned, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(imageViewerDiskBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if err = imageViewerCheckDisk(owned); err == nil {
		t.Fatal("disk budget not enforced")
	}
	if err = removeImageViewerRoot(owned); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(outside)
	if err != nil || string(after) != "preserve" {
		t.Fatal("cleanup followed a symlink")
	}
	info, err := os.Stat(outside)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(root, "other")
	mustWriteFile(t, replacement, []byte("preserve"))
	if err = os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(replacement)
	if err != nil {
		t.Fatal(err)
	}
	if err = imageViewerSameSource(info, other, true); err == nil {
		t.Fatal("local replacement identity missed")
	}
	if err = imageViewerSameSource(info, other, false); err != nil {
		t.Fatalf("remote metadata revalidation: %v", err)
	}
}

func TestImageViewerStorageAdmission(t *testing.T) {
	if validateImageViewerStorage(100000, 10000, 3, 3<<20) != nil {
		t.Fatal("8-bit RGB panorama should fit")
	}
	if validateImageViewerStorage(100000, 10000, 8, 3<<20) == nil {
		t.Fatal("16-bit RGBA spool should exceed budget")
	}
}

func TestImageViewerDecoderArgumentBoundary(t *testing.T) {
	for _, args := range [][]string{nil, {"not-helper"}} {
		if handled, err := RunImageViewerDecoder(args); handled || err != nil {
			t.Fatal(handled, err)
		}
	}
	for _, args := range [][]string{{imageViewerHelperFlag}, {imageViewerHelperFlag, "lib", "relative"}, {imageViewerHelperFlag, "lib", "/x/source", "/x", "pngload"}} {
		if handled, err := RunImageViewerDecoder(args); !handled || err == nil {
			t.Fatal(handled, err)
		}
	}
	for input, want := range map[string]string{"": "", "pngload\n": "pngload", "magickload\n": "!", "pngload": "!", strings.Repeat("x", 80) + "\n": "!"} {
		loader, err := readImageViewerLoader(strings.NewReader(input))
		if want == "!" && err == nil || want != "!" && (err != nil || loader != want) {
			t.Fatalf("%q: %q %v", input, loader, err)
		}
	}
}

func TestImageViewerKeepsWarmDecoderOnlyWhileOpen(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	dir := t.TempDir()
	first, next := filepath.Join(dir, "first.png"), filepath.Join(dir, "next.png")
	imageViewerTestPNG(t, first)
	imageViewerTestPNG(t, next)
	b := imageViewerTestBrowser(t)
	spare := func() *imageViewerDecoder {
		deadline := time.Now().Add(10 * time.Second)
		for {
			b.imageViewerMutex.Lock()
			spare, warming := b.imageViewerSpare, b.imageViewerWarming
			b.imageViewerMutex.Unlock()
			if spare != nil && !warming || time.Now().After(deadline) {
				return spare
			}
			time.Sleep(time.Millisecond)
		}
	}
	b.PrefetchImageViewer([]string{first})
	awaitImageViewerSessionState(t, b, imageViewerTestStandbys(b)[0], "ready")
	b.imageViewerMutex.Lock()
	closedSpare := b.imageViewerSpare
	b.imageViewerMutex.Unlock()
	if closedSpare != nil {
		t.Fatal("decoder warmed while the viewer was closed")
	}
	b.CancelImageViewerPrefetch()
	if ready := awaitImageViewer(t, b, b.OpenImageViewer(first).SessionID); ready.State != "ready" {
		t.Fatal(ready)
	}
	warm := spare()
	if warm == nil {
		t.Fatal("open viewer kept no warm decoder")
	}
	opened := b.OpenImageViewer(next)
	if ready := awaitImageViewer(t, b, opened.SessionID); ready.State != "ready" {
		t.Fatal(ready)
	}
	b.imageViewerMutex.Lock()
	root := b.imageViewerCurrent.root
	b.imageViewerMutex.Unlock()
	if root != warm.root {
		t.Fatal("next image did not use the warm decoder")
	}
	replacement := spare()
	if replacement == nil || replacement == warm {
		t.Fatal("taken spare was not replaced")
	}
	if err := b.CloseImageViewer(opened.SessionID); err != nil {
		t.Fatal(err)
	}
	b.imageViewerMutex.Lock()
	left := b.imageViewerSpare
	b.imageViewerMutex.Unlock()
	if left != nil {
		t.Fatal("closed viewer kept a warm decoder")
	}
	// Close waits for the discarded spare to be reaped and its root removed.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if replacement.cmd.ProcessState == nil {
		t.Fatal("discarded spare was not reaped")
	}
	if _, err := os.Stat(replacement.root); !os.IsNotExist(err) {
		t.Fatalf("spare root remains: %v", err)
	}
}

func TestImageViewerCancelsAndWaitsForStalledDecoder(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	path := filepath.Join(t.TempDir(), "image.png")
	imageViewerTestPNG(t, path)
	b := imageViewerTestBrowser(t)
	b.imageViewerCommand = func(ctx context.Context, args ...string) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestImageViewerDecoderProcess$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "RIZEK_IMAGE_TEST_BLOCK=1")
		return cmd, nil
	}
	opened := b.OpenImageViewer(path)
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for b.GetImageViewerSnapshot(opened.SessionID).State != "preview" {
		select {
		case <-deadline.C:
			t.Fatal("helper did not start")
		case <-ticker.C:
		}
	}
	finished := make(chan error, 1)
	go func() { finished <- b.CloseImageViewer(opened.SessionID) }()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-deadline.C:
		t.Fatal("Close did not terminate and wait for decoder")
	}
}

type imageViewerBlockingWriter struct {
	header           http.Header
	started, release chan struct{}
	once             sync.Once
}

func (w *imageViewerBlockingWriter) Header() http.Header { return w.header }
func (w *imageViewerBlockingWriter) WriteHeader(int)     {}
func (w *imageViewerBlockingWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return len(p), nil
}
func TestImageViewerCloseWaitsForClaimedAssetReader(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS image decoder")
	}
	path := filepath.Join(t.TempDir(), "image.png")
	imageViewerTestPNG(t, path)
	b := imageViewerTestBrowser(t)
	ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
	if ready.State != "ready" {
		t.Fatal(ready)
	}
	b.imageViewerMutex.Lock()
	session := b.imageViewerCurrent
	root := session.root
	b.imageViewerMutex.Unlock()
	writer := &imageViewerBlockingWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
	handlerDone := make(chan struct{})
	go func() {
		defer close(handlerDone)
		b.ImageViewerAssetMiddleware(http.NotFoundHandler()).ServeHTTP(writer, httptest.NewRequest("GET", ready.PreviewURL, nil))
	}()
	<-writer.started
	finished := make(chan error, 1)
	go func() { finished <- b.CloseImageViewer(ready.SessionID) }()
	<-session.ctx.Done()
	select {
	case <-finished:
		t.Fatal("Close returned while an asset reader was active")
	default:
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("owned cache removed under active reader")
	}
	close(writer.release)
	<-handlerDone
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("cache was not released after reader")
	}
}
