// Gotong desktop shell (Wails v3). All the real work happens in core/;
// this file only opens a window, adds the menu-bar icon and forwards
// calls and events.
package main

import (
	"embed"
	"log"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/aslamabdurrohim/gotong/core/backend"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/tray-template.png
var trayIcon []byte

func main() {
	chat := &ChatService{Backend: &backend.Backend{}}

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
			// Keep running when the window is closed, so routines and the
			// webhook keep working. Quit from the menu-bar icon or ⌘Q.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	chat.wails = app

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Gotong",
		Width:            1100,
		Height:           720,
		BackgroundColour: application.NewRGB(24, 24, 27),
		URL:              "/",
	})

	// Closing the window hides it; Gotong stays in the menu bar.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	show := func() {
		window.Show()
		window.Focus()
	}
	// Clicking the Dock icon brings the window back.
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		show()
	})

	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayIcon)
	} else {
		tray.SetIcon(trayIcon)
	}
	tray.SetTooltip("Gotong")
	menu := application.NewMenu()
	menu.Add("Open Gotong").OnClick(func(*application.Context) { show() })
	menu.AddSeparator()
	menu.Add("Quit Gotong").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
