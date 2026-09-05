package main

import (
	"embed"
	"log/slog"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Wails uses Go's `embed` package to embed the frontend files into the
// binary. Any files in the frontend/dist folder are embedded and served by
// the asset server.

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

//go:embed build/tray-whale.png
var trayIcon []byte

// settingsWindowName is the unique window name of the settings window, used
// with WindowManager.GetByName to reuse a still-open settings window.
const settingsWindowName = "settings"

// openSettingsWindow shows the settings window, creating it on first use.
// Closing the settings window destroys it; the next call recreates it.
func openSettingsWindow(app *application.App) {
	if w, ok := app.Window.GetByName(settingsWindowName); ok {
		if !w.IsVisible() {
			w.Show()
		}
		w.Restore()
		w.Focus()
		return
	}
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             settingsWindowName,
		Title:            "应用设置 - Deepseek Harness Desktop",
		Width:            780,
		Height:           620,
		MinWidth:         620,
		MinHeight:        480,
		URL:              "/settings.html",
		BackgroundColour: application.NewRGB(255, 255, 255), // settings page fills the window with a white card
		DevToolsEnabled:  false,
	})
}

// main initialises the DSH service, refreshes the initial status, then
// creates the Wails application. When DSH web is already running the main
// window is created directly pointing at the DSH URL so the user never sees
// a bootstrap flash; otherwise the local bootstrap page is shown.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	// 1. Load settings and create the services.
	settingsStore := NewSettingsStore()
	service := NewDSHService(settingsStore)
	settingsService := NewSettingsService(settingsStore)
	defer service.ServiceShutdown()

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
		Name:        "Deepseek Harness Desktop",
		Description: "Deepseek Harness Desktop - Wails wrapper for the DSH Web UI",
		Icon:        appIcon,
		Services: []application.Service{
			application.NewService(service),
			application.NewService(settingsService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.deepseek.harness.desktop",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if mainWindow := service.mainWindowRef(); mainWindow != nil {
					if !mainWindow.IsVisible() {
						mainWindow.Show()
					}
					mainWindow.Restore()
					mainWindow.Focus()
				}
			},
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
		Title:     "Deepseek Harness Desktop",
		Width:     1280,
		Height:    800,
		MinWidth:  900,
		MinHeight: 600,
		// Standard title bar prevents overlap with website logo (traffic lights vs Deepseek logo).
		URL:              initialURL,
		BackgroundColour: application.NewRGB(255, 255, 255),
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarDefault,
		},
		// The bootstrap page is the only page that may need devtools;
		// the DSH web page itself is a remote origin.
		DevToolsEnabled: false,
	})

	showMainWindow := func() {
		if !mainWindow.IsVisible() {
			mainWindow.Show()
		}
		mainWindow.Focus()
		mainWindow.Restore()
	}

	// 6. Create system tray. On macOS the tray icon should be a monochrome
	// template image (black on transparent); the system tints it to match
	// the menu bar (light/dark). The main app icon (color, rounded) looks
	// like a dock tile with a white background in the menu bar.
	// Windows ignores SetTemplateIcon, so fall back to the full-color icon there.
	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayIcon)
	} else {
		tray.SetIcon(appIcon)
	}
	tray.SetTooltip("Deepseek Harness Desktop")
	tray.OnClick(showMainWindow)
	tray.OnDoubleClick(showMainWindow)

	trayMenu := application.NewMenu()
	trayMenu.Add("显示主界面").OnClick(func(ctx *application.Context) {
		showMainWindow()
	})
	trayMenu.Add("应用设置").OnClick(func(ctx *application.Context) {
		openSettingsWindow(app)
	})
	trayMenu.AddSeparator()
	trayMenu.Add("退出应用").OnClick(func(ctx *application.Context) {
		service.ServiceShutdown()
		app.Quit()
	})
	tray.SetMenu(trayMenu)

	// When user clicks 'X' (window close button), exit the application immediately.
	mainWindow.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		service.ServiceShutdown()
		app.Quit()
	})

	// 7. Save the window reference into the service.
	service.setWindow(mainWindow)

	// 8. Run the application. This blocks until the app exits.
	if err := app.Run(); err != nil {
		slog.Error("application error", "error", err)
		os.Exit(1)
	}
}
