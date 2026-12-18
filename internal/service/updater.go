package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	AppVersion   = "3.0.28"
	GitHubRepo   = "ph4n70m1984/asic-monitor-v3"
	UpdateAPIURL = "https://api.github.com/repos/" + GitHubRepo + "/releases/latest"
)

type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type GitHubRelease struct {
	TagName string         `json:"tag_name"`
	Name    string         `json:"name"`
	Body    string         `json:"body"`
	HTMLURL string         `json:"html_url"`
	Assets  []ReleaseAsset `json:"assets"`
}

type UpdateCheckResult struct {
	CurrentVersion string  `json:"current_version"`
	LatestVersion  string  `json:"latest_version"`
	HasUpdate      bool    `json:"has_update"`
	AssetName      string  `json:"asset_name,omitempty"`
	AssetSizeMB    float64 `json:"asset_size_mb,omitempty"`
	DownloadURL    string  `json:"download_url,omitempty"`
	ReleaseURL     string  `json:"release_url,omitempty"`
	Notes          string  `json:"notes,omitempty"`
}

func parseVersionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v = strings.SplitN(v, "-", 2)[0]
	rawParts := strings.Split(v, ".")
	parts := make([]int, 0, len(rawParts))
	for _, p := range rawParts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			n = 0
		}
		parts = append(parts, n)
	}
	return parts
}

func isNewerVersion(latest, current string) bool {
	a := parseVersionParts(latest)
	b := parseVersionParts(current)
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(a) {
			va = a[i]
		}
		if i < len(b) {
			vb = b[i]
		}
		if va > vb {
			return true
		}
		if va < vb {
			return false
		}
	}
	return false
}

func (s *FarmService) CheckForUpdate() (UpdateCheckResult, error) {
	res := UpdateCheckResult{
		CurrentVersion: AppVersion,
	}

	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest(http.MethodGet, UpdateAPIURL, nil)
	if err != nil {
		return res, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ASIC-Monitor/"+AppVersion)

	resp, err := client.Do(req)
	if err != nil {
		return res, fmt.Errorf("ошибка запроса к GitHub: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("GitHub API вернул статус %d", resp.StatusCode)
	}

	var rel GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return res, fmt.Errorf("ошибка разбора ответа GitHub: %w", err)
	}

	res.LatestVersion = strings.TrimPrefix(rel.TagName, "v")
	res.ReleaseURL = rel.HTMLURL
	res.Notes = rel.Body
	res.HasUpdate = isNewerVersion(rel.TagName, AppVersion)

	targetAsset := "asic-monitor.exe"
	if runtime.GOOS == "android" {
		targetAsset = "asic-monitor-android-arm64-signed.apk"
	}

	for _, asset := range rel.Assets {
		if asset.Name == targetAsset {
			res.AssetName = asset.Name
			res.DownloadURL = asset.BrowserDownloadURL
			res.AssetSizeMB = float64(asset.Size) / (1024 * 1024)
			break
		}
	}

	return res, nil
}

func (s *FarmService) DownloadAndInstallUpdate() (string, error) {
	info, err := s.CheckForUpdate()
	if err != nil {
		return "", err
	}
	if !info.HasUpdate || info.DownloadURL == "" {
		return "", fmt.Errorf("обновление не найдено или уже установлена актуальная версия")
	}

	s.addLog(fmt.Sprintf("Скачивание обновления v%s (%s)...", info.LatestVersion, info.AssetName))
	if s.app != nil {
		s.app.Event.Emit("app:update_progress", map[string]any{
			"status":  "downloading",
			"version": info.LatestVersion,
		})
	}

	client := &http.Client{Timeout: 4 * time.Minute}
	resp, err := client.Get(info.DownloadURL)
	if err != nil {
		return "", fmt.Errorf("ошибка скачивания: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ошибка загрузки файла: HTTP %d", resp.StatusCode)
	}

	if runtime.GOOS == "android" {
		outDir := filepath.Join(resolveAppDataDir(), "updates")
		_ = os.MkdirAll(outDir, 0755)
		outPath := filepath.Join(outDir, info.AssetName)

		f, err := os.Create(outPath)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(f, resp.Body); err != nil {
			f.Close()
			return "", err
		}
		_ = f.Close()

		s.addLog("APK скачан, запуск установщика: " + outPath)
		if s.app != nil {
			s.app.Event.Emit("app:update_progress", map[string]any{
				"status":  "installing",
				"version": info.LatestVersion,
				"path":    outPath,
			})
		}

		launchAndroidApkInstaller(outPath)
		return "Запуск установки обновления v" + info.LatestVersion, nil
	}

	// Windows self-update
	curExe, err := os.Executable()
	if err != nil {
		return "", err
	}
	curExe, _ = filepath.EvalSymlinks(curExe)
	newExe := curExe + ".new.exe"

	f, err := os.Create(newExe)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return "", err
	}
	_ = f.Close()

	batPath := filepath.Join(os.TempDir(), "asic_monitor_update.bat")
	batContent := fmt.Sprintf(
		"@echo off\r\ntimeout /t 2 /nobreak >nul\r\nmove /y \"%s\" \"%s\"\r\nstart \"\" \"%s\"\r\ndel \"%%~f0\"\r\n",
		newExe, curExe, curExe,
	)
	if err := os.WriteFile(batPath, []byte(batContent), 0644); err != nil {
		return "", err
	}

	cmd := exec.Command("cmd", "/c", "start", "", "/min", batPath)
	if err := cmd.Start(); err != nil {
		return "", err
	}

	s.addLog("Обновление Windows скачано, перезапуск...")
	go func() {
		time.Sleep(400 * time.Millisecond)
		os.Exit(0)
	}()

	return "Обновление скачано, приложение перезапускается", nil
}
