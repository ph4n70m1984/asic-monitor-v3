//go:build android || ios

package main

import (
	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func setupDesktopTray(_ *application.App, _ *application.WebviewWindow, _ *service.FarmService) {
}
