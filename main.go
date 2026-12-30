package main

import (
	"embed"
	"fmt"
	"net/http"
	"os"

	"github.com/Dri0m/rizek-commander/internal/fsbrowser"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if handled, err := fsbrowser.RunImageViewerDecoder(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// Create an instance of the app structure
	app := NewApp()

	// Create application with options
	err := wails.Run(&options.App{
		Title:            "Řízek Commander",
		Width:            1280,
		Height:           820,
		AssetServer:      newAssetServerOptions(app),
		StartHidden:      os.Getenv("RIZEK_START_HIDDEN") == "1",
		BackgroundColour: options.NewRGB(239, 240, 240),
		Mac: &mac.Options{
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: true,
				HideTitle:                  false,
				HideTitleBar:               false,
				FullSizeContent:            false,
				UseToolbar:                 false,
				HideToolbarSeparator:       true,
			},
			Appearance: mac.NSAppearanceNameAqua,
		},
		OnStartup:  app.startup,
		OnDomReady: app.domReady,
		OnShutdown: app.shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}

func newAssetServerOptions(app *App) *assetserver.Options {
	return &assetserver.Options{
		Assets: assets,
		Middleware: func(next http.Handler) http.Handler {
			return app.browser.ImageViewerAssetMiddleware(app.browser.ThumbnailAssetMiddleware(next))
		},
	}
}
