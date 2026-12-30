//go:build darwin

package fsbrowser

import (
	"bytes"
	"crypto/rand"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestDropCachedDataReadsFromTheDevice is the positive control behind verify
// after write: a file is written and synced on a mounted disk image, its
// bytes are then changed in the image's backing file (behind the filesystem
// cache), and the read-back has to notice. It attaches disk images, so it
// only runs on request: RIZEK_VERIFY_DEVICE_TEST=1.
func TestDropCachedDataReadsFromTheDevice(t *testing.T) {
	if os.Getenv("RIZEK_VERIFY_DEVICE_TEST") == "" {
		t.Skip("set RIZEK_VERIFY_DEVICE_TEST=1 to attach test disk images")
	}
	for _, filesystem := range []struct {
		name string
		args []string
	}{
		{name: "APFS", args: []string{"-fs", "APFS"}},
		{name: "HFS+", args: []string{"-fs", "HFS+"}},
		{name: "ExFAT", args: []string{"-fs", "ExFAT", "-layout", "NONE"}},
		{name: "FAT32", args: []string{"-fs", "MS-DOS FAT32", "-layout", "NONE"}},
	} {
		t.Run(filesystem.name, func(t *testing.T) {
			root := t.TempDir()
			image := filepath.Join(root, "volume.dmg")
			mount := filepath.Join(root, "mount")
			mustMkdir(t, mount)
			create := append([]string{"create", "-size", "64m", "-volname", "RZVERIFY", "-type", "UDIF", "-o", image}, filesystem.args...)
			if output, err := exec.Command("hdiutil", create...).CombinedOutput(); err != nil {
				t.Fatalf("create image: %v\n%s", err, output)
			}
			if output, err := exec.Command("hdiutil", "attach", image, "-mountpoint", mount, "-nobrowse").CombinedOutput(); err != nil {
				t.Fatalf("attach image: %v\n%s", err, output)
			}
			t.Cleanup(func() { _ = exec.Command("hdiutil", "detach", mount, "-force").Run() })

			for _, size := range []int{5000, 300_000, 4 << 20} {
				for _, drop := range []bool{false, true} {
					data := make([]byte, size)
					if _, err := rand.Read(data); err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(mount, "file.bin")
					file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := file.Write(data); err != nil {
						t.Fatal(err)
					}
					if err := barrierSync(file); err != nil {
						t.Fatal(err)
					}
					if err := file.Close(); err != nil {
						t.Fatal(err)
					}
					changeBytesInImage(t, image, data[size/2:size/2+64])

					reopened, err := os.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					if drop {
						if err := dropCachedData(reopened, int64(size)); err != nil {
							t.Fatal(err)
						}
					}
					got, err := io.ReadAll(reopened)
					_ = reopened.Close()
					if err != nil {
						t.Fatal(err)
					}
					detected := !bytes.Equal(got, data)
					if drop && !detected {
						t.Fatalf("%d bytes: the read-back did not see a change made behind the cache", size)
					}
					if !drop {
						// Usually false: the control that a plain reopen is served from memory.
						t.Logf("%d bytes, plain reopen saw the change: %v", size, detected)
					}
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

// changeBytesInImage flips the first byte of marker inside a raw disk image.
func changeBytesInImage(t *testing.T, image string, marker []byte) {
	t.Helper()
	file, err := os.OpenFile(image, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	contents, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	index := bytes.Index(contents, marker)
	if index < 0 {
		t.Fatal("written bytes were not found in the disk image")
	}
	if _, err := file.WriteAt([]byte{contents[index] ^ 0xff}, int64(index)); err != nil {
		t.Fatal(err)
	}
	if err := file.Sync(); err != nil {
		t.Fatal(err)
	}
}
