//go:build android

package main

import (
	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func newFarmServiceWithNotifier() (*service.FarmService, []application.Service) {
	// На Android не регистрируем Linux D-Bus NotificationService
	return service.NewFarmService(nil), nil
}
