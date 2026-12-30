//go:build darwin

package fsbrowser

/*
#include <stdlib.h>
#include "image_viewer_native.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

func imageViewerLibrary() (string, error) {
	for _, dir := range []string{"/opt/homebrew/lib", "/usr/local/lib"} {
		path := filepath.Join(dir, "libvips.42.dylib")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", errors.New("Image viewer needs libvips 8.18 or newer. Install it with: brew install vips")
}

func imageViewerProcessMemory(pid int) uint64 {
	return uint64(C.rizek_image_process_memory(C.int(pid)))
}

func runImageViewerNative(library, root string, jobs io.Reader, output io.Writer) error {
	clibrary := C.CString(library)
	defer C.free(unsafe.Pointer(clibrary))
	buffer := make([]byte, 2048)
	image := C.rizek_image_init(clibrary, (*C.char)(unsafe.Pointer(&buffer[0])), C.int(len(buffer)))
	if image == nil {
		return fmt.Errorf("image decoder: %s", strings.TrimRight(string(buffer), "\x00"))
	}
	defer C.rizek_image_close(image)
	// A warm decoder waits here, with libvips ready, until its source is staged.
	loader, err := readImageViewerLoader(jobs)
	if loader == "" || err != nil {
		return err
	}
	input := filepath.Join(root, "source")
	cinput, cloader := C.CString(input), C.CString(loader)
	defer C.free(unsafe.Pointer(cinput))
	defer C.free(unsafe.Pointer(cloader))
	if C.rizek_image_load(image, cinput, cloader, (*C.char)(unsafe.Pointer(&buffer[0])), C.int(len(buffer))) != 0 {
		return fmt.Errorf("image decoder: %s", strings.TrimRight(string(buffer), "\x00"))
	}
	width, height := int(C.rizek_image_width(image)), int(C.rizek_image_height(image))
	if err := validateImageViewerDimensions(width, height, loader); err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	if loader == "gifload" {
		pages := int(C.rizek_image_pages(image))
		if pages < 1 || int64(width)*int64(height) > imageViewerAnimationPixels/int64(pages) {
			return errors.New("Animated image exceeds the 128 MiB frame budget")
		}
		return encoder.Encode(imageViewerDecodeUpdate{Width: width, Height: height, Animation: true, Ready: true})
	}
	sourceInfo, err := os.Stat(input)
	if err != nil {
		return err
	}
	if err := validateImageViewerStorage(width, height, int(C.rizek_image_pixel_bytes(image)), sourceInfo.Size()); err != nil {
		return err
	}
	if C.rizek_image_prepare(image) != 0 {
		return fmt.Errorf("convert image color and orientation: %s", C.GoString(C.rizek_image_error(image)))
	}
	width, height = int(C.rizek_image_width(image)), int(C.rizek_image_height(image))
	alpha := C.rizek_image_alpha(image) != 0
	maxLevel, previewLevel := imageViewerMaxLevel(width, height), imageViewerPreviewLevel(width, height)
	preview := C.CString(filepath.Join(root, "preview."+imageViewerFormat(alpha)))
	defer C.free(unsafe.Pointer(preview))
	if C.rizek_image_preview(image, preview, C.int(1)<<(maxLevel-previewLevel)) != 0 {
		return fmt.Errorf("decode image: %s", C.GoString(C.rizek_image_error(image)))
	}
	update := imageViewerDecodeUpdate{Width: width, Height: height, Alpha: alpha}
	if err := encoder.Encode(update); err != nil {
		return err
	}
	// A full-resolution preview already covers every zoom level.
	if previewLevel < maxLevel {
		tiles := C.CString(filepath.Join(root, "tiles"))
		defer C.free(unsafe.Pointer(tiles))
		if C.rizek_image_tiles(image, tiles) != 0 {
			return fmt.Errorf("prepare image tiles: %s", C.GoString(C.rizek_image_error(image)))
		}
	}
	update.Ready = true
	return encoder.Encode(update)
}
