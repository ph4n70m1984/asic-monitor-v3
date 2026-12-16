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
	"strings"
	"time"

	"github.com/256foundation/asic-rs/go/asic_go"
)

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

	authPairs := e.buildAuthCandidates(ip, user, pass, makeName, firmware)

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
