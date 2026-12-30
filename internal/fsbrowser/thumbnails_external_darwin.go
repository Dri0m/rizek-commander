//go:build darwin

package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	externalThumbnailTimeout        = 5 * time.Second
	externalThumbnailPNGMaxBytes    = 8 * 1024 * 1024
	externalThumbnailRAWMaxBytes    = 32 * 1024 * 1024
	externalThumbnailStderrMaxBytes = 64 * 1024
)

var (
	videoThumbnailExtensions = map[string]struct{}{
		"mkv":  {},
		"webm": {},
		"wmv":  {},
		"asf":  {},
		"flv":  {},
		"ogv":  {},
		"ogg":  {},
		"avi":  {},
		"mp4":  {},
		"mov":  {},
		"m4v":  {},
		"3gp":  {},
		"3g2":  {},
		"mpg":  {},
		"mpeg": {},
		"ts":   {},
		"mts":  {},
		"m2ts": {},
	}
	rawThumbnailExtensions = map[string]struct{}{
		"dng": {},
		"cr2": {},
		"cr3": {},
		"crw": {},
		"nef": {},
		"nrw": {},
		"arw": {},
		"srf": {},
		"sr2": {},
		"raf": {},
		"orf": {},
		"rw2": {},
		"rwl": {},
		"pef": {},
		"3fr": {},
		"fff": {},
		"erf": {},
		"mef": {},
		"mos": {},
		"raw": {},
		"srw": {},
		"x3f": {},
		"gpr": {},
		"iiq": {},
	}
	rawThumbnailPreviewTags = []string{"PreviewImage", "JpgFromRaw", "ThumbnailImage"}
)

type externalFileThumbnailProvider struct {
	runner externalThumbnailCommandRunner
}

type externalThumbnailCommandRunner func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error)

type externalThumbnailCommandOutput struct {
	stdout          []byte
	stderr          []byte
	stdoutTruncated bool
	stderrTruncated bool
}

func newExternalFileThumbnailProvider() fileThumbnailProvider {
	return externalFileThumbnailProvider{runner: defaultExternalThumbnailCommandRunner}
}

func (p externalFileThumbnailProvider) FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	extension := thumbnailRequestExtension(request.Path)
	switch {
	case extensionSupported(extension, videoThumbnailExtensions):
		return p.videoThumbnailData(ctx, request)
	case extensionSupported(extension, rawThumbnailExtensions):
		return p.rawThumbnailData(ctx, request)
	default:
		return fileThumbnailData{}, fmt.Errorf("enhanced thumbnail skipped: unsupported extension %q", extension)
	}
}

func (p externalFileThumbnailProvider) videoThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	ffmpeg, err := resolveExternalThumbnailTool("ffmpeg")
	if err != nil {
		return fileThumbnailData{}, err
	}
	var lastErr error
	for _, seek := range []string{"1", "0"} {
		if err := ctx.Err(); err != nil {
			return fileThumbnailData{}, err
		}
		data, err := p.ffmpegVideoThumbnail(ctx, ffmpeg, request, seek)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return fileThumbnailData{}, lastErr
	}
	return fileThumbnailData{}, errors.New("ffmpeg did not return a thumbnail")
}

func (p externalFileThumbnailProvider) ffmpegVideoThumbnail(ctx context.Context, command string, request FileThumbnailRequest, seek string) (fileThumbnailData, error) {
	args := []string{
		"-nostdin",
		"-hide_banner",
		"-loglevel",
		"error",
		"-threads",
		"1",
		"-ss",
		seek,
		"-i",
		request.Path,
		"-map",
		"0:v:0",
		"-an",
		"-sn",
		"-dn",
		"-frames:v",
		"1",
		"-vf",
		externalThumbnailScaleFilter(thumbnailCanonicalDimension, thumbnailCanonicalDimension),
		"-f",
		"image2pipe",
		"-vcodec",
		"png",
		"pipe:1",
	}
	output, err := p.run(ctx, command, args, nil, externalThumbnailPNGMaxBytes)
	if err != nil {
		return fileThumbnailData{}, err
	}
	return externalPNGThumbnailData(output.stdout)
}

func (p externalFileThumbnailProvider) rawThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	exiftool, err := resolveExternalThumbnailTool("exiftool")
	if err != nil {
		return fileThumbnailData{}, err
	}
	ffmpeg, err := resolveExternalThumbnailTool("ffmpeg")
	if err != nil {
		return fileThumbnailData{}, err
	}

	var lastErr error
	for _, tag := range rawThumbnailPreviewTags {
		if err := ctx.Err(); err != nil {
			return fileThumbnailData{}, err
		}
		preview, err := p.extractRAWPreview(ctx, exiftool, tag, request.Path)
		if err != nil {
			lastErr = err
			continue
		}
		if !isSupportedEmbeddedPreview(preview) {
			lastErr = errors.New("raw preview is not jpeg or png")
			continue
		}
		data, err := p.scaleEmbeddedPreview(ctx, ffmpeg, request, preview)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return fileThumbnailData{}, lastErr
	}
	return fileThumbnailData{}, errors.New("raw embedded preview unavailable")
}

func (p externalFileThumbnailProvider) extractRAWPreview(ctx context.Context, command string, tag string, path string) ([]byte, error) {
	args := []string{
		"-config",
		"",
		"-b",
		"-" + tag,
		"--",
		path,
	}
	output, err := p.run(ctx, command, args, nil, externalThumbnailRAWMaxBytes)
	if err != nil {
		return nil, err
	}
	if len(output.stdout) == 0 {
		return nil, errors.New("raw preview tag is empty")
	}
	return output.stdout, nil
}

func (p externalFileThumbnailProvider) scaleEmbeddedPreview(ctx context.Context, command string, request FileThumbnailRequest, preview []byte) (fileThumbnailData, error) {
	args := []string{
		"-hide_banner",
		"-loglevel",
		"error",
		"-threads",
		"1",
		"-i",
		"pipe:0",
		"-frames:v",
		"1",
		"-vf",
		externalThumbnailScaleFilter(thumbnailCanonicalDimension, thumbnailCanonicalDimension),
		"-f",
		"image2pipe",
		"-vcodec",
		"png",
		"pipe:1",
	}
	output, err := p.run(ctx, command, args, preview, externalThumbnailPNGMaxBytes)
	if err != nil {
		return fileThumbnailData{}, err
	}
	return externalPNGThumbnailData(output.stdout)
}

func (p externalFileThumbnailProvider) run(ctx context.Context, command string, args []string, input []byte, stdoutLimit int) (externalThumbnailCommandOutput, error) {
	runner := p.runner
	if runner == nil {
		runner = defaultExternalThumbnailCommandRunner
	}
	ctx, cancel := context.WithTimeout(ctx, externalThumbnailTimeout)
	defer cancel()

	output, err := runner(ctx, command, args, input, stdoutLimit, externalThumbnailStderrMaxBytes)
	if output.stdoutTruncated {
		return output, fmt.Errorf("thumbnail stdout exceeded %d bytes", stdoutLimit)
	}
	if err != nil {
		if ctx.Err() != nil {
			return output, ctx.Err()
		}
		return output, err
	}
	return output, nil
}

func defaultExternalThumbnailCommandRunner(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = string(filepath.Separator)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	stdout := newCappedWriter(stdoutLimit)
	stderr := newCappedWriter(stderrLimit)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	return externalThumbnailCommandOutput{
		stdout:          stdout.Bytes(),
		stderr:          stderr.Bytes(),
		stdoutTruncated: stdout.Truncated(),
		stderrTruncated: stderr.Truncated(),
	}, err
}

func resolveExternalThumbnailTool(tool string) (string, error) {
	if command, err := exec.LookPath(tool); err == nil {
		return command, nil
	}
	for _, dir := range viewerToolFallbackDirs {
		candidate := filepath.Join(dir, tool)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return candidate, nil
	}
	return "", exec.ErrNotFound
}

func thumbnailRequestExtension(path string) string {
	extension := strings.TrimPrefix(filepath.Ext(path), ".")
	return strings.ToLower(extension)
}

func extensionSupported(extension string, supported map[string]struct{}) bool {
	_, ok := supported[extension]
	return ok
}

func externalThumbnailScaleFilter(width int, height int) string {
	return fmt.Sprintf(
		"scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,format=rgb24",
		width,
		height,
	)
}

func externalPNGThumbnailData(data []byte) (fileThumbnailData, error) {
	if len(data) == 0 || len(data) > externalThumbnailPNGMaxBytes || !isPNG(data) {
		return fileThumbnailData{}, errors.New("thumbnail output is not png")
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > thumbnailCanonicalDimension || config.Height > thumbnailCanonicalDimension {
		return fileThumbnailData{}, errors.New("thumbnail png dimensions are invalid")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return fileThumbnailData{}, err
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, decoded, &jpeg.Options{Quality: 88}); err != nil {
		return fileThumbnailData{}, err
	}
	if err := validateThumbnailJPEG(encoded.Bytes()); err != nil {
		return fileThumbnailData{}, err
	}
	return fileThumbnailData{JPEG: encoded.Bytes(), Representation: fileThumbnailRepresentationThumbnail, Width: config.Width, Height: config.Height}, nil
}

func isSupportedEmbeddedPreview(data []byte) bool {
	return isJPEG(data) || isPNG(data)
}

func isJPEG(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
}

func isPNG(data []byte) bool {
	return len(data) >= 8 &&
		data[0] == 0x89 &&
		data[1] == 'P' &&
		data[2] == 'N' &&
		data[3] == 'G' &&
		data[4] == '\r' &&
		data[5] == '\n' &&
		data[6] == 0x1a &&
		data[7] == '\n'
}
