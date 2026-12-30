package fsbrowser

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenFileInvokesRunnerWithCleanFilePath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "nested", "..", "alpha.txt")
	cleanPath := filepath.Clean(path)
	mustWriteFile(t, cleanPath, []byte("alpha\n"))

	var openedPath string
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
		openedPath = path
		return "test launcher", nil
	}

	result := browser.OpenFile(path)

	if result.Error != "" {
		t.Fatalf("expected no error, got %q", result.Error)
	}
	if result.Path != cleanPath {
		t.Fatalf("expected result path %q, got %q", cleanPath, result.Path)
	}
	if result.Launcher != "test launcher" {
		t.Fatalf("expected launcher %q, got %q", "test launcher", result.Launcher)
	}
	if openedPath != cleanPath {
		t.Fatalf("expected runner path %q, got %q", cleanPath, openedPath)
	}
}

func TestOpenFileAcceptsSymlinkToRegularFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "alpha.txt")
	link := filepath.Join(root, "alpha-link.txt")
	mustWriteFile(t, target, []byte("alpha\n"))
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	var openedPath string
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(_ context.Context, path string) (string, error) {
		openedPath = path
		return "test launcher", nil
	}

	result := browser.OpenFile(link)

	if result.Error != "" {
		t.Fatalf("expected no error, got %q", result.Error)
	}
	if openedPath != link {
		t.Fatalf("expected runner path %q, got %q", link, openedPath)
	}
}

func TestOpenFileRejectsDirectories(t *testing.T) {
	root := t.TempDir()
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for directories")
		return "", nil
	}

	result := browser.OpenFile(root)

	if !strings.Contains(result.Error, "is a directory") {
		t.Fatalf("expected directory error, got %#v", result)
	}
}

func TestOpenFileRejectsNonRegularFiles(t *testing.T) {
	if _, err := os.Stat(os.DevNull); err != nil {
		t.Skipf("dev null unavailable: %v", err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for non-regular files")
		return "", nil
	}

	result := browser.OpenFile(os.DevNull)

	if !strings.Contains(result.Error, "is not a regular file") {
		t.Fatalf("expected non-regular file error, got %#v", result)
	}
}

func TestOpenFileReportsRunnerFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "alpha.txt")
	mustWriteFile(t, path, []byte("alpha\n"))

	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		return "test launcher", errors.New("launcher unavailable")
	}

	result := browser.OpenFile(path)

	if result.Error != "launcher unavailable" {
		t.Fatalf("expected runner error, got %#v", result)
	}
	if result.Launcher != "test launcher" {
		t.Fatalf("expected launcher on failure, got %#v", result)
	}
}

func TestOpenFileReportsMissingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.txt")
	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for missing paths")
		return "", nil
	}

	result := browser.OpenFile(path)

	if result.Error == "" {
		t.Fatal("expected missing path error")
	}
}

func TestOpenFileReportsBrokenSymlink(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "broken-link.txt")
	if err := os.Symlink(filepath.Join(root, "missing.txt"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	browser := NewBrowser(fakeVolumeProvider{})
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("runner should not be called for broken symlinks")
		return "", nil
	}

	result := browser.OpenFile(link)

	if result.Error == "" {
		t.Fatal("expected broken symlink error")
	}
}

func TestOpenFileReportsInvalidPath(t *testing.T) {
	result := NewBrowser(fakeVolumeProvider{}).OpenFile(string([]byte{0}))

	if result.Error == "" {
		t.Fatal("expected invalid path error")
	}
}

func TestOpenFileSandboxRejectsHostPathLaunchesOutsideRootAndSymlinkEscapeBeforeRunner(t *testing.T) {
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
	browser.fileOpenRunner = func(context.Context, string) (string, error) {
		t.Fatal("file open runner should not be called for sandbox rejections")
		return "", nil
	}

	insideResult := browser.OpenFile(insideFile)
	if insideResult.Error == "" || !strings.Contains(insideResult.Error, "disabled in filesystem sandbox") {
		t.Fatalf("expected sandbox host path launch rejection, got %#v", insideResult)
	}

	outsideResult := browser.OpenFile(outsideFile)
	if outsideResult.Error == "" || outsideResult.Launcher != "" {
		t.Fatalf("expected outside open rejection, got %#v", outsideResult)
	}

	linkResult := browser.OpenFile(link)
	if linkResult.Error == "" || linkResult.Launcher != "" {
		t.Fatalf("expected symlink escape open rejection, got %#v", linkResult)
	}
}

func TestDefaultFileLauncherCandidatesAreConfigured(t *testing.T) {
	candidates := defaultFileLauncherCandidates()
	if len(candidates) == 0 {
		t.Fatal("expected at least one file launcher candidate")
	}
	for _, candidate := range candidates {
		if candidate.Launcher == "" || candidate.Command == "" {
			t.Fatalf("expected launcher and command, got %#v", candidate)
		}
	}
}

func TestDefaultFileLauncherCandidatesMatchPlatform(t *testing.T) {
	candidates := defaultFileLauncherCandidates()
	switch runtime.GOOS {
	case "darwin":
		assertFileCandidate(t, candidates, 0, "open", nil)
	case "windows":
		assertFileCandidate(t, candidates, 0, "rundll32.exe", []string{"url.dll,FileProtocolHandler"})
	default:
		assertFileCandidate(t, candidates, 0, "xdg-open", nil)
		assertFileCandidate(t, candidates, 1, "gio", []string{"open"})
	}
}

func assertFileCandidate(t *testing.T, candidates []fileLauncherCandidate, index int, command string, args []string) {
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

func TestRunLauncherCommandIncludesStderrInFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}

	err := runLauncherCommand(exec.Command("sh", "-c", "echo no application found >&2; exit 3"))

	if err == nil || !strings.Contains(err.Error(), "exit status 3: no application found") {
		t.Fatalf("expected exit status with stderr detail, got %v", err)
	}
}
