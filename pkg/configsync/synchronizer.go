// Package configsync pulls service configurations after subscription is ready.
package configsync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	fdconfig "fault-diagnosis/pkg/config"
	fd "fault-diagnosis/pkg/configrpc"
	frconfig "fault-tolerance/fault-recovery/pkg/config"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/pkg/configsub"
	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
	hmconfig "health-monitor/pkg/config"
	hm "health-monitor/pkg/configrpc"
)

type target struct {
	module string
	id     string
	status func() (string, string)
}

type fetcher interface {
	FetchMicroServiceConfigContext(context.Context, hm.RecMicroServiceRequest) ([]byte, error)
	Close() error
}

// NewSynchronizer checks compact local JSON against the configuration center.
// A successful empty RPC body (or compatible null/empty compact_config) means
// the local configuration already matches.
func NewSynchronizer(o configsub.Options, modules ...string) configsub.SyncFunc {
	if !o.SyncOnConnect {
		return nil
	}
	selected := make(map[string]bool)
	for _, module := range modules {
		selected[module] = true
	}
	all := []target{
		{fr.DefaultModuleName, o.RecoveryPlanConfigID, func() (string, string) {
			s := frconfig.GetRecoveryPlanConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		}},
		{fd.DefaultModuleName, o.FaultTreeConfigID, func() (string, string) {
			s := fdconfig.GetFaultTreeConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		}},
		{hm.DefaultModuleName, o.ThresholdConfigID, func() (string, string) {
			s := hmconfig.GetThresholdConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		}},
	}
	var targets []target
	for _, t := range all {
		if len(selected) == 0 || selected[t.module] {
			targets = append(targets, t)
		}
	}
	address := o.SyncAddress
	if address == "" {
		address = o.Address
	}
	return synchronize(o, targets, func() fetcher {
		return hm.NewConfigCenterClientWithOptions(address, client.Option{Password: o.Password, ConnectTimeout: o.SyncTimeout}, protocol.RpcMethodSet)
	})
}

func synchronize(o configsub.Options, targets []target, newFetcher func() fetcher) configsub.SyncFunc {
	return func(ctx context.Context, apply func([]byte) error) error {
		if o.SyncTimeout <= 0 {
			return fmt.Errorf("config-sync-timeout must be positive")
		}
		c := newFetcher()
		defer c.Close()
		for _, t := range targets {
			if strings.TrimSpace(t.id) == "" {
				return fmt.Errorf("config_id is empty for %s", t.module)
			}
			_, checksum := t.status()
			if strings.TrimSpace(checksum) == "" {
				return fmt.Errorf("local checksum unavailable for %s", t.module)
			}
			rpcCtx, cancel := context.WithTimeout(ctx, o.SyncTimeout)
			raw, err := c.FetchMicroServiceConfigContext(rpcCtx, hm.RecMicroServiceRequest{ConfigID: t.id, Checksum: checksum})
			cancel()
			if err != nil {
				return fmt.Errorf("pull config_id=%s: %w", t.id, err)
			}
			if len(raw) == 0 {
				continue
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, raw); err != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
				return fmt.Errorf("invalid compact_config for %s", t.id)
			}
			data := compact.String()
			remoteChecksum := checksumHex([]byte(data))
			if strings.EqualFold(remoteChecksum, strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(checksum)), "0X")) {
				continue
			}
			// The consistency response is the configuration file itself, without an
			// update envelope. It has no message version in the current protocol.
			raw, err = json.Marshal(hm.UpdateConfigRequest{ModuleName: t.module, Version: "UNVERSIONED", Checksum: remoteChecksum, ConfigData: data})
			if err != nil {
				return err
			}
			if err := apply(raw); err != nil {
				return fmt.Errorf("apply config_id=%s: %w", t.id, err)
			}
		}
		return nil
	}
}

func checksumHex(raw []byte) string {
	crc := uint16(0xffff)
	for _, b := range raw {
		crc ^= uint16(b) << 8
		for bit := 0; bit < 8; bit++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return fmt.Sprintf("%04X", crc)
}
