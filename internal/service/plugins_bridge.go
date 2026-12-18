package service

import (
	"context"

	"asic-monitor/internal/plugins"
)

type pluginHostAdapter struct {
	svc *FarmService
}

func (a *pluginHostAdapter) Log(msg string) {
	a.svc.addLog(msg)
}

func (a *pluginHostAdapter) PauseSite(_ context.Context, siteID string) error {
	a.svc.SmoothBatchAction(siteID, "pause", 3)
	return nil
}

func (a *pluginHostAdapter) ResumeSite(_ context.Context, siteID string) error {
	a.svc.SmoothBatchAction(siteID, "resume", 3)
	return nil
}

func (a *pluginHostAdapter) PauseMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "pause")
}

func (a *pluginHostAdapter) ResumeMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "resume")
}

func (a *pluginHostAdapter) RestartMiner(_ context.Context, _, ip string) error {
	return a.svc.ControlMiner(ip, "restart")
}

func (a *pluginHostAdapter) SendPush(title, body, severity string) {
	hexColor := "#2563EB" // info
	switch severity {
	case "ok":
		hexColor = "#16A34A"
	case "error", "alarm":
		hexColor = "#DC2626"
	case "warn", "hot":
		hexColor = "#D97706"
	}

	if a.svc.push != nil && a.svc.push.OnEmit != nil {
		a.svc.push.OnEmit(title, body, hexColor)
		return
	}
	if a.svc.app != nil {
		a.svc.app.Event.Emit("app:push_notification", map[string]string{
			"title": title,
			"body":  body,
			"color": hexColor,
		})
	}
}

// --- Методы, которые автоматически биндятся в Wails ---

func (s *FarmService) ListPlugins() []plugins.Manifest {
	if s.pluginMgr == nil {
		return []plugins.Manifest{}
	}
	return s.pluginMgr.ListManifests()
}

func (s *FarmService) SetPluginEnabled(id string, enabled bool) error {
	if s.pluginMgr == nil {
		return nil
	}
	return s.pluginMgr.SetEnabled(id, enabled)
}

func (s *FarmService) SavePluginConfig(id string, cfg map[string]any) error {
	if s.pluginMgr == nil {
		return nil
	}
	return s.pluginMgr.UpdateConfig(id, cfg)
}
