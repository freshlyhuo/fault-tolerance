# 健康检测与数据中心接口说明

## 接口依据与范围

依据 [数据中心服务接入指南 v1.10](../数据中心/数据中心服务接入指南(1).md)（2026-12-21），健康检测作为数据消费方，通过 VSOA GET `/dc/query/latest` 拉取数据，服务默认地址 `127.0.0.1:33001`，服务标识 `data_center_server`。

按指南第 2.6 节的分类前缀和 [监测指标对应表](../数据中心/监测指标对应表.xlsx) 的“字段名”列精确匹配，区分大小写。Sheet1 展开十路温度后有 112 个字段，其中 `wheel_speed_tolerance` 明确无需数据中心提供，继续使用本地配置。接收端覆盖电源 13、热控 21、通信 22、姿轨控 42、动量轮 13 和 Sheet2 的 8 项资源指标，共 119 个键，另保留旧名称。按所属服务分类，发布方可以不同，例如 EPS 发布的 `communication.Com_ExpectedState` 和 `gnc.GNSS_ExpectedState`。

指南列出 108 项内置指标，条数与对应表有差异。联调时通过 GET `/dc/catalog/list` 和请求 `{"limit":2000}` 核实远端的 `metric_key`、单位及采样周期。接收端支持某字段不代表远端已发布该字段。

五类硬件指标复用现有监测、诊断与修复链路。容器、节点、服务指标按选定实例写入状态缓存，未新增告警规则。配置中心订阅仍通过原配置通道工作。

```mermaid
flowchart LR
    Source[业务遥测发布方] -->|订阅采集或 RPC 写入| DC[数据中心]
    DC -->|VSOA GET /dc/query/latest| Bridge[筛选实例、质量、时效、去重及字段映射]
    Bridge --> Dispatcher
    Dispatcher --> StateManager
    Dispatcher --> Generator
    Generator --> Diagnosis[故障诊断接收器（集成入口）]
```

## 启动方式

以下命令从仓库根目录执行，使用 Go 1.25.0。地址替换为实际数据中心地址；本实现使用直接 TCP 地址 `host:port`，不做服务自动发现。

### 单独读取最新值

```sh
go run ./cmd/data_center_query -addr 127.0.0.1:33001
go run ./cmd/data_center_query -addr 127.0.0.1:33001 -metric-key power.TMEZD01095cjb_BatteryVoltage -instance default
```

板上将 `go run ./cmd/data_center_query` 换成 `./data-center-query-sylixos`。工具只发起一次 GET 查询，无需配置中心、监测、诊断或修复进程。默认超时 3 秒，可用 `-timeout 5s` 调整。需要认证时可指定 `-password`。省略 `-instance` 返回该指标所有实例，单独指定实例会报错。

标准输出为包含 `count` 和 `items` 的 JSON，保留指标名、来源、实例、值及类型、两个毫秒时间戳和质量码。这里也显示未映射、过期或质量异常的样本。查询成功但无数据时 `count` 为 0。连接、协议或业务失败时错误输出到标准错误，退出码非零。达到 1000 条时快照可能被截断，请用 `-metric-key` 缩小范围。

### 启动健康监测

独立健康检测：

```sh
go run ./health-monitor/cmd/monitor \
  -enable-data-center \
  -data-center-addr 127.0.0.1:33001 \
  -data-center-instance default \
  -data-center-interval 1s \
  -data-center-timeout 3s \
  -data-center-max-age 2m
```

监测、诊断与计划输出联调：

```sh
go run ./cmd/integration_health_diagnosis_pubsub \
  -enable-data-center \
  -data-center-addr 127.0.0.1:33001 \
  -data-center-instance default \
  -plan-only \
  -timeout 0 \
  -exit-after-diagnoses 0
```

独立健康检测只维护健康状态和告警；需要诊断结果时使用集成入口。板上可对现有 `integration-health-diagnosis-pubsub-sylixos` 使用相同参数，需先使用仓库脚本重新构建。

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `-enable-data-center` | `false` | 启用后替代硬件 PubSub，避免同一数据被两个入口重复检查 |
| `-data-center-addr` | `127.0.0.1:33001` | 数据中心 TCP 地址 |
| `-data-center-password` | 空 | VSOA 握手密码；通常为空 |
| `-data-center-instance` | `default` | 精确筛选单一板卡/实例，不能填通配符 |
| `-data-center-interval` | `1s` | 查询周期，必须为正数；查询串行执行 |
| `-data-center-timeout` | `3s` | 连接、握手、查询共用的单轮超时，必须为正数 |
| `-data-center-max-age` | `2m` | 源采样时间最大年龄，必须为正数，按实际最慢采样周期调整 |

集成入口启用数据中心后自动关闭对仿真发布器的修复反馈；实际修复功能仍由原参数及配置决定。采集启动后立即查询；查询失败记录 `[数据中心]` 日志并在下一周期重连，不退出主流程。每轮使用独立 TCP 会话，停止时取消正在进行的连接/握手/查询并等待采集退出。

## 请求与样本处理

请求使用 VSOA GET，路径 `/dc/query/latest`，JSON 放在 `Param`，`Data` 为空：

```json
{"limit":1000}
```

响应示例：

```json
{
  "result": 0,
  "count": 1,
  "items": [
    {
      "metric_key": "power.TMEZD01095cjb_BatteryVoltage",
      "source": "power_server",
      "instance": "default",
      "source_ts_ms": 1795478400001,
      "receive_ts_ms": 1795478400012,
      "value_type": 2,
      "value": 24.0,
      "quality": 0
    }
  ]
}
```

示例时间戳仅说明格式；联调必须使用当前实际采样时间，否则会被时效检查过滤。

| 条件 | 处理 |
| --- | --- |
| VSOA 非成功状态、业务 `result != 0`、缺失 `result/count/items`、JSON 非法或 `count` 不一致 | 本轮失败，记录错误，下一周期重试 |
| `items: []` 且 `count: 0` | 正常空结果，本轮不更新状态 |
| 返回达到 1000 项 | 本轮报错，避免把可能截断的快照当作全量；当前查询 API 无分页 |
| `instance` 与选定实例不一致 | 忽略，不与当前板卡合并 |
| `quality != 0`、时间戳缺失/非正数、年龄超过最大值、比本地时间超前超过 5 秒 | 忽略，不触发或恢复告警 |
| 未支持的键名、文本、null、类型不符或超出内部数值范围 | 忽略，不用零值替代；不会作为新样本 |
| `-1` 缺测值 | 十路热控温度、两路蓄电池温度和通信 RSSI 按表忽略该值，开关与无符号计数按范围过滤。平台温度、轮速等其他有符号测量仍可取 -1 |
| 同一归一化指标源时间戳重复或倒退 | 不作为新采样；接收时间更新、值改变但源时间不变也不会重复处理 |
| 同一秒内的不同毫秒源时间 | 区分为不同采样；进入现有业务模型时才换算为 Unix 秒 |
| 本轮仅部分字段有新值 | 只检查本轮新采样字段，其他仍有效的快照字段可作为期望状态等辅助输入 |
| 辅助字段过期、质量失效或从快照消失 | 不合并回下一次业务指标；期望状态缺失时沿用原阈值配置的回退规则 |
| 计数字段首次出现或上一快照无有效该字段 | 建立基线，下一次有效源采样才做增量比较 |
| 动量轮 K53029 标志为 1 | 沿用已有转速判据；三轴同轮新采样且正常后本地消费标志，新源时间的指令可重新开启检查 |

源服务需为每次实际采样推进 `source_ts_ms`，包括“新采样但数值不变”；重发同一采样应保留原时间。数据中心未提供源时间而以接收时间补齐时，桥接端无法区分重发和新采样。`source` 不参与实例合并或筛选，部署方需保证同一 `metric_key + instance` 有唯一权威来源。主机和数据源需校时。

桥接端不会写回遥测、删除历史或调用演示/维护接口。轮询最新值不保证捕获两次轮询之间的每次变化；要求每条历史样本都处理的场景需另行使用历史查询或上游可靠推送协议。断链、缺测及过期不会自动清除已有故障，也未新增独立“数据缺失”故障码；最后业务状态仍可能留在缓存中，不能据其认定数据仍新鲜。

## 指标名称对应表

### 分类与类型

| 数据中心前缀 | 内部组件 ID | 业务模型 |
| --- | --- | --- |
| `power.` | `power` | `PowerMetrics` |
| `thermal.` | `thermal` | `ThermalMetrics` |
| `communication.` | `comm` | `CommMetrics` |
| `gnc.` | `attitude_orbit_control` | `AttitudeOrbitControlMetrics` |
| `momentum_wheel.` | `momentum_wheel` | `ActuatorMetrics` |
| `container.`、`node.`、`service.` | `container`、`node`、`service` | `ResourceMetrics` |

开关及期望状态可使用布尔值或整数 0/1，内部整数状态将 true、false 转为 1、0。表中类型为桥接后的内部类型：`float64` 推荐上游 `value_type=2`；整数使用 `value_type=1`，查询返回的 type 2 只有数值本身为整数且在范围内时也可接收；`bool` 接收 type 4 或整数 0/1。type 1 必须是整数字面量；type 2 的查询响应允许 `24` 这种数值输出，但**上游写入数据中心时仍须遵守指南的实数字面量规则**（例如 `24.0`）。

整数范围为 `uint8: 0..255`、`uint16: 0..65535`、`uint32: 0..4294967295`、`int16: -32768..32767`；超限或小数会丢弃，防止截断、回绕。动量轮转速现有模型是 `int16`，小数转速暂不支持。期望状态仍保持原规则的来源优先级；单位不做额外换算，应传入下表所示工程量。SNR/RSSI 的物理编码与阈值语义仍需双方确认。

### 供电逐项映射

| 数据中心 `metric_key` | 健康检测字段 | 内部类型 | 单位 | 用途/目录确认情况 |
| --- | --- | --- | --- | --- |
| `power.Communication_power_status` | `PowerMetrics.CommunicationPowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.GNSSA_power_status` | `PowerMetrics.GNSSAPowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.GNSSB_power_status` | `PowerMetrics.GNSSBPowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.Gyroscope_power_status` | `PowerMetrics.GyroscopePowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.MEMS_power_status` | `PowerMetrics.MEMSPowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.MomentumWheel_power_status` | `PowerMetrics.MomentumWheelPowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.StarTrackerl1_power_status` | `PowerMetrics.StarTracker1PowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.StarTrackerl2_power_status` | `PowerMetrics.StarTracker2PowerStatus` | `bool` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用；目录待核实 |
| `power.StarTrackerl_power_status` | `PowerMetrics.StarTrackerlPowerStatus` | `bool` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `power.TMEZD01011cjb_CPUVoltage` | `PowerMetrics.CPUVoltage` | `float64` | V | 已用于监测告警；目录待核实 |
| `power.TMEZD01095cjb_BatteryVoltage` | `PowerMetrics.BatteryVoltage` | `float64` | V | 已用于监测告警；指南示例 |
| `power.TMEZD01096cjb_BusVoltage` | `PowerMetrics.BusVoltage` | `float64` | V | 已用于监测告警；目录待核实 |
| `power.TMEZD01100cjb_ThermalRefVoltage` | `PowerMetrics.ThermalRefVoltage` | `float64` | V | 已用于监测告警；目录待核实 |
| `power.TMEZD01247_LoadCurrent` | `PowerMetrics.LoadCurrent` | `float64` | A | 已用于监测告警；目录待核实 |

### 热控逐项映射

| 数据中心 `metric_key` | 健康检测字段 | 内部类型 | 单位 | 用途/目录确认情况 |
| --- | --- | --- | --- | --- |
| `thermal.BatteryHeatingSwitch_ExpectedState` | `ThermalMetrics.BatteryHeatingExpected` | `bool` | 无（状态） | 监测判据输入；目录待核实 |
| `thermal.BatteryThermalTemp` | `ThermalMetrics.BatteryThermalTemp` | `float64` | ℃ | 已接入，故障树对应告警逻辑待补；目录待核实 |
| `thermal.PlatformHeatingSwitch_ExpectedState` | `ThermalMetrics.PlatformHeatingExpected` | `bool` | 无（状态） | 监测判据输入；目录待核实 |
| `thermal.PlatformThermalTemp` | `ThermalMetrics.PlatformThermalTemp` | `float64` | ℃ | 已接入，故障树对应告警逻辑待补；指南示例 |
| `thermal.TMEZD01066_ThermalTemps` | `ThermalMetrics.ThermalTemps[0]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01067_ThermalTemps` | `ThermalMetrics.ThermalTemps[1]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01068_ThermalTemps` | `ThermalMetrics.ThermalTemps[2]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01069_ThermalTemps` | `ThermalMetrics.ThermalTemps[3]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01070_ThermalTemps` | `ThermalMetrics.ThermalTemps[4]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01071_ThermalTemps` | `ThermalMetrics.ThermalTemps[5]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01072_ThermalTemps` | `ThermalMetrics.ThermalTemps[6]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01073_ThermalTemps` | `ThermalMetrics.ThermalTemps[7]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01074_ThermalTemps` | `ThermalMetrics.ThermalTemps[8]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01075_ThermalTemps` | `ThermalMetrics.ThermalTemps[9]` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01084_BatteryTemp1` | `ThermalMetrics.BatteryTemp1` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01085_BatteryTemp2` | `ThermalMetrics.BatteryTemp2` | `float64` | ℃ | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01115_TankHeater` | `ThermalMetrics.TankHeaterSwitch` | `bool` | 无（布尔状态） | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01121_PlatformHeater` | `ThermalMetrics.PlatformHeaterSwitch` | `bool` | 无（布尔状态） | 已用于监测告警；目录待核实 |
| `thermal.TMEZD01254_BatteryHeater` | `ThermalMetrics.BatteryHeaterSwitch` | `bool` | 无（布尔状态） | 已用于监测告警；目录待核实 |
| `thermal.TankHeatingSwitch_ExpectedState` | `ThermalMetrics.TankHeatingExpected` | `bool` | 无（状态） | 监测判据输入；目录待核实 |
| `thermal.TankThermalTemp` | `ThermalMetrics.TankThermalTemp` | `float64` | ℃ | 已接入，故障树对应告警逻辑待补；目录待核实 |

### 通信逐项映射

| 数据中心 `metric_key` | 健康检测字段 | 内部类型 | 单位 | 用途/目录确认情况 |
| --- | --- | --- | --- | --- |
| `communication.AirToAirStatus` | `CommMetrics.AirToAirStatus` | `uint8` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `communication.CANStatus` | `CommMetrics.CANStatus` | `uint8` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `communication.Com_CommandSeriaPortCount` | `CommMetrics.CommandSerialPortCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.Com_CorrectRecInstructionCount` | `CommMetrics.CorrectRecInstructionCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.Com_No_telemetry_count` | `CommMetrics.NoTelemetryCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.Com_SoftwareRecInstructionCount` | `CommMetrics.SoftwareRecInstructionCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.Communication_Telemetry_ExpectedState` | `CommMetrics.TelemetryExpected` | `uint8` | 无（状态） | 监测判据输入；目录待核实 |
| `communication.Communicator_RemoteControl_ExpectedState` | `CommMetrics.RemoteControlExpected` | `uint8` | 无（状态） | 监测判据输入；目录待核实 |
| `communication.O1_ReceiveDeviceResponseCount` | `CommMetrics.O1ReceiveDeviceResponseCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.O1_ReceiveRemoteControlResponseCount` | `CommMetrics.O1ReceiveRemoteControlResponseCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.O1_ReceiveTelemetryResponseCount` | `CommMetrics.O1ReceiveTelemetryResponseCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.Rate` | `CommMetrics.Rate` | `uint16` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `communication.SerialStatus` | `CommMetrics.SerialStatus` | `uint8` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `communication.TMEZD01004cjb_InstructionCount` | `CommMetrics.ReceiveCmdCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01046_CheckErrorCount` | `CommMetrics.ParityErrorCount` | `uint16` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01047_FrameHeaderErrorCount` | `CommMetrics.FrameHeaderErrorCount` | `uint16` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01048_FrameLengthErrorCount` | `CommMetrics.FrameLengthErrorCount` | `uint16` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01052_ResetCount` | `CommMetrics.SerialResetCount` | `uint16` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01145_SNR` | `CommMetrics.SNR` | `uint8` | dB（编码待确认） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01147_ReceiveRSSI` | `CommMetrics.ReceiveRSSI` | `int16` | dBm（编码待确认） | 已用于监测告警；指南示例 |
| `communication.TMEZD01150_ReceiveCTACount` | `CommMetrics.ReceiveCTACount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01155_SwitchState` | `CommMetrics.TransmitSwitch` | `uint8` | 无（状态码） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01167_TelemetryEncryptStatus` | `CommMetrics.TelemetryEncryptStatus` | `uint8` | 无（状态码） | 已用于监测告警；目录待核实 |
| `communication.TMEZD01168_TelemetryEncryptStatus` | `CommMetrics.TelecontrolEncryptStatus` | `uint8` | 无（状态码） | 已用于监测告警；目录待核实 |
| `communication.transmission_channel_ExpectedState` | `CommMetrics.TransmissionExpected` | `uint8` | 无（状态） | 监测判据输入；目录待核实 |

### 姿轨控逐项映射

| 数据中心 `metric_key` | 健康检测字段 | 内部类型 | 单位 | 用途/目录确认情况 |
| --- | --- | --- | --- | --- |
| `gnc.GNSS_CommandSeriaPortCount` | `AttitudeOrbitControlMetrics.Values["GNSS_CommandSeriaPortCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.GNSS_CorrectRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["GNSS_CorrectRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.GNSS_ExpectedState` | `AttitudeOrbitControlMetrics.Values["GNSS_ExpectedState"]` | `uint8` | 无（状态） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.GNSS_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["GNSS_No_telemetry_count"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.GNSS_SoftwareRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["GNSS_SoftwareRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.Gyroscope_CommandSeriaPortCount` | `AttitudeOrbitControlMetrics.Values["Gyroscope_CommandSeriaPortCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.Gyroscope_CorrectRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["Gyroscope_CorrectRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.Gyroscope_ExpectedState` | `AttitudeOrbitControlMetrics.Values["Gyroscope_ExpectedState"]` | `uint8` | 无（状态） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.Gyroscope_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["Gyroscope_No_telemetry_count"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.Gyroscope_SoftwareRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["Gyroscope_SoftwareRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.MEMS_CommandSeriaPortCount` | `AttitudeOrbitControlMetrics.Values["MEMS_CommandSeriaPortCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.MEMS_CorrectRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["MEMS_CorrectRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.MEMS_ExpectedState` | `AttitudeOrbitControlMetrics.Values["MEMS_ExpectedState"]` | `uint8` | 无（状态） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.MEMS_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["MEMS_No_telemetry_count"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.MEMS_SoftwareRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["MEMS_SoftwareRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.StarTrackerl1_ExpectedState` | `AttitudeOrbitControlMetrics.Values["StarTracker1_ExpectedState"]` | `0/1` | 无 | 状态缓存 |
| `gnc.StarTrackerl1_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["StarTracker1_No_telemetry_count"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.StarTrackerl2_ExpectedState` | `AttitudeOrbitControlMetrics.Values["StarTracker2_ExpectedState"]` | `0/1` | 无 | 状态缓存 |
| `gnc.StarTrackerl2_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["StarTracker2_No_telemetry_count"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.StarTrackerl_CommandSeriaPortCount` | `AttitudeOrbitControlMetrics.Values["StarTrackerl_CommandSeriaPortCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.StarTrackerl_CorrectRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["StarTrackerl_CorrectRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.StarTrackerl_ExpectedState` | `AttitudeOrbitControlMetrics.Values["StarTrackerl_ExpectedState"]` | `uint8` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `gnc.StarTrackerl_No_telemetry_count` | `AttitudeOrbitControlMetrics.Values["StarTrackerl_No_telemetry_count"]` | `uint32` | — | 状态接入/扩展，当前无专用告警规则；目录待核实 |
| `gnc.StarTrackerl_SoftwareRecInstructionCount` | `AttitudeOrbitControlMetrics.Values["StarTrackerl_SoftwareRecInstructionCount"]` | `uint32` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定；目录待核实 |
| `gnc.TMEZD01021_CheckErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01021_CheckErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01022_FrameHeaderErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01022_FrameHeaderErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01023_FrameLengthErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01023_FrameLengthErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01024_ResetCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01024_ResetCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01025_CheckErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01025_CheckErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01026_FrameHeaderErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01026_FrameHeaderErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01027_FrameLengthErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01027_FrameLengthErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01028_ResetCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01028_ResetCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01033_CheckErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01033_CheckErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01034_FrameHeaderErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01034_FrameHeaderErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01035_FrameLengthErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01035_FrameLengthErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01036_ResetCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01036_ResetCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01037_CheckErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01037_CheckErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01038_FrameHeaderErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01038_FrameHeaderErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01039_FrameLengthErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01039_FrameLengthErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01040_ResetCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01040_ResetCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01041_CheckErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01041_CheckErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01042_FrameHeaderErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01042_FrameHeaderErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01043_FrameLengthErrorCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01043_FrameLengthErrorCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `gnc.TMEZD01044_ResetCount` | `AttitudeOrbitControlMetrics.Values["TMEZD01044_ResetCount"]` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |

### 动量轮逐项映射

| 数据中心 `metric_key` | 健康检测字段 | 内部类型 | 单位 | 用途/目录确认情况 |
| --- | --- | --- | --- | --- |
| `momentum_wheel.MomentumWheel_No_telemetry_count` | `ActuatorMetrics.NoTelemetryCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `momentum_wheel.SendCmd_K53029` | `ActuatorMetrics.SendCmdK53029` | `uint8` | 无（标志） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEGNC2029_WheelSpeedX` | `ActuatorMetrics.WheelSpeedX` | `int16` | rpm（转/分） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEGNC2030_WheelSpeedY` | `ActuatorMetrics.WheelSpeedY` | `int16` | rpm（转/分） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEGNC2031_WheelSpeedZ` | `ActuatorMetrics.WheelSpeedZ` | `int16` | rpm（转/分） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEZD01013_CheckErrorCount` | `ActuatorMetrics.CheckErrorCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEZD01014_FrameHeaderErrorCount` | `ActuatorMetrics.FrameHeaderErrorCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEZD01015_FrameLengthErrorCount` | `ActuatorMetrics.FrameLengthErrorCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `momentum_wheel.TMEZD01016_ResetCount` | `ActuatorMetrics.ResetCount` | `uint32` | 次（无量纲计数） | 已用于监测告警；目录待核实 |
| `momentum_wheel.MomentumWheel_ExpectedState` | `ActuatorMetrics.ExpectedState` | `*int` | 无 | 状态缓存 |
| `momentum_wheel.MomentumWheel_SoftwareRecInstructionCount` | `ActuatorMetrics.SoftwareRecInstructionCount` | `uint32` | 次 | 状态缓存 |
| `momentum_wheel.MomentumWheel_CorrectRecInstructionCount` | `ActuatorMetrics.CorrectRecInstructionCount` | `uint32` | 次 | 状态缓存 |
| `momentum_wheel.MomentumWheel_CommandSeriaPortCount` | `ActuatorMetrics.CommandSerialPortCount` | `uint32` | 次 | 状态缓存 |

### 容器、节点和服务

从 `StateManager.QueryHistory` 按组件 ID 查询，`ResourceMetrics.Values` 以点号后的原字段名保存值。缺测字段不填零，使用率沿用上游单位。

| 组件 ID | 数据中心 `metric_key` |
| --- | --- |
| `container` | `container.cpu_usage`、`container.memory_usage`、`container.disk_usage` |
| `node` | `node.cpu_usage`、`node.memory_usage`、`node.disk_usage` |
| `service` | `service.require_healthy`、`service.instance_online_min` |

### 兼容名称映射

以下名称也由桥接代码识别；归一化后共享同一指标的去重时间戳，不应同时发布相同时间戳但不同值的两种别名。若同时出现，选择源时间较新的记录；同时间使用响应中先出现的记录。

| 数据中心兼容键名 | 归一化后的健康检测载荷字段 | 说明 |
| --- | --- | --- |
| `communication.Com_ExpectedState` | `SerialStatus` | 对应表字段，远端目录待核实 |
| `communication.FrameHeaderErrorCount` | `TMEZD01047_FrameHeaderErrorCount` | 本接口兼容名称，远端目录待核实 |
| `communication.FrameLengthErrorCount` | `TMEZD01048_FrameLengthErrorCount` | 本接口兼容名称，远端目录待核实 |
| `communication.NoTelemetryCount` | `Com_No_telemetry_count` | 本接口兼容名称，远端目录待核实 |
| `communication.ParityErrorCount` | `TMEZD01046_CheckErrorCount` | 本接口兼容名称，远端目录待核实 |
| `communication.ReceiveCTACount` | `TMEZD01150_ReceiveCTACount` | 本接口兼容名称，远端目录待核实 |
| `communication.ReceiveCmdCount` | `TMEZD01004cjb_InstructionCount` | 本接口兼容名称，远端目录待核实 |
| `communication.ReceiveRSSI` | `TMEZD01147_ReceiveRSSI` | 本接口兼容名称，远端目录待核实 |
| `communication.RemoteControlExpected` | `Communicator_RemoteControl_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `communication.SNR` | `TMEZD01145_SNR` | 本接口兼容名称，远端目录待核实 |
| `communication.SerialResetCount` | `TMEZD01052_ResetCount` | 本接口兼容名称，远端目录待核实 |
| `communication.TelecontrolEncryptStatus` | `TMEZD01168_TelemetryEncryptStatus` | 本接口兼容名称，远端目录待核实 |
| `communication.TelemetryExpected` | `Communication_Telemetry_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `communication.TransmissionExpected` | `transmission_channel_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `communication.TransmitSwitch` | `TMEZD01155_SwitchState` | 本接口兼容名称，远端目录待核实 |
| `gnc.GNSS__ExpectedState` | `GNSS_ExpectedState` | 指南目录示例；已兼容 |
| `momentum_wheel.CheckErrorCount` | `TMEZD01013_CheckErrorCount` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.FrameHeaderErrorCount` | `TMEZD01014_FrameHeaderErrorCount` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.FrameLengthErrorCount` | `TMEZD01015_FrameLengthErrorCount` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.NoTelemetryCount` | `MomentumWheel_No_telemetry_count` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.ResetCount` | `TMEZD01016_ResetCount` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.WheelSpeedX` | `TMEGNC2029_WheelSpeedX` | 指南目录示例；已兼容 |
| `momentum_wheel.WheelSpeedY` | `TMEGNC2030_WheelSpeedY` | 本接口兼容名称，远端目录待核实 |
| `momentum_wheel.WheelSpeedZ` | `TMEGNC2031_WheelSpeedZ` | 本接口兼容名称，远端目录待核实 |
| `power.BatteryVoltage` | `TMEZD01095cjb_BatteryVoltage` | 指南格式示例；正式目录优先使用遥测全名 |
| `power.BusVoltage` | `TMEZD01096cjb_BusVoltage` | 本接口兼容名称，远端目录待核实 |
| `power.CPUVoltage` | `TMEZD01011cjb_CPUVoltage` | 本接口兼容名称，远端目录待核实 |
| `power.CommunicationPowerStatus` | `Communication_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.GNSSAPowerStatus` | `GNSSA_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.GNSSBPowerStatus` | `GNSSB_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.GyroscopePowerStatus` | `Gyroscope_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.LoadCurrent` | `TMEZD01247_LoadCurrent` | 本接口兼容名称，远端目录待核实 |
| `power.MEMSPowerStatus` | `MEMS_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.MomentumWheelPowerStatus` | `MomentumWheel_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.StarTracker_power_status` | `StarTrackerl_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.StarTrackerlPowerStatus` | `StarTrackerl_power_status` | 本接口兼容名称，远端目录待核实 |
| `power.ThermalRefVoltage` | `TMEZD01100cjb_ThermalRefVoltage` | 本接口兼容名称，远端目录待核实 |
| `thermal.BatteryHeaterExpected` | `BatteryHeatingSwitch_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `thermal.BatteryHeaterSwitch` | `TMEZD01254_BatteryHeater` | 本接口兼容名称，远端目录待核实 |
| `thermal.BatteryTemp1` | `TMEZD01084_BatteryTemp1` | 本接口兼容名称，远端目录待核实 |
| `thermal.BatteryTemp2` | `TMEZD01085_BatteryTemp2` | 本接口兼容名称，远端目录待核实 |
| `thermal.PlatformHeaterExpected` | `PlatformHeatingSwitch_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `thermal.PlatformHeaterSwitch` | `TMEZD01121_PlatformHeater` | 本接口兼容名称，远端目录待核实 |
| `thermal.TankHeaterExpected` | `TankHeatingSwitch_ExpectedState` | 本接口兼容名称，远端目录待核实 |
| `thermal.TankHeaterSwitch` | `TMEZD01115_TankHeater` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp1` | `TMEZD01066cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp10` | `TMEZD01075cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp2` | `TMEZD01067cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp3` | `TMEZD01068cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp4` | `TMEZD01069cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp5` | `TMEZD01070cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp6` | `TMEZD01071cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp7` | `TMEZD01072cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp8` | `TMEZD01073cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `thermal.ThermalTemp9` | `TMEZD01074cjb_ThermalTemp` | 本接口兼容名称，远端目录待核实 |
| `power.StarTracker1_power_status` | `StarTracker1_power_status` | 旧名称 |
| `gnc.StarTracker1_No_telemetry_count` | `StarTracker1_No_telemetry_count` | 旧名称 |
| `power.StarTracker2_power_status` | `StarTracker2_power_status` | 旧名称 |
| `gnc.StarTracker2_No_telemetry_count` | `StarTracker2_No_telemetry_count` | 旧名称 |
| `thermal.TMEZD01066cjb_ThermalTemp` | `TMEZD01066cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01067cjb_ThermalTemp` | `TMEZD01067cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01068cjb_ThermalTemp` | `TMEZD01068cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01069cjb_ThermalTemp` | `TMEZD01069cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01070cjb_ThermalTemp` | `TMEZD01070cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01071cjb_ThermalTemp` | `TMEZD01071cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01072cjb_ThermalTemp` | `TMEZD01072cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01073cjb_ThermalTemp` | `TMEZD01073cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01074cjb_ThermalTemp` | `TMEZD01074cjb_ThermalTemp` | 旧名称 |
| `thermal.TMEZD01075cjb_ThermalTemp` | `TMEZD01075cjb_ThermalTemp` | 旧名称 |

对应表中的 `StarTrackerl1`、`StarTrackerl2` 在数字前有小写字母 l，分别映射到已有的 `StarTracker1`、`StarTracker2`。未编号的旧星敏字段单独保留。十路温度按编号独立传入，内部沿用原告警编号。拼写 `CommandSeriaPortCount` 与表格一致。

## 联调步骤与验收

1. 启动真实数据中心，用 GET `/dc/health` 验证数据库状态；用 GET `/dc/catalog/list` 导出真实目录并逐项核对本表。
2. 由业务发布源或 SET `/dc/metric/batch` 写入样本，使用 `instance=default`、`quality=0`、当前 Unix 毫秒源时间。电压示例用 `metric_key=power.TMEZD01095cjb_BatteryVoltage`、`value_type=2`、`value=18.0`。
3. 启动上面的独立程序或集成程序，验证低电压生成 `YW-power-TMEZD01095cjb_BatteryVoltage` 告警，故障码 `YW-RG-ZD-3`。仅写入蓄电池电压时，不应产生缺失 CPU/母线电压的零值误报。
4. 重查同一数据不应新增采样/重复诊断。更新为正常电压 `24.0` 并推进源时间，验证恢复；以非零质量码或过期时间写入正常值，不能据此恢复故障。
5. 对通信或姿轨控计数先写基线，再推进源时间及计数，验证增量告警。单纯重复轮询旧计数不能被视作计数未增长。
6. 停止/重启数据中心，观察采集失败日志及自动重连；以 Ctrl+C 结束健康检测，确认无等待握手或 RPC 导致的长期阻塞。

## 实现与验证记录

- `health-monitor/pkg/datacenter/client.go`：TCP VSOA 服务信息握手、GET 查询、协议/业务响应验证；统一超时覆盖握手阶段。
- `health-monitor/pkg/datacenter/adapter.go`、`fields.go`、`field_kind.go`：实例筛选、时效及质量检查、字段映射、类型范围检查、源时间去重。
- `health-monitor/pkg/datacenter/poller.go`：启动参数、串行采集、失败重试和停止等待。
- `health-monitor/pkg/alert/threshold.go`：增量供电/热控及 SNR/RSSI 检查按实际采样字段执行；通信/动量轮计数先确认有效基线。
- `health-monitor/cmd/monitor/main.go` 与 `cmd/integration_health_diagnosis_pubsub/main.go`：采集源选择与生命周期接入。

验证范围：本机回归及模拟数据中心 TCP/VSOA 交互；未与真实数据中心或 SylixOS 板卡联调。指南中 108 项目录的实际存在性、类型和采样周期仍需按上述步骤确认。

本机执行 `go test ./cmd/... ./pkg/... ./fault-recovery/... ./fault-diagnosis/... ./health-monitor/...`。其中 `TestAdapter_WorkbookFieldsOverVSOA` 通过模拟 VSOA 服务验证八类数据进入状态缓存，`TestAdapter_WorkbookUnavailableValues` 验证缺测值和有效负数的区别。

## 加电指令后的负载电流增量

供电遥测使用下表的指令接收标志。数据中心键加 `power.` 前缀，VSOA 发布订阅使用去掉前缀的字段名。标志接受布尔值或数值 0、1。这四个新增键沿用现有指令标志命名，实际目录及上游发送方式待联调确认。

| 指令接收标志 | 设备 | 故障树 | 故障码 |
| --- | --- | --- | --- |
| `power.SendCmd_K50003` | 通信机 | TREE-011 | YW-O2-CS-1 |
| `power.SendCmd_K50001` | GNSSA | TREE-017 | YW-O2-CS-7 |
| `power.SendCmd_K51001` | 陀螺仪 | TREE-019 | YW-O2-CS-9 |
| `power.SendCmd_K51007` | 动量轮 | TREE-025 | YW-O2-CS-15 |

1. 收到首次 1 或 0→1 时，记录指令前最近一次有效的 `power.TMEZD01247_LoadCurrent`（A）。再次下发同一指令前须先让监测端收到 0。设备上电状态、一般指令计数、稳定电流均不会启动检查。
2. 用时间严格晚于指令的首个有效电流样本减去基线。数据中心按字段的 `source_ts_ms` 排序比较，发布订阅使用秒级报文时间戳。分开发送基线、指令和结果时应保证时间戳递增。缺少基线或只有缓存值时不判定。
3. 增量小于 0.1 A 时触发电流告警，下降也算增量不足。后续新电流仍与同一基线比较，达到 0.1 A 后结束本次检查。基线有效期和指令后的观察期限均沿用历史窗口 10 分钟。超时不生成恢复证据，需重新发送指令验证。
4. 诊断还要求相应设备串口无遥测。运行时为原告警 ID `YW-power-TMEZD01247_LoadCurrent` 追加指令后缀（例如 `_K50003`），用于设备隔离及修复复检。健康监测与故障诊断应同步部署。总电流受其他负载影响，联调时逐台加电。

例如通信机依次收到 1.00 A、`SendCmd_K50003=1`、1.05 A，应触发电流告警。后续收到 1.10 A 应恢复。只有电流数据时不触发开机告警。
