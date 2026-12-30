package fsbrowser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	imageViewerHelperFlag      = "--rizek-image-decode"
	imageViewerSourceBytes     = int64(4 << 30)
	imageViewerDiskBytes       = int64(8 << 30)
	imageViewerMemoryBytes     = uint64(1536 << 20)
	imageViewerAnimationPixels = int64(32 << 20)
	imageViewerTileSize        = 512
	// imageViewerPreviewSize bounds the preview's longer side. The preview is
	// a whole pyramid level, so fitted views of large photos need no tiles.
	imageViewerPreviewSize = 4096
)

type imageViewerDecodeUpdate struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Animation bool `json:"animation"`
	Alpha     bool `json:"alpha"`
	Ready     bool `json:"ready"`
}

func imageViewerMaxLevel(width, height int) int {
	return bits.Len(uint(max(width, height) - 1))
}

// imageViewerPreviewLevel is the finest pyramid level within the preview size.
func imageViewerPreviewLevel(width, height int) int {
	level := imageViewerMaxLevel(width, height)
	for shift := 0; (max(width, height)-1)>>shift+1 > imageViewerPreviewSize; shift++ {
		level--
	}
	return level
}

type imageViewerCommand func(context.Context, ...string) (*exec.Cmd, error)

func defaultImageViewerCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, executable, args...), nil
}

// RunImageViewerDecoder is handled before Wails starts. Native decoding runs in
// a disposable child of the app so Close can kill and wait for every decoder.
// The child initializes libvips first, then reads the loader of its staged
// root/source from stdin, so it can start before the image is chosen.
func RunImageViewerDecoder(args []string) (bool, error) {
	if len(args) == 0 || args[0] != imageViewerHelperFlag {
		return false, nil
	}
	if len(args) != 3 {
		return true, errors.New("invalid image decoder arguments")
	}
	library, root := args[1], args[2]
	if !filepath.IsAbs(root) {
		return true, errors.New("invalid image decoder source")
	}
	// libvips temporary random-access storage belongs to this one session.
	if err := os.Setenv("TMPDIR", root); err != nil {
		return true, err
	}
	if err := os.Setenv("VIPS_DISC_THRESHOLD", "64m"); err != nil {
		return true, err
	}
	return true, runImageViewerNative(library, root, os.Stdin, os.Stdout)
}

// readImageViewerLoader returns "" when the parent discards an unused decoder.
func readImageViewerLoader(input io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(input, 64)).ReadString('\n')
	if line == "" && errors.Is(err, io.EOF) {
		return "", nil
	}
	if loader := strings.TrimSuffix(line, "\n"); err == nil && imageViewerLoaderAllowed(loader) {
		return loader, nil
	}
	return "", errors.New("invalid image decoder source")
}

func imageViewerLoaderAllowed(loader string) bool {
	switch loader {
	case "jpegload", "pngload", "gifload", "tiffload", "jxlload", "dcrawload", "webpload", "heifload":
		return true
	}
	return false
}

func imageViewerLoader(name string, header []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if len(header) >= 4 && (string(header[:4]) == "II*\x00" || string(header[:4]) == "MM\x00*") {
		switch ext {
		case ".arw", ".dng", ".nef", ".nrw", ".cr2", ".orf", ".rw2", ".pef", ".srw":
			return "dcrawload", nil
		}
		return "tiffload", nil
	}
	if len(header) >= 4 && (string(header[:4]) == "II+\x00" || string(header[:4]) == "MM\x00+") {
		return "tiffload", nil
	}
	if len(header) >= 3 && string(header[:3]) == "\xff\xd8\xff" {
		return "jpegload", nil
	}
	if len(header) >= 8 && string(header[:8]) == "\x89PNG\r\n\x1a\n" {
		return "pngload", nil
	}
	if len(header) >= 6 && (string(header[:6]) == "GIF87a" || string(header[:6]) == "GIF89a") {
		return "gifload", nil
	}
	if len(header) >= 12 && string(header[:4]) == "RIFF" && string(header[8:12]) == "WEBP" {
		return "webpload", nil
	}
	if len(header) >= 2 && string(header[:2]) == "\xff\x0a" || len(header) >= 12 && string(header[:12]) == "\x00\x00\x00\x0cJXL \r\n\x87\n" {
		return "jxlload", nil
	}
	if len(header) >= 16 && string(header[4:8]) == "ftyp" {
		for offset := 8; offset+4 <= len(header) && offset < 64; offset += 4 {
			switch string(header[offset : offset+4]) {
			case "heic", "heix", "hevc", "hevx", "mif1", "msf1", "avif", "avis":
				return "heifload", nil
			}
		}
	}
	return "", errors.New("This file is not a supported image")
}

func validateImageViewerDimensions(width, height int, loader string) error {
	if width <= 0 || height <= 0 || width > 1000000 || height > 1000000 {
		return errors.New("Image dimensions are invalid or too large")
	}
	limit := int64(1000000000)
	// These codecs need full native pixel buffers even when the display is tiled.
	if loader == "dcrawload" || loader == "heifload" || loader == "jxlload" || loader == "webpload" {
		limit = 120000000
	}
	if int64(width) > limit/int64(height) {
		return errors.New("Image exceeds the decoder pixel budget")
	}
	return nil
}

func validateImageViewerStorage(width, height, pixelBytes int, sourceBytes int64) error {
	// Random-access loaders can unlink their mapped decompression spool, so a
	// directory walk alone cannot account for its disk use. Reserve an estimate
	// for that spool plus an RGBA pyramid, overlap/PNG overhead and the preview.
	pixels := int64(width) * int64(height)
	estimate := sourceBytes + pixels*int64(pixelBytes) + pixels*11/2 + 32<<20
	if estimate > imageViewerDiskBytes {
		return errors.New("Image needs more than the 8 GiB temporary storage budget")
	}
	return nil
}

// imageViewerDecoder is a started helper waiting for its root/source.
type imageViewerDecoder struct {
	cmd     *exec.Cmd
	root    string
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	stderr  *imageViewerLimitedOutput
	cancel  context.CancelFunc
	once    sync.Once
	waitErr error
}

// startImageViewerDecoder creates the decoder's private root and starts it.
// The caller owns both and must call abort or remove.
func (b *Browser) startImageViewerDecoder() (*imageViewerDecoder, error) {
	library, err := imageViewerLibrary()
	if err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "rizek-image-viewer-*")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	decoder := &imageViewerDecoder{root: root, cancel: cancel, stderr: &imageViewerLimitedOutput{limit: 4096}}
	if err := b.startImageViewerDecoderProcess(ctx, library, decoder); err != nil {
		cancel()
		return nil, errors.Join(err, removeImageViewerRoot(root))
	}
	return decoder, nil
}

func (b *Browser) startImageViewerDecoderProcess(ctx context.Context, library string, decoder *imageViewerDecoder) error {
	factory := b.imageViewerCommand
	if factory == nil {
		factory = defaultImageViewerCommand
	}
	cmd, err := factory(ctx, imageViewerHelperFlag, library, decoder.root)
	if err != nil {
		return err
	}
	cmd.Dir = decoder.root
	cmd.WaitDelay = 2 * time.Second
	cmd.Stderr = decoder.stderr
	if decoder.stdin, err = cmd.StdinPipe(); err != nil {
		return err
	}
	if decoder.stdout, err = cmd.StdoutPipe(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start image decoder: %w", err)
	}
	decoder.cmd = cmd
	return nil
}

// wait must follow every stdout read, as exec.Cmd requires.
func (d *imageViewerDecoder) wait() error {
	d.once.Do(func() { d.waitErr = d.cmd.Wait() })
	return d.waitErr
}

// abort kills and reaps the decoder; it is a no-op after a completed decode.
func (d *imageViewerDecoder) abort() {
	d.cancel()
	_ = d.wait()
}

// remove discards a decoder that never received an image.
func (d *imageViewerDecoder) remove() {
	d.abort()
	_ = removeImageViewerRoot(d.root)
}

// decodeImageViewer sends the staged source's loader and waits for the decoder.
func (b *Browser) decodeImageViewer(ctx context.Context, decoder *imageViewerDecoder, loader string, publish func(imageViewerDecodeUpdate) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, decoder.cancel)
	defer stop()
	cmd, root, stderr, stdout := decoder.cmd, decoder.root, decoder.stderr, decoder.stdout
	// A decoder that already failed reports through stderr and Wait below.
	_, _ = io.WriteString(decoder.stdin, loader+"\n")
	_ = decoder.stdin.Close()
	monitorDone := make(chan struct{})
	monitorResult := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		var ticks int
		for {
			select {
			case <-monitorDone:
				monitorResult <- nil
				return
			case <-ctx.Done():
				monitorResult <- ctx.Err()
				return
			case <-ticker.C:
				if imageViewerProcessMemory(cmd.Process.Pid) > imageViewerMemoryBytes {
					cancel()
					monitorResult <- errors.New("Image decoder exceeded the 1.5 GiB memory footprint budget")
					return
				}
				ticks++
				if ticks%5 == 0 {
					if err := imageViewerCheckDisk(root); err != nil {
						cancel()
						monitorResult <- err
						return
					}
				}
			}
		}
	}()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 8192)
	var readErr error
	var ready imageViewerDecodeUpdate
	for scanner.Scan() {
		var update imageViewerDecodeUpdate
		if err := json.Unmarshal(scanner.Bytes(), &update); err != nil {
			readErr = errors.New("Invalid image decoder response")
			break
		}
		if err := validateImageViewerDimensions(update.Width, update.Height, loader); err != nil {
			readErr = err
			break
		}
		if update.Ready {
			ready = update
			continue
		}
		if err := publish(update); err != nil {
			readErr = err
			break
		}
	}
	if readErr != nil || scanner.Err() != nil {
		cancel()
	}
	waitErr := decoder.wait()
	close(monitorDone)
	if err := <-monitorResult; err != nil {
		return err
	}
	if readErr != nil {
		return readErr
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read image decoder: %w", err)
	}
	if waitErr != nil {
		message := strings.TrimSpace(strings.ReplaceAll(stderr.String(), root, "[image cache]"))
		if message == "" {
			message = waitErr.Error()
		}
		return fmt.Errorf("Image decoding failed: %s", message)
	}
	if !ready.Ready {
		return errors.New("Image decoder exited before completing the image")
	}
	if err := imageViewerCheckDisk(root); err != nil {
		return err
	}
	// Publish completion only after the child and final resource checks succeed.
	return publish(ready)
}

func imageViewerCheckDisk(root string) error {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // libvips unlinks its own temporary decompression files.
		}
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			total += info.Size()
			if total > imageViewerDiskBytes {
				return errors.New("Image exceeded the 8 GiB temporary storage budget")
			}
		}
		return nil
	})
	return err
}

type imageViewerLimitedOutput struct {
	data  []byte
	limit int
}

func (w *imageViewerLimitedOutput) Write(p []byte) (int, error) {
	remaining := max(0, w.limit-len(w.data))
	w.data = append(w.data, p[:min(len(p), remaining)]...)
	return len(p), nil
}
func (w *imageViewerLimitedOutput) String() string { return string(w.data) }

// Remove only the private session's observed entries. Never follow links or
// apply recursive deletion to an image source or an operation destination.
func removeImageViewerRoot(path string) error {
	root, err := os.OpenRoot(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries []string
	err = fs.WalkDir(root.FS(), ".", func(path string, _ fs.DirEntry, err error) error {
		if path != "." && err == nil {
			entries = append(entries, path)
		}
		return err
	})
	for i := len(entries) - 1; i >= 0; i-- {
		err = errors.Join(err, root.Remove(entries[i]))
	}
	err = errors.Join(err, root.Close())
	return errors.Join(err, os.Remove(path))
}

var _ io.Writer = (*imageViewerLimitedOutput)(nil)
