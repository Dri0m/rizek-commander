package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func videoViewerContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	}
	return ""
}

// A session-scoped loopback endpoint gives WebKit a seekable HTTP resource.
// No arbitrary paths are served, and the capability expires with the viewer.
func (b *Browser) runLocalVideoViewer(session *imageViewerSession, path, contentType string) error {
	if IsRemotePath(path) || IsArchivePath(path) || !filepath.IsAbs(path) {
		return errors.New("Video playback requires a local or mounted file")
	}
	source, err := b.openImageViewerSource(session.ctx, path)
	if err != nil {
		return err
	}
	defer source.close()
	file, ok := source.reader.(*os.File)
	if !ok {
		return errors.New("Video source is not a local file")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("start video playback: %w", err)
	}
	defer listener.Close()
	assetPath := "/video/" + session.id
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return session.ctx },
	}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.imageViewerMutex.Lock()
		if session.ctx.Err() != nil || b.imageViewerCurrent != session || r.Host != listener.Addr().String() || r.URL.Path != assetPath || r.URL.RawQuery != "" {
			b.imageViewerMutex.Unlock()
			http.NotFound(w, r)
			return
		}
		session.readers.Add(1)
		b.imageViewerMutex.Unlock()
		defer session.readers.Done()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := source.revalidate(); err != nil {
			http.Error(w, "Video source changed or is unavailable", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		// Each request has its own seek offset; concurrent seeks never race.
		http.ServeContent(w, r, source.name, time.Time{}, io.NewSectionReader(file, 0, source.size))
	})
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	b.imageViewerMutex.Lock()
	session.snapshot.State = "ready"
	session.snapshot.VideoURL = "http://" + listener.Addr().String() + assetPath
	b.imageViewerMutex.Unlock()
	select {
	case <-session.ctx.Done():
		_ = server.Close()
		<-done
	case err = <-done:
		session.cancel()
		_ = server.Close()
	}
	// Closing the source also interrupts reads if a mounted volume disappears.
	_ = source.close()
	session.readers.Wait()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("video playback stopped: %w", err)
	}
	return nil
}
