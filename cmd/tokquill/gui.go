//go:build production || bindings

package main

import (
	"github.com/realli07kkk/tokquill/frontend"
	"github.com/realli07kkk/tokquill/internal/core"
	"github.com/realli07kkk/tokquill/internal/desktop"
	"github.com/realli07kkk/tokquill/internal/platform"
	"github.com/realli07kkk/tokquill/internal/service"
	"github.com/wailsapp/wails/v3/pkg/application"
	"log/slog"
)

func init() { desktopEntry = runWindow }
func runWindow(s *service.Service) error {
	if e := checkDesktop(); e != nil {
		return e
	}
	l, e := platform.Lock(s.Config.Work, "instance")
	if e != nil {
		return e
	}
	defer l.Close()
	var app *application.App
	bridge, stop := desktop.New(s, func() string {
		path, e := app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).PromptForSingleSelection()
		if e != nil {
			return ""
		}
		return path
	})
	defer stop()
	app = application.New(application.Options{
		Name: "TokQuill", Logger: slog.New(slog.DiscardHandler),
		Services: []application.Service{application.NewService(bridge)},
		Assets:   application.AssetOptions{Handler: application.BundledAssetFileServer(frontend.Files), DisableLogging: true},
		Mac:      application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}, OnShutdown: stop,
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "TokQuill", URL: "/", Width: 1240, Height: 815, MinWidth: 940, MinHeight: 650,
		ZoomControlEnabled: true, BackgroundColour: application.NewRGB(245, 245, 247),
		// 由页面标识可拖动的空白区，避免原生拖动层截走筛选控件的点击。
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
			Backdrop: application.MacBackdropTranslucent,
		},
	})
	if app.Run() != nil {
		return core.Code("DESKTOP_UNAVAILABLE")
	}
	return nil
}
