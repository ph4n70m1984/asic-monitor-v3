package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const cmdStatusTTLSec int64 = 600 // хранить статусы выполненных команд 10 минут

type PendingCommand struct {
	ID      string          `json:"id"`
	IP      string          `json:"ip"`
	Action  string          `json:"action"`            // pause | resume | restart | set_pools | relay_action
	Pools   json.RawMessage `json:"pools,omitempty"`   // массив пулов для set_pools
	Restart bool            `json:"restart,omitempty"` // перезагрузка после смены пулов
	Relay   json.RawMessage `json:"relay,omitempty"`   // параметры реле для relay_action
}

type CommandStatus struct {
	ID          string `json:"id"`
	SiteTag     string `json:"site_tag"`
	IP          string `json:"ip"`
	Action      string `json:"action"`
	Status      string `json:"status"` // queued | sent | ok | error
	Error       string `json:"error,omitempty"`
	CreatedUnix int64  `json:"created_unix"`
	UpdatedUnix int64  `json:"updated_unix"`
}

type CommandAckRequest struct {
	ID     string `json:"id"`
	Status string `json:"status"` // ok | error
	Error  string `json:"error,omitempty"`
}

type PushPayload struct {
	SiteTag               string            `json:"site_tag"`
	Miners                []json.RawMessage `json:"miners"`
	WhitelistCheckEnabled bool              `json:"whitelist_check_enabled"`
	WhitelistActive       bool              `json:"whitelist_active"`
	WhitelistCheckedUnix  int64             `json:"whitelist_checked_unix,omitempty"`
	WhitelistDetail       string            `json:"whitelist_detail,omitempty"`
}

type PushResponse struct {
	OK       bool             `json:"ok"`
	Commands []PendingCommand `json:"commands"`
}

type SiteSnapshotResponse struct {
	OK                    bool              `json:"ok"`
	SiteTag               string            `json:"site_tag"`
	UpdatedUnix           int64             `json:"updated_unix"`
	Miners                []json.RawMessage `json:"miners"`
	WhitelistCheckEnabled bool              `json:"whitelist_check_enabled"`
	WhitelistActive       bool              `json:"whitelist_active"`
	WhitelistCheckedUnix  int64             `json:"whitelist_checked_unix,omitempty"`
	WhitelistDetail       string            `json:"whitelist_detail,omitempty"`
}

type CommandRequest struct {
	IP      string          `json:"ip"`
	Action  string          `json:"action"`
	Pools   json.RawMessage `json:"pools,omitempty"`
	Restart bool            `json:"restart,omitempty"`
	Relay   json.RawMessage `json:"relay,omitempty"`
}

type persistedSiteSnapshot struct {
	UpdatedUnix           int64             `json:"updated_unix"`
	Miners                []json.RawMessage `json:"miners"`
	WhitelistCheckEnabled bool              `json:"whitelist_check_enabled"`
	WhitelistActive       bool              `json:"whitelist_active"`
	WhitelistCheckedUnix  int64             `json:"whitelist_checked_unix,omitempty"`
	WhitelistDetail       string            `json:"whitelist_detail,omitempty"`
}

type siteState struct {
	updatedUnix           int64
	miners                []json.RawMessage
	commands              []PendingCommand
	cmdStatuses           map[string]*CommandStatus
	whitelistCheckEnabled bool
	whitelistActive       bool
	whitelistCheckedUnix  int64
	whitelistDetail       string
}

type RelayServer struct {
	mu           sync.RWMutex
	saveMu       sync.Mutex // защита от одновременной записи snapshots.json.tmp
	siteKeys     map[string]string
	sites        map[string]*siteState
	filePath     string
	snapshotPath string
	lastMod      time.Time
}

func newRelayServer(filePath, snapshotPath string, initialKeys map[string]string) *RelayServer {
	s := &RelayServer{
		siteKeys:     initialKeys,
		sites:        make(map[string]*siteState),
		filePath:     filePath,
		snapshotPath: snapshotPath,
	}
	s.loadSnapshots()
	return s
}

func (s *RelayServer) loadSnapshots() {
	if s.snapshotPath == "" {
		return
	}
	data, err := os.ReadFile(s.snapshotPath)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("ошибка чтения снапшотов %s: %v", s.snapshotPath, err)
		}
		return
	}
	var raw map[string]persistedSiteSnapshot
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("ошибка разбора снапшотов %s: %v", s.snapshotPath, err)
		return
	}

	s.mu.Lock()
	for tag, snap := range raw {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		s.sites[tag] = &siteState{
			updatedUnix:           snap.UpdatedUnix,
			miners:                snap.Miners,
			cmdStatuses:           make(map[string]*CommandStatus),
			whitelistCheckEnabled: snap.WhitelistCheckEnabled,
			whitelistActive:       snap.WhitelistActive,
			whitelistCheckedUnix:  snap.WhitelistCheckedUnix,
			whitelistDetail:       snap.WhitelistDetail,
		}
	}
	count := len(s.sites)
	s.mu.Unlock()

	log.Printf("загружены снапшоты из %s (площадок: %d)", s.snapshotPath, count)
}

func (s *RelayServer) saveSnapshots() {
	if s.snapshotPath == "" {
		return
	}
	start := time.Now()
	log.Printf("snap: waiting saveMu...")
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	log.Printf("snap: saveMu acquired (waited %v)", time.Since(start))

	lockStart := time.Now()
	s.mu.RLock()
	out := make(map[string]persistedSiteSnapshot, len(s.sites))
	for tag, st := range s.sites {
		if st.updatedUnix <= 0 && len(st.miners) == 0 {
			continue
		}
		out[tag] = persistedSiteSnapshot{
			UpdatedUnix:           st.updatedUnix,
			Miners:                append([]json.RawMessage(nil), st.miners...),
			WhitelistCheckEnabled: st.whitelistCheckEnabled,
			WhitelistActive:       st.whitelistActive,
			WhitelistCheckedUnix:  st.whitelistCheckedUnix,
			WhitelistDetail:       st.whitelistDetail,
		}
	}
	s.mu.RUnlock()
	if d := time.Since(lockStart); d > 50*time.Millisecond {
		log.Printf("snap: slow RLock hold=%v", d)
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Printf("snap: MARSHAL_ERR: %v", err)
		return
	}

	dir := filepath.Dir(s.snapshotPath)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}

	tmpPath := s.snapshotPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		log.Printf("snap: WRITE_ERR %s: %v", tmpPath, err)
		return
	}
	if err := os.Rename(tmpPath, s.snapshotPath); err != nil {
		log.Printf("snap: RENAME_ERR %s -> %s: %v", tmpPath, s.snapshotPath, err)
		return
	}
	log.Printf("snap: OK bytes=%d dur=%v", len(data), time.Since(start))
}

func (s *RelayServer) isValidKey(siteTag, gotKey string) bool {
	s.mu.RLock()
	wantKey, ok := s.siteKeys[siteTag]
	s.mu.RUnlock()

	if !ok || wantKey == "" || gotKey == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(wantKey), []byte(gotKey)) == 1
}

// Авто-перечитывание sites.json без перезапуска процесса
func (s *RelayServer) startKeysWatcher(interval time.Duration) {
	if s.filePath == "" {
		return
	}
	if info, err := os.Stat(s.filePath); err == nil {
		s.mu.Lock()
		s.lastMod = info.ModTime()
		s.mu.Unlock()
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			info, err := os.Stat(s.filePath)
			if err != nil {
				continue
			}

			s.mu.RLock()
			unchanged := !info.ModTime().After(s.lastMod)
			s.mu.RUnlock()
			if unchanged {
				continue
			}

			keys, err := loadSiteKeysFromFile(s.filePath)
			if err != nil {
				log.Printf("ошибка перечитывания %s (оставляю старые ключи): %v", s.filePath, err)
				continue
			}

			s.mu.Lock()
			s.siteKeys = keys
			s.lastMod = info.ModTime()
			s.mu.Unlock()

			log.Printf("ключи обновлены из %s (площадок: %d)", s.filePath, len(keys))
		}
	}()
}

// Фоновый пульс для диагностики зависаний / утечек горутин и очистки старых статусов команд
func (s *RelayServer) startHeartbeat(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for range ticker.C {
			lockStart := time.Now()
			s.mu.Lock()
			wait := time.Since(lockStart)
			var parts []string
			now := time.Now().Unix()
			for tag, st := range s.sites {
				for id, cs := range st.cmdStatuses {
					if now-cs.UpdatedUnix > cmdStatusTTLSec {
						delete(st.cmdStatuses, id)
					}
				}
				age := int64(-1)
				if st.updatedUnix > 0 {
					age = now - st.updatedUnix
				}
				wl := ""
				if st.whitelistCheckEnabled {
					if st.whitelistActive {
						wl = ",wl=ON"
					} else {
						wl = ",wl=off"
					}
				}
				parts = append(parts, tag+":{miners="+itoa(len(st.miners))+",cmds="+itoa(len(st.commands))+",age="+i64toa(age)+"s"+wl+"}")
			}
			s.mu.Unlock()
			log.Printf("hb: goroutines=%d lock_wait=%v sites=[%s]", runtime.NumGoroutine(), wait, strings.Join(parts, " "))
		}
	}()
}

func (s *RelayServer) handleHealthz(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	count := len(s.siteKeys)
	snaps := len(s.sites)
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"time":       time.Now().Unix(),
		"sites_keys": count,
		"snapshots":  snaps,
	})
}

// POST /api/v1/agent/push
func (s *RelayServer) handleAgentPush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}

	start := time.Now()
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		log.Printf("push: READ_ERR from=%s dur=%v err=%v", r.RemoteAddr, time.Since(start), err)
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "failed to read body"})
		return
	}
	log.Printf("push: IN from=%s bytes=%d read_dur=%v", r.RemoteAddr, len(body), time.Since(start))

	var payload PushPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		log.Printf("push: PARSE_ERR from=%s err=%v", r.RemoteAddr, err)
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	siteTag := strings.TrimSpace(payload.SiteTag)
	apiKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if siteTag == "" || !s.isValidKey(siteTag, apiKey) {
		log.Printf("push: UNAUTH from=%s site=%q", r.RemoteAddr, siteTag)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}

	now := time.Now().Unix()

	lockStart := time.Now()
	s.mu.Lock()
	lockWait := time.Since(lockStart)
	st, ok := s.sites[siteTag]
	if !ok {
		st = &siteState{
			cmdStatuses: make(map[string]*CommandStatus),
		}
		s.sites[siteTag] = st
	}
	if st.cmdStatuses == nil {
		st.cmdStatuses = make(map[string]*CommandStatus)
	}
	st.updatedUnix = now
	st.miners = payload.Miners
	st.whitelistCheckEnabled = payload.WhitelistCheckEnabled
	st.whitelistActive = payload.WhitelistActive
	st.whitelistCheckedUnix = payload.WhitelistCheckedUnix
	st.whitelistDetail = payload.WhitelistDetail

	cmds := st.commands
	st.commands = nil
	for _, c := range cmds {
		if cs, exists := st.cmdStatuses[c.ID]; exists {
			cs.Status = "sent"
			cs.UpdatedUnix = now
		} else {
			st.cmdStatuses[c.ID] = &CommandStatus{
				ID:          c.ID,
				SiteTag:     siteTag,
				IP:          c.IP,
				Action:      c.Action,
				Status:      "sent",
				CreatedUnix: now,
				UpdatedUnix: now,
			}
		}
	}
	s.mu.Unlock()

	if lockWait > 20*time.Millisecond {
		log.Printf("push: slow mu.Lock wait=%v site=%s", lockWait, siteTag)
	}

	go s.saveSnapshots()

	if cmds == nil {
		cmds = []PendingCommand{}
	} else {
		for _, c := range cmds {
			log.Printf("push: DISPATCH site=%s id=%s action=%s ip=%s restart=%v status=sent", siteTag, c.ID, c.Action, c.IP, c.Restart)
		}
	}

	log.Printf("push: OK site=%s miners=%d dispatched_cmds=%d wl_enabled=%v wl_active=%v dur=%v",
		siteTag, len(payload.Miners), len(cmds), payload.WhitelistCheckEnabled, payload.WhitelistActive, time.Since(start))
	writeJSON(w, http.StatusOK, PushResponse{
		OK:       true,
		Commands: cmds,
	})
}

// POST /api/v1/agent/sites/{site_tag}/ack
func (s *RelayServer) handleAgentSites(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/agent/sites/")
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[1] != "ack" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}

	siteTag := strings.TrimSpace(parts[0])
	apiKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if siteTag == "" || !s.isValidKey(siteTag, apiKey) {
		log.Printf("ack: UNAUTH from=%s site=%q", r.RemoteAddr, siteTag)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}

	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "failed to read body"})
		return
	}

	var req CommandAckRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	cmdID := strings.TrimSpace(req.ID)
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if cmdID == "" || (status != "ok" && status != "error") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid id or status (ok|error)"})
		return
	}

	now := time.Now().Unix()
	s.mu.Lock()
	st, ok := s.sites[siteTag]
	if !ok {
		st = &siteState{
			cmdStatuses: make(map[string]*CommandStatus),
		}
		s.sites[siteTag] = st
	}
	if st.cmdStatuses == nil {
		st.cmdStatuses = make(map[string]*CommandStatus)
	}
	if cs, exists := st.cmdStatuses[cmdID]; exists {
		cs.Status = status
		cs.Error = strings.TrimSpace(req.Error)
		cs.UpdatedUnix = now
	} else {
		st.cmdStatuses[cmdID] = &CommandStatus{
			ID:          cmdID,
			SiteTag:     siteTag,
			Status:      status,
			Error:       strings.TrimSpace(req.Error),
			CreatedUnix: now,
			UpdatedUnix: now,
		}
	}
	s.mu.Unlock()

	log.Printf("ack: site=%s id=%s status=%s err=%q", siteTag, cmdID, status, strings.TrimSpace(req.Error))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET  /api/v1/client/sites/{site_tag}
// POST /api/v1/client/sites/{site_tag}/command
// GET  /api/v1/client/sites/{site_tag}/commands/{command_id}
func (s *RelayServer) handleClientSites(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/client/sites/")
	path = strings.Trim(path, "/")
	if path == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "site_tag required"})
		return
	}

	parts := strings.Split(path, "/")
	siteTag := strings.TrimSpace(parts[0])
	apiKey := strings.TrimSpace(r.Header.Get("X-API-Key"))

	if !s.isValidKey(siteTag, apiKey) {
		log.Printf("client: UNAUTH from=%s site=%q method=%s path=%s", r.RemoteAddr, siteTag, r.Method, r.URL.Path)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}

	// GET /api/v1/client/sites/{site_tag}
	if len(parts) == 1 && r.Method == http.MethodGet {
		lockStart := time.Now()
		s.mu.RLock()
		lockWait := time.Since(lockStart)
		st, ok := s.sites[siteTag]
		var resp SiteSnapshotResponse
		resp.OK = true
		resp.SiteTag = siteTag
		if ok {
			resp.UpdatedUnix = st.updatedUnix
			resp.Miners = append([]json.RawMessage(nil), st.miners...)
			resp.WhitelistCheckEnabled = st.whitelistCheckEnabled
			resp.WhitelistActive = st.whitelistActive
			resp.WhitelistCheckedUnix = st.whitelistCheckedUnix
			resp.WhitelistDetail = st.whitelistDetail
		} else {
			resp.Miners = []json.RawMessage{}
		}
		s.mu.RUnlock()

		log.Printf("client: GET_SITE site=%s miners=%d rlock_wait=%v dur=%v", siteTag, len(resp.Miners), lockWait, time.Since(start))
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// GET /api/v1/client/sites/{site_tag}/commands/{command_id}
	if len(parts) == 3 && parts[1] == "commands" && r.Method == http.MethodGet {
		cmdID := strings.TrimSpace(parts[2])
		s.mu.RLock()
		st, ok := s.sites[siteTag]
		var found *CommandStatus
		if ok && st.cmdStatuses != nil {
			if cs, exists := st.cmdStatuses[cmdID]; exists {
				cp := *cs
				found = &cp
			}
		}
		s.mu.RUnlock()

		if found == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "command not found"})
			return
		}
		writeJSON(w, http.StatusOK, found)
		return
	}

	// POST /api/v1/client/sites/{site_tag}/command
	if len(parts) == 2 && parts[1] == "command" && r.Method == http.MethodPost {
		log.Printf("cmd: IN from=%s site=%s content_len=%d", r.RemoteAddr, siteTag, r.ContentLength)

		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil {
			log.Printf("cmd: READ_ERR site=%s err=%v", siteTag, err)
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "failed to read body"})
			return
		}
		log.Printf("cmd: BODY site=%s bytes=%d body=%s", siteTag, len(rawBody), strings.TrimSpace(string(rawBody)))

		var req CommandRequest
		if err := json.Unmarshal(rawBody, &req); err != nil {
			log.Printf("cmd: PARSE_ERR site=%s err=%v", siteTag, err)
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}

		ip := strings.TrimSpace(req.IP)
		action := strings.ToLower(strings.TrimSpace(req.Action))
		validAction := action == "pause" || action == "resume" || action == "restart" || action == "set_pools" || action == "relay_action"
		if !validAction || (action != "relay_action" && ip == "") {
			log.Printf("cmd: INVALID site=%s ip=%q action=%q", siteTag, ip, action)
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid ip or action (pause|resume|restart|set_pools|relay_action)"})
			return
		}
		if action == "set_pools" && (len(req.Pools) == 0 || strings.TrimSpace(string(req.Pools)) == "null" || strings.TrimSpace(string(req.Pools)) == "[]") {
			log.Printf("cmd: EMPTY_POOLS site=%s ip=%q", siteTag, ip)
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pools array is required for set_pools"})
			return
		}
		if action == "relay_action" && (len(req.Relay) == 0 || strings.TrimSpace(string(req.Relay)) == "null") {
			log.Printf("cmd: EMPTY_RELAY site=%s ip=%q", siteTag, ip)
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "relay payload is required for relay_action"})
			return
		}

		now := time.Now().Unix()
		cmd := PendingCommand{
			ID:      randomID(),
			IP:      ip,
			Action:  action,
			Pools:   req.Pools,
			Restart: req.Restart,
			Relay:   req.Relay,
		}

		lockStart := time.Now()
		s.mu.Lock()
		lockWait := time.Since(lockStart)
		st, ok := s.sites[siteTag]
		if !ok {
			st = &siteState{
				cmdStatuses: make(map[string]*CommandStatus),
			}
			s.sites[siteTag] = st
		}
		if st.cmdStatuses == nil {
			st.cmdStatuses = make(map[string]*CommandStatus)
		}
		if len(st.commands) >= 100 {
			st.commands = st.commands[len(st.commands)-99:]
		}
		st.commands = append(st.commands, cmd)
		st.cmdStatuses[cmd.ID] = &CommandStatus{
			ID:          cmd.ID,
			SiteTag:     siteTag,
			IP:          cmd.IP,
			Action:      cmd.Action,
			Status:      "queued",
			CreatedUnix: now,
			UpdatedUnix: now,
		}
		qLen := len(st.commands)
		s.mu.Unlock()

		log.Printf("cmd: QUEUED site=%s id=%s action=%s ip=%s restart=%v queue_len=%d lock_wait=%v dur=%v",
			siteTag, cmd.ID, cmd.Action, cmd.IP, cmd.Restart, qLen, lockWait, time.Since(start))

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"command_id": cmd.ID,
			"status":     "queued",
			"command":    cmd,
		})
		log.Printf("cmd: RESP_SENT site=%s id=%s total_dur=%v", siteTag, cmd.ID, time.Since(start))
		return
	}

	writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
}

// Middleware: логирует каждый запрос, статус и ловит паники
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				log.Printf("PANIC %s %s from=%s: %v\n%s", r.Method, r.URL.Path, r.RemoteAddr, p, string(debug.Stack()))
				writeJSON(rec, http.StatusInternalServerError, map[string]any{"ok": false, "error": "internal server error"})
			}
			log.Printf("http: %s %s from=%s -> %d dur=%v", r.Method, r.URL.Path, r.RemoteAddr, rec.status, time.Since(start))
		}()
		next.ServeHTTP(rec, r)
	})
}

func loadSiteKeysFromFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for tag, key := range raw {
		tag = strings.TrimSpace(tag)
		key = strings.TrimSpace(key)
		if tag != "" && key != "" {
			out[tag] = key
		}
	}
	return out, nil
}

func parseSiteKeys(raw string) map[string]string {
	out := make(map[string]string)
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		tag, key, ok := strings.Cut(pair, ":")
		if !ok {
			continue
		}
		tag = strings.TrimSpace(tag)
		key = strings.TrimSpace(key)
		if tag != "" && key != "" {
			out[tag] = key
		}
	}
	return out
}

func randomID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func itoa(v int) string {
	return i64toa(int64(v))
}

func i64toa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)

	addr := strings.TrimSpace(os.Getenv("RELAY_ADDR"))
	if addr == "" {
		addr = ":8090"
	}

	sitesFile := strings.TrimSpace(os.Getenv("RELAY_SITES_FILE"))
	var siteKeys map[string]string
	var err error

	if sitesFile != "" {
		siteKeys, err = loadSiteKeysFromFile(sitesFile)
		if err != nil {
			log.Fatalf("не удалось загрузить %s: %v", sitesFile, err)
		}
	} else if keysRaw := strings.TrimSpace(os.Getenv("RELAY_SITE_KEYS")); keysRaw != "" {
		siteKeys = parseSiteKeys(keysRaw)
	} else if _, statErr := os.Stat("sites.json"); statErr == nil {
		sitesFile = "sites.json"
		siteKeys, err = loadSiteKeysFromFile(sitesFile)
		if err != nil {
			log.Fatalf("не удалось загрузить sites.json: %v", err)
		}
	}

	if len(siteKeys) == 0 {
		log.Fatal("задайте RELAY_SITES_FILE (sites.json) или RELAY_SITE_KEYS (TAG1:KEY1,TAG2:KEY2)")
	}

	snapshotsFile := strings.TrimSpace(os.Getenv("RELAY_SNAPSHOTS_FILE"))
	if snapshotsFile == "" {
		snapshotsFile = "snapshots.json"
	}

	srv := newRelayServer(sitesFile, snapshotsFile, siteKeys)
	srv.startKeysWatcher(5 * time.Second)
	srv.startHeartbeat(30 * time.Second)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", srv.handleHealthz)
	mux.HandleFunc("/api/v1/agent/push", srv.handleAgentPush)
	mux.HandleFunc("/api/v1/agent/sites/", srv.handleAgentSites)
	mux.HandleFunc("/api/v1/client/sites/", srv.handleClientSites)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           withLogging(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("asic-relay-server запущен на %s (площадок: %d, файл ключей: %q, снапшоты: %q)", addr, len(siteKeys), sitesFile, snapshotsFile)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("ошибка сервера: %v", err)
	}
}
