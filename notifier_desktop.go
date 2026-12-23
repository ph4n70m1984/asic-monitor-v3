//go:build !android && !ios

package main

import (
	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func newFarmServiceWithNotifier() (*service.FarmService, []application.Service) {
	n := notifications.New()
	return service.NewFarmService(n), []application.Service{application.NewService(n)}
}
