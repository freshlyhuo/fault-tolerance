# 配置中心接口与动态配置订阅

配置上板验收仅需 [配置更新与上电一致性检查](CONFIG_BOARD_TEST.md)，无需测试下文的全局快照和路由登记。修复容器、配置与其他模块的完整接口状态见 [接口梳理](REPAIR_CONFIG_INTERFACE_STATUS.md)。

以 `配置文件接口说明/接口说明.docx`、`配置发布主题映射表.xlsx`、`globalconfig.h` 及 `testservice.c` 为对接依据。配置中心提供 RPC，本仓库实现调用客户端，以及故障容错三类配置的订阅、校验、持久化和运行时切换。

## 配置 ID 与主题

| 配置 | 默认 `config_id` | 精确订阅主题 |
| --- | --- | --- |
| 健康监测阈值 | `0x0F` | `/configCenter/server/fault_tolerance/health_monitor` |
| 故障诊断故障树 | `0x10` | `/configCenter/server/fault_tolerance/fault_diagnosis` |
| 故障恢复修复策略 | `0x11` | `/configCenter/server/fault_tolerance/fault_recovery` |

默认三个独立订阅，按主题确定目标模块。独立健康监测和独立诊断入口只订阅本模块。可用 `-threshold-config-id`、`-fault-tree-config-id`、`-recovery-plan-config-id` 覆盖 ID。

配置中心接口没有消息版本号字段，一致性以校验和为准。发布消息只有两个字符串字段，目标模块由订阅主题确定：

```json
{
  "checksum": "ca36",
  "config_data": "{\"node\":{\"cpu_usage_max\":42.5}}"
}
```

`config_data` 是完整紧凑 JSON 文件的字符串。CRC 对该字符串解码后的 UTF-8 字节计算。紧凑化去除 JSON 字符串外的空白，保留字符串内的空格、转义、字段顺序和数值表示。算法为 **CRC-16/CCITT-FALSE**（多项式 `0x1021`，初值 `0xFFFF`，MSB first，无最终异或），与配置中心 `calculate_file_checksum` 一致。配置中心请求和发布生成工具统一输出四位小写十六进制字符串（`%04x`）；本地运行状态保留大写表示，接收校验兼容大小写。

`calculate_file_checksum` 直接读取文件原始字节，不会自动紧凑化 JSON。配置中心应对实际发布的紧凑配置正文计算 CRC，使用文件函数时应传入内容与该正文完全一致的紧凑文件。对带换行、缩进、BOM 或额外尾部换行的文件直接计算，可能与紧凑正文得到不同的 CRC；不得只在计算后改变发送正文。标准输入 `123456789`（无换行）的校验和为 `29b1`。

本仓库的上电检查、发布接收、本地更新 RPC 和调试客户端统一先将正文转换为紧凑 JSON，再计算/校验 CRC。仅缩进、字符串外空格或尾部换行变化不会改变校验和；字符串内容、字段顺序、数字表示或转义形式改变仍可能改变校验和，因此不使用“解析成对象再序列化”的方式转换。无效 JSON 返回解析错误；合法 JSON 的紧凑正文与收到的 CRC 不符时返回校验和错误，保留旧配置。

是否更新以紧凑正文的 CRC 为准。CRC 相同则保留当前配置、内部版本标识及运行中的诊断/修复状态，不重复写文件或切换引擎。CRC 不同且正文校验通过、写入成功后才应用新配置。故障树和修复策略更新后以紧凑正文落盘；阈值仍保留本地 `_meta` 包装，并在其中保存接收正文的 CRC，上电时恢复该 CRC，而不是对包装文件计算。

消息优先从 VSOA `Param` 读取，`Param` 为空时读取 `Data`。如果旧部署消息携带 `module_name`，必须与订阅模块匹配。订阅处理不读取或透传消息 `version`，仅在内部使用 `UNVERSIONED` 状态标识适配现有更新流程，该标识不发送到配置中心，也不参与一致性判断。配置文件正文中原有的 `version` 字段仍遵循各模块文件格式，属于校验和覆盖的正文内容。

保留旧部署的服务名覆盖参数：`-health-config-service-name`、`-diagnosis-config-service-name`、`-recovery-config-service-name`，以及统一覆盖 `-config-service-name`。三个默认服务名分别为 `fault_tolerance_health_monitor`、`fault_tolerance_fault_diagnosis`、`fault_tolerance_fault_recovery`，映射到上表主题；自定义服务名沿用 `/configCenter/service/<服务名>`。如果将多个模块合并到同一个旧主题，报文需额外携带 `module_name` 区分模块。

## 上电与重连一致性检查

此检查仅使用下述 `rec_microservice` RPC URL，三类配置通过 `config_id` 区分；不调用全局配置查询 `get_global_config` 或路由登记 `rec_routing`。

使用 **VSOA RPC SET `/rec_microservice`**，请求放在 `Param`，只发送文档规定的两个字段：

```json
{
  "config_id": "0x0F",
  "checksum": "1240"
}
```

请求校验和对应本地紧凑配置。阈值持久化时会保存接收正文的校验和；故障树和修复策略启动时按紧凑文件计算校验和。请求不携带 `server_name` 或消息 `version`。

配置一致时，配置中心返回 **RPC 成功状态及空 JSON 对象 `{}`，或零字节正文**。客户端判定无需更新。

同时兼容以下 JSON 形式：

```json
{"compact_config": null}
```

也兼容 `{"compact_config":""}`。只有成功的空正文、空对象及上述兼容形式表示无需更新；`null`、其他缺少配置字段的对象、截断 JSON、无 RPC 应答、非成功 RPC 状态及连接错误仍报告失败。一致时不会切换引擎或重载策略。

配置不一致时，实际应答 JSON 包含 `checksum` 和 `config_data` 两个字段，正文位于字符串形式的 `config_data` 中：

```json
{"checksum":"0xca36","config_data":"{\"node\":{\"cpu_usage_max\":42.5}}"}
```

客户端先紧凑化 `config_data`，验证其 CRC 与 `checksum` 一致，再复用各模块已有更新流程。CRC 支持 `0x` 前缀及大小写十六进制；内部适配统一使用 `UNVERSIONED` 标识，一致性判断只比较校验和。缺字段、错误 CRC、无效 JSON 或写入失败均保留旧配置并报告错误。历史 `{"compact_config":"<配置正文>"}` 格式仍兼容，但当前对接以 checksum/config_data 两字段为准。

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

只验收配置更新和上电检查时，集成入口可加 `-config-only`，跳过硬件遥测/数据中心连接、仿真修复反馈和诊断数量验收，默认不超时；三类配置仍经真实运行时更新处理器切换。完整步骤见 [配置上板测试](CONFIG_BOARD_TEST.md)。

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
# 生成纯紧凑正文文件，无 BOM、无缩进、无尾部换行；可导入配置中心。
python3 scripts/make_config_center_response.py health-monitor/pkg/config/thresholds.json \
  --compact --output /tmp/thresholds.compact.json

python3 scripts/make_config_center_response.py health-monitor/pkg/config/thresholds.json
# 生成 0 字节的校验和一致应答正文；RPC 服务仍须发送成功应答头。
python3 scripts/make_config_center_response.py --unchanged --output /tmp/unchanged.response.empty
# 校验和一致的空对象应答。
python3 scripts/make_config_center_response.py --unchanged-object
# 兼容的 JSON 示例。
python3 scripts/make_config_center_response.py --unchanged-json
python3 scripts/make_config_center_response.py /tmp/thresholds.compact.json --publication \
  --output /tmp/thresholds.publication.json
```

`--compact` 输出纯配置正文；`--publication` 输出两字段发布消息；默认输出 checksum/config_data 两字段 RPC 更新响应，CRC 带 `0x` 前缀。`--unchanged` 输出零字节、不添加换行；`--unchanged-object` 输出 `{}`；`--unchanged-json` 输出兼容的 null 字段 JSON。`--output` 指定保存路径，省略时输出到标准输出。紧凑正文只去掉字符串外空白，不重新编码字段、数字或转义。使用配置中心文件校验函数时，应计算生成的 `.compact.json`，并发布同一正文。

本地 `configrpc_request -config-file` / `-config-data` 同样自动紧凑化并按紧凑正文生成 CRC。测试非法 JSON 时使用配套 `.rpc.json` 的 `-raw` 请求；`-raw` 保留原始请求，不进行转换。

脚本不再接收旧的 `module_name version` 位置参数。把发布消息发到表格中对应模块的精确主题。生成工具应输入配置中心原始正文或仓库模板，不要输入已带本地 `_meta` 的阈值活动文件；其 `_meta` 是持久化状态，不属于配置中心正文。

## 生效范围与验证

集成入口更新阈值，并在故障树预构建和策略预解析成功、文件持久化后切换运行状态。已排队或执行中的修复任务保留提交时的策略，新任务使用新策略。独立健康监测和诊断入口只更新各自运行状态；配置 Hub 可接收三类配置并落盘，但不会通知其他进程重载。

```sh
go test ./cmd/... ./pkg/... ./fault-recovery/...
go test ./fault-diagnosis/...
go test ./health-monitor/...
go build ./cmd/...
```

回归覆盖精确主题、两字段发布及内部路由、上电请求字段、空配置跳过、三类配置紧凑化、同 CRC 不重复应用、错误 CRC 保留旧配置、重启后 CRC 一致、Python/Go 转换与 CRC 一致、故障配置拒绝、全局快照 Base64/ABI 长度、路由应答、RPC 取消和断线重订阅。真实配置中心及板端联调仍需在部署环境验证。
