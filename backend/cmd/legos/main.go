//go:build darwin && cgo && embedstatic

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"legos-factory/backend/internal/app"
)

func main() {
	if err := run(); err != nil {
		slog.Error("desktop stopped", "error", err)
		os.Exit(1)
	}
}

func run() (err error) {
	cfg, err := app.LoadDesktopConfig()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	paths := append(filepath.SplitList(os.Getenv("PATH")),
		"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin"))
	if err := os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator))); err != nil {
		return err
	}
	logDir := filepath.Join(home, "Library", "Logs", "Legos")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(logDir, "desktop.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	log := slog.New(slog.NewJSONHandler(io.MultiWriter(os.Stderr, file), nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	desktop, err := app.StartDesktop(ctx, *cfg, log)
	if err != nil {
		log.Error("desktop startup failed", "error", err)
		return err
	}
	var shutdownErr error
	closeDesktop := sync.OnceFunc(func() {
		shutdownErr = desktop.Close()
		log.Info("desktop stopped", "error", shutdownErr)
	})
	defer func() {
		closeDesktop()
		err = errors.Join(err, shutdownErr)
	}()

	native := application.New(application.Options{
		Name: "Legos", Logger: log,
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		OnShutdown: closeDesktop,
	})
	window := native.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "main", Title: "Legos", URL: "about:blank", Hidden: true,
		Width: 1320, Height: 860, MinWidth: 880, MinHeight: 620,
		Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInset},
	})
	// The page has no Wails runtime, so tell it about full screen: the window buttons it leaves room for disappear there.
	setFullscreen := func(on bool) {
		if on {
			window.ExecJS(`document.documentElement.dataset.fullscreen = "1"`)
		} else {
			window.ExecJS(`delete document.documentElement.dataset.fullscreen`)
		}
	}
	window.OnWindowEvent(events.Mac.WindowWillEnterFullScreen, func(*application.WindowEvent) { setFullscreen(true) })
	window.OnWindowEvent(events.Mac.WindowWillExitFullScreen, func(*application.WindowEvent) { setFullscreen(false) })
	// A reload loses the flag; the page announces itself again, so send the current state back.
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { go setFullscreen(window.IsFullscreen()) })
	launchURL := desktop.LaunchURL()
	failed := make(chan error, 2)
	var start sync.Once
	window.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
		start.Do(func() {
			if !restrictNavigation(window.NativeWindow(), launchURL) {
				failed <- errors.New("could not install the desktop navigation policy")
				native.Quit()
				return
			}
			window.SetURL(launchURL)
			window.Show()
		})
	})
	native.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			select {
			case <-ctx.Done():
			case err := <-desktop.Done():
				if err == nil {
					return
				}
				failed <- err
			}
			native.Quit()
		}()
	})
	if err := native.Run(); err != nil {
		return err
	}
	select {
	case err := <-failed:
		return err
	default:
		return nil
	}
}
