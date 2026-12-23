//go:build !android && !ios

package main

import (
	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func setupDesktopTray(app *application.App, mainWindow *application.WebviewWindow, farmSvc *service.FarmService) {
	tray := app.SystemTray.New()
	tray.SetLabel("ASIC Monitor")
	trayMenu := app.NewMenu()
	trayMenu.Add("Открыть панель управления").OnClick(func(ctx *application.Context) {
		mainWindow.Show()
		mainWindow.Focus()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("🚀 Плавный запуск всех").OnClick(func(ctx *application.Context) {
		farmSvc.SmoothBatchAction("", "resume", 3)
	})
	trayMenu.Add("🛑 Плавная пауза всех").OnClick(func(ctx *application.Context) {
		farmSvc.SmoothBatchAction("", "pause", 3)
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Выход").OnClick(func(ctx *application.Context) {
		app.Quit()
	})
	tray.SetMenu(trayMenu)
}
