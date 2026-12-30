//go:build darwin

package fsbrowser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPermanentDeleteStopsAtRealMount attaches a disk image, so it only runs
// on request: RIZEK_VERIFY_DEVICE_TEST=1.
func TestPermanentDeleteStopsAtRealMount(t *testing.T) {
	if os.Getenv("RIZEK_VERIFY_DEVICE_TEST") == "" {
		t.Skip("set RIZEK_VERIFY_DEVICE_TEST=1 to attach a test disk image")
	}
	root := t.TempDir()
	folder := filepath.Join(root, "R\u030ci\u0301zek") // decomposed, as macOS lists it
	mount := filepath.Join(folder, "disk")
	image := filepath.Join(root, "volume.dmg")
	mustMkdir(t, folder)
	mustMkdir(t, mount)
	mustWriteFile(t, filepath.Join(folder, "top.txt"), []byte("top"))
	if output, err := exec.Command("hdiutil", "create", "-size", "16m", "-fs", "APFS", "-volname", "RZDELETE", "-type", "UDIF", "-o", image).CombinedOutput(); err != nil {
		t.Fatalf("create image: %v\n%s", err, output)
	}
	if output, err := exec.Command("hdiutil", "attach", image, "-mountpoint", mount, "-nobrowse").CombinedOutput(); err != nil {
		t.Fatalf("attach image: %v\n%s", err, output)
	}
	t.Cleanup(func() { _ = exec.Command("hdiutil", "detach", mount, "-force").Run() })
	mustWriteFile(t, filepath.Join(mount, "precious.txt"), []byte("precious"))

	browser := NewBrowserWithOptions(BrowserOptions{VolumeProvider: fakeVolumeProvider{}, FileOpsPolicy: NewNormalFilesystemPolicy()})
	defer browser.Close()
	result := startAndWaitLocalDelete(t, browser, deleteRequest(folder, DeleteModePermanent))
	if result.Status != FileOperationStatusCompletedWithErrors || !deleteReports(result, nestedMountMessage) {
		t.Fatalf("delete = %#v", result)
	}
	assertPathMissing(t, filepath.Join(folder, "top.txt"))
	assertFileContents(t, filepath.Join(mount, "precious.txt"), "precious")
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, spelling := range []string{
		folder, real, filepath.Join(root, "\u0158\u00edzek"), strings.ToUpper(folder), filepath.Join("/System/Volumes/Data", real),
	} {
		info, err := os.Lstat(spelling)
		if err != nil {
			t.Fatal(err)
		}
		if err := browser.checkTrashFolder(info); err == nil {
			t.Errorf("Trash accepted %q with a disk mounted inside", spelling)
		}
	}
	info, err := os.Lstat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.checkTrashFolder(info); err != nil {
		t.Errorf("Trash refused a folder without a disk: %v", err)
	}
}
