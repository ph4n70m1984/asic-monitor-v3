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
	"strings"
	"sync"
	"time"
)

type PendingCommand struct {
	ID      string          `json:"id"`
	IP      string          `json:"ip"`
	Action  string          `json:"action"`            // pause | resume | restart | set_pools
	Pools   json.RawMessage `json:"pools,omitempty"`   // массив пулов для set_pools
	Restart bool            `json:"restart,omitempty"` // перезагрузка после смены пулов
}

type PushPayload struct {
	SiteTag string            `json:"site_tag"`
	Miners  []json.RawMessage `json:"miners"`
}

type PushResponse struct {
	OK       bool             `json:"ok"`
	Commands []PendingCommand `json:"commands"`
}

type SiteSnapshotResponse struct {
	OK          bool              `json:"ok"`
	SiteTag     string            `json:"site_tag"`
	UpdatedUnix int64             `json:"updated_unix"`
	Miners      []json.RawMessage `json:"miners"`
}

type CommandRequest struct {
	IP      string          `json:"ip"`
	Action  string          `json:"action"`
	Pools   json.RawMessage `json:"pools,omitempty"`
	Restart bool            `json:"restart,omitempty"`
}

type persistedSiteSnapshot struct {
	UpdatedUnix int64             `json:"updated_unix"`
	Miners      []json.RawMessage `json:"miners"`
}

type siteState struct {
	updatedUnix int64
	miners      []json.RawMessage
	commands    []PendingCommand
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
			updatedUnix: snap.UpdatedUnix,
			miners:      snap.Miners,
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
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.RLock()
	out := make(map[string]persistedSiteSnapshot, len(s.sites))
	for tag, st := range s.sites {
		if st.updatedUnix <= 0 && len(st.miners) == 0 {
			continue
		}
		out[tag] = persistedSiteSnapshot{
			UpdatedUnix: st.updatedUnix,
			Miners:      append([]json.RawMessage(nil), st.miners...),
		}
	}
	s.mu.RUnlock()

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Printf("ошибка сериализации снапшотов: %v", err)
		return
	}

	dir := filepath.Dir(s.snapshotPath)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}

	tmpPath := s.snapshotPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		log.Printf("ошибка записи временного файла снапшотов %s: %v", tmpPath, err)
		return
	}
	if err := os.Rename(tmpPath, s.snapshotPath); err != nil {
		log.Printf("ошибка переименования снапшотов %s -> %s: %v", tmpPath, s.snapshotPath, err)
	}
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
	log.Printf("push: IN from=%s bytes=%d dur=%v", r.RemoteAddr, len(body), time.Since(start))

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

	s.mu.Lock()
	st, ok := s.sites[siteTag]
	if !ok {
		st = &siteState{}
		s.sites[siteTag] = st
	}
	st.updatedUnix = now
	st.miners = payload.Miners

	cmds := st.commands
	st.commands = nil
	s.mu.Unlock()

	go s.saveSnapshots()

	if cmds == nil {
		cmds = []PendingCommand{}
	}

	log.Printf("push: OK site=%s miners=%d dispatched_cmds=%d dur=%v", siteTag, len(payload.Miners), len(cmds), time.Since(start))
	writeJSON(w, http.StatusOK, PushResponse{
		OK:       true,
		Commands: cmds,
	})
}

// GET  /api/v1/client/sites/{site_tag}
// POST /api/v1/client/sites/{site_tag}/command
func (s *RelayServer) handleClientSites(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return
	}

	// GET /api/v1/client/sites/{site_tag}
	if len(parts) == 1 && r.Method == http.MethodGet {
		s.mu.RLock()
		st, ok := s.sites[siteTag]
		var resp SiteSnapshotResponse
		resp.OK = true
		resp.SiteTag = siteTag
		if ok {
			resp.UpdatedUnix = st.updatedUnix
			resp.Miners = append([]json.RawMessage(nil), st.miners...)
		} else {
			resp.Miners = []json.RawMessage{}
		}
		s.mu.RUnlock()

		writeJSON(w, http.StatusOK, resp)
		return
	}

	// POST /api/v1/client/sites/{site_tag}/command
	if len(parts) == 2 && parts[1] == "command" && r.Method == http.MethodPost {
		var req CommandRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}

		ip := strings.TrimSpace(req.IP)
		action := strings.ToLower(strings.TrimSpace(req.Action))
		validAction := action == "pause" || action == "resume" || action == "restart" || action == "set_pools"
		if ip == "" || !validAction {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid ip or action (pause|resume|restart|set_pools)"})
			return
		}
		if action == "set_pools" && (len(req.Pools) == 0 || strings.TrimSpace(string(req.Pools)) == "null" || strings.TrimSpace(string(req.Pools)) == "[]") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "pools array is required for set_pools"})
			return
		}

		cmd := PendingCommand{
			ID:      randomID(),
			IP:      ip,
			Action:  action,
			Pools:   req.Pools,
			Restart: req.Restart,
		}

		s.mu.Lock()
		st, ok := s.sites[siteTag]
		if !ok {
			st = &siteState{}
			s.sites[siteTag] = st
		}
		if len(st.commands) >= 100 {
			st.commands = st.commands[len(st.commands)-99:]
		}
		st.commands = append(st.commands, cmd)
		s.mu.Unlock()

		log.Printf("command queued: site=%s id=%s action=%s ip=%s", siteTag, cmd.ID, cmd.Action, cmd.IP)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"command": cmd,
		})
		return
	}

	writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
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

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func main() {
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

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", srv.handleHealthz)
	mux.HandleFunc("/api/v1/agent/push", srv.handleAgentPush)
	mux.HandleFunc("/api/v1/client/sites/", srv.handleClientSites)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           mux,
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
