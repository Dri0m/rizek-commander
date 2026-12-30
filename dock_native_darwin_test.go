//go:build darwin

package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// Opt-in: AppKit needs the window server. This draws with the production view
// in an isolated test process, never replacing another application's Dock.
func TestDockNativeRendering(t *testing.T) {
	root := os.Getenv("RIZEK_DOCK_RENDER_TEST_DIR")
	if root == "" {
		t.Skip("set RIZEK_DOCK_RENDER_TEST_DIR for native AppKit drawing")
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"", "count", "decision", "warning", "failure", "pause", "stop", "success", "busy"} {
		name := marker
		if name == "" {
			name = "idle"
		}
		m := dockModel{Marker: marker, Badge: "5", Neutral: marker == "pause" || marker == "stop"}
		if marker != "" && marker != "success" {
			m.Bar = "progress"
			m.Fraction = .65
		}
		if marker == "busy" {
			m.Marker = ""
			m.Bar = "busy"
		}
		data, _ := json.Marshal(m)
		path := filepath.Join(root, name+".png")
		if !renderDockFixture(string(data), path) {
			t.Fatalf("native render %s failed", name)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() < 128 {
			t.Fatal("unexpected native image size")
		}
		_, _, _, a := img.At(0, 0).RGBA()
		if a != 0 {
			t.Fatal("background is not transparent")
		}
		colored := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				_, _, _, a := img.At(x, y).RGBA()
				if a > 0 {
					colored++
				}
			}
		}
		if colored < 100 {
			t.Fatal("empty rendering")
		}
	}
}
