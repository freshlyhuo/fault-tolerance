package engine

import (
	"fmt"
	"slices"
	"sync"

	"fault-diagnosis/pkg/models"
	"go.uber.org/zap"
)

// DiagnosisEngine 故障诊断引擎
type DiagnosisEngine struct {
	faultTree           *models.FaultTree            // 故障树配置
	topEvents           []*models.EventNode          // 顶层事件节点
	eventNodes          map[string]*models.EventNode // 事件ID -> 节点
	alertToEvent        map[string]string            // 告警ID -> 基本事件ID
	stateManager        *StateManager                // 状态管理器
	evaluator           *Evaluator                   // 求值器
	logger              *zap.Logger                  // 日志
	mu                  sync.RWMutex                 // 读写锁
	callback            DiagnosisCallback            // 诊断回调函数
	topEventSource      map[string]string            // 顶层事件ID -> 触发源
	topEventServiceID   map[string]string            // 顶层事件ID -> serviceId
	topEventServiceName map[string]string            // 顶层事件ID -> serviceName
	topEventPlanIDs     map[string][]string          // 顶层事件ID -> 触发时命中的修复计划ID
	topEventMu          sync.RWMutex                 // 顶层事件上下文锁
}

// DiagnosisCallback 诊断回调函数类型
type DiagnosisCallback func(*models.DiagnosisResult)

// NewDiagnosisEngine 创建诊断引擎
func NewDiagnosisEngine(faultTree *models.FaultTree, logger *zap.Logger) (*DiagnosisEngine, error) {
	if faultTree == nil {
		return nil, fmt.Errorf("故障树配置不能为空")
	}

	if logger == nil {
		logger = zap.NewNop()
	}

	engine := &DiagnosisEngine{
		faultTree:           faultTree,
		eventNodes:          make(map[string]*models.EventNode),
		alertToEvent:        make(map[string]string),
		stateManager:        NewStateManager(),
		logger:              logger,
		topEventSource:      make(map[string]string),
		topEventServiceID:   make(map[string]string),
		topEventServiceName: make(map[string]string),
		topEventPlanIDs:     make(map[string][]string),
	}

	// 构建故障树运行时结构
	if err := engine.buildTree(); err != nil {
		return nil, fmt.Errorf("构建故障树失败: %w", err)
	}

	// 创建求值器
	engine.evaluator = NewEvaluator(engine.stateManager)

	return engine, nil
}

// 旧配置的四个开机故障共用一个电流告警。按指令隔离运行时节点，
// 让诊断路由和修复复检表达式引用同一台设备，保持配置中心原文及校验和不变。
func startupCurrentAlertID(treeID, id string) string {
	if id != "YW-power-TMEZD01247_LoadCurrent" {
		return id
	}
	switch treeID {
	case "TREE-011":
		return id + "_K50003"
	case "TREE-017":
		return id + "_K50001"
	case "TREE-019":
		return id + "_K51001"
	case "TREE-025":
		return id + "_K51007"
	}
	return id
}

// buildTree 构建故障树运行时结构
func (e *DiagnosisEngine) buildTree() error {
	// 1. 创建所有基本事件节点
	for _, basicEvent := range e.faultTree.BasicEvents {
		node := &models.EventNode{
			EventID:     basicEvent.EventID,
			Name:        basicEvent.Name,
			Description: basicEvent.Description,
			IsBasic:     true,
			AlertID:     startupCurrentAlertID(e.faultTree.FaultTreeID, basicEvent.AlertID),
			State:       models.StateFalse,
			Children:    make([]*models.EventNode, 0),
		}
		e.eventNodes[basicEvent.EventID] = node
		e.alertToEvent[node.AlertID] = basicEvent.EventID

		// 初始化状态为假
		e.stateManager.SetState(basicEvent.EventID, models.StateFalse)
	}

	// 2. 创建所有中间事件节点
	for _, intermediateEvent := range e.faultTree.IntermediateEvents {
		node := &models.EventNode{
			EventID:        intermediateEvent.EventID,
			RecoveryPlanID: intermediateEvent.RecoveryPlanID,
			Name:           intermediateEvent.Name,
			Description:    intermediateEvent.Description,
			GateType:       intermediateEvent.GateType,
			IsBasic:        false,
			State:          models.StateFalse,
			Children:       make([]*models.EventNode, 0),
		}
		e.eventNodes[intermediateEvent.EventID] = node
	}

	// 3. 创建所有顶层事件节点
	e.topEvents = make([]*models.EventNode, 0, len(e.faultTree.TopEvents))
	for _, topEvent := range e.faultTree.TopEvents {
		node := &models.EventNode{
			EventID:        topEvent.EventID,
			RecoveryPlanID: topEvent.RecoveryPlanID,
			Name:           topEvent.Name,
			Description:    topEvent.Description,
			FaultCode:      topEvent.FaultCode,
			GateType:       topEvent.GateType,
			IsBasic:        false,
			State:          models.StateFalse,
			Children:       make([]*models.EventNode, 0),
		}
		e.eventNodes[topEvent.EventID] = node
		e.topEvents = append(e.topEvents, node)
	}

	// 4. 建立父子关系（处理中间事件）
	for _, intermediateEvent := range e.faultTree.IntermediateEvents {
		parentNode := e.eventNodes[intermediateEvent.EventID]
		for _, childID := range intermediateEvent.Children {
			// 处理 NOT 前缀
			actualChildID := childID
			isNOT := false
			if len(childID) > 4 && childID[:4] == "NOT-" {
				isNOT = true
				actualChildID = childID[4:]
			}

			childNode, ok := e.eventNodes[actualChildID]
			if !ok {
				return fmt.Errorf("中间事件 %s 的子事件 %s 不存在", intermediateEvent.EventID, actualChildID)
			}

			if isNOT {
				// 创建一个NOT门节点
				notNode := &models.EventNode{
					EventID:  "NOT-" + actualChildID,
					Name:     "NOT " + childNode.Name,
					GateType: models.GateNOT,
					IsBasic:  false,
					State:    models.StateFalse,
					Children: []*models.EventNode{childNode},
				}
				parentNode.AddChild(notNode)
			} else {
				parentNode.AddChild(childNode)
			}
		}
	}

	// 5. 建立父子关系（处理顶层事件）
	for _, topEvent := range e.faultTree.TopEvents {
		parentNode := e.eventNodes[topEvent.EventID]
		for _, childID := range topEvent.Children {
			// 处理 NOT 前缀
			actualChildID := childID
			isNOT := false
			if len(childID) > 4 && childID[:4] == "NOT-" {
				isNOT = true
				actualChildID = childID[4:]
			}

			childNode, ok := e.eventNodes[actualChildID]
			if !ok {
				return fmt.Errorf("顶层事件 %s 的子事件 %s 不存在", topEvent.EventID, actualChildID)
			}

			if isNOT {
				// 创建一个NOT门节点
				notNode := &models.EventNode{
					EventID:  "NOT-" + actualChildID,
					Name:     "NOT " + childNode.Name,
					GateType: models.GateNOT,
					IsBasic:  false,
					State:    models.StateFalse,
					Children: []*models.EventNode{childNode},
				}
				parentNode.AddChild(notNode)
			} else {
				parentNode.AddChild(childNode)
			}
		}
	}

	return nil
}

// SetCallback 设置诊断回调函数
func (e *DiagnosisEngine) SetCallback(callback DiagnosisCallback) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.callback = callback
}

// ProcessAlert 处理告警事件（支持恢复告警）
func (e *DiagnosisEngine) ProcessAlert(alert *models.AlertEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()

	isResolved := alert.IsResolved()

	// 将告警映射到基本事件
	eventID, ok := e.alertToEvent[alert.AlertID]
	if !ok {
		return
	}

	// 根据告警状态更新基本事件
	if isResolved {
		// 恢复告警：将基本事件置为假
		e.stateManager.SetState(eventID, models.StateFalse)
	} else {
		// 触发告警：将基本事件置为真
		e.stateManager.SetState(eventID, models.StateTrue)
	}

	// 触发诊断求值（无论触发/恢复都进行，以更新故障状态）
	serviceID := ""
	serviceName := ""
	if alert.Metadata != nil {
		if v, ok := alert.Metadata["serviceId"].(string); ok {
			serviceID = v
		}
		if v, ok := alert.Metadata["serviceName"].(string); ok {
			serviceName = v
		}
	}
	e.diagnose(alert.Source, serviceID, serviceName)
}

// diagnose 执行诊断求值
func (e *DiagnosisEngine) diagnose(source, serviceID, serviceName string) {
	triggered := 0

	for _, topEvent := range e.topEvents {
		prevState := e.stateManager.GetState(topEvent.EventID)
		// 热控开关按CAN、AD、OC顺序处置。刷新全部分支，避免OR短路留下旧路径。
		sequential := e.faultTree.FaultTreeID == "TREE-005" || e.faultTree.FaultTreeID == "TREE-006" || e.faultTree.FaultTreeID == "TREE-009"
		if sequential {
			for _, child := range topEvent.Children {
				e.evaluator.EvaluateNode(child)
			}
		}
		state := e.evaluator.EvaluateNode(topEvent)

		if state != prevState {
			e.stateManager.SetState(topEvent.EventID, state)
		}

		if state == models.StateTrue {
			triggered++
			var path []string
			e.evaluator.CollectTriggerPath(topEvent, &path)
			currentPlans := e.recoveryPlanIDsForPath(path)
			previousPlans := e.getTopEventPlanIDs(topEvent.EventID)
			planChanged := sequential && prevState == models.StateTrue && !slices.Equal(currentPlans, previousPlans)
			if prevState != models.StateTrue || planChanged {
				e.setTopEventContext(topEvent.EventID, source, serviceID, serviceName)
				ctxSource, ctxServiceID, ctxServiceName := e.getTopEventContext(topEvent.EventID, source, serviceID, serviceName)
				diagnosis := e.generateDiagnosisResult(topEvent, ctxSource)
				planIDs := e.recoveryPlanIDsForPath(diagnosis.TriggerPath)
				e.setTopEventPlanIDs(topEvent.EventID, planIDs)
				e.applyRecoveryPlanMetadata(diagnosis, planIDs)
				if planChanged {
					diagnosis.Metadata["superseded_recovery_plan_ids"] = previousPlans
				}
				if ctxServiceID != "" {
					diagnosis.Metadata["serviceId"] = ctxServiceID
				}
				if ctxServiceName != "" {
					diagnosis.Metadata["serviceName"] = ctxServiceName
				}

				// 调用回调函数
				if e.callback != nil {
					e.callback(diagnosis)
				}
			}
		} else if prevState == models.StateTrue {
			// 故障恢复：发送恢复诊断结果（使用触发时的上下文）
			ctxSource, ctxServiceID, ctxServiceName := e.getTopEventContext(topEvent.EventID, source, serviceID, serviceName)
			diagnosis := e.generateDiagnosisResult(topEvent, ctxSource)
			e.applyRecoveryPlanMetadata(diagnosis, e.getTopEventPlanIDs(topEvent.EventID))
			if ctxServiceID != "" {
				diagnosis.Metadata["serviceId"] = ctxServiceID
			}
			if ctxServiceName != "" {
				diagnosis.Metadata["serviceName"] = ctxServiceName
			}
			diagnosis.Metadata["status"] = "RESOLVED"
			e.clearTopEventContext(topEvent.EventID)
			if e.callback != nil {
				e.callback(diagnosis)
			}
		}
	}

	if triggered == 0 {
		e.logger.Debug("未触发任何顶层故障事件")
	}
}

func (e *DiagnosisEngine) setTopEventContext(eventID, source, serviceID, serviceName string) {
	e.topEventMu.Lock()
	defer e.topEventMu.Unlock()
	if source != "" {
		e.topEventSource[eventID] = source
	}
	if serviceID != "" {
		e.topEventServiceID[eventID] = serviceID
	}
	if serviceName != "" {
		e.topEventServiceName[eventID] = serviceName
	}
}

func (e *DiagnosisEngine) getTopEventContext(eventID, fallbackSource, fallbackServiceID, fallbackServiceName string) (string, string, string) {
	e.topEventMu.RLock()
	defer e.topEventMu.RUnlock()
	source := fallbackSource
	if v, ok := e.topEventSource[eventID]; ok && v != "" {
		source = v
	}
	serviceID := fallbackServiceID
	if v, ok := e.topEventServiceID[eventID]; ok && v != "" {
		serviceID = v
	}
	serviceName := fallbackServiceName
	if v, ok := e.topEventServiceName[eventID]; ok && v != "" {
		serviceName = v
	}
	return source, serviceID, serviceName
}

func (e *DiagnosisEngine) clearTopEventContext(eventID string) {
	e.topEventMu.Lock()
	defer e.topEventMu.Unlock()
	delete(e.topEventSource, eventID)
	delete(e.topEventServiceID, eventID)
	delete(e.topEventServiceName, eventID)
	delete(e.topEventPlanIDs, eventID)
}

func (e *DiagnosisEngine) setTopEventPlanIDs(eventID string, planIDs []string) {
	e.topEventMu.Lock()
	defer e.topEventMu.Unlock()
	e.topEventPlanIDs[eventID] = append([]string(nil), planIDs...)
}

func (e *DiagnosisEngine) getTopEventPlanIDs(eventID string) []string {
	e.topEventMu.RLock()
	defer e.topEventMu.RUnlock()
	return append([]string(nil), e.topEventPlanIDs[eventID]...)
}

func (e *DiagnosisEngine) recoveryPlanIDsForPath(path []string) []string {
	seen := make(map[string]bool)
	planIDs := make([]string, 0)
	for _, eventID := range path {
		node, ok := e.eventNodes[eventID]
		if !ok || node.RecoveryPlanID == "" || seen[node.RecoveryPlanID] {
			continue
		}
		seen[node.RecoveryPlanID] = true
		planIDs = append(planIDs, node.RecoveryPlanID)
	}
	return planIDs
}

func (e *DiagnosisEngine) applyRecoveryPlanMetadata(diagnosis *models.DiagnosisResult, planIDs []string) {
	if diagnosis == nil {
		return
	}
	if diagnosis.Metadata == nil {
		diagnosis.Metadata = make(map[string]interface{})
	}
	if len(planIDs) == 0 {
		return
	}
	copied := append([]string(nil), planIDs...)
	diagnosis.Metadata["recovery_plan_ids"] = copied
	diagnosis.Metadata["primary_recovery_plan_id"] = copied[0]
}

// generateDiagnosisResult 生成诊断结果
func (e *DiagnosisEngine) generateDiagnosisResult(topEvent *models.EventNode, source string) *models.DiagnosisResult {
	diagnosis := models.NewDiagnosisResult(
		e.faultTree.FaultTreeID,
		topEvent.EventID,
		topEvent.Name,
		topEvent.FaultCode,
		topEvent.Description,
	)
	diagnosis.Source = source

	// 收集触发路径
	triggerPath := make([]string, 0)
	e.evaluator.CollectTriggerPath(topEvent, &triggerPath)
	diagnosis.TriggerPath = triggerPath

	// 收集触发的基本事件
	basicEvents := make([]string, 0)
	e.evaluator.CollectTriggeredBasicEvents(topEvent, &basicEvents)
	diagnosis.BasicEvents = basicEvents
	if diagnosis.Metadata == nil {
		diagnosis.Metadata = make(map[string]interface{})
	}
	diagnosis.Metadata["recheck_expression"] = recheckExpression(topEvent)

	return diagnosis
}

// 携带完整条件（包括当前未命中的OR分支），供修复后使用新判定复检。
func recheckExpression(node *models.EventNode) map[string]interface{} {
	if node.IsBasic {
		return map[string]interface{}{"alert_id": node.AlertID}
	}
	children := make([]map[string]interface{}, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, recheckExpression(child))
	}
	return map[string]interface{}{"gate": node.GateType, "children": children}
}

// ResetAll 重置所有事件状态
func (e *DiagnosisEngine) ResetAll() {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.stateManager.ResetAll()
}
