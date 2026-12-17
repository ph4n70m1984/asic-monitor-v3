package scanner

import (
	"context"
	"fmt"
	"net"
	"reflect"
	"strings"
	"time"

	"github.com/256foundation/asic-rs/go/asic_go"
)

func (e *Engine) probePorts(ip string) string {
	ports := []string{"4028", "80", "443"}
	parts := make([]string, 0, len(ports))

	for _, p := range ports {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		conn, err := e.dial(ctx, "tcp", net.JoinHostPort(ip, p))
		cancel()
		if err == nil {
			_ = conn.Close()
			parts = append(parts, p+":ok")
		} else {
			parts = append(parts, fmt.Sprintf("%s:fail(%v)", p, err))
		}
	}
	return strings.Join(parts, ", ")
}

func (e *Engine) pollWithFactory(f *asic_go.MinerFactory, siteID string, target PollTarget, user, pass string) (MinerOutput, error) {
	ip := target.IP

	e.ffiMu.Lock()
	miner, err1 := f.GetMiner(ip)
	e.ffiMu.Unlock()

	err := err1
	if err1 != nil {
		time.Sleep(400 * time.Millisecond)
		e.ffiMu.Lock()
		miner, err = f.GetMiner(ip)
		e.ffiMu.Unlock()
	}

	if err != nil {
		probe := e.probePorts(ip)
		var errMsg string
		if err1 != nil && err != err1 {
			errMsg = fmt.Sprintf("идентификация (GetMiner): попытка1=%v | попытка2=%v | порты=[%s]", err1, err, probe)
		} else {
			errMsg = fmt.Sprintf("идентификация (GetMiner): %v | порты=[%s]", err, probe)
		}
		return MinerOutput{IP: ip, SiteID: siteID, Online: false, LastError: errMsg}, err
	}
	defer func() {
		e.ffiMu.Lock()
		miner.Close()
		e.ffiMu.Unlock()
	}()

	creds := e.buildAuthCandidates(ip, user, pass, target.Make, target.Firmware)
	cachedAuth, hasCached := e.getCachedAuth(ip)

	var data *asic_go.MinerData
	var lastDataErr error
	var lastUser string

	for _, c := range creds {
		_ = miner.SetAuth(c.User, c.Pass)
		d, err := miner.GetData()
		if err == nil && d != nil {
			data = d
			e.setCachedAuth(ip, c)
			break
		}
		if hasCached && c == cachedAuth {
			e.clearCachedAuth(ip)
		}
		lastUser = c.User
		lastDataErr = err
	}
	if data == nil {
		probe := e.probePorts(ip)
		errMsg := fmt.Sprintf("нет данных (GetData, последний логин '%s'): %v | порты=[%s]", lastUser, lastDataErr, probe)
		return MinerOutput{IP: ip, SiteID: siteID, Online: false, LastError: errMsg}, fmt.Errorf("%s", errMsg)
	}

	return mapMinerDataToOutput(miner, data, siteID, ip), nil
}

func mapMinerDataToOutput(miner *asic_go.Miner, data *asic_go.MinerData, siteID, ip string) MinerOutput {
	hashrate, _ := data.HashrateTH()
	caps, _ := miner.Supports()

	var apiVerStr string
	if vPtr, err := miner.GetAPIVersion(); err == nil && vPtr != nil {
		apiVerStr = *vPtr
	}

	minTemp, maxTemp, activeBoards, boardStatuses := extractBoardMetrics(data)
	fanRPMs := extractFanRPMs(data)
	uptimeSec := extractUptimeSec(data)
	poolURL, poolUser := extractPrimaryPool(miner)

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
		macStr = strings.TrimSpace(*data.MAC)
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
	}
}

func extractBoardMetrics(data *asic_go.MinerData) (minTemp, maxTemp *float64, activeBoards int, boardStatuses []bool) {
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
	return minTemp, maxTemp, activeBoards, boardStatuses
}

func extractFanRPMs(data *asic_go.MinerData) []int {
	var fanRPMs []int
	for _, fItem := range data.Fans {
		if fItem.RPM != nil {
			fanRPMs = append(fanRPMs, int(*fItem.RPM))
		}
	}
	return fanRPMs
}

func extractUptimeSec(data *asic_go.MinerData) int64 {
	if data.Uptime == nil {
		return 0
	}
	v := reflect.ValueOf(*data.Uptime)
	if v.Kind() == reflect.Struct && v.NumField() > 0 {
		f0 := v.Field(0)
		if f0.CanInt() {
			return f0.Int()
		}
		if f0.CanUint() {
			return int64(f0.Uint())
		}
		return 0
	}
	if v.CanInt() {
		return v.Int()
	}
	if v.CanUint() {
		return int64(v.Uint())
	}
	return 0
}

func extractPrimaryPool(miner *asic_go.Miner) (poolURL, poolUser string) {
	pools, err := miner.GetPools()
	if err != nil || len(pools) == 0 {
		return "", ""
	}
	for _, group := range pools {
		for _, p := range group.Pools {
			if p.URL != nil {
				poolURL = p.URL.String()
				if p.User != nil {
					poolUser = *p.User
				}
				return poolURL, poolUser
			}
		}
	}
	return "", ""
}
