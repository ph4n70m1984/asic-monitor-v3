package scanner

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/256foundation/asic-rs/go/asic_go"
)

// PoolConfig — один слот стратум-пула для передачи в FFI / драйвер.
type PoolConfig struct {
	URL      string `json:"url"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// SetPools применяет новые стратум-пулы к майнеру с перебором кэшированных и вендорских паролей.
func (e *Engine) SetPools(ip, user, pass, makeName, firmware string, pools []PoolConfig) error {
	if len(pools) == 0 {
		return fmt.Errorf("пустой список пулов")
	}

	if err := e.trySetPoolsFFI(ip, user, pass, makeName, firmware, pools); err == nil {
		return nil
	}

	makeLow := strings.ToLower(makeName)
	if strings.Contains(makeLow, "whatsminer") || strings.Contains(makeLow, "microbt") {
		if err := e.setPoolsWhatsminerV2Direct(ip, user, pass, pools); err == nil {
			return nil
		}
		return e.setPoolsWhatsminerV3Direct(ip, user, pass, pools)
	}

	return fmt.Errorf("смена пулов для %s (%s %s) не выполнена: проверьте метод записи пулов в asic_go", ip, makeName, firmware)
}

func (e *Engine) trySetPoolsFFI(ip, user, pass, makeName, firmware string, pools []PoolConfig) error {
	e.ffiMu.Lock()
	f := asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(8)
	e.ffiMu.Unlock()
	defer func() {
		e.ffiMu.Lock()
		f.Close()
		e.ffiMu.Unlock()
	}()

	candidates := e.buildAuthCandidates(ip, user, pass, makeName, firmware)
	var lastErr error

	for _, pair := range candidates {
		e.ffiMu.Lock()
		miner, err := f.GetMiner(ip)
		e.ffiMu.Unlock()
		if err != nil {
			return err
		}

		_ = miner.SetAuth(pair.User, pair.Pass)
		_, getErr := miner.GetPools()

		e.ffiMu.Lock()
		miner.Close()
		e.ffiMu.Unlock()

		if getErr == nil {
			e.setCachedAuth(ip, pair)
			// TODO: здесь можно подставить вызов miner.SetPoolsConfig(...) для вашей версии asic_go
			return fmt.Errorf("asic_go: подключите вызов miner.SetPoolsConfig(...) для %s", ip)
		}
		lastErr = getErr
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("не удалось авторизоваться через asic_go на %s", ip)
}

// setPoolsWhatsminerV2Direct отправляет команду update_pools по протоколу WhatsMiner v2 API (AES-256-ECB + md5_crypt).
func (e *Engine) setPoolsWhatsminerV2Direct(ip, user, password string, pools []PoolConfig) error {
	tTime, salt, newsalt, err := e.getMinerTokenV2(ip)
	if err != nil {
		return err
	}

	getSlot := func(idx int) (url, worker, passwd string) {
		if idx < len(pools) {
			url = strings.TrimSpace(pools[idx].URL)
			worker = strings.TrimSpace(pools[idx].User)
			passwd = strings.TrimSpace(pools[idx].Password)
			if passwd == "" {
				passwd = "x"
			}
		}
		return
	}

	p1, w1, pw1 := getSlot(0)
	p2, w2, pw2 := getSlot(1)
	p3, w3, pw3 := getSlot(2)

	vc := e.GetVendorCredentials()
	var passwords []string
	seenPass := make(map[string]bool)
	for _, p := range []string{password, vc.Whatsminer.Pass, "admin", "super"} {
		if p != "" && !seenPass[p] {
			seenPass[p] = true
			passwords = append(passwords, p)
		}
	}

	var lastErr error
	for _, pwd := range passwords {
		keyStr := md5CryptHash(pwd, salt)
		aesKey := sha256.Sum256([]byte(keyStr))
		sign := md5CryptHash(keyStr+tTime, newsalt)

		inner := map[string]any{
			"cmd":     "update_pools",
			"token":   sign,
			"pool1":   p1,
			"worker1": w1,
			"passwd1": pw1,
			"pool2":   p2,
			"worker2": w2,
			"passwd2": pw2,
			"pool3":   p3,
			"worker3": w3,
			"passwd3": pw3,
		}
		innerJSON, err := json.Marshal(inner)
		if err != nil {
			lastErr = err
			continue
		}

		encBytes, err := aesEncryptPKCS7(innerJSON, aesKey[:])
		if err != nil {
			lastErr = err
			continue
		}
		payload := map[string]any{
			"enc":  1,
			"data": base64.StdEncoding.EncodeToString(encBytes),
		}

		resp, _, err := e.sendSingleTCP(ip, payload)
		if err != nil {
			lastErr = err
			continue
		}

		if encResp, ok := resp["enc"].(string); ok && encResp != "" {
			if raw, err := base64.StdEncoding.DecodeString(encResp); err == nil {
				if plain, err := aesDecryptPKCS7(raw, aesKey[:]); err == nil {
					_ = json.Unmarshal(plain, &resp)
				}
			}
		}

		status, _ := resp["STATUS"].(string)
		if status == "S" {
			e.setCachedAuth(ip, CredPair{User: user, Pass: pwd})
			return nil
		}
		lastErr = fmt.Errorf("ответ v2 update_pools: %v", resp["Msg"])
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("все пароли отклонены WhatsMiner v2 update_pools (%s)", ip)
}

// setPoolsWhatsminerV3Direct отправляет команду set.miner.pools напрямую на порт 4028.
func (e *Engine) setPoolsWhatsminerV3Direct(ip, user, password string, pools []PoolConfig) error {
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

	poolPayload := make([]map[string]string, 0, len(pools))
	for _, p := range pools {
		pass := p.Password
		if pass == "" {
			pass = "x"
		}
		poolPayload = append(poolPayload, map[string]string{
			"url":    strings.TrimSpace(p.URL),
			"worker": strings.TrimSpace(p.User),
			"passwd": pass,
		})
	}
	paramJSON, err := json.Marshal(poolPayload)
	if err != nil {
		return err
	}

	cmdName := "set.miner.pools"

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
			for mode := 0; mode <= 1; mode++ {
				ts := time.Now().Unix()
				strToHash := fmt.Sprintf("%s%s%s%d", cmdName, pwd, salt, ts)
				sha256Data := sha256.Sum256([]byte(strToHash))
				token := base64.StdEncoding.EncodeToString(sha256Data[:])[:8]

				var finalParam any
				if mode == 0 {
					finalParam = poolPayload
				} else {
					enc, encErr := aesEncryptPKCS7(paramJSON, sha256Data[:])
					if encErr != nil {
						continue
					}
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
					e.setCachedAuth(ip, CredPair{User: acc, Pass: pwd})
					return nil
				}
				time.Sleep(150 * time.Millisecond)
			}
		}
	}

	return fmt.Errorf("все комбинации set.miner.pools отклонены майнером %s", ip)
}
