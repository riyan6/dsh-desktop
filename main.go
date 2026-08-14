package main

import (
	"embed"
	"log/slog"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Wails uses Go's `embed` package to embed the frontend files into the
// binary. Any files in the frontend/dist folder are embedded and served by
// the asset server.

//go:embed all:frontend/dist
var assets embed.FS

// main initialises the DSH service, refreshes the initial status, then
// creates the Wails application. When DSH web is already running the main
// window is created directly pointing at the DSH URL so the user never sees
// a bootstrap flash; otherwise the local bootstrap page is shown.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	// 1. Create the service.
	service := NewDSHService()

	// 2. Refresh the initial status (dsh executable + web probe).
	initial := service.RefreshStatus()

	// 3. Decide the initial URL.
	initialURL := "/"
	if initial.Installed && initial.Running {
		initialURL = initial.URL
		if initialURL == "" {
			initialURL = DefaultDSHURL
		}
	}
	slog.Info("initial status", "installed", initial.Installed, "running", initial.Running, "url", initialURL)

	// 4. Create the application.
	app := application.New(application.Options{
		Name:        "DSH Desktop",
		Description: "DSH Desktop - Wails wrapper for the DSH Web UI",
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: func() {
			// Only terminate the dsh process this app started.
			// (Wails also invokes the service's ServiceShutdown method
			// automatically; this explicit call makes the intent clear.)
			service.ServiceShutdown()
		},
	})

	// 5. Create the main window.
	mainWindow := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "DSH Desktop",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 600,
		// Keep the native system title bar (no frameless window).
		URL:              initialURL,
		BackgroundColour: application.NewRGB(255, 255, 255),
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
		},
		// The bootstrap page is the only page that may need devtools;
		// the DSH web page itself is a remote origin.
		DevToolsEnabled: false,
	})

	// 6. Save the window reference into the service.
	service.setWindow(mainWindow)

	// 7. Run the application. This blocks until the app exits.
	if err := app.Run(); err != nil {
		slog.Error("application error", "error", err)
		os.Exit(1)
	}
}
