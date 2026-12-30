//go:build darwin && rizek_image_integration

package fsbrowser

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func imageViewerVips(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("vips", args...).CombinedOutput(); err != nil {
		t.Fatalf("vips %v: %v %s", args, err, out)
	}
}
func imageViewerReadImage(t *testing.T, b *Browser, url string) image.Image {
	t.Helper()
	response := httptest.NewRecorder()
	b.ImageViewerAssetMiddleware(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", url, nil))
	if response.Code != 200 {
		t.Fatalf("asset %s: %d %s", url, response.Code, response.Body.String())
	}
	im, _, err := image.Decode(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return im
}
func TestImageViewerRequiredNativeFormats(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.png")
	imageViewerTestPNG(t, source)
	b := imageViewerTestBrowser(t)
	for _, extension := range []string{"jpg", "png", "tif", "webp", "jxl", "heic", "avif"} {
		t.Run(extension, func(t *testing.T) {
			path := filepath.Join(root, "converted."+extension)
			imageViewerVips(t, "copy", source, path)
			ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
			if ready.State != "ready" || ready.Width != 1200 || ready.Height != 800 {
				t.Fatal(ready)
			}
			preview := imageViewerReadImage(t, b, ready.PreviewURL)
			r, g, blue, _ := preview.At(128, 128).RGBA()
			if r < 80*257 || r > 180*257 || g < 80*257 || blue < 120*257 {
				t.Fatalf("unexpected decoded color: %d %d %d", r, g, blue)
			}
		})
	}
	t.Run("EXIF orientation", func(t *testing.T) {
		jpeg, err := os.ReadFile(filepath.Join(root, "converted.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		// APP1 Exif, little-endian IFD0 with orientation=6 (rotate clockwise).
		exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
		oriented := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
		oriented = append(oriented, jpeg[2:]...)
		path := filepath.Join(root, "oriented.jpg")
		mustWriteFile(t, path, oriented)
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" || ready.Width != 800 || ready.Height != 1200 {
			t.Fatal(ready)
		}
		preview := imageViewerReadImage(t, b, ready.PreviewURL)
		if preview.Bounds().Dx() != 800 || preview.Bounds().Dy() != 1200 {
			t.Fatal(preview.Bounds())
		}
	})
	t.Run("16-bit tiled compressed TIFF", func(t *testing.T) {
		scaled := filepath.Join(root, "scaled.v")
		imageViewerVips(t, "linear", source, scaled, "257", "0")
		high := filepath.Join(root, "high.v")
		imageViewerVips(t, "cast", scaled, high, "ushort")
		rgb := filepath.Join(root, "rgb16.v")
		imageViewerVips(t, "copy", high, rgb, "--interpretation=rgb16")
		path := filepath.Join(root, "high.tif")
		imageViewerVips(t, "tiffsave", rgb, path, "--tile", "--compression=deflate")
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" {
			t.Fatal(ready)
		}
	})
	t.Run("alpha and ICC", func(t *testing.T) {
		im := image.NewNRGBA(image.Rect(0, 0, 100, 80))
		for y := 0; y < 80; y++ {
			for x := 0; x < 100; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: 230, G: 90, B: 20, A: 128})
			}
		}
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, im); err != nil {
			t.Fatal(err)
		}
		input := filepath.Join(root, "alpha.png")
		mustWriteFile(t, input, buffer.Bytes())
		path := filepath.Join(root, "icc.png")
		imageViewerVips(t, "pngsave", input, path, "--profile=/System/Library/ColorSync/Profiles/sRGB Profile.icc")
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" || ready.Format != "png" {
			t.Fatal(ready)
		}
		output := imageViewerReadImage(t, b, ready.PreviewURL)
		c := color.NRGBAModel.Convert(output.At(30, 30)).(color.NRGBA)
		if c.A != 128 || c.R < 225 || c.R > 235 {
			t.Fatalf("alpha/color changed: %#v", c)
		}
	})
	t.Run("animated GIF frame metadata and original asset", func(t *testing.T) {
		palette := color.Palette{color.Transparent, color.White, color.Black}
		one := image.NewPaletted(image.Rect(0, 0, 32, 24), palette)
		two := image.NewPaletted(one.Rect, palette)
		for i := range two.Pix {
			two.Pix[i] = 2
		}
		original := gif.GIF{Image: []*image.Paletted{one, two}, Delay: []int{7, 13}, Disposal: []byte{gif.DisposalBackground, gif.DisposalPrevious}, LoopCount: 3}
		var buffer bytes.Buffer
		if err := gif.EncodeAll(&buffer, &original); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "animated.gif")
		mustWriteFile(t, path, buffer.Bytes())
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" || ready.AnimationURL == "" || ready.Width != 32 || ready.Height != 24 {
			t.Fatal(ready)
		}
		response := httptest.NewRecorder()
		b.ImageViewerAssetMiddleware(http.NotFoundHandler()).ServeHTTP(response, httptest.NewRequest("GET", ready.AnimationURL, nil))
		if !bytes.Equal(response.Body.Bytes(), buffer.Bytes()) {
			t.Fatal("GIF was flattened or modified")
		}
	})
	t.Run("full sensor Sony ARW", func(t *testing.T) {
		path := os.Getenv("RIZEK_IMAGE_ARW_FIXTURE")
		if path == "" {
			t.Fatal("run scripts/verify-image-viewer-native.sh to provide the checksummed CC0 camera fixture")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "250784580ea527442c09004417bb0eead484f2bf3ee8f9121a776ac65bb50d0f" {
			t.Fatal("camera fixture checksum mismatch")
		}
		ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
		if ready.State != "ready" || ready.Width != 6024 || ready.Height != 4024 {
			t.Fatalf("expected demosaiced sensor image, got %#v", ready)
		}
		im := imageViewerReadImage(t, b, ready.TileBaseURL+"13/5_3.jpg")
		if im.Bounds().Dx() != 514 {
			t.Fatal("missing full resolution sensor tile")
		}
	})
}

// A procedural non-tiled source avoids allocating a source-sized fixture bitmap.
type imageViewerPanorama struct{}

func (imageViewerPanorama) ColorModel() color.Model { return color.NRGBAModel }
func (imageViewerPanorama) Bounds() image.Rectangle { return image.Rect(0, 0, 100000, 10000) }
func (imageViewerPanorama) At(x, y int) color.Color {
	if x%512 < 8 || y%512 < 8 {
		return color.NRGBA{255, 255, 255, 255}
	}
	if x < 50000 {
		return color.NRGBA{230, 40, uint8(40 + y/50), 255}
	}
	return color.NRGBA{40, 220, uint8(40 + y/50), 255}
}
func TestImageViewerPanorama(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panorama.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, imageViewerPanorama{}); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	b := imageViewerTestBrowser(t)
	ready := awaitImageViewer(t, b, b.OpenImageViewer(path).SessionID)
	if ready.State != "ready" || ready.Width != 100000 || ready.Height != 10000 {
		t.Fatal(ready)
	}
	for _, key := range []string{"17/0_0.jpg", "17/97_9.jpg", "17/195_19.jpg"} {
		im := imageViewerReadImage(t, b, ready.TileBaseURL+key)
		if im.Bounds().Dx() > 514 || im.Bounds().Dy() > 514 {
			t.Fatalf("unbounded tile: %s %v", key, im.Bounds())
		}
		white := color.NRGBAModel.Convert(im.At(2, 2)).(color.NRGBA)
		detail := color.NRGBAModel.Convert(im.At(32, 32)).(color.NRGBA)
		// JPEG tiles ring slightly beside the saturated detail.
		if white.R < 230 || white.G < 230 || detail == white {
			t.Fatalf("missing distant detail: %s white=%v detail=%v", key, white, detail)
		}
	}
	b.imageViewerMutex.Lock()
	root := b.imageViewerCurrent.root
	b.imageViewerMutex.Unlock()
	if err := imageViewerCheckDisk(root); err != nil {
		t.Fatal(err)
	}
	if err := b.CloseImageViewer(ready.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("panorama cache remained: %v", err)
	}
}
