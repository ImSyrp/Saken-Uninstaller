package main

import (
	"embed"
	"os"
	"strconv"
	"strings"
	"time"

	"saken/internal/system"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func waitForRelaunchParentIfPresent() {
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, "--relaunch-pid=") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(arg, "--relaunch-pid="))
		if pid, err := strconv.Atoi(raw); err == nil && pid > 0 {
			system.WaitForProcessExit(pid, 5*time.Second)
		}
		return
	}
}

func main() {
	waitForRelaunchParentIfPresent()
	if shouldRunCLI(os.Args) {
		attachParentConsoleIfNeeded()
		// CLI commands run directly under the caller's token without GUI auto-elevation.
		app := NewApp()
		os.Exit(runCLI(os.Args[1:], app, os.Stdout, os.Stderr))
	}
	app := NewApp()
	if app.ShouldAutoElevate(os.Args) {
		if err := app.provider.RelaunchElevated("--elevate-attempted"); err == nil {
			return
		}
	}

	err := wails.Run(&options.App{
		Title:     "Saken Uninstaller",
		Width:     1280,
		Height:    800,
		MinWidth:  960,
		MinHeight: 640,
		Frameless: true,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "saken-uninstaller-imsyrp-single-instance-v1",
			OnSecondInstanceLaunch: app.onSecondInstanceLaunch,
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop:     true,
			DisableWebViewDrop: false,
			CSSDropProperty:    "--wails-drop-target",
			CSSDropValue:       "drop",
		},
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: system.IconAssetMiddleware(),
		},
		BackgroundColour: &options.RGBA{R: 9, G: 9, B: 11, A: 255},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		reportStartupError(err)
		os.Exit(1)
	}
}
