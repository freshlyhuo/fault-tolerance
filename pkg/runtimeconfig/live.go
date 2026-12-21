// Package runtimeconfig activates validated configurations in running services.
package runtimeconfig

import (
	"fmt"
	"os"
	"sync"

	fdconfig "fault-diagnosis/pkg/config"
	"fault-diagnosis/pkg/engine"
	"fault-diagnosis/pkg/models"
	frconfig "fault-tolerance/fault-recovery/pkg/config"
	"fault-tolerance/fault-recovery/pkg/recovery"
	"go.uber.org/zap"
)

// DiagnosisCallback receives the mapping belonging to the engine that produced
// the result, so a tree replacement cannot mix old results with new alert IDs.
type DiagnosisCallback func(*models.DiagnosisResult, map[string]string)

type Diagnosis struct {
	mu       sync.RWMutex
	current  *engine.MultiDiagnosisEngine
	mapping  map[string]string
	callback DiagnosisCallback
	logger   *zap.Logger
}

func NewDiagnosis(path string, logger *zap.Logger) (*Diagnosis, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	next, mapping, err := prepareDiagnosis(raw, logger)
	if err != nil {
		return nil, err
	}
	fdconfig.SetFaultTreeConfigPath(path)
	return &Diagnosis{current: next, mapping: mapping, logger: logger}, nil
}

func prepareDiagnosis(raw []byte, logger *zap.Logger) (*engine.MultiDiagnosisEngine, map[string]string, error) {
	cfg, err := fdconfig.ParseFaultTreeConfig(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", fdconfig.ErrConfigParse, err)
	}
	next, err := engine.NewMultiDiagnosisEngine(cfg.FaultTrees, logger)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", fdconfig.ErrConfigParse, err)
	}
	mapping := make(map[string]string)
	for _, tree := range cfg.FaultTrees {
		for _, event := range tree.BasicEvents {
			mapping[event.EventID] = event.AlertID
		}
	}
	return next, mapping, nil
}

func (d *Diagnosis) SetCallback(callback DiagnosisCallback) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.callback = callback
	d.setCallback(d.current, d.mapping)
}

func (d *Diagnosis) setCallback(next *engine.MultiDiagnosisEngine, mapping map[string]string) {
	callback := d.callback
	next.SetCallback(func(result *models.DiagnosisResult) {
		if callback != nil {
			callback(result, mapping)
		}
	})
}

func (d *Diagnosis) ProcessAlert(alert *models.AlertEvent) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	d.current.ProcessAlert(alert)
}

func (d *Diagnosis) UpdateFaultTreeConfig(version, checksum, data string) error {
	// Construct the engine before writing anything: JSON validation alone does
	// not catch invalid fault-tree edges or gates.
	next, mapping, err := prepareDiagnosis([]byte(data), d.logger)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	previous := fdconfig.GetFaultTreeConfigStatus().CurrentChecksum
	if err := fdconfig.UpdateFaultTreeConfig(version, checksum, data); err != nil {
		return err
	}
	if fdconfig.GetFaultTreeConfigStatus().CurrentChecksum == previous {
		return nil
	}
	d.setCallback(next, mapping)
	d.current, d.mapping = next, mapping
	return nil
}

func (d *Diagnosis) GetFaultTreeConfigStatus() fdconfig.FaultTreeConfigStatus {
	return fdconfig.GetFaultTreeConfigStatus()
}

type Recovery struct {
	mu      sync.Mutex
	service *recovery.RecoveryService
}

func NewRecovery(path string, service *recovery.RecoveryService) *Recovery {
	frconfig.SetRecoveryPlanConfigPath(recovery.ResolvePlanConfigPath(path))
	return &Recovery{service: service}
}

func (r *Recovery) UpdateRecoveryPlanConfig(version, checksum, data string) error {
	next, err := recovery.ParsePlanRegistry([]byte(data))
	if err != nil {
		return fmt.Errorf("%w: %v", frconfig.ErrConfigParse, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	previous := frconfig.GetRecoveryPlanConfigStatus().CurrentChecksum
	if err := frconfig.UpdateRecoveryPlanConfig(version, checksum, data); err != nil {
		return err
	}
	if frconfig.GetRecoveryPlanConfigStatus().CurrentChecksum == previous {
		return nil
	}
	r.service.ReplacePlanRegistry(next)
	return nil
}

func (r *Recovery) GetRecoveryPlanConfigStatus() frconfig.RecoveryPlanConfigStatus {
	return frconfig.GetRecoveryPlanConfigStatus()
}
