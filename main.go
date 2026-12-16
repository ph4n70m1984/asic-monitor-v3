package main

import (
	"embed"
	"io/fs"
	"log"

	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	distFS, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Printf("fs.Sub error: %v", err)
		return
	}

	notifier, extraServices := createNotifier()
	farmSvc := service.NewFarmService(notifier)

	services := []application.Service{
		application.NewService(farmSvc),
	}
	services = append(services, extraServices...)

	app := application.New(application.Options{
		Name:        "ASIC Monitor v3.0",
		Description: "Автономный мониторинг и управление ASIC-фермами",
		Services:    services,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(distFS),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	mainWindow := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "ASIC Monitor v3.0",
		Width:            1120,
		Height:           840,
		MinWidth:         390,
		MinHeight:        640,
		BackgroundColour: application.NewRGB(248, 250, 252),
		URL:              "/",
	})

	setupDesktopTray(app, mainWindow, farmSvc)

	if err := app.Run(); err != nil {
		log.Printf("app.Run error: %v", err)
	}
}
