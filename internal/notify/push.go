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

type workerAlertState struct {
	inProblem bool
	reason    string
	lastNotif time.Time
}

type PushManager struct {
	notifier *notifications.NotificationService
	cooldown time.Duration
	OnEmit   func(title, body, hexColor string)
	mu       sync.Mutex
	states   map[string]*workerAlertState
}

func NewPushManager(notifier *notifications.NotificationService, cooldown time.Duration) *PushManager {
	if cooldown <= 0 {
		cooldown = 15 * time.Minute
	}
	return &PushManager{
		notifier: notifier,
		cooldown: cooldown,
		states:   make(map[string]*workerAlertState),
	}
}

func evaluateProblem(it AlertItem) (hasProblem bool, reason string) {
	if !it.Online {
		return true, fmt.Sprintf("ОФФЛАЙН (нет связи с %s)", it.IP)
	}
	if it.AlarmTemp > 0 && it.MaxChipTemp > it.AlarmTemp {
		return true, fmt.Sprintf("ПЕРЕГРЕВ %.1f°C (порог %.0f°C)", it.MaxChipTemp, it.AlarmTemp)
	}
	if it.IsMining && it.MinHashrate > 0 && it.HashrateTH < it.MinHashrate {
		return true, fmt.Sprintf("НИЗКИЙ ХЕШРЕЙТ %.0f TH/s (мин. %.0f TH/s)", it.HashrateTH, it.MinHashrate)
	}
	return false, ""
}

func (p *PushManager) Check(items []AlertItem) {
	if p == nil || (p.notifier == nil && p.OnEmit == nil) {
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	for _, it := range items {
		workerName := it.Worker
		if workerName == "" {
			workerName = it.IP
		}
		key := it.SiteID + "::" + workerName

		st, exists := p.states[key]
		if !exists {
			st = &workerAlertState{}
			p.states[key] = st
		}

		problem, reason := evaluateProblem(it)

		if problem {
			if !st.inProblem || st.reason != reason || now.Sub(st.lastNotif) >= p.cooldown {
				st.inProblem = true
				st.reason = reason
				st.lastNotif = now

				title := fmt.Sprintf("🔴 ПРОБЛЕМА: %s (%s)", workerName, it.SiteName)
				body := fmt.Sprintf("%s • IP: %s", reason, it.IP)
				p.sendColoredNotification(key+"_alarm", title, body, "#DC2626")
			}
		} else if st.inProblem {
			st.inProblem = false
			st.reason = ""
			st.lastNotif = now

			title := fmt.Sprintf("🟢 ВОССТАНОВЛЕН: %s (%s)", workerName, it.SiteName)
			body := fmt.Sprintf("В сети • %.0f TH/s • %.1f°C • IP: %s", it.HashrateTH, it.MaxChipTemp, it.IP)
			p.sendColoredNotification(key+"_recover", title, body, "#16A34A")
		}
	}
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
