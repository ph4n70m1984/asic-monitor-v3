//go:build ios

package service

import (
	"os"
	"path/filepath"
)

func resolveAppDataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}

	appDir := filepath.Join(base, "AsicMonitorV3")
	_ = os.MkdirAll(appDir, 0755)
	return appDir
}
