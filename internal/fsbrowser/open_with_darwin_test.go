//go:build darwin

package fsbrowser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRevalidateDarwinOpenWithApplicationRejectsExecutableReplacementAndRemoval(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Editor.app")
	executable := filepath.Join(root, "Contents", "MacOS", "Editor")
	if err := os.MkdirAll(filepath.Dir(executable), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("original"), 0o700); err != nil {
		t.Fatal(err)
	}
	application := nativeOpenWithApplication{Path: root, ExecutablePath: executable}
	application.Identity, _ = os.Stat(root)
	application.ExecutableIdentity, _ = os.Stat(executable)
	if err := revalidateDarwinOpenWithApplication(application); err != nil {
		t.Fatalf("valid application rejected: %v", err)
	}

	replacement := executable + ".replacement"
	if err := os.WriteFile(replacement, []byte("replacement"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, executable); err != nil {
		t.Fatal(err)
	}
	if err := revalidateDarwinOpenWithApplication(application); err == nil {
		t.Fatal("replaced executable was accepted")
	}
	if err := os.Remove(executable); err != nil {
		t.Fatal(err)
	}
	if err := revalidateDarwinOpenWithApplication(application); err == nil {
		t.Fatal("missing executable was accepted")
	}
}

func TestRevalidateDarwinOpenWithApplicationRejectsBundleRootReplacement(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Editor.app")
	executable := filepath.Join(root, "Contents", "MacOS", "Editor")
	if err := os.MkdirAll(filepath.Dir(executable), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("original"), 0o700); err != nil {
		t.Fatal(err)
	}
	application := nativeOpenWithApplication{Path: root, ExecutablePath: executable}
	application.Identity, _ = os.Stat(root)
	application.ExecutableIdentity, _ = os.Stat(executable)

	if err := os.Rename(root, root+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("replacement"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := revalidateDarwinOpenWithApplication(application); err == nil {
		t.Fatal("replaced application bundle root was accepted")
	}
}

func TestValidateDarwinResolvedApplicationID(t *testing.T) {
	if err := validateDarwinResolvedApplicationID("com.example.Editor", true, darwinOpenWithApplicationJSON{ApplicationID: "com.other.Editor"}); err == nil {
		t.Fatal("mismatched resolved bundle identifier was accepted")
	}
	if err := validateDarwinResolvedApplicationID("com.example.Editor", true, darwinOpenWithApplicationJSON{ApplicationID: "com.example.Editor"}); err != nil {
		t.Fatalf("matching resolved bundle identifier rejected: %v", err)
	}
}
