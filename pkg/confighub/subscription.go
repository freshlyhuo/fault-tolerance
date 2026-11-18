package confighub

import (
	"encoding/json"
	"fmt"
	"log"

	fdconfigrpc "fault-diagnosis/pkg/configrpc"
	frconfigrpc "fault-tolerance/fault-recovery/pkg/configrpc"
	hmconfigrpc "health-monitor/pkg/configrpc"
)

// HandlePublishPayload dispatches one complete configuration file using the
// existing RPC envelope and validators. PubSub does not send an RPC response.
func (s *ConfigHubServer) HandlePublishPayload(payload []byte) error {
	var req hmconfigrpc.UpdateConfigRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return fmt.Errorf("decode configuration publication: %w", err)
	}
	var code int
	var active string
	switch req.ModuleName {
	case hmconfigrpc.DefaultModuleName:
		resp := s.hm.HandleUpdateConfigPayload(payload)
		code, active = resp.StatusCode, resp.ActiveVersion
	case fdconfigrpc.DefaultModuleName:
		resp := s.fd.HandleUpdateConfigPayload(payload)
		code, active = resp.StatusCode, resp.ActiveVersion
	case frconfigrpc.DefaultModuleName:
		resp := s.fr.HandleUpdateConfigPayload(payload)
		code, active = resp.StatusCode, resp.ActiveVersion
	default:
		return fmt.Errorf("unsupported configuration module_name %q", req.ModuleName)
	}
	if code != 0 {
		return fmt.Errorf("module=%s version=%s status_code=%d active_version=%s", req.ModuleName, req.Version, code, active)
	}
	log.Printf("[配置订阅] 更新成功 module=%s active_version=%s", req.ModuleName, active)
	return nil
}
