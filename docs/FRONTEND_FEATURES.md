# 前端展示信息与接口清单

本次范围按需求收敛为三个部分：**告警、故障信息、修复执行状态**。数据中心不由本项目负责，不提供遥测历史曲线、指标目录或数据中心管理接口；本次也不包含配置编辑、手动下发修复指令和测试场景控制。

本文依据当前代码整理已有数据，并给出只读展示的字段和接口建议。**下述展示 RPC、发布主题及新增字段是待实现契约，当前尚未对外提供，不能直接调用。** 已有 Go 结构体、进程内回调或日志不等于已有前端接口。

## 1. 展示范围

| 页面/区域 | 列表中显示 | 点击后显示 |
| --- | --- | --- |
| 告警 | 告警名称或规则 ID、来源、触发值、触发时间、当前状态 | 本次告警详情、恢复时间、关联故障 |
| 故障信息 | 故障码、故障原因、来源、诊断时间、是否仍存在、关联修复状态 | 关联告警、故障树与触发节点 ID、匹配的修复计划 |
| 修复执行状态 | 目标、计划、任务状态、当前步骤、开始/结束时间、错误原因 | 指令与控制步骤、尝试次数、容器执行结果、效果是否已确认 |

列表上方可由这些记录计算“当前活跃告警数、当前故障数、执行中任务数”。这些统计不扩展为系统健康评分。

“故障恢复”和“修复任务执行结束”是两个独立状态。告警自行恢复、故障分支切换、任务取消等情形，不能在前端统一显示成“修复成功”。

## 2. 告警信息

来源：[告警模型](../health-monitor/pkg/models/alert.go)、[告警生成器](../health-monitor/pkg/alert/generator.go)、[告警适配器](../health-monitor/pkg/alert/adapter.go)。

| 对外字段 | 说明 | 当前来源/需要补充 |
| --- | --- | --- |
| `alert_instance_id` | 一次告警从触发到恢复的唯一编号 | 需新增；同一规则再次触发应创建新的发生实例 |
| `alert_id` | 告警规则 ID，如 `YW-power-TMEZD01095cjb_BatteryVoltage` | 已有 `AlertID`；用于识别规则，不是每次发生的唯一编号 |
| `source` | 当前告警来源 | 已有 `Source`；有时是指标名，不能直接视作板卡或设备 ID |
| `status` | `firing` 或 `resolved` | 已有 `Status`；旧事件的空状态按现有逻辑视为 `firing` |
| `message` | 本次触发或恢复说明 | 已有 `Message` |
| `fault_code` | 产生告警时已有的故障码 | 已有 `FaultCode`，部分告警可能为空；不由前端猜测 |
| `metric_value` | 这次告警涉及的数值/状态码 | 已有 `MetricValue`；仅作告警快照，不提供连续曲线；不适用时由展示适配层返回 `null` |
| `fired_at_ms` | 本次首次触发时间，Unix 毫秒 | 需由展示层保存首次 firing 的时间，不能在恢复时覆盖 |
| `updated_at_ms` | 最近一次告警状态变化时间 | 可优先取 `Metadata.health_alert_ms`，缺失时由原 Unix 秒时间换算；换算不增加原始精度 |
| `resolved_at_ms` | 本次恢复时间，未恢复为 `null` | 由恢复事件汇总，需保存 |
| `fault_instance_ids` | 与本次告警相关联的故障发生实例 | 需新增关联记录，允许一对多 |
| `type` | 告警类别，作为详情可选字段 | 已有 `Type`，当前不保证每个事件均填充 |

首期列表必需：`alert_instance_id`、`alert_id`、`source`、`status`、`message`、`fired_at_ms`、`resolved_at_ms`。触发值和故障码在有值时展示。

当前没有统一的“严重/一般/提示”等级，也没有确认、屏蔽、处理人等工作流。本次不编造这些字段。单位与阈值不是统一附在每条告警里的字段，首期可不显示；若后续需要，再由产生告警的规则提供。

告警状态展示：

| 原始状态 | 显示文案 |
| --- | --- |
| `firing` | 告警中 |
| `resolved` | 已恢复 |

## 3. 故障信息

来源：[诊断模型](../fault-diagnosis/pkg/models/diagnosis.go)、[诊断引擎](../fault-diagnosis/pkg/engine/engine.go)、[集成入口](../cmd/integration_health_diagnosis_pubsub/main.go)。

| 对外字段 | 说明 | 当前来源/需要补充 |
| --- | --- | --- |
| `fault_instance_id` | 一次故障从产生到消除的稳定唯一编号 | 需新增，触发与恢复事件共用，分支变化时维持故障实例并更新计划关联 |
| `diagnosis_id` | 本次诊断通知的原始编号 | 已有 `DiagnosisID`，保留用于追溯；不能直接用作可靠的故障发生实例 ID |
| `fault_code` | 故障码 | 已有 `FaultCode` |
| `fault_reason` | 故障原因/诊断说明 | 已有 `FaultReason` |
| `source` | 诊断来源 | 已有 `Source`，不能据此保证有唯一物理设备标识 |
| `status` | `FIRING` 或 `RESOLVED` | 由 `Metadata.status` 提取；原逻辑缺省为 `FIRING` |
| `fault_tree_id` | 命中的故障树 ID | 已有 `FaultTreeID` |
| `top_event_id`、`top_event_name` | 顶事件标识和名称 | 已有 `TopEventID`、`TopEventName` |
| `trigger_path` | 本次触发的节点 ID 列表 | 已有 `TriggerPath`；首期展示列表即可，不要求绘制整棵树 |
| `basic_events` | 参与诊断的基本事件 ID | 已有 `BasicEvents` |
| `alert_ids` | 基本事件对应的告警规则 ID | 可结合诊断回调提供的基本事件到告警映射转换；当前不是原始诊断结构的直接字段 |
| `alert_instance_ids` | 参与本次故障的告警发生实例 | 需由展示关联层绑定，不能只凭规则 ID 假定是哪一次告警 |
| `recovery_plan_ids` | 匹配的全部修复计划 | 已在 `Metadata.recovery_plan_ids` 中提供，应支持多个计划 |
| `superseded_recovery_plan_ids` | 分支变化后被替换的旧计划 | 部分诊断已在 Metadata 提供；可选详情字段，不表示故障已消除 |
| `diagnosed_at_ms` | 本次诊断通知时间 | 已有 `Timestamp`，由 `time.Time` 转为 Unix 毫秒 |
| `first_detected_at_ms`、`resolved_at_ms` | 本次故障首次产生、消除时间 | 需保存首次 FIRING 和后续 RESOLVED 的时间 |
| `repair_task_ids` | 本次故障产生的修复任务 | 需新增关联记录，允许一个故障有多个任务 |

首期列表必需：`fault_instance_id`、`fault_code`、`fault_reason`、`source`、`status`、`first_detected_at_ms`、`recovery_plan_ids`、`repair_task_ids`。其余放在详情。

当前 `DiagnosisID` 生成到秒，同一秒可能出现同名通知；引擎恢复时也会产生新的诊断通知。展示层需另外生成唯一发生实例编号，并将同一来源、故障树、顶事件的触发/恢复关联起来。不能以相同故障码或相近时间直接合并不同故障。

故障状态展示：

| 原始状态 | 显示文案 |
| --- | --- |
| `FIRING` | 故障存在 |
| `RESOLVED` | 故障已消除 |

故障消除只表示诊断判据恢复，不单独证明是某次修复动作造成的。

## 4. 修复执行状态

来源：[计划与执行器](../fault-recovery/pkg/recovery/service.go)、[结果结构](../fault-recovery/pkg/recovery/types.go)、[指令请求上下文](../fault-recovery/pkg/recovery/dispatch_context.go)、[修复容器客户端](../fault-recovery/pkg/recovery/container_client.go)、[容器响应](../fault-recovery/pkg/microrepair/service.go)。

### 4.1 任务级信息

| 对外字段 | 说明 | 当前来源/需要补充 |
| --- | --- | --- |
| `task_id` | 一次计划执行的唯一任务编号 | 需新增；相同计划可执行多次，不能只用 `plan_id` 做列表主键 |
| `fault_instance_id` | 关联故障发生实例 | 需新增关联 |
| `trace_id` | 当前恢复流程已有的追踪标识 | `NormalizedEvent`、`RecoveryPlanEvent` 已有，当前通常源于原始 DiagnosisID，不能代替新增唯一实例编号 |
| `target_id` | 当前恢复目标 | 已有目标标识；若来自指标名，应原样说明含义，不假称物理设备 ID |
| `fault_code` | 对应故障码 | 已有 |
| `plan_id`、`plan_description` | 计划 ID、描述 | 回调已有 PlanID，描述可从任务提交时的计划快照补齐 |
| `status` | 任务状态 | 开始/结束回调及 RecoveryResult 已有基础；排队状态需新增事件 |
| `execution_mode` | `execute`、`plan_only` 或 `log_only` | 由运行模式和实际计划执行器补充；用于区分实际执行、计划预览、日志处置 |
| `current_step`、`total_steps` | 当前步骤及总步骤数 | 计划中有指令序列、执行循环有索引；需新增结构化步骤事件，不由前端解析终端日志 |
| `attempt` | 当前步骤第几次尝试，从 1 开始 | 执行器内部已有 attempt；需转换并导出，原内部重试计数从 0 开始 |
| `started_at_ms`、`finished_at_ms` | 任务开始/结束时间，未结束为 null | 开始/结束回调有毫秒；RecoveryResult 的秒级时间可换算，不增加精度 |
| `message`、`error_code`、`error_message` | 结果说明和错误 | RecoveryResult 已有 Message/Error；容器 DispatchError 有结构化 Code，尚需汇总导出 |
| `effect_status` | 修复效果是否被确认 | 需结合实际复检证据单独导出；不能仅从任务 SUCCESS 推断 CONFIRMED |

当前 `RecoveryResult` 没有 `task_id`、`trace_id`、故障实例关联和完整步骤详情；`OnPlanStart`/`OnPlanFinish` 也不是完整的任务记录。需要在执行器回调处汇总字段，不能只把最后结果结构直接转成前端 DTO。

### 4.2 任务状态与显示规则

| 对外状态 | 前端文案 | 当前基础/含义 |
| --- | --- | --- |
| `QUEUED` | 排队中 | 建议新增：成功进入恢复队列时发出 |
| `RUNNING` | 执行中 | 建议新增：根据 OnPlanStart 生成；当前开始回调 Status 为空，不能直接取该字段 |
| `SUCCESS` | 执行流程完成 | 现有结果值；仍要查看 execution_mode 和 effect_status |
| `UNCONFIRMED` | 已执行，效果待确认 | 现有结果值；微服务动作完成但没有最终恢复证据等情形 |
| `FAILED` | 执行失败 | 现有结果值，展示具体错误；容器结果 UNKNOWN 时还应保留“执行结果未知”的细节 |
| `REJECTED` | 请求被拒绝 | 现有结果值，例如队列已满；不能显示为已执行 |
| `NO_ACTION` | 未执行动作 | 现有结果值，例如没有计划、计划不存在、无指令或当前故障已消除，结合 message 区分 |
| `CANCELED` | 已取消 | 现有结果值，例如故障恢复后取消、程序停止或上下文结束；保留原始原因 |
| `PLANNED` | 仅输出计划，未执行 | 建议新增展示状态；plan-only 当前主要写日志，需补事件，不能标成 SUCCESS |
| `TIMEOUT` | 超时 | 代码已定义，但当前部分计划超时路径输出 CANCELED；首期保留真实原始状态和原因，不按耗时自行改为 TIMEOUT |

`log_only` 计划可能返回 SUCCESS，页面应显示“日志处置完成，未下发硬件指令”。一个任务执行失败不一定意味着故障仍存在，应分别显示故障状态和任务状态。

### 4.3 指令与步骤详情

| 对外字段 | 含义与来源 |
| --- | --- |
| `step_index` | 执行序列原索引，从 0 开始；页面可显示为第 index+1 步 |
| `instruction_id` | 如 K50003 或 CTRL_WAIT_1000ms，来自任务计划快照 |
| `step_kind` | `command` 或 `control`；CTRL_WAIT/RECHECK/VERIFY 是本地编排步骤，不是容器 K 指令 |
| `request_id` | 指令请求已有稳定 ID，同一步重试复用；本地控制步骤为 null |
| `attempt`、`started_at_ms`、`finished_at_ms` | 本次尝试次数和时间，需补步骤事件 |
| `transport_status` | 微服务容器已有 NOT_SENT、REPLIED、UNKNOWN；串口或本地控制步骤不适用时为 null |
| `execution_status` | 微服务容器已有 SUCCEEDED、FAILED、REJECTED、UNKNOWN、DRY_RUN 等，原样保留；串口和本地控制步骤需要各自适配 |
| `effect_status` | 容器当前返回 UNCONFIRMED；其他确认信息只能由实际验证逻辑补充 |
| `error_code`、`error_message` | 保留 NOT_IMPLEMENTED、NOT_CONFIGURED、BUSINESS_FAILED、RESULT_UNKNOWN 等业务原因 |

传输回复 REPLIED、接口执行 SUCCEEDED、故障已经恢复，是三个不同结论。UNKNOWN 应显示“结果未知”，不能自动转换为成功；前端本次仅展示，不据此自动重试。

首期可以先展示任务开始、结束与最终结果。若需要当前步骤和重试次数，必须补对应回调后再提供，缺失值返回 null，不能显示为“第 0 步”或“0 次尝试”。

## 5. 三类记录的关联

建议关系：告警发生实例 → 故障发生实例 → 修复任务 → 指令/控制步骤。一个故障可由多个告警触发，并关联多个计划；一个告警也可能关联多个故障，应使用关联 ID 数组。

新增 `alert_instance_id`、`fault_instance_id` 和 `task_id` 是展示记录标识，不改变现有修复 request_id 的重试去重规则。源数据尚未能建立可靠关联时返回空数组并注明未关联，不让前端按时间或相同故障码猜测关联。

触发和恢复应更新同一发生实例；恢复后再次触发创建新实例。告警规则 ID、故障树 ID、计划 ID 是定义标识，不是发生次数标识。还需要实例/进程启动标识隔离不同板卡和重启前后的记录。

## 6. 最小只读接口建议

以下是待实现的 VSOA 接口，统一前缀 `/fault_tolerance/display`。所有请求/响应 JSON 放在 Param；这里的 GET 是 VSOA RPC method，不是现有 HTTP 路由。浏览器接入方式由展示系统适配，本项目只约定这三类信息出口。

| 类型 | 接口 | 功能 |
| --- | --- | --- |
| GET RPC | `/snapshot` | 初始页面获取三类当前记录、列表统计、运行模式和统一事件水位 |
| GET RPC | `/alerts/query` | 查询告警记录；可按 alert_instance_id、alert_id、source、status 筛选 |
| GET RPC | `/faults/query` | 查询故障记录；可按 fault_instance_id、fault_code、source、status 筛选 |
| GET RPC | `/repairs/query` | 查询修复任务；可按 task_id、fault_instance_id、plan_id、status 筛选；单一 ID 查询返回详情 |
| 发布主题 | `/alerts` | 告警产生和恢复变化 |
| 发布主题 | `/faults` | 故障产生、诊断分支/计划变化、故障消除 |
| 发布主题 | `/repairs` | 排队、开始、步骤变化、结束，以及 plan-only 的计划输出；待相应事件实现后提供 |

接口名均应加上表中的统一前缀，例如 `/fault_tolerance/display/alerts/query`。本次不增加数据中心接口、曲线接口、配置操作或修复下发接口。

查询返回记录必须是运行进程汇总后的 DTO，不能只在独立配置 Hub 读文件来替代告警和执行状态。

### 6.1 公共消息字段

| 字段 | 约定 |
| --- | --- |
| `schema_version` | 对外格式版本，首版建议为 1 |
| `instance_id` | 对接时配置的板卡/服务实例标识，不从 source 猜测 |
| `boot_id` | 每次运行进程启动时生成，区分重启前后的记录和序号 |
| `event_id` | 一次状态变化通知的唯一 ID |
| `seq` | 同一 instance_id/boot_id 内展示事件的递增序号；不是现有仅覆盖指标接收的 state_version |
| `event_type` | 建议 alert.firing/resolved、fault.firing/updated/resolved、repair.queued/started/step/finished/planned |
| `occurred_at_ms` | 该次变化时间，Unix 毫秒；不以推送时间冒充原业务发生时间 |
| `data` | 对应告警、故障或修复 DTO；可提供多个关联 ID |

未产生的结束/恢复时间、不可用的步骤信息为 null；列表无记录返回空数组。运行模式应明确 execute、plan-only、config-only，避免把 config-only 中没有事件误解成接口故障或宣称完整业务正常。

### 6.2 查询及重连

- 查询至少支持 `limit` 和游标，响应说明实际保留窗口；列表和详情只针对本项目保留的告警/故障/修复记录，不涉及遥测曲线。
- snapshot 需要提供同一一致性切点的三类记录及 last_seq；订阅从该水位衔接，防止查询与订阅之间丢掉状态变化。
- 断线后用 boot_id 和 seq 判断缺口。有保留事件时补发；超出缓存范围或 boot_id 变化时明确要求重新获取 snapshot，不静默宣称已补齐。
- 事件缓存、容量和是否跨重启保留均需实现并在响应中说明。首期可提供受限的内存记录，不承诺长期历史或跨重启留存。
- 前端断开、慢消费不能阻塞告警生成、诊断或修复；展示消息通过独立队列复制，不增加与诊断争抢同一个告警 channel 的消费者。

## 7. 展示对象示例

下例只是目标 DTO 的字段示意，不是当前已经输出的响应；其中发生实例 ID、任务 ID 及关联关系需要按上文补充。例中的修复接口已返回成功，但效果尚待确认，因此任务状态为 UNCONFIRMED。

```json
{
  "alerts": [
    {
      "alert_instance_id": "ALERT-OCC-001",
      "alert_id": "YW-thermal-TMEZD01121_PlatformHeater",
      "source": "TMEZD01121_PlatformHeater",
      "status": "firing",
      "message": "平台加热开关实际关闭，期望开启",
      "metric_value": 0,
      "fired_at_ms": 1795564800000,
      "resolved_at_ms": null,
      "fault_instance_ids": ["FAULT-OCC-001"]
    }
  ],
  "faults": [
    {
      "fault_instance_id": "FAULT-OCC-001",
      "fault_code": "YW-RG-ZD-5",
      "fault_reason": "平台加热总开关状态异常",
      "source": "TMEZD01121_PlatformHeater",
      "status": "FIRING",
      "fault_tree_id": "TREE-005",
      "alert_instance_ids": ["ALERT-OCC-001"],
      "recovery_plan_ids": ["RP-008"],
      "repair_task_ids": ["REPAIR-TASK-001"]
    }
  ],
  "repairs": [
    {
      "task_id": "REPAIR-TASK-001",
      "fault_instance_id": "FAULT-OCC-001",
      "plan_id": "RP-008",
      "status": "UNCONFIRMED",
      "execution_mode": "execute",
      "effect_status": "UNCONFIRMED",
      "message": "修复接口已返回成功，效果待确认",
      "steps": [
        {
          "step_index": 0,
          "step_kind": "command",
          "transport_status": "REPLIED",
          "execution_status": "SUCCEEDED",
          "effect_status": "UNCONFIRMED"
        }
      ]
    }
  ]
}
```

示例只列出部分字段；真实任务的容器响应应关联到具体步骤，不能用最后一步成功覆盖前面步骤失败或把它当成整个计划成功。

## 8. 当前缺口与接入位置

| 数据出口 | 现有基础 | 本次展示接口仍需补充 |
| --- | --- | --- |
| 告警 | Generator 已产生 firing/resolved，并发送到诊断接收器 | 在发送链路旁复制通知，生成发生实例，保存当前记录和恢复时间 |
| 故障 | 集成入口 Diagnosis.SetCallback 已有诊断结果和告警映射 | 在现有回调旁复制，不覆盖恢复提交逻辑；建立故障发生实例及告警关联 |
| 修复任务 | OnPlanStart/OnPlanFinish、RecoveryResult 已有开始结束和结果 | 保存每次任务，不仅保存每目标的最后结果；补队列、步骤、重试和计划预览事件 |
| 指令结果 | DispatchResponse 可取得部分容器执行状态；完整容器日志更丰富 | 将实际返回和 DispatchError 结构化附到步骤，不依赖前端解析日志 |
| 效果结论 | 复检、目标验证逻辑中已有判断，部分计划会返回 UNCONFIRMED | 单独导出证据结论；SUCCESS、故障 RESOLVED 与效果确认分别记录 |
| 对外服务 | 现有配置 RPC、修复容器 RPC 不提供统一三类展示数据 | 增加上述只读查询、发布主题、缓存及一致性水位 |

本次完成的是信息清单与接口约定整理，没有新增展示服务或更改故障处理逻辑。实施时建议先提供三类列表、任务开始/结束与关联详情，再补步骤进度；未实现的字段应保持可选或 null。
