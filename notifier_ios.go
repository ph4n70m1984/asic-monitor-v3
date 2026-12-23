//go:build ios

package main

import (
	"asic-monitor/internal/service"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func newFarmServiceWithNotifier() (*service.FarmService, []application.Service) {
	// На iOS десктопный NotificationService не используется
	return service.NewFarmService(nil), nil
}
