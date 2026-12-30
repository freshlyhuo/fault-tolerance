# Health-Monitor 业务指标 VSOA Push 接口设计

## 1. 背景与目标

当前 health-monitor 已有配置更新 RPC 接口，但尚缺少面向业务服务的统一指标上报 VSOA 接口。

本设计目标：

1. 由各业务服务主动 Push 指标到 health-monitor。
2. 每个业务服务提供独立接口路径。
3. 所有业务指标接口在一个统一管理模块中注册与维护。
4. 与配置更新接口严格分离，避免职责混合。
5. 覆盖 thresholds1.json 中除 node、container、service 之外的业务分组。

非目标：

1. 不实现 node、container、service 的上报接口。
2. 不改变现有阈值配置更新协议。
3. 不引入 Python 或额外运行时依赖。

## 2. 范围定义

依据 [health-monitor/pkg/config/thresholds1.json](health-monitor/pkg/config/thresholds1.json)，本次开放的业务服务接口范围：

1. power
2. thermal
3. comm
4. AttitudeOrbitControl
5. MomentumWheel

不在本次范围：

1. node
2. container
3. service

## 3. 总体架构

### 3.1 接口分层

1. 配置更新 RPC：继续使用 [health-monitor/pkg/configrpc/service.go](health-monitor/pkg/configrpc/service.go) 与 [health-monitor/pkg/configrpc/vsoa_server.go](health-monitor/pkg/configrpc/vsoa_server.go)。
2. 业务指标上报 RPC：新增独立模块 metricsrpc，包含独立 server、独立路径集合、独立 handler。

### 3.2 启动与运行隔离

在 [health-monitor/cmd/monitor/main.go](health-monitor/cmd/monitor/main.go) 中新增业务指标 RPC 启动参数：

1. enable-metrics-rpc
2. metrics-rpc-addr

配置 RPC 与业务指标 RPC 分别创建、分别启动、分别关闭。

## 4. 接口设计

### 4.1 路径与方法

统一前缀：/fault_tolerance/health_monitor/metrics

每个服务一个接口路径，方法均为 RpcMethodSet：

1. /fault_tolerance/health_monitor/metrics/power/report
2. /fault_tolerance/health_monitor/metrics/thermal/report
3. /fault_tolerance/health_monitor/metrics/comm/report
4. /fault_tolerance/health_monitor/metrics/attitude_orbit_control/report
5. /fault_tolerance/health_monitor/metrics/momentum_wheel/report

### 4.2 请求体

各接口请求体使用统一 Envelope：

1. module_name: 固定 fault_tolerance/health_monitor
2. service: power | thermal | comm | attitude_orbit_control | momentum_wheel
3. timestamp: 可选，秒级时间戳
4. data: 服务对应指标对象

说明：接口路径决定目标服务，service 字段用于一致性校验，data 用于具体反序列化。

### 4.3 响应体

响应体统一结构：

1. status_code
2. message

状态码定义：

1. 0 成功
2. 1 参数错误
3. 2 解析错误
4. 3 类型不匹配

不对外返回内部错误码。内部处理异常统一降级返回 2。

## 5. 服务映射与处理链路

服务映射定义为 路径 -> service -> 数据结构 -> 内部组件类型 -> 阈值检查函数。

### 5.1 映射表

1. power
- 数据结构: PowerMetrics
- 组件类型: 0x03
- 阈值函数: CheckPowerThresholdsWithState

2. thermal
- 数据结构: ThermalMetrics
- 组件类型: 0x06
- 阈值函数: CheckThermalThresholds

3. comm
- 数据结构: CommMetrics
- 组件类型: 0x02
- 阈值函数: CheckCommThresholds

4. attitude_orbit_control
- 数据结构: 新增 AttitudeOrbitControlMetrics
- 组件类型: 0x07
- 阈值函数: 第一版先不触发专用规则，先完成接收与状态入库

5. momentum_wheel
- 数据结构: ActuatorMetrics
- 组件类型: 0x0B
- 阈值函数: CheckActuatorThresholds

### 5.2 链路步骤

每条业务上报接口处理步骤一致：

1. 读取请求载荷。
2. 反序列化 Envelope。
3. 校验 module_name 与必填字段。
4. 校验路径 service 与 body service 一致性。
5. 将 data 映射到对应指标结构。
6. 封装 BusinessMetrics 后写入 StateManager。
7. 调用 Generator 走已有阈值与告警链路。
8. 返回统一响应。

## 6. 错误处理与容错

### 6.1 状态码判定边界

1. 参数错误 1
- 缺少 module_name、service、data
- service 非法枚举

2. 解析错误 2
- JSON 非法
- 字段类型反序列化失败
- 服务端内部异常后的对外降级

3. 类型不匹配 3
- 接口路径目标服务与 body service 不一致
- 路径对应 data 结构与实际 payload 语义不一致

### 6.2 内部异常策略

1. 服务端对 panic 做 recover。
2. 记录错误与堆栈日志。
3. 对外统一返回 status_code=2 和通用错误信息。
4. 不向上游服务暴露内部错误细节。

## 7. 与现有模块的边界关系

1. 配置更新接口保持原有路径与实现，不迁移到 metricsrpc。
2. metricsrpc 仅负责业务指标接收与分发，不负责阈值配置更新。
3. 业务指标处理尽量复用：
- [health-monitor/pkg/business/dispatcher.go](health-monitor/pkg/business/dispatcher.go)
- [health-monitor/pkg/alert/generator.go](health-monitor/pkg/alert/generator.go)
- [health-monitor/pkg/alert/threshold.go](health-monitor/pkg/alert/threshold.go)

## 8. 测试策略

### 8.1 单元测试

1. 请求参数校验测试。
2. 解析错误与类型不匹配测试。
3. 五个服务路径的成功上报测试。
4. 内部异常 recover 后返回 2 的测试。

### 8.2 集成测试

1. 启动 metricsrpc server 后，模拟五类请求。
2. 验证状态写入 StateManager。
3. 验证可用规则服务触发告警检查。
4. 验证配置更新接口行为不受影响。

### 8.3 回归测试

1. 现有 configrpc 的 update_config_rpc 与 get_status_rpc 用例保持通过。
2. monitor 主流程在启用/禁用 metricsrpc 时均可正常启动和退出。

## 9. 验收标准

1. 五个业务服务接口均可访问并返回统一响应结构。
2. 对外状态码仅出现 0、1、2、3。
3. 配置更新接口与业务指标接口分离，互不影响。
4. node/container/service 不新增上报接口。
5. 业务上报成功后可进入统一状态与告警链路。

## 10. 影响文件清单

预计新增或修改：

1. health-monitor/pkg/metricsrpc 下新增服务实现与 server 实现
2. [health-monitor/cmd/monitor/main.go](health-monitor/cmd/monitor/main.go)
3. health-monitor/pkg/metricsrpc 对应测试文件
4. [health-monitor/pkg/models/metrics.go](health-monitor/pkg/models/metrics.go) 增加 AttitudeOrbitControlMetrics 结构
