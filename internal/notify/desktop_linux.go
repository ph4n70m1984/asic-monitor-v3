//go:build linux && !android

package notify

import (
	"os/exec"
	"strings"
)

// SendDesktopNotification отправляет нативное уведомление на Linux через notify-send.
// urgency: "low" | "normal" | "critical"
func SendDesktopNotification(title, body, hexColor string) error {
	path, err := exec.LookPath("notify-send")
	if err != nil {
		return err
	}

	urgency := "normal"
	color := strings.ToUpper(strings.TrimSpace(hexColor))
	if color == "#DC2626" || color == "#EF4444" {
		urgency = "critical"
	}

	args := []string{
		"--app-name=ASIC Monitor",
		"--urgency=" + urgency,
		"--icon=asic-monitor",
		title,
		body,
	}

	return exec.Command(path, args...).Start()
}
