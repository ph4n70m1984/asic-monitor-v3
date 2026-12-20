package notify

import (
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type AlertItem struct {
	IP          string
	SiteID      string
	SiteName    string
	Worker      string
	HashrateTH  float64
	MaxChipTemp float64
	MinHashrate float64
	AlarmTemp   float64
	IsMining    bool
	Online      bool
}

type PushSettings struct {
	Enabled          bool `json:"enabled"`
	OfflineDelayMins int  `json:"offlineDelayMins"`
	CooldownMins     int  `json:"cooldownMins"`
}

type workerAlertState struct {
	inProblem    bool
	problemKind  string
	reason       string
	lastNotif    time.Time
	problemSince time.Time
}

type PushManager struct {
	notifier     *notifications.NotificationService
	enabled      bool
	offlineDelay time.Duration
	cooldown     time.Duration
	OnEmit       func(title, body, hexColor string)
	mu           sync.Mutex
	states       map[string]*workerAlertState
}

func NewPushManager(notifier *notifications.NotificationService, cooldown time.Duration) *PushManager {
	if cooldown <= 0 {
		cooldown = 15 * time.Minute
	}
	return &PushManager{
		notifier:     notifier,
		enabled:      true,
		offlineDelay: 5 * time.Minute,
		cooldown:     cooldown,
		states:       make(map[string]*workerAlertState),
	}
}

func (p *PushManager) GetSettings() PushSettings {
	if p == nil {
		return PushSettings{
			Enabled:          true,
			OfflineDelayMins: 5,
			CooldownMins:     15,
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	return PushSettings{
		Enabled:          p.enabled,
		OfflineDelayMins: int(p.offlineDelay / time.Minute),
		CooldownMins:     int(p.cooldown / time.Minute),
	}
}

func (p *PushManager) UpdateSettings(s PushSettings) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	p.enabled = s.Enabled
	if s.OfflineDelayMins < 0 {
		s.OfflineDelayMins = 0
	}
	p.offlineDelay = time.Duration(s.OfflineDelayMins) * time.Minute

	if s.CooldownMins <= 0 {
		s.CooldownMins = 15
	}
	p.cooldown = time.Duration(s.CooldownMins) * time.Minute
}

func detectCondition(it AlertItem) (hasProblem bool, kind string, reason string) {
	if !it.Online {
		return true, "offline", fmt.Sprintf("ОФФЛАЙН (нет связи с %s)", it.IP)
	}
	if it.AlarmTemp > 0 && it.MaxChipTemp > it.AlarmTemp {
		return true, "temp", fmt.Sprintf("ПЕРЕГРЕВ %.1f°C (порог %.0f°C)", it.MaxChipTemp, it.AlarmTemp)
	}
	if it.IsMining && it.MinHashrate > 0 && it.HashrateTH < it.MinHashrate {
		return true, "hashrate", fmt.Sprintf("НИЗКИЙ ХЕШРЕЙТ %.0f TH/s (мин. %.0f TH/s)", it.HashrateTH, it.MinHashrate)
	}
	return false, "", ""
}

func (p *PushManager) Check(items []AlertItem) {
	if p == nil || (p.notifier == nil && p.OnEmit == nil) {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.enabled {
		return
	}

	now := time.Now()
	for _, it := range items {
		workerName := it.Worker
		if workerName == "" {
			workerName = it.IP
		}
		key := it.SiteID + "::" + workerName
		ipKey := it.SiteID + "::" + it.IP

		if workerName != it.IP {
			if oldSt, hasOld := p.states[ipKey]; hasOld {
				if _, hasNew := p.states[key]; !hasNew {
					p.states[key] = oldSt
				}
				delete(p.states, ipKey)
			}
		}

		st, exists := p.states[key]
		if !exists {
			st = &workerAlertState{}
			p.states[key] = st
		}

		hasProblem, kind, reason := detectCondition(it)

		if hasProblem {
			if st.problemSince.IsZero() || st.problemKind != kind {
				st.problemSince = now
				st.problemKind = kind
			}

			elapsed := now.Sub(st.problemSince)
			if elapsed < p.offlineDelay {
				continue
			}

			if !st.inProblem || now.Sub(st.lastNotif) >= p.cooldown {
				st.inProblem = true
				st.reason = reason
				st.lastNotif = now

				mins := int(elapsed.Minutes())
				detail := reason
				if mins > 0 {
					detail = fmt.Sprintf("%s • %d мин", reason, mins)
				}

				title := fmt.Sprintf("🔴 ПРОБЛЕМА: %s (%s)", workerName, it.SiteName)
				body := fmt.Sprintf("%s • IP: %s", detail, it.IP)
				p.sendColoredNotification(key+"_alarm", title, body, "#DC2626")
			}
		} else {
			st.problemSince = time.Time{}
			st.problemKind = ""

			if st.inProblem {
				st.inProblem = false
				st.reason = ""
				st.lastNotif = now

				title := fmt.Sprintf("🟢 ВОССТАНОВЛЕН: %s (%s)", workerName, it.SiteName)
				body := fmt.Sprintf("В сети • %.0f TH/s • %.1f°C • IP: %s", it.HashrateTH, it.MaxChipTemp, it.IP)
				p.sendColoredNotification(key+"_recover", title, body, "#16A34A")
			}
		}
	}
}

// SendAlert отправляет произвольное цветное нативное уведомление (например, о смене режима БС),
// минуя проверку задержки и кулдауна отдельных майнеров.
func (p *PushManager) SendAlert(id, title, body, hexColor string) {
	if p == nil || (p.notifier == nil && p.OnEmit == nil) {
		return
	}
	p.mu.Lock()
	enabled := p.enabled
	p.mu.Unlock()
	if !enabled {
		return
	}
	p.sendColoredNotification(id, title, body, hexColor)
}

func (p *PushManager) sendColoredNotification(id, title, body, hexColor string) {
	if p.notifier != nil {
		_ = p.notifier.SendNotification(notifications.NotificationOptions{
			ID:       id,
			Title:    title,
			Subtitle: hexColor,
			Body:     body,
		})
	}
	if p.OnEmit != nil {
		p.OnEmit(title, body, hexColor)
	}
}
