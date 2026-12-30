//go:build ignore

package main

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
)

func main() {
	root := os.Args[1]
	if err := os.MkdirAll(root, 0700); err != nil {
		panic(err)
	}
	images := map[string][]byte{}
	for _, spec := range []struct {
		name string
		w, h int
	}{{"01-landscape.png", 2400, 1200}, {"02-portrait.png", 800, 1600}, {"03-alpha.png", 900, 600}} {
		im := image.NewNRGBA(image.Rect(0, 0, spec.w, spec.h))
		for y := 0; y < spec.h; y++ {
			for x := 0; x < spec.w; x++ {
				c := color.NRGBA{R: 240, G: 40, B: 40, A: 255}
				if x >= spec.w/2 {
					c = color.NRGBA{R: 40, G: 210, B: 70, A: 255}
				}
				if y >= spec.h/2 {
					c.B = 240
				}
				if spec.name == "03-alpha.png" {
					c.A = 128
				}
				if x%128 < 3 || y%128 < 3 {
					c.R = 255
					c.G = 255
					c.B = 255
				}
				im.SetNRGBA(x, y, c)
			}
		}
		var data bytes.Buffer
		if err := png.Encode(&data, im); err != nil {
			panic(err)
		}
		images[spec.name] = data.Bytes()
	}
	animation := gif.GIF{Delay: []int{20, 20}, LoopCount: 0, Disposal: []byte{gif.DisposalBackground, gif.DisposalPrevious}}
	palette := color.Palette{color.Transparent, color.NRGBA{R: 255, A: 255}, color.NRGBA{B: 255, A: 255}}
	for frame := 0; frame < 2; frame++ {
		im := image.NewPaletted(image.Rect(0, 0, 300, 200), palette)
		for i := range im.Pix {
			im.Pix[i] = uint8(frame + 1)
		}
		animation.Image = append(animation.Image, im)
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &animation); err != nil {
		panic(err)
	}
	images["04-animated.gif"] = data.Bytes()
	images["05-corrupt.png"] = []byte("\x89PNG\r\n\x1a\ncorrupt")
	images["06-not-image.txt"] = []byte("Not an image")
	for name, data := range images {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			panic(err)
		}
	}
	f, err := os.Create(filepath.Join(root, "images.zip"))
	if err != nil {
		panic(err)
	}
	archive := zip.NewWriter(f)
	member, err := archive.Create("inside.png")
	if err != nil {
		panic(err)
	}
	if _, err = member.Write(images["01-landscape.png"]); err != nil {
		panic(err)
	}
	if err = archive.Close(); err != nil {
		panic(err)
	}
	if err = f.Close(); err != nil {
		panic(err)
	}
}
