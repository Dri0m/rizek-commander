package fsbrowser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
)

func (b *Browser) ClearThumbnailCache() error {
	if b == nil || b.fileThumbnailCache == nil {
		return nil
	}
	return b.fileThumbnailCache.clear()
}

const (
	fileThumbnailRepresentationThumbnail  = "thumbnail"
	fileThumbnailRepresentationLowQuality = "low_quality"
)

type fileThumbnailProvider interface {
	FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error)
}

type fileThumbnailData struct {
	JPEG           []byte
	Representation string
	Width          int
	Height         int
}

type emptyFileThumbnailProvider struct{}

func (emptyFileThumbnailProvider) FileThumbnailData(context.Context, FileThumbnailRequest) (fileThumbnailData, error) {
	return fileThumbnailData{}, errors.New("native file thumbnails are unavailable on this platform")
}

func (b *Browser) CloseAllFileThumbnails() {
	b.thumbnailRequestMutex.Lock()
	if b.thumbnailShutdown {
		b.thumbnailRequestMutex.Unlock()
		return
	}
	b.thumbnailShutdown = true
	cancel := b.thumbnailCancel
	b.thumbnailRequestMutex.Unlock()
	if cancel != nil {
		cancel()
	}
	if b.fileThumbnailCache != nil {
		b.fileThumbnailCache.close()
	}
	b.thumbnailWG.Wait()
}

func (b *Browser) beginFileThumbnailRequest() (context.Context, func(), bool) {
	b.thumbnailRequestMutex.Lock()
	defer b.thumbnailRequestMutex.Unlock()
	if b.thumbnailShutdown {
		return nil, nil, false
	}
	if b.thumbnailContext == nil || b.thumbnailCancel == nil {
		b.thumbnailContext, b.thumbnailCancel = context.WithCancel(context.Background())
	}
	ctx, cancel := context.WithCancel(b.thumbnailContext)
	b.thumbnailWG.Add(1)
	return ctx, func() {
		cancel()
		b.thumbnailWG.Done()
	}, true
}

func (b *Browser) ListFileThumbnails(requests []FileThumbnailRequest) []FileThumbnail {
	if len(requests) == 0 {
		return []FileThumbnail{}
	}
	ctx, release, ok := b.beginFileThumbnailRequest()
	if !ok {
		return []FileThumbnail{}
	}
	defer release()

	results := make([]FileThumbnail, 0, len(requests))
	seenKeys := make(map[string]struct{}, len(requests))
	for _, request := range requests {
		if request.Key == "" {
			continue
		}
		if _, duplicate := seenKeys[request.Key]; duplicate {
			continue
		}
		seenKeys[request.Key] = struct{}{}

		identity, err := b.validatedFileThumbnailIdentity(request)
		if err != nil {
			results = append(results, FileThumbnail{Key: request.Key, Error: err.Error()})
			continue
		}

		validateSource := func() error {
			info, err := b.fileOpsPolicy.Stat(identity.path)
			if err != nil {
				return fmt.Errorf("thumbnail source revalidation failed: %w", err)
			}
			if !identity.matches(info) {
				return errors.New("thumbnail source changed during generation")
			}
			return nil
		}
		entry, err := b.fileThumbnailCache.get(ctx, identity.digest, request.Refresh, func(providerCtx context.Context) (thumbnailGeneration, error) {
			data, err := b.fileThumbnailProvider.FileThumbnailData(providerCtx, request)
			if err != nil {
				return thumbnailGeneration{}, err
			}
			return thumbnailGeneration{data: data.JPEG, representation: data.Representation}, nil
		}, validateSource)
		thumbnail := FileThumbnail{Key: request.Key}
		if err != nil {
			thumbnail.Error = err.Error()
			results = append(results, thumbnail)
			continue
		}
		thumbnail.AssetURL = entry.assetURL()
		thumbnail.Representation = entry.representation
		thumbnail.Width = entry.width
		thumbnail.Height = entry.height
		results = append(results, thumbnail)
	}
	return results
}

func (b *Browser) validatedFileThumbnailIdentity(request FileThumbnailRequest) (thumbnailSourceIdentity, error) {
	if err := validateFileThumbnailRequest(request); err != nil {
		return thumbnailSourceIdentity{}, err
	}
	if isVirtualPathCandidate(request.Path) || IsArchivePath(request.Path) || IsRemotePath(request.Path) || IsNetworkPath(request.Path) {
		return thumbnailSourceIdentity{}, virtualPathDeniedError("thumbnail", request.Path)
	}
	if err := b.fileOpsPolicy.CheckRead(request.Path); err != nil {
		return thumbnailSourceIdentity{}, err
	}
	if b.fileOpsPolicy.Mode() == FilesystemModeSandbox {
		return thumbnailSourceIdentity{}, errors.New("thumbnail denied: native host path thumbnail lookup is disabled in filesystem sandbox")
	}
	path, err := filepath.Abs(request.Path)
	if err != nil {
		return thumbnailSourceIdentity{}, fmt.Errorf("thumbnail path normalization failed: %w", err)
	}
	info, err := b.fileOpsPolicy.Stat(path)
	if err != nil {
		return thumbnailSourceIdentity{}, fmt.Errorf("thumbnail stat failed: %w", err)
	}
	if info.IsDir() {
		return thumbnailSourceIdentity{}, errors.New("thumbnail skipped: directories use fallback icons")
	}
	if !info.Mode().IsRegular() {
		return thumbnailSourceIdentity{}, errors.New("thumbnail skipped: unsupported file kind")
	}
	return newThumbnailSourceIdentity(path, info), nil
}

func validateFileThumbnailRequest(request FileThumbnailRequest) error {
	if strings.TrimSpace(request.Path) == "" {
		return errors.New("thumbnail request path is empty")
	}
	return nil
}

// ThumbnailAssetMiddleware serves only immutable, digest-addressed thumbnail
// cache objects and delegates every unrelated request to the Wails asset chain.
func (b *Browser) ThumbnailAssetMiddleware(next http.Handler) http.Handler {
	if b.fileThumbnailCache == nil {
		return next
	}
	return b.fileThumbnailCache.middleware(next)
}
