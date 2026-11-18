package recovery

import (
	"context"
	"errors"
	"fmt"
)

// 目标复检只检查业务目标，不使用可能因其他分支变化而恢复的顶层故障。
func (s *RecoveryService) verifyTarget(ctx context.Context, ev NormalizedEvent, instruction string, state *planExecutionState) error {
	var alerts []string
	switch instruction {
	case "CTRL_VERIFY_TransmissionState":
		alerts = []string{"YW-comm-TMEZD01155_SwitchState"}
	case "CTRL_VERIFY_TelemetryState":
		alerts = []string{"YW-comm-TMEZD01167_TelemetryEncryptStatus"}
	case "CTRL_VERIFY_RemoteControlState":
		alerts = []string{"YW-comm-TMEZD01168_TelemetryEncryptStatus"}
	case "CTRL_VERIFY_WheelSpeed":
		alerts = []string{"YW-MomentumWheel-WheelSpeed_X", "YW-MomentumWheel-WheelSpeed_Y", "YW-MomentumWheel-WheelSpeed_Z"}
	default:
		return fmt.Errorf("unsupported target verification: %s", instruction)
	}
	if state == nil || !state.faultBaselineSet {
		return fmt.Errorf("%s: missing post-dispatch baseline", instruction)
	}
	expression := faultExpression{Gate: "OR"}
	for _, id := range alerts {
		expression.Children = append(expression.Children, faultExpression{AlertID: id})
	}
	target := ev
	target.Metadata = map[string]interface{}{"recheck_expression": expression}
	err := s.recheckFreshFault(ctx, target, state)
	if errors.Is(err, errRecoveryPlanComplete) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", instruction, err)
	}
	return fmt.Errorf("%s: fresh telemetry does not meet target", instruction)
}
