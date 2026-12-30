//go:build darwin

package fsbrowser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDarwinThumbnailProviderUsesNativeThumbnailBeforeExternal(t *testing.T) {
	native := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("native"),
		Representation: fileThumbnailRepresentationThumbnail,
		Width:          96,
		Height:         96,
	}}
	external := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("external"),
		Representation: fileThumbnailRepresentationThumbnail,
	}}
	provider := darwinFileThumbnailProvider{quickLook: native, external: external}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("photo", "/tmp/photo.jpg"))

	if err != nil {
		t.Fatalf("native thumbnail returned error: %v", err)
	}
	if !bytes.Equal(data.JPEG, native.data.JPEG) {
		t.Fatalf("expected native thumbnail, got %#v", data)
	}
	if len(external.requests) != 0 {
		t.Fatalf("external provider should not run after native thumbnail success: %#v", external.requests)
	}
}

func TestDarwinThumbnailProviderUsesNativeLowQualityBeforeExternal(t *testing.T) {
	native := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("native-low"),
		Representation: fileThumbnailRepresentationLowQuality,
	}}
	external := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("external"),
		Representation: fileThumbnailRepresentationThumbnail,
	}}
	provider := darwinFileThumbnailProvider{quickLook: native, external: external}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("photo", "/tmp/photo.jpg"))

	if err != nil {
		t.Fatalf("native low-quality thumbnail returned error: %v", err)
	}
	if !bytes.Equal(data.JPEG, native.data.JPEG) {
		t.Fatalf("expected native low-quality thumbnail, got %#v", data)
	}
	if len(external.requests) != 0 {
		t.Fatalf("external provider should not run after native low-quality success: %#v", external.requests)
	}
}

func TestDarwinThumbnailProviderUsesExternalAfterNativeError(t *testing.T) {
	native := &scriptedThumbnailProvider{err: errors.New("quick look miss")}
	external := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("external"),
		Representation: fileThumbnailRepresentationThumbnail,
	}}
	provider := darwinFileThumbnailProvider{quickLook: native, external: external}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("video", "/tmp/video.mkv"))

	if err != nil {
		t.Fatalf("external thumbnail should replace native error: %v", err)
	}
	if !bytes.Equal(data.JPEG, external.data.JPEG) {
		t.Fatalf("expected external thumbnail, got %#v", data)
	}
}

func TestDarwinThumbnailProviderReturnsErrorAfterNativeAndExternalMiss(t *testing.T) {
	native := &scriptedThumbnailProvider{err: errors.New("quick look miss")}
	external := &scriptedThumbnailProvider{err: errors.New("unsupported media")}
	provider := darwinFileThumbnailProvider{quickLook: native, external: external}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("video", "/tmp/video.mkv"))

	if err == nil || len(data.JPEG) != 0 {
		t.Fatalf("expected providers to miss so frontend icons can render, data=%#v err=%v", data, err)
	}
}

func TestListFileThumbnailsCachesExternalFallbackResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mkv")
	mustWriteFile(t, path, []byte("video"))
	native := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           nil,
		Representation: fileThumbnailRepresentationThumbnail,
	}}
	external := &scriptedThumbnailProvider{data: fileThumbnailData{
		JPEG:           thumbnailJPEGForLabel("external"),
		Representation: fileThumbnailRepresentationThumbnail,
		Width:          128,
		Height:         72,
	}}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = darwinFileThumbnailProvider{quickLook: native, external: external}

	initial := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("clip", path)})
	cached := browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("clip", path)})

	if len(initial) != 1 || initial[0].AssetURL == "" || initial[0].Representation != fileThumbnailRepresentationThumbnail {
		t.Fatalf("expected initial external thumbnail, got %#v", initial)
	}
	if len(cached) != 1 || cached[0].AssetURL != initial[0].AssetURL {
		t.Fatalf("expected cached external thumbnail, got %#v", cached)
	}
	if len(external.requests) != 1 {
		t.Fatalf("expected cached result to avoid second external call, got %#v", external.requests)
	}
}

func TestCloseAllFileThumbnailsCancelsExternalWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.mkv")
	mustWriteFile(t, path, []byte("video"))
	installFakeTool(t, "ffmpeg")
	started := make(chan struct{})
	provider := externalFileThumbnailProvider{runner: func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
		close(started)
		<-ctx.Done()
		return externalThumbnailCommandOutput{}, ctx.Err()
	}}
	browser := newThumbnailTestBrowser(t)
	browser.fileThumbnailProvider = provider

	done := make(chan []FileThumbnail, 1)
	go func() {
		done <- browser.ListFileThumbnails([]FileThumbnailRequest{thumbnailRequest("clip", path)})
	}()

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("external thumbnail runner did not start")
	}

	closeDone := make(chan struct{})
	go func() {
		browser.CloseAllFileThumbnails()
		close(closeDone)
	}()

	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("CloseAllFileThumbnails did not cancel external work")
	}

	select {
	case thumbnails := <-done:
		if len(thumbnails) != 1 || thumbnails[0].Error == "" {
			t.Fatalf("expected canceled thumbnail error, got %#v", thumbnails)
		}
	case <-time.After(time.Second):
		t.Fatal("ListFileThumbnails did not return after cancellation")
	}
}

func TestExternalVideoThumbnailBuildsArgsAndRetriesAtZero(t *testing.T) {
	ffmpeg := installFakeTool(t, "ffmpeg")
	pngData := testPNG(t, 2, 1)
	var calls [][]string
	provider := externalFileThumbnailProvider{runner: func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
		if command != ffmpeg {
			t.Fatalf("unexpected command: got %q want %q", command, ffmpeg)
		}
		if len(input) != 0 {
			t.Fatalf("video thumbnail should not pass stdin input")
		}
		calls = append(calls, append([]string(nil), args...))
		if len(calls) == 1 {
			return externalThumbnailCommandOutput{stderr: []byte("no frame")}, errors.New("ffmpeg failed")
		}
		return externalThumbnailCommandOutput{stdout: pngData}, nil
	}}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("video", "/tmp/clip.mkv"))

	if err != nil {
		t.Fatalf("video thumbnail failed: %v", err)
	}
	if data.Representation != fileThumbnailRepresentationThumbnail || data.Width != 2 || data.Height != 1 {
		t.Fatalf("unexpected video thumbnail data: %#v", data)
	}
	if len(calls) != 2 {
		t.Fatalf("expected retry, got calls %#v", calls)
	}
	assertArgSequence(t, calls[0], "-ss", "1")
	assertArgSequence(t, calls[1], "-ss", "0")
	assertArgSequence(t, calls[0], "-nostdin")
	assertArgSequence(t, calls[0], "-map", "0:v:0")
	assertArgSequence(t, calls[0], "-an", "-sn", "-dn")
	assertArgSequence(t, calls[0], "-f", "image2pipe")
	assertArgSequence(t, calls[0], "-vcodec", "png")
	assertArgSequence(t, calls[0], "-vf", "scale=256:256:force_original_aspect_ratio=decrease:force_divisible_by=2,format=rgb24")
}

func TestExternalThumbnailRejectsUnsupportedExtensionBeforeToolLookup(t *testing.T) {
	t.Setenv("PATH", "")
	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{t.TempDir()}
	t.Cleanup(func() { viewerToolFallbackDirs = originalFallbackDirs })

	provider := externalFileThumbnailProvider{runner: func(context.Context, string, []string, []byte, int, int) (externalThumbnailCommandOutput, error) {
		t.Fatal("runner should not be called for unsupported extensions")
		return externalThumbnailCommandOutput{}, nil
	}}

	_, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("text", "/tmp/readme.txt"))

	if err == nil || !strings.Contains(err.Error(), "unsupported extension") {
		t.Fatalf("expected unsupported extension error, got %v", err)
	}
}

func TestExternalRAWThumbnailExtractsTagsInOrderAndScalesPreview(t *testing.T) {
	tools := installFakeTools(t, "exiftool", "ffmpeg")
	exiftool := tools["exiftool"]
	ffmpeg := tools["ffmpeg"]
	pngData := testPNG(t, 3, 2)
	jpegPreview := []byte{0xff, 0xd8, 0xff, 0xdb, 0x00}
	var tags []string
	var scaleInput []byte
	provider := externalFileThumbnailProvider{runner: func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
		switch command {
		case exiftool:
			tag := exiftoolTagArg(t, args)
			tags = append(tags, tag)
			switch tag {
			case "-PreviewImage":
				return externalThumbnailCommandOutput{}, nil
			case "-JpgFromRaw":
				return externalThumbnailCommandOutput{stdout: []byte("not an image")}, nil
			case "-ThumbnailImage":
				return externalThumbnailCommandOutput{stdout: jpegPreview}, nil
			default:
				t.Fatalf("unexpected raw preview tag %q", tag)
			}
		case ffmpeg:
			scaleInput = append([]byte(nil), input...)
			assertArgSequence(t, args, "-i", "pipe:0")
			assertArgSequence(t, args, "-vf", "scale=256:256:force_original_aspect_ratio=decrease:force_divisible_by=2,format=rgb24")
			return externalThumbnailCommandOutput{stdout: pngData}, nil
		default:
			t.Fatalf("unexpected command %q", command)
		}
		return externalThumbnailCommandOutput{}, errors.New("unreachable")
	}}

	data, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("raw", "/tmp/photo.CR3"))

	if err != nil {
		t.Fatalf("raw thumbnail failed: %v", err)
	}
	if !reflect.DeepEqual(tags, []string{"-PreviewImage", "-JpgFromRaw", "-ThumbnailImage"}) {
		t.Fatalf("unexpected tag order: %#v", tags)
	}
	if !bytes.Equal(scaleInput, jpegPreview) {
		t.Fatalf("ffmpeg did not receive extracted preview: %#v", scaleInput)
	}
	if data.Width != 3 || data.Height != 2 || len(data.JPEG) == 0 {
		t.Fatalf("unexpected raw thumbnail data: %#v", data)
	}
}

func TestExternalRAWThumbnailRequiresExiftoolAndFFmpeg(t *testing.T) {
	t.Setenv("PATH", "")
	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{t.TempDir()}
	t.Cleanup(func() { viewerToolFallbackDirs = originalFallbackDirs })

	provider := externalFileThumbnailProvider{runner: func(context.Context, string, []string, []byte, int, int) (externalThumbnailCommandOutput, error) {
		t.Fatal("runner should not be called when tools are missing")
		return externalThumbnailCommandOutput{}, nil
	}}

	_, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("raw", "/tmp/photo.nef"))

	if err == nil {
		t.Fatal("expected missing tool error")
	}
}

func TestExternalThumbnailRejectsTruncatedAndInvalidPNGOutput(t *testing.T) {
	ffmpeg := installFakeTool(t, "ffmpeg")
	provider := externalFileThumbnailProvider{runner: func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
		if command != ffmpeg {
			t.Fatalf("unexpected command: %q", command)
		}
		return externalThumbnailCommandOutput{stdout: []byte("not png"), stdoutTruncated: true}, nil
	}}

	_, err := provider.FileThumbnailData(context.Background(), thumbnailRequest("video", "/tmp/clip.webm"))

	if err == nil || !strings.Contains(err.Error(), "stdout exceeded") {
		t.Fatalf("expected stdout cap error, got %v", err)
	}

	provider.runner = func(ctx context.Context, command string, args []string, input []byte, stdoutLimit int, stderrLimit int) (externalThumbnailCommandOutput, error) {
		return externalThumbnailCommandOutput{stdout: []byte("not png")}, nil
	}
	_, err = provider.FileThumbnailData(context.Background(), thumbnailRequest("video", "/tmp/clip.webm"))
	if err == nil || !strings.Contains(err.Error(), "not png") {
		t.Fatalf("expected invalid png error, got %v", err)
	}
}

func TestResolveExternalThumbnailToolUsesPathThenFallbackDirs(t *testing.T) {
	pathDir := t.TempDir()
	fallbackDir := t.TempDir()
	pathTool := writeExecutable(t, pathDir, "ffmpeg")
	fallbackTool := writeExecutable(t, fallbackDir, "ffmpeg")
	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{fallbackDir}
	t.Cleanup(func() { viewerToolFallbackDirs = originalFallbackDirs })

	t.Setenv("PATH", pathDir)
	resolved, err := resolveExternalThumbnailTool("ffmpeg")
	if err != nil {
		t.Fatalf("resolve PATH tool: %v", err)
	}
	if resolved != pathTool {
		t.Fatalf("expected PATH tool %q, got %q", pathTool, resolved)
	}

	t.Setenv("PATH", "")
	resolved, err = resolveExternalThumbnailTool("ffmpeg")
	if err != nil {
		t.Fatalf("resolve fallback tool: %v", err)
	}
	if resolved != fallbackTool {
		t.Fatalf("expected fallback tool %q, got %q", fallbackTool, resolved)
	}
}

func TestDefaultExternalThumbnailCommandRunnerCancelsAndCapsOutput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := defaultExternalThumbnailCommandRunner(ctx, "/bin/sleep", []string{"5"}, nil, 16, 16)
	if err == nil {
		t.Fatal("expected canceled command error")
	}

	writer := filepath.Join(t.TempDir(), "writer")
	if err := os.WriteFile(writer, []byte("#!/bin/sh\nprintf 'abcdef'\nprintf 'ghijkl' >&2\n"), 0o755); err != nil {
		t.Fatalf("write fake writer: %v", err)
	}
	output, err := defaultExternalThumbnailCommandRunner(context.Background(), writer, nil, nil, 3, 4)
	if err != nil {
		t.Fatalf("fake writer failed: %v", err)
	}
	if string(output.stdout) != "abc" || !output.stdoutTruncated {
		t.Fatalf("stdout was not capped: %#v", output)
	}
	if string(output.stderr) != "ghij" || !output.stderrTruncated {
		t.Fatalf("stderr was not capped: %#v", output)
	}
}

type scriptedThumbnailProvider struct {
	data     fileThumbnailData
	err      error
	requests []FileThumbnailRequest
}

func (p *scriptedThumbnailProvider) FileThumbnailData(ctx context.Context, request FileThumbnailRequest) (fileThumbnailData, error) {
	if err := ctx.Err(); err != nil {
		return fileThumbnailData{}, err
	}
	p.requests = append(p.requests, request)
	if p.err != nil {
		return fileThumbnailData{}, p.err
	}
	return p.data, nil
}

func installFakeTool(t *testing.T, name string) string {
	t.Helper()
	return installFakeTools(t, name)[name]
}

func installFakeTools(t *testing.T, names ...string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	tools := make(map[string]string, len(names))
	for _, name := range names {
		tools[name] = writeExecutable(t, dir, name)
	}
	originalFallbackDirs := viewerToolFallbackDirs
	viewerToolFallbackDirs = []string{dir}
	t.Cleanup(func() { viewerToolFallbackDirs = originalFallbackDirs })
	t.Setenv("PATH", "")
	return tools
}

func writeExecutable(t *testing.T, dir string, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	return path
}

func testPNG(t *testing.T, width int, height int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buffer.Bytes()
}

func assertArgSequence(t *testing.T, args []string, sequence ...string) {
	t.Helper()
	for i := 0; i <= len(args)-len(sequence); i++ {
		matched := true
		for j, value := range sequence {
			if args[i+j] != value {
				matched = false
				break
			}
		}
		if matched {
			return
		}
	}
	t.Fatalf("args %#v do not contain sequence %#v", args, sequence)
}

func exiftoolTagArg(t *testing.T, args []string) string {
	t.Helper()
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, "Image") {
			return arg
		}
		if arg == "-JpgFromRaw" {
			return arg
		}
	}
	t.Fatalf("tag arg not found in %#v", args)
	return ""
}
