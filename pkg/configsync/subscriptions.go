package configsync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	fd "fault-diagnosis/pkg/configrpc"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/pkg/configsub"
	hm "health-monitor/pkg/configrpc"
)

type subscription struct {
	options configsub.Options
	modules []string
}

// StartSubscriptions subscribes each module under its own service name. An
// explicit shared service-name override groups modules into one subscription.
func StartSubscriptions(ctx context.Context, o configsub.Options, handle func([]byte) error, modules ...string) error {
	if o.Address == "" {
		return nil
	}
	if ctx == nil || handle == nil {
		return fmt.Errorf("configuration subscription context and handler must be non-nil")
	}
	subscriptions, err := moduleSubscriptions(o, modules...)
	if err != nil {
		return err
	}
	// Validate every subscription before starting any background workers.
	for _, sub := range subscriptions {
		if _, err := configsub.NewSubscriber(sub.options, handle); err != nil {
			return err
		}
		if o.SyncOnConnect && o.SyncTimeout <= 0 {
			return fmt.Errorf("config-sync-timeout must be positive")
		}
	}
	for _, sub := range subscriptions {
		if err := sub.options.Start(ctx, sub.handler(handle), NewSynchronizer(sub.options, sub.modules...)); err != nil {
			return err
		}
	}
	return nil
}

func moduleSubscriptions(o configsub.Options, modules ...string) ([]subscription, error) {
	defaults := []struct {
		module, service, fallback string
	}{
		{fr.DefaultModuleName, o.RecoveryServiceName, configsub.FaultRecoveryServiceName},
		{fd.DefaultModuleName, o.DiagnosisServiceName, configsub.FaultDiagnosisServiceName},
		{hm.DefaultModuleName, o.HealthServiceName, configsub.HealthMonitorServiceName},
	}
	selected := make(map[string]bool)
	for _, module := range modules {
		if module != fr.DefaultModuleName && module != fd.DefaultModuleName && module != hm.DefaultModuleName {
			return nil, fmt.Errorf("unsupported configuration module_name %q", module)
		}
		selected[module] = true
	}
	var subscriptions []subscription
	byService := make(map[string]int)
	for _, d := range defaults {
		if len(selected) > 0 && !selected[d.module] {
			continue
		}
		name := d.service
		if name == "" {
			name = d.fallback
		}
		if o.ServiceName != "" {
			name = o.ServiceName
		}
		if _, err := configsub.ServiceTopic(name); err != nil {
			return nil, err
		}
		index, exists := byService[name]
		if !exists {
			index = len(subscriptions)
			byService[name] = index
			options := o
			options.ServiceName = name
			subscriptions = append(subscriptions, subscription{options: options})
		}
		subscriptions[index].modules = append(subscriptions[index].modules, d.module)
	}
	return subscriptions, nil
}

func (s subscription) handler(apply func([]byte) error) func([]byte) error {
	return func(payload []byte) error {
		// The center's publication has no message version. Decode its wire
		// fields separately from the internal update request.
		var publication struct {
			ModuleName string `json:"module_name"` // Legacy shared topics only.
			Checksum   string `json:"checksum"`
			ConfigData string `json:"config_data"`
		}
		if err := json.Unmarshal(payload, &publication); err != nil {
			return fmt.Errorf("decode configuration publication: %w", err)
		}
		update := hm.UpdateConfigRequest{
			ModuleName: publication.ModuleName,
			Version:    "UNVERSIONED", // Internal adapter marker, never a center field.
			Checksum:   publication.Checksum,
			ConfigData: publication.ConfigData,
		}

		// New publications identify their module by the exact subscribed topic.
		// Shared legacy topics still need an explicit module_name to disambiguate.
		if update.ModuleName == "" && len(s.modules) == 1 {
			update.ModuleName = s.modules[0]
		}
		for _, module := range s.modules {
			if update.ModuleName == module {
				if strings.TrimSpace(update.Checksum) == "" || strings.TrimSpace(update.ConfigData) == "" {
					return fmt.Errorf("publication requires checksum and config_data")
				}
				normalized, err := json.Marshal(update)
				if err != nil {
					return err
				}
				return apply(normalized)
			}
		}
		return fmt.Errorf("configuration service %s does not accept module_name %q", s.options.ServiceName, update.ModuleName)
	}
}
