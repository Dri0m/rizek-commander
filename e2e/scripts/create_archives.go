package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/DataDog/zstd"
)

var fixtureTime = time.Date(2026, 5, 13, 7, 5, 0, 0, time.UTC)

func main() {
	if len(os.Args) < 3 {
		fatalf("usage: create_archives <target-dir> <root|browser|clutter-browser|paged-browser>")
	}
	targetDir := os.Args[1]
	mode := os.Args[2]
	switch mode {
	case "root":
		mustWriteTarGzip(filepath.Join(targetDir, "archive.tar.gz"), []tarFixtureEntry{{Name: "archive/readme.txt", Body: []byte("root archive\n")}})
	case "browser":
		mustMkdir(targetDir)
		nestedZip := zipBytes(map[string][]byte{"inner.txt": []byte("nested zip\n")})
		streamGz := gzipBytes([]byte("stream gzip\n"))
		streamZst := zstdBytes([]byte("stream zstd\n"))
		mustWriteZip(filepath.Join(targetDir, "browse.zip"), map[string][]byte{
			"docs/readme.txt": []byte("zip readme\n"),
			"docs/nested.zip": nestedZip,
			"docs/stream.gz":  streamGz,
		})
		tarEntries := []tarFixtureEntry{
			{Name: "docs/readme.txt", Body: []byte("tar readme\n")},
			{Name: "docs/stream.zst", Body: streamZst},
		}
		mustWriteTar(filepath.Join(targetDir, "browse.tar"), tarEntries)
		mustWriteTarGzip(filepath.Join(targetDir, "browse.tar.gz"), tarEntries)
		mustWriteTarZstd(filepath.Join(targetDir, "browse.tar.zst"), tarEntries)
		mustWriteFile(filepath.Join(targetDir, "stream.gz"), streamGz)
		mustWriteFile(filepath.Join(targetDir, "stream.zst"), streamZst)
	case "clutter-browser":
		mustWriteZip(filepath.Join(targetDir, "clutter.zip"), map[string][]byte{
			"keep.txt":            []byte("keep\n"),
			".DS_Store":           []byte("finder metadata\n"),
			"__MACOSX/._keep.txt": []byte("archive metadata\n"),
			"docs/readme.txt":     []byte("readme\n"),
		})
	case "paged-browser":
		mustMkdir(targetDir)
		entries := make(map[string][]byte, 520)
		tarEntries := make([]tarFixtureEntry, 0, 520)
		for index := 0; index < 520; index++ {
			name := fmt.Sprintf("item-%04d.txt", index)
			body := []byte(fmt.Sprintf("paged archive item %04d\n", index))
			entries[name] = body
			tarEntries = append(tarEntries, tarFixtureEntry{Name: name, Body: body})
		}
		mustWriteZip(filepath.Join(targetDir, "paged.zip"), entries)
		mustWriteTar(filepath.Join(targetDir, "paged.tar"), tarEntries)
	default:
		fatalf("unknown mode %q", mode)
	}
}

type tarFixtureEntry struct {
	Name string
	Body []byte
}

func mustWriteZip(target string, entries map[string][]byte) {
	mustMkdir(filepath.Dir(target))
	file, err := os.Create(target)
	if err != nil {
		fatalf("create zip: %v", err)
	}
	writer := zip.NewWriter(file)
	for _, name := range sortedArchiveNames(entries) {
		body := entries[name]
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		header.SetModTime(fixtureTime)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			fatalf("create zip entry: %v", err)
		}
		if _, err := entry.Write(body); err != nil {
			fatalf("write zip entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		fatalf("close zip writer: %v", err)
	}
	if err := file.Close(); err != nil {
		fatalf("close zip file: %v", err)
	}
	mustChtimes(target)
}

func zipBytes(entries map[string][]byte) []byte {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range sortedArchiveNames(entries) {
		body := entries[name]
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o644)
		header.SetModTime(fixtureTime)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			fatalf("create nested zip entry: %v", err)
		}
		if _, err := entry.Write(body); err != nil {
			fatalf("write nested zip entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		fatalf("close nested zip: %v", err)
	}
	return buffer.Bytes()
}

func sortedArchiveNames(entries map[string][]byte) []string {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func mustWriteTar(target string, entries []tarFixtureEntry) {
	mustMkdir(filepath.Dir(target))
	file, err := os.Create(target)
	if err != nil {
		fatalf("create tar: %v", err)
	}
	writer := tar.NewWriter(file)
	writeTarEntries(writer, entries)
	if err := writer.Close(); err != nil {
		fatalf("close tar writer: %v", err)
	}
	if err := file.Close(); err != nil {
		fatalf("close tar file: %v", err)
	}
	mustChtimes(target)
}

func mustWriteTarGzip(target string, entries []tarFixtureEntry) {
	mustMkdir(filepath.Dir(target))
	file, err := os.Create(target)
	if err != nil {
		fatalf("create tgz: %v", err)
	}
	gzipWriter := gzip.NewWriter(file)
	gzipWriter.ModTime = fixtureTime
	writer := tar.NewWriter(gzipWriter)
	writeTarEntries(writer, entries)
	if err := writer.Close(); err != nil {
		fatalf("close tgz tar writer: %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		fatalf("close gzip writer: %v", err)
	}
	if err := file.Close(); err != nil {
		fatalf("close tgz file: %v", err)
	}
	mustChtimes(target)
}

func mustWriteTarZstd(target string, entries []tarFixtureEntry) {
	mustMkdir(filepath.Dir(target))
	file, err := os.Create(target)
	if err != nil {
		fatalf("create tzst: %v", err)
	}
	zstdWriter := zstd.NewWriterLevel(file, zstd.DefaultCompression)
	writer := tar.NewWriter(zstdWriter)
	writeTarEntries(writer, entries)
	if err := writer.Close(); err != nil {
		fatalf("close tzst tar writer: %v", err)
	}
	if err := zstdWriter.Close(); err != nil {
		fatalf("close zstd writer: %v", err)
	}
	if err := file.Close(); err != nil {
		fatalf("close tzst file: %v", err)
	}
	mustChtimes(target)
}

func writeTarEntries(writer *tar.Writer, entries []tarFixtureEntry) {
	dirs := map[string]bool{}
	for _, entry := range entries {
		dir := filepath.ToSlash(filepath.Dir(entry.Name))
		if dir != "." && !dirs[dir] {
			if err := writer.WriteHeader(&tar.Header{Name: dir + "/", Typeflag: tar.TypeDir, Mode: 0o755, ModTime: fixtureTime}); err != nil {
				fatalf("write tar dir: %v", err)
			}
			dirs[dir] = true
		}
		header := &tar.Header{Name: entry.Name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(entry.Body)), ModTime: fixtureTime}
		if err := writer.WriteHeader(header); err != nil {
			fatalf("write tar header: %v", err)
		}
		if _, err := writer.Write(entry.Body); err != nil {
			fatalf("write tar body: %v", err)
		}
	}
}

func gzipBytes(body []byte) []byte {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	writer.ModTime = fixtureTime
	if _, err := writer.Write(body); err != nil {
		fatalf("write gzip bytes: %v", err)
	}
	if err := writer.Close(); err != nil {
		fatalf("close gzip bytes: %v", err)
	}
	return buffer.Bytes()
}

func zstdBytes(body []byte) []byte {
	var buffer bytes.Buffer
	writer := zstd.NewWriterLevel(&buffer, zstd.DefaultCompression)
	if _, err := writer.Write(body); err != nil {
		fatalf("write zstd bytes: %v", err)
	}
	if err := writer.Close(); err != nil {
		fatalf("close zstd bytes: %v", err)
	}
	return buffer.Bytes()
}

func mustWriteFile(target string, body []byte) {
	mustMkdir(filepath.Dir(target))
	if err := os.WriteFile(target, body, 0o644); err != nil {
		fatalf("write file: %v", err)
	}
	mustChtimes(target)
}

func mustMkdir(path string) {
	if err := os.MkdirAll(path, 0o755); err != nil {
		fatalf("mkdir: %v", err)
	}
}

func mustChtimes(path string) {
	if err := os.Chtimes(path, fixtureTime, fixtureTime); err != nil {
		fatalf("chtimes: %v", err)
	}
}

func fatalf(format string, args ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
