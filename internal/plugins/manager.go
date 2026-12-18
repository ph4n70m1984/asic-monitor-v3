package plugins

import (
	"context"
	"fmt"
	"sync"
)

type Manager struct {
	mu      sync.RWMutex
	host    HostAPI
	ctx     context.Context
	plugins map[string]Plugin
	states  map[string]bool
	configs map[string]map[string]any
	onSave  func(states map[string]bool, configs map[string]map[string]any)
}

func NewManager(
	ctx context.Context,
	host HostAPI,
	onSave func(states map[string]bool, configs map[string]map[string]any),
) *Manager {
	return &Manager{
		host:    host,
		ctx:     ctx,
		plugins: make(map[string]Plugin),
		states:  make(map[string]bool),
		configs: make(map[string]map[string]any),
		onSave:  onSave,
	}
}

func (m *Manager) Register(p Plugin, enabled bool, cfg map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()

	mf := p.Manifest()
	if cfg == nil {
		cfg = make(map[string]any)
	}
	// Подставляем значения по умолчанию из схемы
	for _, f := range mf.Fields {
		if _, ok := cfg[f.Key]; !ok && f.Default != nil {
			cfg[f.Key] = f.Default
		}
	}

	m.plugins[mf.ID] = p
	m.states[mf.ID] = enabled
	m.configs[mf.ID] = cfg

	if enabled {
		if err := p.Start(m.ctx, m.host, cfg); err != nil {
			m.host.Log(fmt.Sprintf("[plugin:%s] ошибка старта: %v", mf.ID, err))
			m.states[mf.ID] = false
		}
	}
}

func (m *Manager) ListManifests() []Manifest {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]Manifest, 0, len(m.plugins))
	for id, p := range m.plugins {
		mf := p.Manifest()
		mf.Enabled = m.states[id]
		mf.Config = m.configs[id]
		out = append(out, mf)
	}
	return out
}

func (m *Manager) SetEnabled(id string, enabled bool) error {
	m.mu.Lock()
	p, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	cfg := m.configs[id]
	prev := m.states[id]
	m.states[id] = enabled
	m.mu.Unlock()

	if enabled && !prev {
		if err := p.Start(m.ctx, m.host, cfg); err != nil {
			m.mu.Lock()
			m.states[id] = false
			m.mu.Unlock()
			return err
		}
		m.host.Log(fmt.Sprintf("[plugin:%s] включён", id))
	} else if !enabled && prev {
		_ = p.Stop()
		m.host.Log(fmt.Sprintf("[plugin:%s] выключен", id))
	}

	m.save()
	return nil
}

func (m *Manager) UpdateConfig(id string, cfg map[string]any) error {
	m.mu.Lock()
	p, ok := m.plugins[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q not found", id)
	}
	m.configs[id] = cfg
	active := m.states[id]
	m.mu.Unlock()

	if active {
		if err := p.UpdateConfig(cfg); err != nil {
			return err
		}
	}
	m.save()
	return nil
}

func (m *Manager) Emit(ev Event) {
	m.mu.RLock()
	activeList := make([]Plugin, 0)
	for id, p := range m.plugins {
		if m.states[id] {
			activeList = append(activeList, p)
		}
	}
	m.mu.RUnlock()

	for _, p := range activeList {
		go func(pl Plugin) {
			_ = pl.OnEvent(m.ctx, ev)
		}(p)
	}
}

func (m *Manager) save() {
	if m.onSave == nil {
		return
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.onSave(m.states, m.configs)
}
