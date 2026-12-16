package scanner

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/256foundation/asic-rs/go/asic_go"
)

type CredPair struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

type VendorCredentials struct {
	Bitmain    CredPair `json:"bitmain"`
	Whatsminer CredPair `json:"whatsminer"`
	Vnish      CredPair `json:"vnish"`
}

type MinerOutput struct {
	IP            string   `json:"ip"`
	SiteID        string   `json:"site_id"`
	Model         string   `json:"model"`
	Make          string   `json:"make"`
	Firmware      string   `json:"firmware"`
	APIVersion    string   `json:"api_version,omitempty"`
	MAC           string   `json:"mac,omitempty"`
	IsMining      bool     `json:"is_mining"`
	HashrateTH    float64  `json:"hashrate_th"`
	Wattage       *float64 `json:"wattage,omitempty"`
	MinChipTemp   *float64 `json:"min_chip_temp,omitempty"`
	MaxChipTemp   *float64 `json:"max_chip_temp,omitempty"`
	FanRPMs       []int    `json:"fan_rpms,omitempty"`
	ActiveBoards  int      `json:"active_boards"`
	TotalBoards   int      `json:"total_boards"`
	BoardStatuses []bool   `json:"board_statuses,omitempty"`
	UptimeSec     int64    `json:"uptime_sec"`
	PoolURL       string   `json:"pool_url,omitempty"`
	PoolUser      string   `json:"pool_user,omitempty"`
	WorkerShort   string   `json:"worker_short"`
	CanRestart    bool     `json:"can_restart"`
	CanPause      bool     `json:"can_pause"`
	CanResume     bool     `json:"can_resume"`
	Online        bool     `json:"online"`
	LastError     string   `json:"last_error,omitempty"`
}

type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

type Engine struct {
	dial    DialFunc
	ffiMu   sync.Mutex
	credsMu sync.RWMutex
	creds   VendorCredentials
}

func NewEngine(dial DialFunc) *Engine {
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	return &Engine{
		dial: dial,
		creds: VendorCredentials{
			Bitmain:    CredPair{User: "root", Pass: "root"},
			Whatsminer: CredPair{User: "super", Pass: "super"},
			Vnish:      CredPair{User: "admin", Pass: "admin"},
		},
	}
}

func (e *Engine) SetVendorCredentials(vc VendorCredentials) {
	e.credsMu.Lock()
	e.creds = vc
	e.credsMu.Unlock()
}

func (e *Engine) GetVendorCredentials() VendorCredentials {
	e.credsMu.RLock()
	defer e.credsMu.RUnlock()
	return e.creds
}

func ExpandCIDR(cidr string) ([]string, error) {
	prefix, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		return nil, err
	}
	prefix = prefix.Masked()
	var ips []string
	for addr := prefix.Addr(); prefix.Contains(addr); addr = addr.Next() {
		if addr.Is4() {
			b := addr.As4()
			if b[3] == 0 || b[3] == 255 {
				continue
			}
		}
		ips = append(ips, addr.String())
	}
	return ips, nil
}

func (e *Engine) probeMinerCmd(targetIP, cmdJSON string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	conn, err := e.dial(ctx, "tcp", net.JoinHostPort(targetIP, "4028"))
	if err != nil {
		return false
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))

	if _, err := conn.Write([]byte(cmdJSON + "\n")); err != nil {
		return false
	}

	buf := make([]byte, 2048)
	n, _ := conn.Read(buf)
	if n == 0 {
		return false
	}

	resp := string(buf[:n])
	return strings.Contains(resp, "\"STATUS\"") ||
		strings.Contains(resp, "\"SUMMARY\"") ||
		strings.Contains(resp, "\"Msg\"") ||
		strings.Contains(resp, "\"salt\"") ||
		strings.Contains(resp, "\"code\"")
}

func (e *Engine) isRealMiner(targetIP string) bool {
	if e.probeMinerCmd(targetIP, `{"command":"summary"}`) {
		return true
	}
	return e.probeMinerCmd(targetIP, `{"cmd":"get.device.info"}`)
}

func (e *Engine) ScanSubnetsWithProgress(subnets []string, onProgress func(done, total, found int)) []string {
	var allIPs []string
	for _, s := range subnets {
		if ips, err := ExpandCIDR(s); err == nil {
			allIPs = append(allIPs, ips...)
		}
	}

	total := len(allIPs)
	if total == 0 {
		if onProgress != nil {
			onProgress(0, 0, 0)
		}
		return make([]string, 0)
	}

	if onProgress != nil {
		onProgress(0, total, 0)
	}

	var discovered []string
	var mu sync.Mutex
	seen := make(map[string]bool)
	var doneCount atomic.Int32
	var foundCount atomic.Int32

	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup

	for _, ip := range allIPs {
		wg.Add(1)
		go func(targetIP string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if e.isRealMiner(targetIP) {
				mu.Lock()
				if !seen[targetIP] {
					seen[targetIP] = true
					discovered = append(discovered, targetIP)
					foundCount.Add(1)
				}
				mu.Unlock()
			}

			d := int(doneCount.Add(1))
			if onProgress != nil && (d%8 == 0 || d == total) {
				onProgress(d, total, int(foundCount.Load()))
			}
		}(ip)
	}
	wg.Wait()
	return discovered
}

func (e *Engine) ScanSubnets(subnets []string) []string {
	return e.ScanSubnetsWithProgress(subnets, nil)
}

func (e *Engine) buildAuthCandidates(user, pass, makeName, firmware string) []CredPair {
	vc := e.GetVendorCredentials()

	var list []CredPair
	seen := make(map[string]bool)
	add := func(u, p string) {
		if u == "" {
			return
		}
		key := u + "\x00" + p
		if !seen[key] {
			seen[key] = true
			list = append(list, CredPair{User: u, Pass: p})
		}
	}

	fwLow := strings.ToLower(firmware)
	makeLow := strings.ToLower(makeName)

	// 1. Явно заданные креды площадки имеют высший приоритет
	if user != "" || pass != "" {
		add(user, pass)
	}

	// 2. Креды определённого вендора/прошивки из глобальных настроек
	if strings.Contains(fwLow, "vnish") {
		add(vc.Vnish.User, vc.Vnish.Pass)
	}
	if strings.Contains(makeLow, "bitmain") || strings.Contains(makeLow, "antminer") {
		add(vc.Bitmain.User, vc.Bitmain.Pass)
	}
	if strings.Contains(makeLow, "whatsminer") || strings.Contains(makeLow, "microbt") {
		add(vc.Whatsminer.User, vc.Whatsminer.Pass)
	}

	// 3. Все сохранённые пользовательские пары по вендорам
	add(vc.Bitmain.User, vc.Bitmain.Pass)
	add(vc.Vnish.User, vc.Vnish.Pass)
	add(vc.Whatsminer.User, vc.Whatsminer.Pass)

	// 4. Заводские значения по умолчанию как резерв
	add("root", "root")
	add("admin", "admin")
	if pass != "" {
		add("super", pass)
	}
	add("super", "super")

	return list
}

func (e *Engine) PollMiner(siteID, ip, user, pass string) (MinerOutput, error) {
	e.ffiMu.Lock()
	f := asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(18)
	e.ffiMu.Unlock()
	defer func() {
		e.ffiMu.Lock()
		f.Close()
		e.ffiMu.Unlock()
	}()

	return e.pollWithFactory(f, siteID, ip, user, pass)
}

func (e *Engine) pollWithFactory(f *asic_go.MinerFactory, siteID, ip, user, pass string) (MinerOutput, error) {
	e.ffiMu.Lock()
	miner, err := f.GetMiner(ip)
	e.ffiMu.Unlock()
	if err != nil {
		errMsg := fmt.Sprintf("идентификация (GetMiner): %v", err)
		return MinerOutput{IP: ip, SiteID: siteID, Online: false, LastError: errMsg}, err
	}
	defer func() {
		e.ffiMu.Lock()
		miner.Close()
		e.ffiMu.Unlock()
	}()

	creds := e.buildAuthCandidates(user, pass, "", "")
	var data *asic_go.MinerData
	var lastDataErr error
	var lastUser string

	for _, c := range creds {
		_ = miner.SetAuth(c.User, c.Pass)
		d, err := miner.GetData()
		if err == nil && d != nil {
			data = d
			break
		}
		lastUser = c.User
		lastDataErr = err
	}
	if data == nil {
		errMsg := fmt.Sprintf("нет данных (GetData, последний логин '%s'): %v", lastUser, lastDataErr)
		return MinerOutput{IP: ip, SiteID: siteID, Online: false, LastError: errMsg}, fmt.Errorf("%s", errMsg)
	}

	hashrate, _ := data.HashrateTH()
	caps, _ := miner.Supports()

	var apiVerStr string
	if vPtr, err := miner.GetAPIVersion(); err == nil && vPtr != nil {
		apiVerStr = *vPtr
	}

	var minTemp, maxTemp *float64
	var boardStatuses []bool
	activeBoards := 0

	for _, b := range data.Hashboards {
		boardAlive := false
		for _, chip := range b.Chips {
			if chip.Temperature != nil {
				val := *chip.Temperature
				if minTemp == nil || val < *minTemp {
					minTemp = &val
				}
				if maxTemp == nil || val > *maxTemp {
					maxTemp = &val
				}
				boardAlive = true
			}
		}
		if b.Hashrate != nil && b.Hashrate.Value > 0 {
			boardAlive = true
		}
		if boardAlive {
			activeBoards++
		}
		boardStatuses = append(boardStatuses, boardAlive)
	}
	if maxTemp == nil && data.AverageTemperature != nil {
		val := *data.AverageTemperature
		minTemp = &val
		maxTemp = &val
	}

	var fanRPMs []int
	for _, fItem := range data.Fans {
		if fItem.RPM != nil {
			fanRPMs = append(fanRPMs, int(*fItem.RPM))
		}
	}

	var uptimeSec int64
	if data.Uptime != nil {
		v := reflect.ValueOf(*data.Uptime)
		if v.Kind() == reflect.Struct && v.NumField() > 0 {
			f0 := v.Field(0)
			if f0.CanInt() {
				uptimeSec = f0.Int()
			} else if f0.CanUint() {
				uptimeSec = int64(f0.Uint())
			}
		} else if v.CanInt() {
			uptimeSec = v.Int()
		} else if v.CanUint() {
			uptimeSec = int64(v.Uint())
		}
	}

	var poolURL, poolUser string
	pools, err := miner.GetPools()
	if err == nil && len(pools) > 0 {
		for _, group := range pools {
			for _, p := range group.Pools {
				if p.URL != nil {
					poolURL = p.URL.String()
					if p.User != nil {
						poolUser = *p.User
					}
					break
				}
			}
			if poolURL != "" {
				break
			}
		}
	}

	workerName := strings.TrimSpace(poolUser)
	if workerName == "" {
		workerName = ip
	}

	canPause := caps.Pause
	canResume := caps.Resume
	if strings.EqualFold(data.DeviceInfo.Make, "WhatsMiner") || strings.EqualFold(data.DeviceInfo.Make, "MicroBT") {
		canPause = true
		canResume = true
	}

	var macStr string
	if data.MAC != nil {
		macStr = *data.MAC
	}

	return MinerOutput{
		IP:            ip,
		SiteID:        siteID,
		Model:         data.DeviceInfo.Model,
		Make:          data.DeviceInfo.Make,
		Firmware:      data.DeviceInfo.Firmware,
		APIVersion:    apiVerStr,
		MAC:           macStr,
		IsMining:      data.IsMining,
		HashrateTH:    hashrate,
		Wattage:       data.Wattage,
		MinChipTemp:   minTemp,
		MaxChipTemp:   maxTemp,
		FanRPMs:       fanRPMs,
		ActiveBoards:  activeBoards,
		TotalBoards:   len(data.Hashboards),
		BoardStatuses: boardStatuses,
		UptimeSec:     uptimeSec,
		PoolURL:       poolURL,
		PoolUser:      poolUser,
		WorkerShort:   workerName,
		CanRestart:    true,
		CanPause:      canPause,
		CanResume:     canResume,
		Online:        true,
	}, nil
}

func (e *Engine) PollBatch(siteID string, ips []string, user, pass string, concurrency int) []MinerOutput {
	if len(ips) == 0 {
		return make([]MinerOutput, 0)
	}
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 2
	}

	e.ffiMu.Lock()
	f := asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(18)
	e.ffiMu.Unlock()
	defer func() {
		e.ffiMu.Lock()
		f.Close()
		e.ffiMu.Unlock()
	}()

	results := make([]MinerOutput, len(ips))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, ip := range ips {
		wg.Add(1)
		go func(idx int, targetIP string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			res, _ := e.pollWithFactory(f, siteID, targetIP, user, pass)
			results[idx] = res
		}(i, ip)
	}
	wg.Wait()
	return results
}

func (e *Engine) ExecuteAction(ip, user, pass, makeName, firmware, action string) error {
	if e.tryAsicRsFFI(ip, user, pass, makeName, firmware, action) {
		return nil
	}
	return e.executeWhatsminerV3Direct(ip, user, pass, action)
}

func (e *Engine) tryAsicRsFFI(ip, user, pass, makeName, firmware, action string) bool {
	e.ffiMu.Lock()
	f := asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(8)
	e.ffiMu.Unlock()
	defer func() {
		e.ffiMu.Lock()
		f.Close()
		e.ffiMu.Unlock()
	}()

	authPairs := e.buildAuthCandidates(user, pass, makeName, firmware)

	for _, pair := range authPairs {
		e.ffiMu.Lock()
		miner, err := f.GetMiner(ip)
		e.ffiMu.Unlock()
		if err != nil {
			return false
		}
		_ = miner.SetAuth(pair.User, pair.Pass)

		var ok bool
		switch action {
		case "pause", "stop":
			ok, _ = miner.Pause(nil)
		case "resume", "start":
			ok, _ = miner.Resume(nil)
		case "restart", "reboot":
			ok, _ = miner.Restart()
		}

		e.ffiMu.Lock()
		miner.Close()
		e.ffiMu.Unlock()

		if ok {
			return true
		}
	}
	return false
}

func aesEncryptPKCS7(plain []byte, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	padLen := bs - (len(plain) % bs)
	pad := bytes.Repeat([]byte{byte(padLen)}, padLen)
	plain = append(plain, pad...)

	cipherText := make([]byte, len(plain))
	for start := 0; start < len(plain); start += bs {
		block.Encrypt(cipherText[start:start+bs], plain[start:start+bs])
	}
	return cipherText, nil
}

func (e *Engine) sendSingleTCP(ip string, payload any) (map[string]any, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	conn, err := e.dial(ctx, "tcp", net.JoinHostPort(ip, "4028"))
	if err != nil {
		return nil, "", err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(6 * time.Second))

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	data = append(data, '\n')

	if _, err := conn.Write(data); err != nil {
		return nil, "", err
	}

	buf := make([]byte, 8192)
	n, err := conn.Read(buf)
	if err != nil && err != io.EOF {
		return nil, "", err
	}
	if n == 0 {
		return nil, "", fmt.Errorf("пустой ответ (сокет закрыт майнером)")
	}

	respText := strings.TrimRight(string(buf[:n]), "\x00\r\n ")
	var result map[string]any
	if err := json.Unmarshal([]byte(respText), &result); err != nil {
		return nil, respText, fmt.Errorf("невалидный JSON: %s", respText)
	}
	return result, respText, nil
}

func (e *Engine) getMinerSalt(ip string) (string, error) {
	cmds := []map[string]any{
		{"cmd": "get.device.info"},
		{"command": "get_token"},
		{"cmd": "get_token"},
	}

	for _, c := range cmds {
		resp, _, err := e.sendSingleTCP(ip, c)
		if err != nil || resp == nil {
			continue
		}
		if status, ok := resp["STATUS"].(string); ok && status == "E" {
			continue
		}
		if s, ok := resp["salt"].(string); ok && s != "" {
			return s, nil
		}
		if msgMap, ok := resp["msg"].(map[string]any); ok {
			if s, ok := msgMap["salt"].(string); ok && s != "" {
				return s, nil
			}
		}
		if msgMap, ok := resp["Msg"].(map[string]any); ok {
			if s, ok := msgMap["salt"].(string); ok && s != "" {
				return s, nil
			}
		}
	}
	return "", fmt.Errorf("не удалось получить salt")
}

func (e *Engine) executeWhatsminerV3Direct(ip, user, password, action string) error {
	salt, err := e.getMinerSalt(ip)
	if err != nil {
		return err
	}

	vc := e.GetVendorCredentials()
	if user == "" {
		user = vc.Whatsminer.User
	}
	if password == "" {
		password = vc.Whatsminer.Pass
	}

	cmdName := "set.miner.service"
	var paramsToTry []string
	switch action {
	case "pause", "stop":
		paramsToTry = []string{"stop", "disable"}
	case "resume", "start":
		paramsToTry = []string{"start", "enable"}
	default:
		paramsToTry = []string{"restart"}
	}

	var accounts []string
	seenAcc := make(map[string]bool)
	for _, a := range []string{user, vc.Whatsminer.User, "super"} {
		if a != "" && !seenAcc[a] {
			seenAcc[a] = true
			accounts = append(accounts, a)
		}
	}

	var passwords []string
	seenPass := make(map[string]bool)
	for _, p := range []string{password, vc.Whatsminer.Pass, "super"} {
		if p != "" && !seenPass[p] {
			seenPass[p] = true
			passwords = append(passwords, p)
		}
	}

	for _, acc := range accounts {
		for _, pwd := range passwords {
			for _, pStr := range paramsToTry {
				for mode := 0; mode <= 2; mode++ {
					ts := time.Now().Unix()
					strToHash := fmt.Sprintf("%s%s%s%d", cmdName, pwd, salt, ts)
					sha256Data := sha256.Sum256([]byte(strToHash))
					token := base64.StdEncoding.EncodeToString(sha256Data[:])[:8]

					var finalParam string
					switch mode {
					case 0:
						finalParam = pStr
					case 1:
						enc, _ := aesEncryptPKCS7([]byte(pStr), sha256Data[:])
						finalParam = base64.StdEncoding.EncodeToString(enc)
					case 2:
						jsonBytes, _ := json.Marshal(pStr)
						enc, _ := aesEncryptPKCS7(jsonBytes, sha256Data[:])
						finalParam = base64.StdEncoding.EncodeToString(enc)
					}

					payload := map[string]any{
						"cmd":     cmdName,
						"ts":      ts,
						"token":   token,
						"account": acc,
						"param":   finalParam,
					}

					resp, _, err := e.sendSingleTCP(ip, payload)
					if err != nil {
						time.Sleep(150 * time.Millisecond)
						continue
					}

					code, hasCode := resp["code"].(float64)
					status, _ := resp["STATUS"].(string)
					msg, _ := resp["msg"].(string)

					if (hasCode && code == 0) || status == "S" || strings.EqualFold(msg, "ok") {
						return nil
					}
					time.Sleep(150 * time.Millisecond)
				}
			}
		}
	}
	return fmt.Errorf("все комбинации set.miner.service отклонены майнером")
}
