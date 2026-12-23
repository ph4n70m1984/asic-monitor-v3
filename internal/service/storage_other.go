//go:build !ios

package service

import (
	"os"
	"path/filepath"
)

func resolveAppDataDir() string {
	base := os.Getenv("WAILS_APP_DATA_DIR")

	if base == "" {
		if rawCmd, err := os.ReadFile("/proc/self/cmdline"); err == nil && len(rawCmd) > 0 {
			for i, b := range rawCmd {
				if b == 0 {
					rawCmd = rawCmd[:i]
					break
				}
			}
			pkg := string(rawCmd)
			if pkg != "" && !filepath.IsAbs(pkg) {
				candidate := filepath.Join("/data/data", pkg, "files")
				if st, err := os.Stat(candidate); err == nil && st.IsDir() {
					base = candidate
				}
			}
		}
	}

	if base == "" {
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			base = cfgDir
		} else if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			base = cacheDir
		} else {
			base = os.TempDir()
		}
	}

	appDir := filepath.Join(base, "AsicMonitorV3")
	_ = os.MkdirAll(appDir, 0755)
	return appDir
}
