package state

import (
	"math"
	"sync"

	model "health-monitor/pkg/models"
)

// StartupCurrentResult 表示一次加电指令前后的负载电流（A）。
type StartupCurrentResult struct {
	Command       string
	Before, After float64
	Low           bool
}

type startupWindow struct {
	high              bool
	flagMS, commandMS int64
	baseline          float64
}

type startupCurrentState struct {
	mu       sync.Mutex
	sequence int64
	last     float64
	lastMS   int64
	windows  map[string]startupWindow
}

// CheckStartupCurrent 只在指令标志上升沿锁定基线。后续小增量持续复检，
// 达标后关闭本次窗口，不将正常运行时的电流回落解释为开机失败。
func (sm *StateManager) CheckStartupCurrent(m *model.PowerMetrics) []StartupCurrentResult {
	s := &sm.startup
	s.mu.Lock()
	defer s.mu.Unlock()
	fallbackMS := m.Timestamp * 1000
	if fallbackMS == 0 {
		s.sequence++
		fallbackMS = s.sequence
	}
	stamp := func(key string) int64 {
		if ms := m.SourceTimesMS[key]; ms > 0 {
			return ms
		}
		return fallbackMS
	}
	const key = "TMEZD01247_LoadCurrent"
	currentMS := stamp(key)
	sampled := m.SampledValues == nil || m.SampledValues[key] || m.SampledValues["LoadCurrent"]
	fresh := sampled && currentMS > s.lastMS && !math.IsNaN(m.LoadCurrent) && !math.IsInf(m.LoadCurrent, 0)
	if s.windows == nil {
		s.windows = make(map[string]startupWindow)
	}
	for cmd, flag := range m.StartupCommands {
		w := s.windows[cmd]
		ms := stamp("SendCmd_" + cmd)
		if ms <= w.flagMS {
			continue
		}
		if flag && !w.high {
			w.commandMS = 0
			before, at := s.last, s.lastMS
			// 同一批数据中心样本的采集时间可能不同。
			if fresh && currentMS < ms {
				before, at = m.LoadCurrent, currentMS
			}
			if at > 0 && at < ms && ms-at <= HistoryRetention.Milliseconds() {
				w.commandMS, w.baseline = ms, before
			}
		}
		w.flagMS, w.high = ms, flag
		s.windows[cmd] = w
	}
	if !fresh {
		return nil
	}
	s.last, s.lastMS = m.LoadCurrent, currentMS
	var results []StartupCurrentResult
	for cmd, w := range s.windows {
		if w.commandMS == 0 || currentMS <= w.commandMS {
			continue
		}
		if currentMS-w.commandMS > HistoryRetention.Milliseconds() {
			w.commandMS = 0
			s.windows[cmd] = w
			continue
		}
		// 避免十进制边界（如 1.2 - 1.1）因浮点误差误报。
		low := m.LoadCurrent-w.baseline < 0.1-1e-12
		results = append(results, StartupCurrentResult{Command: cmd, Before: w.baseline, After: m.LoadCurrent, Low: low})
		if !low {
			w.commandMS = 0
			s.windows[cmd] = w
		}
	}
	return results
}
