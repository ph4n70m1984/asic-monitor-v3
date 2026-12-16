//go:build android

package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func createNotifier() (*notifications.NotificationService, []application.Service) {
	// Не регистрируем Linux D-Bus NotificationService на Android
	return nil, nil
}
