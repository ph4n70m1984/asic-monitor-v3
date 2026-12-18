package plugins

import "context"

// EventType — типы событий ядра, на которые могут подписываться плагины.
type EventType string

const (
	EventTelemetryUpdate EventType = "telemetry_update"
	EventMinerOffline    EventType = "miner_offline"
	EventMinerRecovered  EventType = "miner_recovered"
	EventAlarm           EventType = "alarm"
)

type Event struct {
	Type     EventType      `json:"type"`
	SiteID   string         `json:"site_id,omitempty"`
	SiteName string         `json:"site_name,omitempty"`
	MinerIP  string         `json:"miner_ip,omitempty"`
	Worker   string         `json:"worker,omitempty"`
	Message  string         `json:"message,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
	UnixTime int64          `json:"unix_time"`
}

// FieldOption — вариант для select-полей.
type FieldOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// FieldSchema — декларативное описание одного поля настроек для Vue.
type FieldSchema struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"` // "string" | "password" | "number" | "bool" | "select" | "textarea"
	Default     any           `json:"default,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Help        string        `json:"help,omitempty"`
	Options     []FieldOption `json:"options,omitempty"`
}

// Manifest — паспорт плагина, который отдаётся во фронтенд.
type Manifest struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Description string         `json:"description"`
	Enabled     bool           `json:"enabled"`
	Fields      []FieldSchema  `json:"fields"`
	Config      map[string]any `json:"config"`
}

// HostAPI — методы ядра asic-monitor, доступные плагинам (без циклических импортов).
type HostAPI interface {
	Log(msg string)
	PauseSite(ctx context.Context, siteID string) error
	ResumeSite(ctx context.Context, siteID string) error
	PauseMiner(ctx context.Context, siteID, ip string) error
	ResumeMiner(ctx context.Context, siteID, ip string) error
	RestartMiner(ctx context.Context, siteID, ip string) error
	SendPush(title, body, severity string)
}

// Plugin — единый интерфейс любого модуля.
type Plugin interface {
	Manifest() Manifest
	Start(ctx context.Context, host HostAPI, cfg map[string]any) error
	Stop() error
	UpdateConfig(cfg map[string]any) error
	OnEvent(ctx context.Context, ev Event) error
}
