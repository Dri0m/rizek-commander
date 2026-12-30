package fsbrowser

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/gzip"
	"os"
	"testing"
	"time"

	"github.com/DataDog/zstd"
)

type tarEntry struct {
	name     string
	contents string
	typeflag byte
	linkname string
	// dirMode is the mode of a folder; 0 means 0o755.
	dirMode int64
}

func createTar(t *testing.T, target string, entries []tarEntry) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := tar.NewWriter(file)
	writeTarEntries(t, writer, entries)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func createZip(t *testing.T, target string, entries map[string]string) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for name, contents := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func createTarGzip(t *testing.T, target string, entries []tarEntry) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)
	writeTarEntries(t, tarWriter, entries)
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
}

func createTarZstd(t *testing.T, target string, entries []tarEntry) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zstdWriter := zstd.NewWriter(file)
	tarWriter := tar.NewWriter(zstdWriter)
	writeTarEntries(t, tarWriter, entries)
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zstdWriter.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTarEntries(t *testing.T, writer *tar.Writer, entries []tarEntry) {
	t.Helper()
	for _, entry := range entries {
		if entry.typeflag == tar.TypeDir {
			if err := writer.WriteHeader(&tar.Header{
				Name: entry.name, Mode: cmp.Or(entry.dirMode, 0o755), Typeflag: tar.TypeDir, ModTime: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if entry.typeflag == tar.TypeSymlink {
			if err := writer.WriteHeader(&tar.Header{
				Name: entry.name, Mode: 0o777, Typeflag: tar.TypeSymlink,
				Linkname: entry.linkname, ModTime: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if entry.typeflag == tar.TypeFifo || entry.typeflag == tar.TypeChar || entry.typeflag == tar.TypeBlock || entry.typeflag == tar.TypeLink {
			if err := writer.WriteHeader(&tar.Header{
				Name: entry.name, Mode: 0o644, Typeflag: entry.typeflag,
				Linkname: entry.linkname, ModTime: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		data := []byte(entry.contents)
		if err := writer.WriteHeader(&tar.Header{
			Name: entry.name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
}
