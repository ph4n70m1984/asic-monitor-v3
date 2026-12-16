package scanner

import (
	"context"
	"net"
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

type PollTarget struct {
	IP       string
	Make     string
	Firmware string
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
