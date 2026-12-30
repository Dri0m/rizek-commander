package fsbrowser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenInEditorInvokesRunnerWithCleanFilePath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nested", "..", "alpha.txt")
	cleanPath := filepath.Clean(path)
	mustWriteFile(t, cleanPath, []byte("alpha\n"))

	var openedPath string
	browser := NewBrowser(fakeVolumeProvider{})
	browser.editorOpenRunner = func(_ context.Context, path string) (string, error) {
		openedPath = path
		return "test editor", nil
	}

	result := browser.OpenInEditor(path)

	if result.Error != "" {
		t.Fatalf("expected no error, got %q", result.Error)
	}
	if result.Path != cleanPath {
		t.Fatalf("expected result path %q, got %q", cleanPath, result.Path)
	}
	if result.Launcher != "test editor" {
		t.Fatalf("expected launcher %q, got %q", "test editor", result.Launcher)
	}
	if openedPath != cleanPath {
		t.Fatalf("expected runner path %q, got %q", cleanPath, openedPath)
	}
}

func TestOpenInEditorRejectsDirectories(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowser(fakeVolumeProvider{})
	browser.editorOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for directories")
		return "", nil
	}

	result := browser.OpenInEditor(root)

	if !strings.Contains(result.Error, "is a directory") {
		t.Fatalf("expected directory error, got %#v", result)
	}
}

func TestOpenInEditorRejectsNonRegularFiles(t *testing.T) {
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Skipf("dev null unavailable: %v", err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	browser.editorOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for non-regular files")
		return "", nil
	}

	result := browser.OpenInEditor(os.DevNull)

	if !strings.Contains(result.Error, "is not a regular file") {
		t.Fatalf("expected non-regular file error, got %#v", result)
	}
}

func TestOpenInEditorReportsRunnerFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	browser.editorOpenRunner = func(context.Context, string) (string, error) {
		return "test editor", errors.New("vscode unavailable")
	}

	result := browser.OpenInEditor(path)

	if result.Error != "vscode unavailable" {
		t.Fatalf("expected runner error, got %#v", result)
	}
	if result.Launcher != "test editor" {
		t.Fatalf("expected launcher on failure, got %#v", result)
	}
}

func TestOpenInEditorReportsMissingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.txt")
	browser := NewBrowser(fakeVolumeProvider{})
	browser.editorOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for missing paths")
		return "", nil
	}

	result := browser.OpenInEditor(path)

	if result.Error == "" {
		t.Fatal("expected missing path error")
	}
}

func TestOpenInEditorReportsInvalidPath(t *testing.T) {
	result := NewBrowser(fakeVolumeProvider{}).OpenInEditor(string([]byte{0}))

	if result.Error == "" {
		t.Fatal("expected invalid path error")
	}
}

func TestOpenInEditorSandboxRejectsHostPathLaunchesOutsideRootAndSymlinkEscapeBeforeRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}

	root := t.TempDir()
	insideFile := filepath.Join(root, "inside.txt")
	mustWriteFile(t, insideFile, []byte("inside"))
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	mustWriteFile(t, outsideFile, []byte("outside"))
	link := filepath.Join(root, "outside-link.txt")
	mustSymlink(t, outsideFile, link)
	browser := newSandboxBrowser(t, root)
	browser.editorOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("editor runner should not be called for sandbox rejections")
		return "", nil
	}

	insideResult := browser.OpenInEditor(insideFile)
	if insideResult.Error == "" || !strings.Contains(insideResult.Error, "disabled in filesystem sandbox") {
		t.Fatalf("expected sandbox host path launch rejection, got %#v", insideResult)
	}

	outsideResult := browser.OpenInEditor(outsideFile)
	if outsideResult.Error == "" || outsideResult.Launcher != "" {
		t.Fatalf("expected outside editor rejection, got %#v", outsideResult)
	}

	linkResult := browser.OpenInEditor(link)
	if linkResult.Error == "" || linkResult.Launcher != "" {
		t.Fatalf("expected symlink escape editor rejection, got %#v", linkResult)
	}
}

func TestDefaultEditorLauncherCandidatesAreConfigured(t *testing.T) {
	candidates := defaultEditorLauncherCandidates()
	if len(candidates) == 0 {
		t.Fatal("expected at least one editor launcher candidate")
	}
	for _, candidate := range candidates {
		if candidate.Launcher == "" || candidate.Command == "" {
			t.Fatalf("expected launcher and command, got %#v", candidate)
		}
	}
}

func TestDefaultEditorLauncherCandidatesMatchPlatform(t *testing.T) {
	candidates := defaultEditorLauncherCandidates()
	switch runtime.GOOS {
	case "darwin":
		assertEditorCandidate(t, candidates, 0, "open", []string{"-b", "com.microsoft.VSCode"})
		assertEditorCandidate(t, candidates, 1, "open", []string{"-a", "Visual Studio Code"})
		assertEditorCandidate(t, candidates, 2, "open", []string{"-t"})
	case "windows":
		assertEditorCandidate(t, candidates, 0, "code.cmd", []string{"--reuse-window"})
		assertEditorCandidate(t, candidates, 1, "rundll32.exe", []string{"url.dll,FileProtocolHandler"})
	default:
		assertEditorCandidate(t, candidates, 0, "code", []string{"--reuse-window"})
		assertEditorCandidate(t, candidates, 1, "xdg-open", nil)
		assertEditorCandidate(t, candidates, 2, "gio", []string{"open"})
	}
}

func assertEditorCandidate(t *testing.T, candidates []editorLauncherCandidate, index int, command string, args []string) {
	t.Helper()
	if len(candidates) <= index {
		t.Fatalf("expected candidate %d in %#v", index, candidates)
	}
	if candidates[index].Command != command {
		t.Fatalf("expected command %q at %d, got %q", command, index, candidates[index].Command)
	}
	if strings.Join(candidates[index].Args, "\x00") != strings.Join(args, "\x00") {
		t.Fatalf("expected args %#v at %d, got %#v", args, index, candidates[index].Args)
	}
}
