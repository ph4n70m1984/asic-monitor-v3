//go:build !linux || android

package notify

// SendDesktopNotification — на Android/macOS/Windows используется Wails NotificationService или нативный мост.
func SendDesktopNotification(title, body, hexColor string) error {
	return nil
}
