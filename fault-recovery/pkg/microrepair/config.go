package microrepair

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// ServiceConfig contains deployment facts, not guessed container addresses or RPC methods.
type ServiceConfig struct {
	Enabled          bool   `json:"enabled"`
	Address          string `json:"address"`
	Method           string `json:"method"`
	PasswordEnv      string `json:"password_env"`
	ConnectTimeoutMS int    `json:"connect_timeout_ms"`
	RequestTimeoutMS int    `json:"request_timeout_ms"`
}

type Config struct {
	Listen      string                   `json:"listen"`
	PasswordEnv string                   `json:"password_env"`
	JournalPath string                   `json:"journal_path"`
	MaxRequests int                      `json:"max_requests"`
	Services    map[string]ServiceConfig `json:"services"`
}

func LoadConfig(path string) (Config, error) {
	var cfg Config
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("load repair config: %w (bytes_read=%d)", err, len(b))
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("decode repair config: %w", err)
	}
	if err := dec.Decode(new(interface{})); err != io.EOF {
		return cfg, fmt.Errorf("repair config must contain exactly one JSON object")
	}
	return cfg, cfg.Validate()
}

func (c Config) Validate() error {
	if err := validateAddress(c.Listen, false); err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	if c.JournalPath == "" || c.MaxRequests <= 0 {
		return fmt.Errorf("journal_path and positive max_requests are required")
	}
	for alias, svc := range c.Services {
		if alias != "POWER" && alias != "THERMAL" {
			return fmt.Errorf("unsupported service alias %q", alias)
		}
		if !svc.Enabled {
			continue
		}
		if err := validateAddress(svc.Address, true); err != nil {
			return fmt.Errorf("%s: invalid service address: %w", alias, err)
		}
		if svc.Method != "GET" && svc.Method != "SET" {
			return fmt.Errorf("%s: method must be explicitly confirmed as GET or SET", alias)
		}
		if svc.ConnectTimeoutMS <= 0 || svc.RequestTimeoutMS <= 0 {
			return fmt.Errorf("%s: positive connect and request timeouts are required", alias)
		}
	}
	return nil
}

func validateAddress(address string, requireHost bool) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if requireHost && strings.TrimSpace(host) == "" {
		return fmt.Errorf("target host is required")
	}
	value, err := strconv.Atoi(port)
	if err != nil || value < 1 || value > 65535 {
		return fmt.Errorf("port must be a number from 1 to 65535")
	}
	return nil
}
