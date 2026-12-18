package plugins

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type PowerScheduler struct {
	mu      sync.Mutex
	host    HostAPI
	cfg     map[string]any
	cancel  context.CancelFunc
	lastKey string // защита от повторного срабатывания в ту же минуту
}

func NewPowerScheduler() *PowerScheduler {
	return &PowerScheduler{cfg: make(map[string]any)}
}

func (p *PowerScheduler) Manifest() Manifest {
	return Manifest{
		ID:          "power-scheduler",
		Name:        "Расписание и лимиты мощности",
		Version:     "1.0.0",
		Description: "Автопауза и запуск площадок по времени (пиковый тариф / жара)",
		Fields: []FieldSchema{
			{
				Key:         "site_ids",
				Label:       "ID площадок (через запятую)",
				Type:        "string",
				Default:     "",
				Placeholder: "site-1, site-2 (пусто = все)",
			},
			{
				Key:         "pause_time",
				Label:       "Время остановки (ЧЧ:ММ)",
				Type:        "string",
				Default:     "17:00",
				Placeholder: "17:00",
			},
			{
				Key:         "resume_time",
				Label:       "Время запуска (ЧЧ:ММ)",
				Type:        "string",
				Default:     "23:00",
				Placeholder: "23:00",
			},
			{
				Key:     "tz_offset_hours",
				Label:   "Часовой пояс площадки (UTC смещение)",
				Type:    "number",
				Default: 3,
				Help:    "Например: 3 для Москвы (MSK), 5 для Екатеринбурга",
			},
			{
				Key:     "notify_push",
				Label:   "Отправлять Push при переключении",
				Type:    "bool",
				Default: true,
			},
		},
	}
}

func (p *PowerScheduler) Start(ctx context.Context, host HostAPI, cfg map[string]any) error {
	p.mu.Lock()
	p.host = host
	p.cfg = cfg
	runCtx, cancel := context.WithCancel(ctx)
	p.cancel = cancel
	p.mu.Unlock()

	go p.loop(runCtx)
	return nil
}

func (p *PowerScheduler) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	return nil
}

func (p *PowerScheduler) UpdateConfig(cfg map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = cfg
	p.lastKey = ""
	return nil
}

func (p *PowerScheduler) OnEvent(_ context.Context, _ Event) error {
	return nil
}

func (p *PowerScheduler) loop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.check(ctx)
		}
	}
}

func (p *PowerScheduler) check(ctx context.Context) {
	p.mu.Lock()
	host := p.host
	pauseTime, _ := p.cfg["pause_time"].(string)
	resumeTime, _ := p.cfg["resume_time"].(string)
	siteIDsRaw, _ := p.cfg["site_ids"].(string)
	notifyPush, _ := p.cfg["notify_push"].(bool)
	tzOffset := 3
	if v, ok := p.cfg["tz_offset_hours"].(float64); ok {
		tzOffset = int(v)
	} else if v, ok := p.cfg["tz_offset_hours"].(int); ok {
		tzOffset = v
	}

	loc := time.FixedZone("SITE", tzOffset*3600)
	now := time.Now().In(loc)
	hhmm := now.Format("15:04")
	key := now.Format("2006-01-02 15:04")
	if key == p.lastKey {
		p.mu.Unlock()
		return
	}

	var action string
	if strings.TrimSpace(pauseTime) == hhmm {
		action = "pause"
	} else if strings.TrimSpace(resumeTime) == hhmm {
		action = "resume"
	}
	if action == "" {
		p.mu.Unlock()
		return
	}
	p.lastKey = key
	p.mu.Unlock()

	targets := parseCSV(siteIDsRaw)
	for _, siteID := range targets {
		if action == "pause" {
			if err := host.PauseSite(ctx, siteID); err != nil {
				host.Log(fmt.Sprintf("[power-scheduler] ошибка паузы %s: %v", siteID, err))
			} else {
				host.Log(fmt.Sprintf("[power-scheduler] площадка %s остановлена по расписанию (%s)", siteID, hhmm))
				if notifyPush {
					host.SendPush("Расписание мощности", "Площадка "+siteID+" поставлена на паузу ("+hhmm+")", "info")
				}
			}
		} else {
			if err := host.ResumeSite(ctx, siteID); err != nil {
				host.Log(fmt.Sprintf("[power-scheduler] ошибка запуска %s: %v", siteID, err))
			} else {
				host.Log(fmt.Sprintf("[power-scheduler] площадка %s запущена по расписанию (%s)", siteID, hhmm))
				if notifyPush {
					host.SendPush("Расписание мощности", "Площадка "+siteID+" запущена ("+hhmm+")", "ok")
				}
			}
		}
	}
	_ = strconv.Itoa(tzOffset)
}

func parseCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}
