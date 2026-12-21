package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrChecksumMismatch = errors.New("checksum mismatch")
	ErrConfigParse      = errors.New("config parse error")
)

// RecoveryPlanConfigStatus 表示当前生效配置版本与校验和。
type RecoveryPlanConfigStatus struct {
	CurrentVersion  string `json:"current_version"`
	CurrentChecksum string `json:"current_checksum"`
}

var (
	recoveryPlanStatusOnce sync.Once
	recoveryPlanStatusMu   sync.RWMutex
	recoveryPlanStatus     RecoveryPlanConfigStatus
	recoveryPlanConfigPath string
)

type recoveryPlanConfigFile struct {
	Version string                     `json:"version"`
	Plans   map[string]json.RawMessage `json:"plans"`
}

func candidateRecoveryPlanPaths() []string {
	if p := strings.TrimSpace(os.Getenv("FR_RECOVERY_PLAN_CONFIG")); p != "" {
		return []string{p}
	}
	return []string{
		"./fault-recovery/configs/recovery_plan_mapping_template.json",
		"./configs/recovery_plan_mapping_template.json",
	}
}

func formatCRC16Hex(v uint16) string {
	return fmt.Sprintf("%04X", v)
}

func crc16CCITTFalse(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func normalizeChecksumToken(v string) string {
	t := strings.ToUpper(strings.TrimSpace(v))
	t = strings.TrimPrefix(t, "0X")
	return t
}

func checksumMatched(data []byte, provided string) bool {
	provided = normalizeChecksumToken(provided)
	if provided == "" {
		return false
	}

	actual := crc16CCITTFalse(data)
	if provided == formatCRC16Hex(actual) {
		return true
	}

	if u, err := strconv.ParseUint(provided, 16, 16); err == nil && uint16(u) == actual {
		return true
	}

	if u, err := strconv.ParseUint(provided, 10, 16); err == nil && uint16(u) == actual {
		return true
	}

	return false
}

func validateRecoveryPlanConfigData(configData string) error {
	var cfg recoveryPlanConfigFile
	if err := json.Unmarshal([]byte(configData), &cfg); err != nil {
		return fmt.Errorf("%w: %v", ErrConfigParse, err)
	}
	if strings.TrimSpace(cfg.Version) == "" {
		return fmt.Errorf("%w: version is required", ErrConfigParse)
	}
	if cfg.Plans == nil || len(cfg.Plans) == 0 {
		return fmt.Errorf("%w: plans is required", ErrConfigParse)
	}
	return nil
}

func initializeRecoveryPlanConfigStatus() {
	status := RecoveryPlanConfigStatus{CurrentVersion: "DEFAULT"}
	activePath := ""

	for _, p := range candidateRecoveryPlanPaths() {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := validateRecoveryPlanConfigData(string(b)); err != nil {
			continue
		}
		status = recoveryPlanFileStatus(b)
		activePath = p
		break
	}

	recoveryPlanStatusMu.Lock()
	recoveryPlanStatus = status
	recoveryPlanConfigPath = activePath
	recoveryPlanStatusMu.Unlock()
}

func recoveryPlanFileStatus(raw []byte) RecoveryPlanConfigStatus {
	var cfg recoveryPlanConfigFile
	_ = json.Unmarshal(raw, &cfg)
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = "BOOTSTRAP"
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) == nil {
		raw = compact.Bytes()
	}
	return RecoveryPlanConfigStatus{CurrentVersion: version, CurrentChecksum: formatCRC16Hex(crc16CCITTFalse(raw))}
}

func ensureRecoveryPlanStatusInitialized() {
	recoveryPlanStatusOnce.Do(initializeRecoveryPlanConfigStatus)
}

// SetRecoveryPlanConfigPath selects the same file used by the running service.
func SetRecoveryPlanConfigPath(path string) {
	ensureRecoveryPlanStatusInitialized()
	if path = strings.TrimSpace(path); path != "" {
		var status *RecoveryPlanConfigStatus
		if raw, err := os.ReadFile(path); err == nil && validateRecoveryPlanConfigData(string(raw)) == nil {
			s := recoveryPlanFileStatus(raw)
			status = &s
		}
		recoveryPlanStatusMu.Lock()
		if path != recoveryPlanConfigPath && status != nil {
			recoveryPlanStatus = *status
		}
		recoveryPlanConfigPath = path
		recoveryPlanStatusMu.Unlock()
	}
}

func resolveRecoveryPlanWritePath() string {
	recoveryPlanStatusMu.RLock()
	if recoveryPlanConfigPath != "" {
		p := recoveryPlanConfigPath
		recoveryPlanStatusMu.RUnlock()
		return p
	}
	recoveryPlanStatusMu.RUnlock()

	for _, p := range candidateRecoveryPlanPaths() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}

	candidates := candidateRecoveryPlanPaths()
	if len(candidates) > 0 {
		return candidates[0]
	}
	return "./fault-recovery/configs/recovery_plan_mapping_template.json"
}

func writeRecoveryPlanConfigAtomically(path, configData string) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create config dir failed: %w", err)
		}
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(configData), 0o644); err != nil {
		return fmt.Errorf("write temp config file failed: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace config file failed: %w", err)
	}
	return nil
}

// UpdateRecoveryPlanConfig 在运行时更新修复映射配置。
func UpdateRecoveryPlanConfig(version, checksum, configData string) error {
	ensureRecoveryPlanStatusInitialized()

	version = strings.TrimSpace(version)
	checksum = normalizeChecksumToken(checksum)
	if version == "" || checksum == "" || strings.TrimSpace(configData) == "" {
		return fmt.Errorf("invalid update request")
	}

	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(configData)); err != nil {
		return ErrConfigParse
	}
	raw := compact.Bytes()
	configData = compact.String()
	actualChecksum := formatCRC16Hex(crc16CCITTFalse(raw))
	if !checksumMatched(raw, checksum) {
		return ErrChecksumMismatch
	}

	if err := validateRecoveryPlanConfigData(configData); err != nil {
		return err
	}
	if GetRecoveryPlanConfigStatus().CurrentChecksum == actualChecksum {
		return nil
	}

	writePath := resolveRecoveryPlanWritePath()
	if err := writeRecoveryPlanConfigAtomically(writePath, configData); err != nil {
		return err
	}

	recoveryPlanStatusMu.Lock()
	recoveryPlanStatus = RecoveryPlanConfigStatus{
		CurrentVersion:  version,
		CurrentChecksum: actualChecksum,
	}
	recoveryPlanConfigPath = writePath
	recoveryPlanStatusMu.Unlock()

	return nil
}

// GetRecoveryPlanConfigStatus 返回当前修复映射配置状态。
func GetRecoveryPlanConfigStatus() RecoveryPlanConfigStatus {
	ensureRecoveryPlanStatusInitialized()
	recoveryPlanStatusMu.RLock()
	defer recoveryPlanStatusMu.RUnlock()
	return recoveryPlanStatus
}

// ResetRecoveryPlanConfigStatusForTest resets runtime caches for isolated tests.
func ResetRecoveryPlanConfigStatusForTest() {
	recoveryPlanStatusMu.Lock()
	defer recoveryPlanStatusMu.Unlock()
	recoveryPlanStatusOnce = sync.Once{}
	recoveryPlanStatus = RecoveryPlanConfigStatus{}
	recoveryPlanConfigPath = ""
}
