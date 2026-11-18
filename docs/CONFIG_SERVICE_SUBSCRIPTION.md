# 配置中心接口与动态配置订阅

以 `配置文件接口说明/接口说明.docx`、`配置发布主题映射表.xlsx`、`globalconfig.h` 及 `testservice.c` 为对接依据。配置中心提供 RPC，本仓库实现调用客户端，以及故障容错三类配置的订阅、校验、持久化和运行时切换。

## 配置 ID 与主题

| 配置 | 默认 `config_id` | 精确订阅主题 |
| --- | --- | --- |
| 健康监测阈值 | `0x0F` | `/configCenter/server/fault_tolerance/health_monitor` |
| 故障诊断故障树 | `0x10` | `/configCenter/server/fault_tolerance/fault_diagnosis` |
| 故障恢复修复策略 | `0x11` | `/configCenter/server/fault_tolerance/fault_recovery` |

默认三个独立订阅，按主题确定目标模块。独立健康监测和独立诊断入口只订阅本模块。可用 `-threshold-config-id`、`-fault-tree-config-id`、`-recovery-plan-config-id` 覆盖 ID。

发布消息当前只有两个必填字符串字段，不要求消息版本号或 `module_name`：

```json
{
  "checksum": "CA36",
  "config_data": "{\"node\":{\"cpu_usage_max\":42.5}}"
}
```

`config_data` 是完整紧凑 JSON 文件的字符串。CRC 对该字符串解码后的 UTF-8 字节计算。紧凑化去除 JSON 字符串外的空白，保留字符串内的空格、转义、字段顺序和数值表示。接口文档只标注 CRC16；实现沿用项目现有 **CRC-16/CCITT-FALSE**（多项式 `0x1021`，初值 `0xFFFF`），推荐四位大写十六进制字符串，联调时需与配置中心保持一致。

消息优先从 VSOA `Param` 读取，`Param` 为空时读取 `Data`。如果消息携带 `module_name`，必须与订阅模块匹配；可选字符串 `version` 会传给现有更新流程。没有消息版本号时，仅在内部使用 `UNVERSIONED` 状态标识，不发送到配置中心，也不把本地旧版本冒充远端版本。配置文件本身原有的 `version` 字段仍遵循各模块文件格式。

保留旧部署的服务名覆盖参数：`-health-config-service-name`、`-diagnosis-config-service-name`、`-recovery-config-service-name`，以及统一覆盖 `-config-service-name`。三个默认服务名分别为 `fault_tolerance_health_monitor`、`fault_tolerance_fault_diagnosis`、`fault_tolerance_fault_recovery`，映射到上表主题；自定义服务名沿用 `/configCenter/service/<服务名>`。如果将多个模块合并到同一个旧主题，报文需额外携带 `module_name` 区分模块。

## 上电与重连一致性检查

使用 **SET `/configCenter_server/rec_microservice`**，请求放在 `Param`，只发送文档规定的两个字段：

```json
{
  "config_id": "0x0F",
  "checksum": "1240"
}
```

请求校验和对应本地紧凑配置。阈值持久化时会保存接收正文的校验和；故障树和修复策略启动时按紧凑文件计算校验和。请求不携带 `server_name` 或消息 `version`。

配置一致时：

```json
{"compact_config": null}
```

兼容空字符串表示一致；缺少 `compact_config` 字段仍视为错误。一致时不会重建引擎或重载策略。

配置不一致时，返回的字符串就是完整紧凑配置文件，不包裹更新消息：

```json
{"compact_config": "{\"node\":{\"cpu_usage_max\":42.5}}"}
```

客户端校验 JSON，计算正文 CRC，再复用各模块已有更新流程。响应没有独立的正文校验和字段，因此本次计算用于本地记录及后续一致性请求。同步超时、传输错误、配置无效或写入失败时保留当前配置并重试。

启动和每次重连后先订阅、再检查一致性；期间业务继续使用本地配置。拉取和发布更新共用串行处理队列，拉取期间收到发布时先应用发布，再重新检查，避免旧快照覆盖新更新。三个订阅独立连接和重试，三个配置文件之间没有跨消息事务。

## 全局不变配置查询

使用 **GET `/configCenter_server/get_global_config`**，与 `testservice.c` 一致：

```json
{"item_id": 20}
```

响应为 `ret`、`len`、`data`，其中 `data` 是 C 结构体二进制快照的 Base64。`item_id` 常量在 `health-monitor/pkg/configrpc/global_config_items.go`，按当前头文件的有效枚举排列：`ALL=0`、`IDENTITY=1`、`HARDWARE=7`、`ORBIT_ENV=20`，被注释的路由枚举不占 ID。

Go 调用示例：

```go
raw, err := center.GetGlobalConfigContext(ctx, configrpc.ConfigItemOrbitEnv, expectedSize)
```

`expectedSize` 必须取与服务端使用相同头文件和 ABI 编译得到的 `sizeof(config_orbit_env_t)`。客户端检查 `ret==0`、声明长度、Base64 编码及解码长度，返回原始二进制字节。C 结构体仍由提供的头文件定义，Go 端不使用自行复制的结构体或不安全内存转换。

## APP 安装后登记路由

使用 **SET `/configCenter_server/rec_routing`**：

```json
{"id": "0x90", "url": "/app/command"}
```

`RegisterRoutingContext(ctx, configrpc.RecRoutingRequest{ID: "0x90", URL: "/app/command"})` 检查必填字段，只在响应明确为 `{"ok":true}` 时成功。由 APP 安装成功的调用方触发登记，容错服务启动时不会自动登记任意路由。

三个客户端接口共用连接、认证、VSOA 状态检查、`Param`/`Data` 响应读取和上下文取消；调用失败后可重新连接。

## 启动与联调

```sh
go run ./cmd/integration_health_diagnosis_pubsub \
  -hardware-pubsub-addr 192.168.1.20:3002 \
  -config-center-addr 192.168.1.10:3005 \
  -exit-after-diagnoses 0 \
  -timeout 0
```

`-config-center-addr` 默认为空，配置后才启用订阅。认证使用 `-config-center-password`；`-config-retry-delay` 默认 `3s`；`-config-sync` 默认 `true`；`-config-center-rpc-addr` 为空时复用发布地址；`-config-sync-timeout` 默认 `5s`。文件落盘路径必须可写。

使用命令行工具检查实际配置中心：

```sh
# CRC 按紧凑文件计算；也可以用 -checksum 显式提供当前状态的CRC。
go run ./cmd/configcenter_request -addr 192.168.1.10:3005 \
  -operation check -config-id 0x10 \
  -config-file fault-diagnosis/configs/fault_trees_multi_template.json

# -size 使用同ABI编译得到的sizeof，下面以单字节sensor_count为例。
go run ./cmd/configcenter_request -addr 192.168.1.10:3005 \
  -operation global -item-id 9 -size 1

# APP安装成功后再执行。
go run ./cmd/configcenter_request -addr 192.168.1.10:3005 \
  -operation routing -id 0x90 -url /app/command
```

生成配置中心响应或发布消息：

```sh
python3 scripts/make_config_center_response.py health-monitor/pkg/config/thresholds.json
python3 scripts/make_config_center_response.py --unchanged
python3 scripts/make_config_center_response.py health-monitor/pkg/config/thresholds.json --publication
```

脚本不再接收旧的 `module_name version` 位置参数。把发布消息发到表格中对应模块的精确主题。阈值文件中的本地 `_meta` 是持久化状态，不是消息版本字段。

## 生效范围与验证

集成入口更新阈值，并在故障树预构建和策略预解析成功、文件持久化后切换运行状态。已排队或执行中的修复任务保留提交时的策略，新任务使用新策略。独立健康监测和诊断入口只更新各自运行状态；配置 Hub 可接收三类配置并落盘，但不会通知其他进程重载。

```sh
go test ./cmd/... ./pkg/... ./fault-recovery/...
go test ./fault-diagnosis/...
go test ./health-monitor/...
go build ./cmd/...
```

回归覆盖精确主题、两字段发布及内部路由、上电请求字段、空配置跳过、故障配置拒绝、全局快照 Base64/ABI 长度、路由应答、RPC 取消和断线重订阅。真实配置中心及板端联调仍需在部署环境验证。
