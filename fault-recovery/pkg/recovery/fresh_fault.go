package recovery

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type faultExpression struct {
	AlertID  string            `json:"alert_id"`
	Gate     string            `json:"gate"`
	Children []faultExpression `json:"children"`
}

func (c *HealthMonitorStateChecker) CurrentFaultVersion(ctx context.Context) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if c == nil || c.sm == nil {
		return 0, fmt.Errorf("health state unavailable")
	}
	version, _, _ := c.sm.AlertEvaluationSnapshot()
	return version, nil
}

func (c *HealthMonitorStateChecker) CheckFaultSince(ctx context.Context, ev NormalizedEvent, min uint64) (bool, bool, error) {
	if err := ctx.Err(); err != nil {
		return false, false, err
	}
	if c == nil || c.sm == nil {
		return false, false, fmt.Errorf("health state unavailable")
	}
	raw, ok := ev.Metadata["recheck_expression"]
	if !ok {
		return false, false, fmt.Errorf("missing recheck_expression; cannot confirm fault")
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return false, false, err
	}
	var expression faultExpression
	if err := json.Unmarshal(data, &expression); err != nil {
		return false, false, err
	}
	_, states, versions := c.sm.AlertEvaluationSnapshot()
	return expression.evaluate(states, versions, min)
}

func (e faultExpression) evaluate(states map[string]bool, versions map[string]uint64, min uint64) (bool, bool, error) {
	if e.AlertID != "" {
		if e.Gate != "" || len(e.Children) != 0 {
			return false, false, fmt.Errorf("invalid mixed recheck expression")
		}
		return states[e.AlertID], versions[e.AlertID] > min, nil
	}
	gate := strings.ToUpper(e.Gate)
	if len(e.Children) == 0 || (gate != "AND" && gate != "OR" && gate != "NOT" && gate != "BASIC") || ((gate == "NOT" || gate == "BASIC") && len(e.Children) != 1) {
		return false, false, fmt.Errorf("invalid recheck gate %q", e.Gate)
	}
	active, fresh := gate == "AND", true
	for _, child := range e.Children {
		value, ready, err := child.evaluate(states, versions, min)
		if err != nil {
			return false, false, err
		}
		fresh = fresh && ready // 全部相关判据均须更新，旧OR分支不能掩盖新异常。
		switch gate {
		case "AND":
			active = active && value
		case "OR":
			active = active || value
		case "NOT":
			active = !value
		case "BASIC":
			active = value
		}
	}
	return active, fresh, nil
}

func (s *RecoveryService) recheckFreshFault(ctx context.Context, ev NormalizedEvent, state *planExecutionState) error {
	checker, ok := s.checker.(FreshFaultChecker)
	if !ok || !state.faultBaselineSet {
		return fmt.Errorf("fresh fault recheck unavailable: no post-dispatch baseline")
	}
	waitCtx, cancel := context.WithTimeout(ctx, s.freshRecheckTimeout)
	defer cancel()
	ticker := time.NewTicker(s.freshRecheckInterval)
	defer ticker.Stop()
	for {
		active, fresh, err := checker.CheckFaultSince(waitCtx, ev, state.faultMinVersion)
		if err != nil {
			return fmt.Errorf("fresh fault recheck failed: %w", err)
		}
		if fresh {
			if !active {
				return errRecoveryPlanComplete
			}
			return nil
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("fresh fault recheck timed out or canceled after version %d: %w", state.faultMinVersion, waitCtx.Err())
		case <-ticker.C:
		}
	}
}
