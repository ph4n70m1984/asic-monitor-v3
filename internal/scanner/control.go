package scanner

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"time"

	"github.com/256foundation/asic-rs/go/asic_go"
)

func (e *Engine) ExecuteAction(ip, user, pass, makeName, firmware, action string) error {
	log.Printf("[control] START ip=%s action=%s make=%q fw=%q user=%q pass_set=%v",
		ip, action, makeName, firmware, user, pass != "")

	if e.tryAsicRsFFI(ip, user, pass, makeName, firmware, action) {
		log.Printf("[control] OK via asic_rs_ffi ip=%s action=%s", ip, action)
		return nil
	}

	log.Printf("[control] fallback -> whatsminer_v2 ip=%s action=%s", ip, action)
	if err := e.executeWhatsminerV2Direct(ip, user, pass, action); err == nil {
		log.Printf("[control] OK via whatsminer_v2 ip=%s action=%s", ip, action)
		return nil
	} else {
		log.Printf("[control] FAIL whatsminer_v2 ip=%s action=%s err=%v", ip, action, err)
	}

	log.Printf("[control] fallback -> whatsminer_v3 ip=%s action=%s", ip, action)
	if err := e.executeWhatsminerV3Direct(ip, user, pass, action); err == nil {
		log.Printf("[control] OK via whatsminer_v3 ip=%s action=%s", ip, action)
		return nil
	} else {
		log.Printf("[control] FAIL whatsminer_v3 ip=%s action=%s err=%v", ip, action, err)
		return err
	}
}

func (e *Engine) tryAsicRsFFI(ip, user, pass, makeName, firmware, action string) bool {
	e.ffiMu.Lock()
	f := asic_go.NewMinerFactory().WithIdentificationTimeoutSecs(5)
	e.ffiMu.Unlock()
	defer func() {
		e.ffiMu.Lock()
		f.Close()
		e.ffiMu.Unlock()
	}()

	authPairs := []struct{ u, p string }{
		{user, pass},
		{"super", pass},
		{"super", "super"},
		{"admin", "admin"},
	}

	for _, pair := range authPairs {
		e.ffiMu.Lock()
		miner, err := f.GetMiner(ip)
		e.ffiMu.Unlock()
		if errors.Is(err, asic_go.ErrNotFound) {
			log.Printf("[FFI-TRY] ip=%s GetMiner -> ErrNotFound (устройство не опознано asic-rs)", ip)
			return false
		}
		if err != nil {
			log.Printf("[FFI-TRY] ip=%s GetMiner err=%v", ip, err)
			return false
		}

		if pair.u != "" {
			if err := miner.SetAuth(pair.u, pair.p); err != nil {
				log.Printf("[FFI-TRY] ip=%s user=%s SetAuth err=%v", ip, pair.u, err)
			}
		}

		caps, capsErr := miner.Supports()
		if capsErr != nil {
			log.Printf("[FFI-TRY] ip=%s user=%s Supports() err=%v", ip, pair.u, capsErr)
		} else {
			log.Printf("[FFI-TRY] ip=%s user=%s caps(pause=%v resume=%v restart=%v)",
				ip, pair.u, caps.Pause, caps.Resume, caps.Restart)
		}

		var ok bool
		var callErr error
		switch action {
		case "pause", "stop":
			ok, callErr = miner.Pause(nil)
		case "resume", "start":
			ok, callErr = miner.Resume(nil)
		case "restart", "reboot":
			ok, callErr = miner.Restart()
		}

		e.ffiMu.Lock()
		miner.Close()
		e.ffiMu.Unlock()

		log.Printf("[FFI-TRY] ip=%s user=%s action=%s -> ok=%t err=%v", ip, pair.u, action, ok, callErr)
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

func aesDecryptPKCS7(cipherText []byte, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(cipherText) == 0 || len(cipherText)%bs != 0 {
		return nil, fmt.Errorf("invalid ciphertext size")
	}
	plain := make([]byte, len(cipherText))
	for start := 0; start < len(cipherText); start += bs {
		block.Decrypt(plain[start:start+bs], cipherText[start:start+bs])
	}
	padLen := int(plain[len(plain)-1])
	if padLen > 0 && padLen <= bs && padLen <= len(plain) {
		return plain[:len(plain)-padLen], nil
	}
	return plain, nil
}

// md5CryptHash вычисляет FreeBSD/Linux MD5-crypt ($1$salt$hash) для WhatsMiner v2 API.
func md5CryptHash(password, salt string) string {
	const itoa64 = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	if len(salt) > 8 {
		salt = salt[:8]
	}
	pw := []byte(password)
	sb := []byte(salt)
	magic := []byte("$1$")

	alt := md5.New()
	alt.Write(pw)
	alt.Write(sb)
	alt.Write(pw)
	altSum := alt.Sum(nil)

	ctx := md5.New()
	ctx.Write(pw)
	ctx.Write(magic)
	ctx.Write(sb)
	for i := len(pw); i > 0; i -= 16 {
		n := i
		if n > 16 {
			n = 16
		}
		ctx.Write(altSum[:n])
	}
	for i := len(pw); i != 0; i >>= 1 {
		if i&1 != 0 {
			ctx.Write([]byte{0})
		} else {
			ctx.Write(pw[:1])
		}
	}
	final := ctx.Sum(nil)

	for i := 0; i < 1000; i++ {
		c := md5.New()
		if i&1 != 0 {
			c.Write(pw)
		} else {
			c.Write(final)
		}
		if i%3 != 0 {
			c.Write(sb)
		}
		if i%7 != 0 {
			c.Write(pw)
		}
		if i&1 != 0 {
			c.Write(final)
		} else {
			c.Write(pw)
		}
		final = c.Sum(nil)
	}

	b64 := func(b2, b1, b0 byte, n int) string {
		v := (uint32(b2) << 16) | (uint32(b1) << 8) | uint32(b0)
		var out strings.Builder
		for i := 0; i < n; i++ {
			out.WriteByte(itoa64[v&0x3f])
			v >>= 6
		}
		return out.String()
	}

	return b64(final[0], final[6], final[12], 4) +
		b64(final[1], final[7], final[13], 4) +
		b64(final[2], final[8], final[14], 4) +
		b64(final[3], final[9], final[15], 4) +
		b64(final[4], final[10], final[5], 4) +
		b64(0, 0, final[11], 2)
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

func (e *Engine) getMinerTokenV2(ip string) (tTime, salt, newsalt string, err error) {
	resp, rawResp, err := e.sendSingleTCP(ip, map[string]string{"cmd": "get_token"})
	if err != nil {
		log.Printf("[control:v2] ip=%s get_token err=%v raw=%q", ip, err, rawResp)
		return "", "", "", err
	}
	log.Printf("[control:v2] ip=%s get_token resp=%s", ip, rawResp)

	msgMap, ok := resp["Msg"].(map[string]any)
	if !ok {
		return "", "", "", fmt.Errorf("нет Msg в ответе get_token")
	}
	tTime, _ = msgMap["time"].(string)
	salt, _ = msgMap["salt"].(string)
	newsalt, _ = msgMap["newsalt"].(string)
	if tTime == "" || salt == "" || newsalt == "" {
		return "", "", "", fmt.Errorf("неполный токен v2")
	}
	return tTime, salt, newsalt, nil
}

func (e *Engine) executeWhatsminerV2Direct(ip, user, password, action string) error {
	tTime, salt, newsalt, err := e.getMinerTokenV2(ip)
	if err != nil {
		return err
	}

	var cmdName string
	switch action {
	case "pause", "stop":
		cmdName = "power_off"
	case "resume", "start":
		cmdName = "power_on"
	case "restart", "reboot":
		cmdName = "reboot"
	default:
		return fmt.Errorf("неизвестное действие: %s", action)
	}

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
	for idx, pwd := range passwords {
		keyStr := md5CryptHash(pwd, salt)
		aesKey := sha256.Sum256([]byte(keyStr))
		sign := md5CryptHash(keyStr+tTime, newsalt)

		inner := map[string]any{
			"cmd":   cmdName,
			"token": sign,
		}
		if cmdName == "power_off" {
			inner["respbefore"] = "true"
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

		resp, rawResp, err := e.sendSingleTCP(ip, payload)
		if err != nil {
			log.Printf("[control:v2] ip=%s cmd=%s try=%d/%d pass_len=%d tcp_err=%v raw=%q",
				ip, cmdName, idx+1, len(passwords), len(pwd), err, rawResp)
			lastErr = err
			continue
		}

		decodedStr := ""
		if encResp, ok := resp["enc"].(string); ok && encResp != "" {
			if raw, err := base64.StdEncoding.DecodeString(encResp); err == nil {
				if plain, err := aesDecryptPKCS7(raw, aesKey[:]); err == nil {
					decodedStr = string(plain)
					_ = json.Unmarshal(plain, &resp)
				}
			}
		}

		if decodedStr != "" {
			log.Printf("[control:v2] ip=%s cmd=%s try=%d/%d pass_len=%d resp_dec=%s",
				ip, cmdName, idx+1, len(passwords), len(pwd), decodedStr)
		} else {
			log.Printf("[control:v2] ip=%s cmd=%s try=%d/%d pass_len=%d resp_raw=%s",
				ip, cmdName, idx+1, len(passwords), len(pwd), rawResp)
		}

		status, _ := resp["STATUS"].(string)
		if status == "S" {
			e.setCachedAuth(ip, CredPair{User: user, Pass: pwd})
			return nil
		}
		lastErr = fmt.Errorf("ответ v2 %s: %v", cmdName, resp["Msg"])
	}

	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("все пароли отклонены WhatsMiner v2 (%s)", ip)
}

func (e *Engine) getMinerSalt(ip string) (string, error) {
	cmds := []map[string]any{
		{"cmd": "get.device.info"},
		{"command": "get_token"},
		{"cmd": "get_token"},
	}

	for _, c := range cmds {
		resp, rawResp, err := e.sendSingleTCP(ip, c)
		log.Printf("[control:v3] ip=%s salt_probe cmd=%v err=%v raw=%q", ip, c, err, rawResp)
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

					resp, rawResp, err := e.sendSingleTCP(ip, payload)
					if err != nil {
						log.Printf("[control:v3] ip=%s acc=%q pass_len=%d param=%q mode=%d tcp_err=%v raw=%q",
							ip, acc, len(pwd), pStr, mode, err, rawResp)
						time.Sleep(150 * time.Millisecond)
						continue
					}

					log.Printf("[control:v3] ip=%s acc=%q pass_len=%d param=%q mode=%d resp_raw=%s",
						ip, acc, len(pwd), pStr, mode, rawResp)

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
