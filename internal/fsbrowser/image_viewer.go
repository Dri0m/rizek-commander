package fsbrowser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dri0m/rizek-commander/internal/streamcopy"
)

const imageViewerAssetPrefix = "/__rizek/images/v1/"

type ImageViewerSnapshot struct {
	SessionID    string `json:"sessionId"`
	State        string `json:"state"`
	Name         string `json:"name"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	TileSize     int    `json:"tileSize"`
	MaxLevel     int    `json:"maxLevel"`
	PreviewURL   string `json:"previewUrl"`
	TileBaseURL  string `json:"tileBaseUrl"`
	PreviewLevel int    `json:"previewLevel"` // pyramid level the preview reproduces
	Format       string `json:"format"`       // preview and tile extension: jpg, or png for alpha
	AnimationURL string `json:"animationUrl"`
	VideoURL     string `json:"videoUrl,omitempty"`
	Error        string `json:"error"`
}

type imageViewerSession struct {
	id       string
	path     string
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	started  chan struct{} // closed once the session holds decode lanes or stops
	after    <-chan struct{}
	readers  sync.WaitGroup
	root     string
	snapshot ImageViewerSnapshot // guarded by Browser.imageViewerMutex
	// unchanged rechecks a staged local source before standby promotion.
	unchanged func() error // guarded by Browser.imageViewerMutex
}

// imageViewerMaxStandby bounds prefetched images beside the current one.
const imageViewerMaxStandby = 4

// JPEG decoding is single-threaded, so standbys decode beside the current
// image. Each decoder has its own memory and disk budget, and source size is
// the only cost known before decoding, so a large source takes every lane.
var imageViewerLaneCount = max(1, min(3, runtime.NumCPU()/2))

const imageViewerLaneSourceBytes = int64(64 << 20)

type imageViewerLanes struct {
	mutex   sync.Mutex
	free    int
	changed chan struct{} // closed and replaced on every release
}

func (l *imageViewerLanes) acquire(ctx context.Context, lanes int) error {
	for {
		l.mutex.Lock()
		if l.changed == nil {
			l.free, l.changed = imageViewerLaneCount, make(chan struct{})
		}
		if l.free >= lanes {
			l.free -= lanes
			l.mutex.Unlock()
			return nil
		}
		changed := l.changed
		l.mutex.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (l *imageViewerLanes) release(lanes int) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	l.free += lanes
	close(l.changed)
	l.changed = make(chan struct{})
}

// takeImageViewerDecoder returns the warm spare, or starts a decoder when none
// is ready, and replaces the spare in the background.
func (b *Browser) takeImageViewerDecoder() (*imageViewerDecoder, error) {
	b.imageViewerMutex.Lock()
	decoder := b.imageViewerSpare
	b.imageViewerSpare = nil
	b.warmImageViewerDecoderLocked()
	b.imageViewerMutex.Unlock()
	if decoder != nil {
		return decoder, nil
	}
	return b.startImageViewerDecoder()
}

// warmImageViewerDecoderLocked requires imageViewerMutex and that Close has
// not started waiting, which every caller's own session or open check ensures.
func (b *Browser) warmImageViewerDecoderLocked() {
	b.imageViewerWG.Add(1)
	go func() {
		defer b.imageViewerWG.Done()
		b.warmImageViewerDecoder()
	}()
}

// warmImageViewerDecoder keeps one started decoder while the viewer is open,
// so the next image skips process start and libvips initialization. An idle
// spare costs a few MiB and no CPU, so none is kept while the viewer is closed.
func (b *Browser) warmImageViewerDecoder() {
	b.imageViewerMutex.Lock()
	wanted := b.imageViewerCurrent != nil && !b.imageViewerClosing && b.imageViewerSpare == nil && !b.imageViewerWarming
	b.imageViewerWarming = wanted
	b.imageViewerMutex.Unlock()
	if !wanted {
		return
	}
	decoder, err := b.startImageViewerDecoder()
	b.imageViewerMutex.Lock()
	b.imageViewerWarming = false
	if err == nil && b.imageViewerCurrent != nil && !b.imageViewerClosing && b.imageViewerSpare == nil {
		b.imageViewerSpare, decoder = decoder, nil
	}
	b.imageViewerMutex.Unlock()
	if decoder != nil {
		decoder.remove()
	}
}

// discardImageViewerSpareLocked requires imageViewerMutex.
func (b *Browser) discardImageViewerSpareLocked() {
	spare := b.imageViewerSpare
	if spare == nil {
		return
	}
	b.imageViewerSpare = nil
	b.imageViewerWG.Add(1)
	go func() {
		defer b.imageViewerWG.Done()
		spare.remove()
	}()
}

func (b *Browser) OpenImageViewer(path string) ImageViewerSnapshot {
	// Recheck a staged local standby outside the mutex; Lstat may block on a mount.
	b.imageViewerMutex.Lock()
	var checked *imageViewerSession
	unchanged := func() error { return nil }
	for _, standby := range b.imageViewerStandby {
		if standby.path == path {
			checked = standby
			if standby.unchanged != nil {
				unchanged = standby.unchanged
			}
		}
	}
	b.imageViewerMutex.Unlock()
	fresh := unchanged() == nil
	b.imageViewerMutex.Lock()
	defer b.imageViewerMutex.Unlock()
	if b.imageViewerClosing {
		return ImageViewerSnapshot{State: "error", Error: "Image viewer is closing"}
	}
	if b.imageViewerCurrent != nil {
		b.imageViewerCurrent.cancel()
	}
	// A matching standby is promoted and later standbys stay queued behind it.
	// Skipped earlier standbys would delay it, and any other open is a jump.
	for i, standby := range b.imageViewerStandby {
		if fresh && standby == checked && standby.ctx.Err() == nil && standby.snapshot.State != "error" {
			for _, skipped := range b.imageViewerStandby[:i] {
				skipped.cancel()
			}
			b.imageViewerStandby = slices.Clone(b.imageViewerStandby[i+1:])
			b.imageViewerCurrent = standby
			b.warmImageViewerDecoderLocked()
			return standby.snapshot
		}
	}
	b.cancelImageViewerStandbyLocked()
	session, err := b.startImageViewerLocked(path, nil)
	if err != nil {
		b.imageViewerCurrent = nil
		b.discardImageViewerSpareLocked()
		return ImageViewerSnapshot{State: "error", Error: err.Error()}
	}
	b.imageViewerCurrent = session
	b.warmImageViewerDecoderLocked()
	return session.snapshot
}

// PrefetchImageViewer keeps standby sessions for exactly these likely-next
// images, nearest first, so OpenImageViewer can promote one on an exact path
// match. Each standby waits for decode lanes only after the current image and
// the previous standby hold theirs. Videos and the current image are never
// prefetched.
func (b *Browser) PrefetchImageViewer(paths []string) {
	b.imageViewerMutex.Lock()
	defer b.imageViewerMutex.Unlock()
	if b.imageViewerClosing {
		return
	}
	wanted := make([]string, 0, imageViewerMaxStandby)
	for _, path := range paths {
		if len(wanted) == imageViewerMaxStandby {
			break
		}
		if videoViewerContentType(path) != "" || slices.Contains(wanted, path) {
			continue
		}
		if current := b.imageViewerCurrent; current != nil && current.path == path && current.ctx.Err() == nil {
			continue
		}
		wanted = append(wanted, path)
	}
	kept := make(map[string]*imageViewerSession, len(b.imageViewerStandby))
	for _, standby := range b.imageViewerStandby {
		if slices.Contains(wanted, standby.path) && standby.ctx.Err() == nil {
			kept[standby.path] = standby
		} else {
			standby.cancel()
		}
	}
	b.imageViewerStandby = b.imageViewerStandby[:0]
	// Standbys never take decode lanes ahead of the image being viewed.
	var after <-chan struct{}
	if current := b.imageViewerCurrent; current != nil {
		after = current.started
	}
	for _, path := range wanted {
		session := kept[path]
		if session == nil {
			var err error
			if session, err = b.startImageViewerLocked(path, after); err != nil {
				continue
			}
		}
		b.imageViewerStandby = append(b.imageViewerStandby, session)
		after = session.started
	}
}

func (b *Browser) CancelImageViewerPrefetch() {
	b.imageViewerMutex.Lock()
	defer b.imageViewerMutex.Unlock()
	b.cancelImageViewerStandbyLocked()
}

// cancelImageViewerStandbyLocked requires imageViewerMutex.
func (b *Browser) cancelImageViewerStandbyLocked() {
	for _, standby := range b.imageViewerStandby {
		standby.cancel()
	}
	b.imageViewerStandby = nil
}

// startImageViewerLocked requires imageViewerMutex. A non-nil after delays
// decoding until that earlier session holds its lanes or stops.
func (b *Browser) startImageViewerLocked(path string, after <-chan struct{}) (*imageViewerSession, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, errors.New("Could not create image viewer session")
	}
	ctx, cancel := context.WithCancel(context.Background())
	id := hex.EncodeToString(idBytes)
	session := &imageViewerSession{
		id: id, path: path, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		started: make(chan struct{}), after: after,
		snapshot: ImageViewerSnapshot{SessionID: id, State: "loading", Name: filepath.Base(path), TileSize: imageViewerTileSize},
	}
	b.imageViewerWG.Add(1)
	go b.runImageViewer(session, path)
	return session, nil
}

func (b *Browser) GetImageViewerSnapshot(id string) ImageViewerSnapshot {
	b.imageViewerMutex.Lock()
	defer b.imageViewerMutex.Unlock()
	if session := b.imageViewerCurrent; session != nil && session.id == id && session.ctx.Err() == nil {
		return session.snapshot
	}
	return ImageViewerSnapshot{SessionID: id, State: "error", Error: "Image viewer session is closed"}
}

func (b *Browser) CloseImageViewer(id string) error {
	b.imageViewerMutex.Lock()
	session := b.imageViewerCurrent
	if session == nil || session.id != id {
		b.imageViewerMutex.Unlock()
		return nil
	}
	b.imageViewerCurrent = nil
	session.cancel()
	b.discardImageViewerSpareLocked()
	b.imageViewerMutex.Unlock()
	<-session.done
	return nil
}

func (b *Browser) cancelImageViewers() {
	b.imageViewerMutex.Lock()
	b.imageViewerClosing = true
	if b.imageViewerCurrent != nil {
		b.imageViewerCurrent.cancel()
		b.imageViewerCurrent = nil
	}
	b.cancelImageViewerStandbyLocked()
	b.discardImageViewerSpareLocked()
	b.imageViewerMutex.Unlock()
}

func (b *Browser) runImageViewer(session *imageViewerSession, path string) {
	defer b.imageViewerWG.Done()
	defer close(session.done)
	markStarted := sync.OnceFunc(func() { close(session.started) })
	defer markStarted()
	if contentType := videoViewerContentType(path); contentType != "" {
		// A video decodes nothing here, so neighbours may prefetch right away.
		markStarted()
		if err := b.runLocalVideoViewer(session, path, contentType); err != nil && session.ctx.Err() == nil {
			b.imageViewerMutex.Lock()
			session.snapshot.State = "error"
			session.snapshot.Error = err.Error()
			session.snapshot.VideoURL = ""
			b.imageViewerMutex.Unlock()
		}
		return
	}
	if session.after != nil {
		select {
		case <-session.after:
		case <-session.ctx.Done():
			return
		}
	}
	err := b.prepareImageViewer(session, path, markStarted)
	markStarted()
	if err != nil && session.ctx.Err() == nil {
		b.imageViewerMutex.Lock()
		session.snapshot.State = "error"
		session.snapshot.Error = err.Error()
		session.snapshot.PreviewURL = ""
		session.snapshot.TileBaseURL = ""
		session.snapshot.AnimationURL = ""
		b.imageViewerMutex.Unlock()
	}
	if err == nil {
		<-session.ctx.Done()
	}
	// No new reader can enter after cancellation or a terminal error.
	session.readers.Wait()
	b.imageViewerMutex.Lock()
	root := session.root
	b.imageViewerMutex.Unlock()
	if root != "" {
		_ = removeImageViewerRoot(root)
	}
}

// prepareImageViewer calls started once it holds decode lanes.
func (b *Browser) prepareImageViewer(session *imageViewerSession, path string, started func()) error {
	if err := session.ctx.Err(); err != nil {
		return err
	}
	source, err := b.openImageViewerSource(session.ctx, path)
	if err != nil {
		return err
	}
	defer source.close()
	limit := imageViewerSourceBytes
	if IsArchivePath(path) {
		limit = min(limit, b.currentArchiveTemporaryPreferences().ViewerMaxEntryBytes)
	}
	if source.size < 0 || source.size > limit {
		return errors.New("Image exceeds the source temporary storage limit")
	}
	lanes := 1
	if source.size > imageViewerLaneSourceBytes {
		lanes = imageViewerLaneCount
	}
	if err := b.imageViewerLanes.acquire(session.ctx, lanes); err != nil {
		return err
	}
	defer b.imageViewerLanes.release(lanes)
	started()
	decoder, err := b.takeImageViewerDecoder()
	if err != nil {
		return err
	}
	defer decoder.abort()
	root := decoder.root
	b.imageViewerMutex.Lock()
	session.root = root
	b.imageViewerMutex.Unlock()
	file, err := os.OpenFile(filepath.Join(root, "source"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("stage image: %w", err)
	}
	stop := context.AfterFunc(session.ctx, func() { _ = source.close() })
	written, copyErr := streamcopy.Copy(session.ctx, file, io.LimitReader(source.reader, limit+1), streamcopy.Options{BufferSize: 256 * 1024})
	stop()
	closeErr := file.Close()
	if copyErr != nil {
		return fmt.Errorf("read image: %w", redactRemoteError(copyErr))
	}
	if closeErr != nil {
		return fmt.Errorf("stage image: %w", closeErr)
	}
	if written != source.size || written > limit {
		return errors.New("Image source changed during loading or exceeded its size limit")
	}
	if err := source.revalidate(); err != nil {
		return err
	}
	if !IsRemotePath(path) && !IsArchivePath(path) {
		b.imageViewerMutex.Lock()
		session.unchanged = source.revalidate
		b.imageViewerMutex.Unlock()
	}
	// Nothing after staging needs the remote file or archive lease.
	if err := source.close(); err != nil {
		return fmt.Errorf("close image source: %w", redactRemoteError(err))
	}
	staged, err := os.Open(filepath.Join(root, "source"))
	if err != nil {
		return err
	}
	header := make([]byte, 64)
	n, readErr := staged.Read(header)
	_ = staged.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return readErr
	}
	loader, err := imageViewerLoader(source.name, header[:n])
	if err != nil {
		return err
	}
	if loader == "gifload" && written > 64<<20 {
		return errors.New("Animated image exceeds the 64 MiB source limit")
	}
	b.imageViewerMutex.Lock()
	session.snapshot.Name = source.name
	b.imageViewerMutex.Unlock()
	return b.decodeImageViewer(session.ctx, decoder, loader, func(update imageViewerDecodeUpdate) error {
		b.imageViewerMutex.Lock()
		defer b.imageViewerMutex.Unlock()
		if err := session.ctx.Err(); err != nil {
			return err
		}
		snapshot := &session.snapshot
		snapshot.Width, snapshot.Height = update.Width, update.Height
		snapshot.MaxLevel = imageViewerMaxLevel(update.Width, update.Height)
		snapshot.State = "preview"
		base := imageViewerAssetPrefix + session.id + "/"
		if update.Animation {
			snapshot.AnimationURL = base + "animation.gif"
		} else {
			snapshot.Format = imageViewerFormat(update.Alpha)
			snapshot.PreviewLevel = imageViewerPreviewLevel(update.Width, update.Height)
			snapshot.PreviewURL = base + "preview." + snapshot.Format
		}
		if update.Ready {
			snapshot.State = "ready"
			// The decoder writes tiles only for levels finer than the preview.
			if !update.Animation && snapshot.PreviewLevel < snapshot.MaxLevel {
				snapshot.TileBaseURL = base + "tiles/"
			}
		}
		return nil
	})
}

type imageViewerSource struct {
	reader     io.ReadCloser
	name       string
	size       int64
	revalidate func() error
	close      func() error
}

func (b *Browser) openImageViewerSource(ctx context.Context, path string) (imageViewerSource, error) {
	if IsArchivePath(path) {
		session, node, release, found := b.leaseArchiveBrowseEntry(path)
		if !found {
			return imageViewerSource{}, errors.New("Archive image is no longer available")
		}
		if node.Kind != FileKindRegular || node.Size > b.currentArchiveTemporaryPreferences().ViewerMaxEntryBytes {
			_ = release()
			return imageViewerSource{}, errors.New("Archive image is not a regular file or exceeds the viewer size limit")
		}
		reader, err := b.openArchiveEntryReaderForNodeContext(ctx, session, node)
		if err != nil {
			_ = release()
			return imageViewerSource{}, redactRemoteError(err)
		}
		var once sync.Once
		var closeErr error
		return imageViewerSource{reader: reader, name: node.Name, size: node.Size,
			revalidate: func() error { return ctx.Err() },
			close:      func() error { once.Do(func() { closeErr = errors.Join(reader.Close(), release()) }); return closeErr },
		}, nil
	}
	if IsRemotePath(path) {
		session, remotePath, err := b.resolveRemotePath(path)
		if err != nil {
			return imageViewerSource{}, redactRemoteError(err)
		}
		info, err := session.Lstat(ctx, remotePath)
		if err != nil {
			return imageViewerSource{}, redactRemoteError(err)
		}
		if !info.Mode().IsRegular() {
			return imageViewerSource{}, errors.New("Image source must be a regular file, not a link")
		}
		reader, err := session.Open(ctx, remotePath)
		if err != nil {
			return imageViewerSource{}, redactRemoteError(err)
		}
		var once sync.Once
		var closeErr error
		return imageViewerSource{reader: reader, name: info.Name(), size: info.Size(),
			revalidate: func() error {
				current, err := session.Lstat(ctx, remotePath)
				if err != nil {
					return redactRemoteError(err)
				}
				return imageViewerSameSource(info, current, false)
			},
			close: func() error { once.Do(func() { closeErr = reader.Close() }); return closeErr },
		}, nil
	}
	clean, err := cleanAbsolutePath(path)
	if err != nil {
		return imageViewerSource{}, err
	}
	info, err := b.fileOpsPolicy.Lstat(clean)
	if err != nil {
		return imageViewerSource{}, err
	}
	if !info.Mode().IsRegular() {
		return imageViewerSource{}, errors.New("Image source must be a regular file, not a link")
	}
	file, err := b.fileOpsPolicy.Open(clean)
	if err != nil {
		return imageViewerSource{}, err
	}
	opened, err := file.Stat()
	if err == nil {
		err = imageViewerSameSource(info, opened, true)
	}
	if err != nil {
		_ = file.Close()
		return imageViewerSource{}, err
	}
	var once sync.Once
	var closeErr error
	return imageViewerSource{reader: file, name: info.Name(), size: info.Size(),
		revalidate: func() error {
			current, err := b.fileOpsPolicy.Lstat(clean)
			if err != nil {
				return err
			}
			return imageViewerSameSource(info, current, true)
		},
		close: func() error { once.Do(func() { closeErr = file.Close() }); return closeErr },
	}, nil
}

func imageViewerSameSource(before, after os.FileInfo, local bool) error {
	if !after.Mode().IsRegular() || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || local && !os.SameFile(before, after) {
		return errors.New("Image source changed during loading")
	}
	return nil
}

func (b *Browser) ImageViewerAssetMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, imageViewerAssetPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, imageViewerAssetPrefix), "/")
		b.imageViewerMutex.Lock()
		session := b.imageViewerCurrent
		if session == nil || len(parts) < 2 || parts[0] != session.id || session.ctx.Err() != nil || session.snapshot.State == "error" {
			b.imageViewerMutex.Unlock()
			http.NotFound(w, r)
			return
		}
		asset, contentType := imageViewerAsset(session.snapshot, parts[1:])
		if asset == "" {
			b.imageViewerMutex.Unlock()
			http.NotFound(w, r)
			return
		}
		session.readers.Add(1)
		root := session.root
		b.imageViewerMutex.Unlock()
		defer session.readers.Done()
		file, err := os.Open(filepath.Join(root, asset))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		stop := context.AfterFunc(session.ctx, func() { _ = file.Close() })
		defer stop()
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Second))
		http.ServeContent(w, r, filepath.Base(asset), time.Time{}, file)
	})
}

func imageViewerFormat(alpha bool) string {
	if alpha {
		return "png"
	}
	return "jpg"
}

func imageViewerAsset(snapshot ImageViewerSnapshot, parts []string) (string, string) {
	contentType := "image/png"
	if snapshot.Format == "jpg" {
		contentType = "image/jpeg"
	}
	if len(parts) == 1 {
		if parts[0] == "preview."+snapshot.Format && snapshot.PreviewURL != "" {
			return parts[0], contentType
		}
		if parts[0] == "animation.gif" && snapshot.AnimationURL != "" {
			return "source", "image/gif"
		}
	}
	if len(parts) != 3 || parts[0] != "tiles" || snapshot.TileBaseURL == "" {
		return "", ""
	}
	level, err := strconv.Atoi(parts[1])
	if err != nil || level < 0 || level > snapshot.MaxLevel || strconv.Itoa(level) != parts[1] {
		return "", ""
	}
	var x, y int
	tile := "%d_%d." + snapshot.Format
	if _, err := fmt.Sscanf(parts[2], tile, &x, &y); err != nil || fmt.Sprintf(tile, x, y) != parts[2] || x < 0 || y < 0 {
		return "", ""
	}
	factor := 1 << (snapshot.MaxLevel - level)
	width, height := (snapshot.Width+factor-1)/factor, (snapshot.Height+factor-1)/factor
	if x >= (width+imageViewerTileSize-1)/imageViewerTileSize || y >= (height+imageViewerTileSize-1)/imageViewerTileSize {
		return "", ""
	}
	return filepath.Join("tiles_files", parts[1], parts[2]), contentType
}
