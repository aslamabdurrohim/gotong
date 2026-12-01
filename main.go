// Gotong desktop shell (Wails v3). All the real work happens in core/;
// this file only opens a window and forwards calls and events.
package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	chat := &ChatService{}

	app := application.New(application.Options{
		Name:        "Gotong",
		Description: "Personal AI agents in a chat",
		Services: []application.Service{
			application.NewService(chat),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	chat.wails = app

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Gotong",
		Width:            1100,
		Height:           720,
		BackgroundColour: application.NewRGB(24, 24, 27),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
