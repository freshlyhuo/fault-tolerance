package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type MetricThreshold struct {
	Value *float64 `json:"value"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
	Unit  string   `json:"unit,omitempty"`
}

type IntThreshold struct {
	Value *int   `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

type BoolThreshold struct {
	Value *bool  `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

type IndexedMetricThreshold struct {
	Index int      `json:"index"`
	Value *float64 `json:"value"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
	Unit  string   `json:"unit,omitempty"`
}

// ThresholdConfig 告警阈值配置
// 支持从 JSON 覆盖默认值。
type ThresholdConfig struct {
	Power struct {
		TMEZD01095CjBBatteryVolt MetricThreshold `json:"TMEZD01095cjb_BatteryVoltage"`
		TMEZD01096CjBBusVolt     MetricThreshold `json:"TMEZD01096cjb_BusVoltage"`
		TMEZD01011CjBCPUVolt     MetricThreshold `json:"TMEZD01011cjb_CPUVoltage"`
		TMEZD01100CjBThermalRef  MetricThreshold `json:"TMEZD01100cjb_ThermalRefVoltage"`
		TMEZD01247LoadCurrent    MetricThreshold `json:"TMEZD01247_LoadCurrent"`
	} `json:"power"`

	Thermal struct {
		ThermalTemps            []IndexedMetricThreshold `json:"TMEZD01066-TMEZD01075_ThermalTemps"`
		BatteryTemp1            MetricThreshold          `json:"TMEZD01084_BatteryTemp1"`
		BatteryTemp2            MetricThreshold          `json:"TMEZD01085_BatteryTemp2"`
		PlatformThermalTemp     MetricThreshold          `json:"PlatformThermalTemp"`
		BatteryThermalTemp      MetricThreshold          `json:"BatteryThermalTemp"`
		TankThermalTemp         MetricThreshold          `json:"TankThermalTemp"`
		PlatformHeatingExpected BoolThreshold            `json:"PlatformHeatingSwitch_ExpectedState"`
		BatteryHeatingExpected  BoolThreshold            `json:"BatteryHeatingSwitch_ExpectedState"`
		TankHeatingExpected     BoolThreshold            `json:"TankHeatingSwitch_ExpectedState"`
		SendCmdPlatformHeat     BoolThreshold            `json:"SendCmd_PlatformHeatingSwitchON"`
		SendCmdBatteryHeat      BoolThreshold            `json:"SendCmd_BatteryHeatingSwitchON"`
		SendCmdTankHeat         BoolThreshold            `json:"SendCmd_TankHeatingSwitchON"`
		HeaterSwitchState       struct {
			PlatformHeater *bool `json:"TMEZD01121_PlatformHeater"`
			BatteryHeater  *bool `json:"TMEZD01254_BatteryHeater"`
			TankHeater     *bool `json:"TMEZD01115_TankHeater"`
		} `json:"HeaterSwitchState"`
	} `json:"thermal"`

	Comm struct {
		ComSerialPort            IntThreshold `json:"ComSerialPort"`
		O1ReceiveDeviceResponse  IntThreshold `json:"O1_ReceiveDeviceResponseCount"`
		O1ReceiveTelemetryResp   IntThreshold `json:"O1_ReceiveTelemetryResponseCount"`
		O1ReceiveRemoteCtrlResp  IntThreshold `json:"O1_ReceiveRemoteControlResponseCount"`
		ComNoTelemetryCount      IntThreshold `json:"Com_No_telemetry_count"`
		InstructionCount         IntThreshold `json:"TMEZD01004cjb_InstructionCount"`
		SendInstruction          IntThreshold `json:"SendInstruction"`
		CheckErrorCount          IntThreshold `json:"TMEZD01046_CheckErrorCount"`
		FrameHeaderErrorCount    IntThreshold `json:"TMEZD01047_FrameHeaderErrorCount"`
		FrameLengthErrorCount    IntThreshold `json:"TMEZD01048_FrameLengthErrorCount"`
		ResetCount               IntThreshold `json:"TMEZD01052_ResetCount"`
		SendCmdK52519            IntThreshold `json:"SendCmd_K52519"`
		TransmissionExpected     IntThreshold `json:"transmission_channel_ExpectedState"`
		SwitchState              IntThreshold `json:"TMEZD01155_SwitchState"`
		ReceiveCTACount          IntThreshold `json:"TMEZD01150_ReceiveCTACount"`
		SNR                      IntThreshold `json:"TMEZD01145_SNR"`
		ReceiveRSSI              IntThreshold `json:"TMEZD01147_ReceiveRSSI"`
		SendCmdK50502            IntThreshold `json:"SendCmd_K50502"`
		TelemetryExpected        IntThreshold `json:"Communication_Telemetry_ExpectedState"`
		TelemetryEncryptStatus   IntThreshold `json:"TMEZD01167_TelemetryEncryptStatus"`
		SendCmdK50504            IntThreshold `json:"SendCmd_K50504"`
		RemoteControlExpected    IntThreshold `json:"Communicator_RemoteControl_ExpectedState"`
		TelecontrolEncryptStatus IntThreshold `json:"TMEZD01168_TelemetryEncryptStatus"`
	} `json:"comm"`

	AttitudeOrbitControl struct {
		GNSSNoTelemetryCount         IntThreshold `json:"GNSS_No_telemetry_count"`
		GNSSExpectedState            IntThreshold `json:"GNSS_ExpectedState"`
		GNSSSoftwareRecCount         IntThreshold `json:"GNSS_SoftwareRecInstructionCount"`
		GNSSCorrectRecCount          IntThreshold `json:"GNSS_CorrectRecInstructionCount"`
		GNSSCommandSerialPort        IntThreshold `json:"GNSS_CommandSeriaPortCount"`
		TMEZD01041CheckErrorCount    IntThreshold `json:"TMEZD01041_CheckErrorCount"`
		TMEZD01042FrameHeaderErr     IntThreshold `json:"TMEZD01042_FrameHeaderErrorCount"`
		TMEZD01043FrameLengthErr     IntThreshold `json:"TMEZD01043_FrameLengthErrorCount"`
		TMEZD01044ResetCount         IntThreshold `json:"TMEZD01044_ResetCount"`
		GyroscopeNoTelemetryCount    IntThreshold `json:"Gyroscope_No_telemetry_count"`
		GyroscopeExpectedState       IntThreshold `json:"Gyroscope_ExpectedState"`
		GyroscopeSoftwareRecCount    IntThreshold `json:"Gyroscope_SoftwareRecInstructionCount"`
		GyroscopeCorrectRecCount     IntThreshold `json:"Gyroscope_CorrectRecInstructionCount"`
		GyroscopeCommandSerialPort   IntThreshold `json:"Gyroscope_CommandSeriaPortCount"`
		TMEZD01021CheckErrorCount    IntThreshold `json:"TMEZD01021_CheckErrorCount"`
		TMEZD01022FrameHeaderErr     IntThreshold `json:"TMEZD01022_FrameHeaderErrorCount"`
		TMEZD01023FrameLengthErr     IntThreshold `json:"TMEZD01023_FrameLengthErrorCount"`
		TMEZD01024ResetCount         IntThreshold `json:"TMEZD01024_ResetCount"`
		MEMSNoTelemetryCount         IntThreshold `json:"MEMS_No_telemetry_count"`
		MEMSExpectedState            IntThreshold `json:"MEMS_ExpectedState"`
		MEMSSoftwareRecCount         IntThreshold `json:"MEMS_SoftwareRecInstructionCount"`
		MEMSCorrectRecCount          IntThreshold `json:"MEMS_CorrectRecInstructionCount"`
		MEMSCommandSerialPort        IntThreshold `json:"MEMS_CommandSeriaPortCount"`
		TMEZD01025CheckErrorCount    IntThreshold `json:"TMEZD01025_CheckErrorCount"`
		TMEZD01026FrameHeaderErr     IntThreshold `json:"TMEZD01026_FrameHeaderErrorCount"`
		TMEZD01027FrameLengthErr     IntThreshold `json:"TMEZD01027_FrameLengthErrorCount"`
		TMEZD01028ResetCount         IntThreshold `json:"TMEZD01028_ResetCount"`
		StarTracker1NoTelemetryCount IntThreshold `json:"StarTracker1_No_telemetry_count"`
		StarTracker1ExpectedState    IntThreshold `json:"StarTracker1_ExpectedState"`
		StarTracker2NoTelemetryCount IntThreshold `json:"StarTracker2_No_telemetry_count"`
		StarTracker2ExpectedState    IntThreshold `json:"StarTracker2_ExpectedState"`
		StarTrackerNoTelemetryCount  IntThreshold `json:"StarTrackerl_No_telemetry_count"`
		StarTrackerExpectedState     IntThreshold `json:"StarTrackerl_ExpectedState"`
		StarTrackerSoftwareRecCount  IntThreshold `json:"StarTrackerl_SoftwareRecInstructionCount"`
		StarTrackerCorrectRecCount   IntThreshold `json:"StarTrackerl_CorrectRecInstructionCount"`
		StarTrackerCommandSerialPort IntThreshold `json:"StarTrackerl_CommandSeriaPortCount"`
		TMEZD01033CheckErrorCount    IntThreshold `json:"TMEZD01033_CheckErrorCount"`
		TMEZD01034FrameHeaderErr     IntThreshold `json:"TMEZD01034_FrameHeaderErrorCount"`
		TMEZD01035FrameLengthErr     IntThreshold `json:"TMEZD01035_FrameLengthErrorCount"`
		TMEZD01036ResetCount         IntThreshold `json:"TMEZD01036_ResetCount"`
		TMEZD01037CheckErrorCount    IntThreshold `json:"TMEZD01037_CheckErrorCount"`
		TMEZD01038FrameHeaderErr     IntThreshold `json:"TMEZD01038_FrameHeaderErrorCount"`
		TMEZD01039FrameLengthErr     IntThreshold `json:"TMEZD01039_FrameLengthErrorCount"`
		TMEZD01040ResetCount         IntThreshold `json:"TMEZD01040_ResetCount"`
	} `json:"AttitudeOrbitControl"`

	MomentumWheel struct {
		NoTelemetryCount          IntThreshold    `json:"MomentumWheel_No_telemetry_count"`
		MomentumWheelSerialPort   IntThreshold    `json:"MomentumWheelSerialPort"`
		SendCmdK53029             IntThreshold    `json:"SendCmd_K53029"`
		WheelSpeedX               MetricThreshold `json:"TMEGNC2029_WheelSpeedX"`
		WheelSpeedY               MetricThreshold `json:"TMEGNC2030_WheelSpeedY"`
		WheelSpeedZ               MetricThreshold `json:"TMEGNC2031_WheelSpeedZ"`
		WheelSpeedTolerance       *float64        `json:"wheel_speed_tolerance,omitempty"`
		TMEZD01013CheckErrorCount IntThreshold    `json:"TMEZD01013_CheckErrorCount"`
		TMEZD01014FrameHeaderErr  IntThreshold    `json:"TMEZD01014_FrameHeaderErrorCount"`
		TMEZD01015FrameLengthErr  IntThreshold    `json:"TMEZD01015_FrameLengthErrorCount"`
		TMEZD01016ResetCount      IntThreshold    `json:"TMEZD01016_ResetCount"`
	} `json:"MomentumWheel"`

	Node struct {
		CPUUsageMax    float64 `json:"cpu_usage_max"`
		MemoryUsageMax float64 `json:"memory_usage_max"`
		DiskUsageMax   float64 `json:"disk_usage_max"`
	} `json:"node"`

	Container struct {
		CPUUsageMax    float64 `json:"cpu_usage_max"`
		MemoryUsageMax float64 `json:"memory_usage_max"`
		DiskUsageMax   float64 `json:"disk_usage_max"`
	} `json:"container"`

	Service struct {
		RequireHealthy    bool `json:"require_healthy"`
		InstanceOnlineMin int  `json:"instance_online_min"`
	} `json:"service"`
}

var (
	thresholdOnce sync.Once
	thresholdMu   sync.RWMutex
	thresholdCfg  *ThresholdConfig
	thresholdMeta ThresholdConfigStatus
	thresholdPath string
)

var (
	ErrChecksumMismatch = errors.New("checksum mismatch")
	ErrConfigParse      = errors.New("config parse error")
)

// ThresholdConfigStatus 表示当前生效配置版本与校验和。
type ThresholdConfigStatus struct {
	CurrentVersion  string `json:"current_version"`
	CurrentChecksum string `json:"current_checksum"`
}

type ThresholdFileMeta struct {
	ActiveVersion  string `json:"active_version"`
	ActiveChecksum string `json:"active_checksum"`
	UpdatedAt      string `json:"updated_at"`
}

type thresholdPersistedFile struct {
	Meta ThresholdFileMeta `json:"_meta"`
	ThresholdConfig
}

func defaultThresholdConfig() *ThresholdConfig {
	cfg := &ThresholdConfig{}
	cfg.Node.CPUUsageMax = 85.0
	cfg.Node.MemoryUsageMax = 90.0
	cfg.Node.DiskUsageMax = 90.0

	cfg.Container.CPUUsageMax = 65.0
	cfg.Container.MemoryUsageMax = 80.0
	cfg.Container.DiskUsageMax = 65.0

	cfg.Service.RequireHealthy = true
	cfg.Service.InstanceOnlineMin = 1
	return cfg
}

func candidateThresholdPaths() []string {
	if p := os.Getenv("HM_THRESHOLD_CONFIG"); p != "" {
		return []string{p}
	}
	return []string{
		"./health-monitor/pkg/config/thresholds.json",
		"./pkg/config/thresholds.json",
		"./thresholds.json",
	}
}

func initializeThresholdConfig() {
	cfg := defaultThresholdConfig()
	meta := ThresholdConfigStatus{CurrentVersion: "DEFAULT"}
	activePath := ""
	legacyFileLoaded := false
	var loadErrors []string

	for _, p := range candidateThresholdPaths() {
		b, err := os.ReadFile(p)
		if err != nil {
			loadErrors = append(loadErrors, err.Error())
			continue
		}
		candidate := defaultThresholdConfig()
		if err := json.Unmarshal(b, candidate); err != nil {
			loadErrors = append(loadErrors, fmt.Sprintf("parse %s: %v", p, err))
			continue
		}
		cfg = candidate
		if fileMeta, ok := extractStatusFromPersistedMeta(b); ok {
			meta = fileMeta
			if !looksLikeCRC16Token(meta.CurrentChecksum) {
				if cfgChecksum, err := checksumForConfig(cfg); err == nil {
					meta.CurrentChecksum = cfgChecksum
					legacyFileLoaded = true
				}
			}
		} else {
			meta.CurrentVersion = "BOOTSTRAP"
			var compact bytes.Buffer
			if json.Compact(&compact, b) == nil {
				meta.CurrentChecksum = formatCRC16Hex(crc16CCITTFalse(compact.Bytes()))
			}
			legacyFileLoaded = true
		}
		activePath = p
		break
	}

	if meta.CurrentChecksum == "" {
		if b, err := json.Marshal(cfg); err == nil {
			meta.CurrentChecksum = formatCRC16Hex(crc16CCITTFalse(b))
		}
	}

	thresholdMu.Lock()
	thresholdCfg = cfg
	thresholdMeta = meta
	thresholdPath = activePath
	thresholdMu.Unlock()

	if activePath == "" {
		log.Printf("[健康阈值配置] 未加载本地文件，使用内置默认配置 version=%s checksum=%s load_errors=%q", meta.CurrentVersion, meta.CurrentChecksum, strings.Join(loadErrors, "; "))
	} else {
		log.Printf("[健康阈值配置] 已加载 path=%s version=%s checksum=%s", activePath, meta.CurrentVersion, meta.CurrentChecksum)
	}
	if activePath != "" && legacyFileLoaded {
		if err := persistThresholdConfig(activePath, cfg, meta); err != nil {
			log.Printf("[健康阈值配置] 持久化失败 path=%s: %v", activePath, err)
		}
	}
}

func checksumForConfig(cfg *ThresholdConfig) (string, error) {
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return formatCRC16Hex(crc16CCITTFalse(b)), nil
}

func extractStatusFromPersistedMeta(raw []byte) (ThresholdConfigStatus, bool) {
	var m struct {
		Meta ThresholdFileMeta `json:"_meta"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ThresholdConfigStatus{}, false
	}
	if m.Meta.ActiveVersion == "" || m.Meta.ActiveChecksum == "" {
		return ThresholdConfigStatus{}, false
	}
	return ThresholdConfigStatus{
		CurrentVersion:  m.Meta.ActiveVersion,
		CurrentChecksum: normalizeChecksumToken(m.Meta.ActiveChecksum),
	}, true
}

func resolveThresholdWritePath() string {
	for _, p := range candidateThresholdPaths() {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	candidates := candidateThresholdPaths()
	if len(candidates) > 0 {
		return candidates[0]
	}
	return "./thresholds.json"
}

func persistThresholdConfig(path string, cfg *ThresholdConfig, status ThresholdConfigStatus) error {
	if cfg == nil {
		return fmt.Errorf("threshold config is nil")
	}

	payload := thresholdPersistedFile{
		Meta: ThresholdFileMeta{
			ActiveVersion:  status.CurrentVersion,
			ActiveChecksum: status.CurrentChecksum,
			UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
		},
		ThresholdConfig: *cfg,
	}

	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal threshold file: %w", err)
	}

	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create threshold dir: %w", err)
		}
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return fmt.Errorf("write threshold temp file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace threshold file: %w", err)
	}

	return nil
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

func normalizeChecksumToken(s string) string {
	v := strings.TrimSpace(strings.ToUpper(s))
	v = strings.TrimPrefix(v, "0X")
	return v
}

func looksLikeCRC16Token(s string) bool {
	v := normalizeChecksumToken(s)
	if len(v) != 4 {
		return false
	}
	_, err := strconv.ParseUint(v, 16, 16)
	return err == nil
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

// GetThresholdConfig 获取阈值配置（进程内懒加载）
// 未找到配置文件或解析失败时自动回退到默认值。
func GetThresholdConfig() *ThresholdConfig {
	thresholdOnce.Do(func() {
		initializeThresholdConfig()
	})
	thresholdMu.RLock()
	defer thresholdMu.RUnlock()
	return thresholdCfg
}

// UpdateThresholdConfig 运行时更新阈值配置。
func UpdateThresholdConfig(version, checksum, configData string) error {
	thresholdOnce.Do(func() {
		initializeThresholdConfig()
	})

	// Check the same compact JSON bytes used by the configuration center.
	// Compact preserves key order, number spelling and whitespace inside strings.
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(configData)); err != nil {
		return ErrConfigParse
	}
	raw := compact.Bytes()
	if !checksumMatched(raw, checksum) {
		return ErrChecksumMismatch
	}

	cfg := defaultThresholdConfig()
	if err := json.Unmarshal(raw, cfg); err != nil {
		return ErrConfigParse
	}
	if GetThresholdConfigStatus().CurrentChecksum == formatCRC16Hex(crc16CCITTFalse(raw)) {
		return nil
	}

	status := ThresholdConfigStatus{
		CurrentVersion:  version,
		CurrentChecksum: formatCRC16Hex(crc16CCITTFalse(raw)),
	}

	thresholdMu.RLock()
	path := thresholdPath
	thresholdMu.RUnlock()
	if path == "" {
		path = resolveThresholdWritePath()
	}

	if err := persistThresholdConfig(path, cfg, status); err != nil {
		return fmt.Errorf("persist threshold config failed: %w", err)
	}

	thresholdMu.Lock()
	thresholdCfg = cfg
	thresholdMeta = status
	thresholdPath = path
	thresholdMu.Unlock()

	return nil
}

// GetThresholdConfigStatus 返回当前生效配置状态。
func GetThresholdConfigStatus() ThresholdConfigStatus {
	thresholdOnce.Do(func() {
		initializeThresholdConfig()
	})

	thresholdMu.RLock()
	defer thresholdMu.RUnlock()
	return thresholdMeta
}

// ResetThresholdCachesForTest resets threshold runtime caches for isolated tests.
func ResetThresholdCachesForTest() {
	thresholdMu.Lock()
	defer thresholdMu.Unlock()
	thresholdOnce = sync.Once{}
	thresholdCfg = nil
	thresholdMeta = ThresholdConfigStatus{}
	thresholdPath = ""
}
