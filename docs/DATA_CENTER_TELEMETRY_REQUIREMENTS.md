# 数据中心遥测需求对接表

本表依据当前工作区的遥测接入、阈值检查、故障树及修复配置整理。字段名为本项目当前使用或由故障树推导的对接名称，不代表数据中心已采用同名字段。计数单位“次”表示无量纲累计计数，其统计事件、清零和回绕规则需要双方确认。ECSM容器指标由另一接口提供，不包含在本表。

当前实际监测字段优先对接；期望状态需确定权威来源；上电状态用于后续复检；故障树缺口应同步补代码；预留字段待需求确认，不作为已实现能力。

TMAN01046（12V功率模块1电压）和 TMAN01050（通用连接机构支架d-12V供电电流）已确认无需监测，不再要求对接；仅依赖这两项的 TREE-001（CJB 加电异常）已从故障树配置移除。

## 供电

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 蓄电池 | 蓄电池电压 | `TMEZD01095cjb_BatteryVoltage` | V | 已用于监测告警 |  |
| 供电母线 | 母线电压 | `TMEZD01096cjb_BusVoltage` | V | 已用于监测告警 |  |
| CPU板 | CPU板3.3V电压 | `TMEZD01011cjb_CPUVoltage` | V | 已用于监测告警 |  |
| 热敏采集电路 | 热敏基准电压 | `TMEZD01100cjb_ThermalRefVoltage` | V | 已用于监测告警 |  |
| 供电系统 | 负载电流 | `TMEZD01247_LoadCurrent` | A | 已用于监测告警 |  |

## 热控

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 热控测点（位置待确认） | 热控温度1 | `TMEZD01066cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度2 | `TMEZD01067cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度3 | `TMEZD01068cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度4 | `TMEZD01069cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度5 | `TMEZD01070cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度6 | `TMEZD01071cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度7 | `TMEZD01072cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度8 | `TMEZD01073cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度9 | `TMEZD01074cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 热控测点（位置待确认） | 热控温度10 | `TMEZD01075cjb_ThermalTemp` | ℃ | 已用于监测告警 |  |
| 蓄电池 | 蓄电池温度1 | `TMEZD01084_BatteryTemp1` | ℃ | 已用于监测告警 |  |
| 蓄电池 | 蓄电池温度2 | `TMEZD01085_BatteryTemp2` | ℃ | 已用于监测告警 |  |
| 平台加热器 | 加热总开关实际状态 | `TMEZD01121_PlatformHeater` | 无（布尔状态） | 已用于监测告警 | 当前模型 true=打开，false=关闭 |
| 蓄电池加热器 | 加热总开关实际状态 | `TMEZD01254_BatteryHeater` | 无（布尔状态） | 已用于监测告警 | 当前模型 true=打开，false=关闭 |
| 储箱加热器 | 加热总开关实际状态 | `TMEZD01115_TankHeater` | 无（布尔状态） | 已用于监测告警 | 当前模型 true=打开，false=关闭 |

## 通信

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| O1通信接口（归属待确认） | 设备响应计数 | `O1_ReceiveDeviceResponseCount` | 次（无量纲计数） | 已用于监测告警 |  |
| O1通信接口（归属待确认） | 遥测响应计数 | `O1_ReceiveTelemetryResponseCount` | 次（无量纲计数） | 已用于监测告警 |  |
| O1通信接口（归属待确认） | 遥控响应计数 | `O1_ReceiveRemoteControlResponseCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星务/CAN指令链路 | 星务接收命令计数 | `TMEZD01004cjb_InstructionCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 无遥测计数 | `Com_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 软件接收指令计数 | `Com_SoftwareRecInstructionCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 接收正确指令计数 | `Com_CorrectRecInstructionCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 指令下发串口计数 | `Com_CommandSeriaPortCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 串口校验错计数 | `TMEZD01046_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 串口帧头错误计数 | `TMEZD01047_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 串口帧长错误计数 | `TMEZD01048_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 串口复位计数 | `TMEZD01052_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机/星务通信链路 | 空空遥控接收计数 | `TMEZD01150_ReceiveCTACount` | 次（无量纲计数） | 已用于监测告警 |  |
| 通信机 | 发射通道开关实际状态 | `TMEZD01155_SwitchState` | 无（状态码） | 已用于监测告警 |  |
| 通信机 | 信息通道接收信噪比 | `TMEZD01145_SNR` | dB（编码待确认） | 已用于监测告警 |  |
| 通信机 | 接收信号强度RSSI | `TMEZD01147_ReceiveRSSI` | dBm（编码待确认） | 已用于监测告警 |  |
| 通信机 | 遥测明/密状态 | `TMEZD01167_TelemetryEncryptStatus` | 无（状态码） | 已用于监测告警 |  |
| 通信机 | 遥控明/密状态 | `TMEZD01168_TelemetryEncryptStatus` | 无（状态码） | 已用于监测告警 |  |

## 姿轨控

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| GNSS接收机/串口12 | 无遥测计数 | `GNSS_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| GNSS接收机/串口12 | 校验错计数 | `TMEZD01041_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| GNSS接收机/串口12 | 帧头错误计数 | `TMEZD01042_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| GNSS接收机/串口12 | 帧长错误计数 | `TMEZD01043_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| GNSS接收机/串口12 | 复位计数 | `TMEZD01044_ResetCount` | 次（无量纲计数） | 已用于监测告警 | 监测、诊断与数据接入统一使用TMEZD01044_ResetCount |
| 陀螺仪（微光纤）/串口5 | 无遥测计数 | `Gyroscope_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| 陀螺仪（微光纤）/串口5 | 校验错计数 | `TMEZD01021_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 陀螺仪（微光纤）/串口5 | 帧头错误计数 | `TMEZD01022_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 陀螺仪（微光纤）/串口5 | 帧长错误计数 | `TMEZD01023_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 陀螺仪（微光纤）/串口5 | 复位计数 | `TMEZD01024_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |
| MEMS（微机械）/串口6 | 无遥测计数 | `MEMS_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| MEMS（微机械）/串口6 | 校验错计数 | `TMEZD01025_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| MEMS（微机械）/串口6 | 帧头错误计数 | `TMEZD01026_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| MEMS（微机械）/串口6 | 帧长错误计数 | `TMEZD01027_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| MEMS（微机械）/串口6 | 复位计数 | `TMEZD01028_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |

## 星敏

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 星敏感器1 | 无遥测计数 | `StarTracker1_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器2 | 无遥测计数 | `StarTracker2_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器1/串口8 | 校验错计数 | `TMEZD01033_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器1/串口8 | 帧头错误计数 | `TMEZD01034_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器1/串口8 | 帧长错误计数 | `TMEZD01035_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器1/串口8 | 复位计数 | `TMEZD01036_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器2/串口9 | 校验错计数 | `TMEZD01037_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器2/串口9 | 帧头错误计数 | `TMEZD01038_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器2/串口9 | 帧长错误计数 | `TMEZD01039_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 星敏感器2/串口9 | 复位计数 | `TMEZD01040_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |

## 动量轮

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| X轴动量轮 | 转速反馈 | `TMEGNC2029_WheelSpeedX` | rpm（转/分） | 已用于监测告警 | 对应遥测编号 TMEGNC2029 |
| Y轴动量轮 | 转速反馈 | `TMEGNC2030_WheelSpeedY` | rpm（转/分） | 已用于监测告警 | 对应遥测编号 TMEGNC2030 |
| Z轴动量轮 | 转速反馈 | `TMEGNC2031_WheelSpeedZ` | rpm（转/分） | 已用于监测告警 | 对应遥测编号 TMEGNC2031 |
| 动量轮指令链路 | K53029转速设置指令标志 | `SendCmd_K53029` | 无（标志） | 已用于监测告警 | 当前值为1时启用转速检查；指令事件来源、有效期需确认 |
| 动量轮/串口1 | 无遥测计数 | `MomentumWheel_No_telemetry_count` | 次（无量纲计数） | 已用于监测告警 |  |
| 动量轮/串口1 | 校验错计数 | `TMEZD01013_CheckErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 动量轮/串口1 | 帧头错误计数 | `TMEZD01014_FrameHeaderErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 动量轮/串口1 | 帧长错误计数 | `TMEZD01015_FrameLengthErrorCount` | 次（无量纲计数） | 已用于监测告警 |  |
| 动量轮/串口1 | 复位计数 | `TMEZD01016_ResetCount` | 次（无量纲计数） | 已用于监测告警 |  |

## 期望状态

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 平台加热器 | 期望开关状态 | `PlatformHeatingSwitch_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |
| 蓄电池加热器 | 期望开关状态 | `BatteryHeatingSwitch_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |
| 储箱加热器 | 期望开关状态 | `TankHeatingSwitch_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |
| 通信机发射通道 | 期望开关状态 | `transmission_channel_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |
| 通信机遥测 | 期望明/密状态 | `Communication_Telemetry_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |
| 通信机遥控 | 期望明/密状态 | `Communicator_RemoteControl_ExpectedState` | 无（状态） | 监测判据输入 | 可由配置或载荷提供，不一定来自数据中心；须确定权威来源和生效时间 |

## 上电状态

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 通信机 | 实际上电状态 | `Communication_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| GNSS A机 | 实际上电状态 | `GNSSA_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| GNSS B机 | 实际上电状态 | `GNSSB_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | GNSS B状态当前不在修复计划复检中 |
| 陀螺仪 | 实际上电状态 | `Gyroscope_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| MEMS | 实际上电状态 | `MEMS_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| 星敏感器1 | 实际上电状态 | `StarTracker1_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| 星敏感器2 | 实际上电状态 | `StarTracker2_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |
| 动量轮 | 实际上电状态 | `MomentumWheel_power_status` | 无（布尔状态） | 已接入状态缓存，供后续修复复检使用 | 当前只输出计划时，不执行修复复检 |

## 待补齐监测链路

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 平台热控 | 平台热控温度 | `PlatformThermalTemp` | ℃ | 已接入，故障树对应告警逻辑待补 |  |
| 蓄电池热控 | 蓄电池热控温度 | `BatteryThermalTemp` | ℃ | 已接入，故障树对应告警逻辑待补 |  |
| 储箱热控 | 储箱热控温度 | `TankThermalTemp` | ℃ | 已接入，故障树对应告警逻辑待补 |  |

## 预留字段

| 所属硬件 | 名称 | 字段名 | 单位 | 当前用途/状态 | 备注 |
|---|---|---|---|---|---|
| 通信机 | 期望通信/运行状态（语义待确认） | `Com_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| GNSS接收机 | 期望通信/运行状态（语义待确认） | `GNSS_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| GNSS接收机 | 软件接收指令计数 | `GNSS_SoftwareRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| GNSS接收机 | 接收正确指令计数 | `GNSS_CorrectRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| GNSS接收机 | 指令下发串口计数 | `GNSS_CommandSeriaPortCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 陀螺仪 | 期望通信/运行状态（语义待确认） | `Gyroscope_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| 陀螺仪 | 软件接收指令计数 | `Gyroscope_SoftwareRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 陀螺仪 | 接收正确指令计数 | `Gyroscope_CorrectRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 陀螺仪 | 指令下发串口计数 | `Gyroscope_CommandSeriaPortCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| MEMS | 期望通信/运行状态（语义待确认） | `MEMS_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| MEMS | 软件接收指令计数 | `MEMS_SoftwareRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| MEMS | 接收正确指令计数 | `MEMS_CorrectRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| MEMS | 指令下发串口计数 | `MEMS_CommandSeriaPortCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 星敏感器1 | 期望通信/运行状态（语义待确认） | `StarTracker1_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| 星敏感器2 | 期望通信/运行状态（语义待确认） | `StarTracker2_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| 星敏感器 | 软件接收指令计数 | `StarTrackerl_SoftwareRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 星敏感器 | 接收正确指令计数 | `StarTrackerl_CorrectRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 星敏感器 | 指令下发串口计数 | `StarTrackerl_CommandSeriaPortCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 动量轮 | 期望通信/运行状态（语义待确认） | `MomentumWheel_ExpectedState` | 无（状态） | 配置预留，当前未用于对应告警判定 |  |
| 动量轮 | 软件接收指令计数 | `MomentumWheel_SoftwareRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 动量轮 | 接收正确指令计数 | `MomentumWheel_CorrectRecInstructionCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |
| 动量轮 | 指令下发串口计数 | `MomentumWheel_CommandSeriaPortCount` | 次（无量纲计数） | 配置预留，当前未用于对应告警判定 |  |

## 需要共同确认

- GNSS复位计数已统一为 `TMEZD01044_ResetCount`；采样文档还有 `GNSS__ExpectedState` 双下划线，与配置不一致。
- `StarTrackerl` 最后一个字符为小写字母 l；`CommandSeriaPortCount` 沿用代码拼写。`TMEZD01168_TelemetryEncryptStatus` 实际表示遥控明/密状态。正式协议应确定规范名和兼容映射。
- 热控10个测点的实际安装位置待确认。表中逐点字段是接入函数读取的名称；现有自动分组未覆盖这些逐点名称，发送时应显式指定 `component=thermal`，不要直接把配置中的温度数组键当成已支持的载荷格式。
- SNR/RSSI配置标注dB/dBm，但接入分别存为uint8/int16，告警代码按0～127判断。需确认原始码、工程量、符号和分辨率；确认前不能把该范围视为最终物理阈值。
- 多个设备的无遥测计数可能是上游软件统计量，需确定谁计算、缺失时间窗和清零条件。正常指令计数未增长只有在预期有指令时才有诊断意义。
- 期望状态和指令标志需要明确来源、有效期及生效时间。动量轮目前在指令标志为1时按100±10 rpm默认值检查，三轴转速均正常后将本地 `SendCmd_K53029` 及遥测合并缓存清零；异常时保留1，发布端再次明确下发1会重新启用检查。真实对接还需明确指令目标转速。
- 采样周期参考 `docs/采样.md`：多数供电/状态/转速为1s，温度为15s，多数计数为1min。这是仓库仿真配置，正式更新周期需双方确认。
- 需确定 `timestamp`（当前为Unix秒）、设备/板卡标识、每项数据的有效性、源采样时间和缺测表示。当前缺测处理不完善，不能以0替代缺测，也不能将旧值反复当作新采样。

## 来源

- `health-monitor/pkg/pubsub/client.go`：外部字段到内部指标的映射。
- `health-monitor/pkg/alert/threshold.go`：实际告警判定。
- `health-monitor/pkg/config/thresholds.json`：单位、阈值及预留项。
- `fault-diagnosis/configs/fault_trees_multi_template.json`：诊断所需基本事件及硬件说明。
- `fault-recovery/configs/recovery_plan_mapping_template.json`：上电状态复检。
- `docs/采样.md`：仿真采样周期。

星敏1/2新增字段分别使用StarTracker1_*和StarTracker2_*。旧StarTrackerl_*保留兼容但不自动映射到任一台；期望状态暂不参与诊断。K51005/K51006暂按同时控制全部星敏处理；任一台无遥测通过TREE-023触发一次RP-026，分别复检两台上下电状态。
