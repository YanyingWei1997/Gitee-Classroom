package main

import (
	"embed"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"

	"classroom.local/gitee"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed ui/*
var assets embed.FS

//go:embed ui/tray.png
var icon []byte

func main() {
	if askpass() {
		return
	}
	if environmentCheck() || !preflight() {
		return
	}
	service := newService()
	source, _ := fs.Sub(assets, "ui")
	var win *application.WebviewWindow
	var mu sync.Mutex
	show := func() {
		mu.Lock()
		w := win
		mu.Unlock()
		if w != nil {
			w.Show()
			w.UnMinimise()
			w.Focus()
		}
	}
	app := application.New(application.Options{
		Name: "码云助手", Description: "用于上传、下载和同步 Gitee 项目", Icon: icon,
		Windows: desktopOptions(), ErrorHandler: startupError,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Mac:            application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: false},
		SingleInstance: &application.SingleInstanceOptions{UniqueID: "cn.classroom.gitee-assistant.go.v1", OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() }},
		Services:       []application.Service{application.NewService(service)},
		Assets: application.AssetOptions{
			Handler:    application.BundledAssetFileServer(source),
			Middleware: classroom.WithReleaseNotices,
		},
		ShouldQuit: func() bool { return service.canIdle() == nil },
	})
	service.open = app.Browser.OpenURL
	service.copy = app.Clipboard.SetText
	service.pick = func(title string) (string, error) {
		return app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).SetTitle(title).PromptForSingleSelection()
	}
	service.update = func(event, line string) {
		app.Event.Emit(event, line)
		if event == "classroom:login" && strings.HasPrefix(line, "ok:") {
			show()
		}
	}
	service.exit = func() bool {
		if service.canIdle() != nil {
			return false
		}
		app.Quit()
		return true
	}
	w := app.Window.NewWithOptions(application.WebviewWindowOptions{Title: "码云助手", Name: "classroom", Width: 1120, Height: 720, MinWidth: 700, MinHeight: 540, URL: "/", DevToolsEnabled: false})
	mu.Lock()
	win = w
	mu.Unlock()
	service.save = func(filename string) (string, error) {
		path, err := app.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
			Title: "导出小组贡献记录", Filename: filename, CanCreateDirectories: true, Window: w,
			Filters: []application.FileFilter{{DisplayName: "Excel 工作簿", Pattern: "*.xlsx"}},
		}).PromptForSingleSelection()
		// Wails v3.1.0 的 Windows 取消错误未公开；升级 Wails 时重新核对。
		if path == "" && err != nil && err.Error() == "cancelled by user" {
			return "", nil
		}
		return path, err
	}
	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) { e.Cancel(); w.Hide() })
	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("码云助手")
	menu := app.NewMenu()
	menu.Add("打开码云助手").OnClick(func(*application.Context) { show() })
	menu.Add("换人／退出登录").OnClick(func(*application.Context) {
		if err := service.Logout(); err != nil {
			show()
			app.Event.Emit("classroom:notice", err.Error())
			return
		}
		show()
		app.Event.Emit("classroom:reset")
	})
	menu.AddSeparator()
	var noticesWindowMu sync.Mutex
	menu.Add("开源许可").OnClick(func(*application.Context) {
		noticesWindowMu.Lock()
		defer noticesWindowMu.Unlock()
		const name = "open-source-licenses"
		if existing, ok := app.Window.GetByName(name); ok {
			existing.Show()
			existing.Focus()
			return
		}
		app.Window.NewWithOptions(application.WebviewWindowOptions{
			Name: name, Title: "码云助手 · 开源许可", URL: classroom.ReleaseNoticesPath,
			Width: 860, Height: 640,
		})
	})
	menu.Add("彻底退出").OnClick(func(*application.Context) {
		if !service.exit() {
			show()
			app.Event.Emit("classroom:notice", "请等当前操作结束，再退出")
		}
	})
	tray.SetMenu(menu)
	if err := app.Run(); err != nil {
		os.Stderr.WriteString("无法启动码云助手。\n")
		os.Exit(1)
	}
}
