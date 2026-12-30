# 修复容器与配置接口现状

核对日期：2026-11-24。依据当前代码与部署模板；“已实现”不等于已完成真实硬件联调。配置验收范围按要求限定为配置更新、上电一致性检查两项。

## 修复容器与其他模块

| 调用方 → 接收方 | 接口/数据 | 当前状态 |
| --- | --- | --- |
| 健康监测 → 故障诊断 | `AlertEvent`，进程内 `ChannelReceiver` | 集成入口已接通；两个独立进程之间没有外部告警网络通道 |
| 故障诊断 → 故障恢复 | 诊断回调、归一化事件、`recovery_plan_ids` | 集成入口已接通，恢复模块按计划执行 |
| 故障恢复 → 修复容器 | VSOA SET `/v1/dispatch` | 已实现；携带指令、稳定 `request_id`、计划/追踪信息及兼容指标 |
| 运维/测试 → 修复容器 | GET `/health`、GET `/v1/commands`；SET `/v1/dispatch` 的 `send=false` | 已实现，分别用于存活、指令目录、预览 |
| 微服务修复容器 → 电源服务 | `/power/set`，Param JSON `hardware_id/value` | 已实现 13 条指令；实际地址、RPC method、认证和硬件 ID 由部署确认 |
| 微服务修复容器 → 热控服务 | `/temp/set`，Param JSON `hardware_id/value` | 已实现 3 条指令；同上 |
| 微服务修复容器 → 通信/飞轮/其他设备 | 通信命令、飞轮参数、其他硬件操作 | 尚未完整接入；13 条待适配指令返回 `NOT_IMPLEMENTED`，不执行部分动作 |
| 修复容器 → 故障恢复 | 同一次 RPC 的执行响应 | 已接通；区分传输、执行、效果状态；没有独立硬件最终结果回调接口 |
| 遥测/数据中心 → 健康监测 → 修复复检 | 硬件 PubSub 或数据中心 latest RPC，更新共享健康状态 | 集成入口已接入；真实硬件恢复仍需新遥测与计划复检，不能凭控制接口应答认定恢复 |

指令及请求、返回结构详见 [修复镜像跨容器调用测试](REPAIR_MICROSERVICE_TEST.md) 和源码目录 `fault-recovery/test_container/fault_repair_microservice/README.md`。K51005/K51006 仍按当前确认的共用星敏供电映射执行，不代表已经具备两台星敏独立供电控制。

微服务版默认端口 `4552`；旧串口版默认 `4551`，两者是不同执行器。上游通过 `FR_REPAIR_CONTAINER_ADDR`、`FR_REPAIR_CONTAINER_PASSWORD`、`FR_REPAIR_CONTAINER_TIMEOUT_MS` 选择服务。微服务版还需要 `repair-services.json` 配置 POWER/THERMAL 的地址、明确 method、认证和超时；生产模板默认禁用目标。控制 JSON 放在 VSOA `Param`，不是 HTTP 请求。

微服务成功应答含 `transport_status=REPLIED`、`execution_status=SUCCEEDED`，`effect_status` 仍为 `UNCONFIRMED`。请求 ID 去重、持久化日志、超时后结果未知及禁止盲目重发均有实现。`CTRL_WAIT_*`、`CTRL_RECHECK_*`、`CTRL_VERIFY_*` 由恢复编排器处理，不发给修复容器。

## 配置与其他模块

| 配置文件 | 配置服务身份 | config_id | 配置中心精确发布主题 |
| --- | --- | --- | --- |
| `thresholds.json` | `fault_tolerance_health_monitor` | `0x0F` | `/configCenter/server/fault_tolerance/health_monitor` |
| `fault-diagnosis/configs/fault_trees_multi_template.json` | `fault_tolerance_fault_diagnosis` | `0x10` | `/configCenter/server/fault_tolerance/fault_diagnosis` |
| `fault-recovery/configs/recovery_plan_mapping_template.json` | `fault_tolerance_fault_recovery` | `0x11` | `/configCenter/server/fault_tolerance/fault_recovery` |

| 方向 | 接口/数据 | 当前状态 |
| --- | --- | --- |
| 配置中心 → 三模块 | VSOA PubSub；`checksum`、`config_data` 两字段 | 已实现：按主题路由、CRC 校验、配置验证、持久化；消息版本号非必填 |
| 三模块 → 配置中心 | SET `/rec_microservice`；请求 config_id/checksum | 已实现：启动/重连后检查；成功 `{}`/空应答表示一致；不一致时验证 checksum/config_data 两字段并应用；兼容历史 compact_config |
| 本地调试客户端 → 模块/配置 Hub | SET `/fault_tolerance/{health_monitor\|fault_diagnosis\|fault_recovery}/update_config_rpc` | 三条实际路由已实现；RPC 请求还需 `module_name`、`version`，不能把两字段发布消息直接当 RPC 更新请求 |
| 本地客户端 → 健康配置服务 | GET `/fault_tolerance/health_monitor/get_status_rpc` | 已实现，查询当前版本与 CRC；诊断和恢复没有对应 GET 状态路由 |
| 更新处理器 → 健康监测 | 阈值缓存切换 | 在持有该缓存的进程中生效 |
| 更新处理器 → 故障诊断 | 预构建新引擎，落盘后切换 | 集成入口和独立诊断入口已实现 |
| 更新处理器 → 故障恢复 | 预解析新计划注册表，落盘后替换 | 集成入口已实现；已提交任务沿用原策略，新任务使用新策略 |
| 独立配置 Hub → 其他运行进程 | 跨进程重载通知 | 未提供；Hub 更新成功只能证明其自身校验/持久化完成 |
| 配置中心 → 修复容器 `repair-services.json` | 部署连接配置热更新 | 未接入这套三配置协议；修复容器仅在启动时加载该文件 |

上电一致性请求不带 `server_name` 或消息 `version`；默认 ID/主题已按当前代码核对，不沿用早期共享主题协议。CRC 为 CRC-16/CCITT-FALSE，对紧凑正文 UTF-8 字节计算。阈值持久化含本地 `_meta`，应使用状态接口的 CRC，不对元数据包装后的文件重新计算作为活动正文 CRC。

本次核对发现修复策略模板缺少校验器要求的根级 `version`，会使默认上电检查拿不到本地 CRC；现已补为 `V1.2` 并增加模板回归用例。部署旧配置时也应确认符合该格式。

## 上板文档和验证证据

| 内容 | 文档 | 已有证据/限制 |
| --- | --- | --- |
| 构建、上传、程序与端口 | [上板运行指南](BOARD_EXECUTABLES.md) | 清单已纳入 `configcenter-request-sylixos`，共 13 个程序 |
| 修复容器跨容器模拟测试 | [修复测试步骤](REPAIR_MICROSERVICE_TEST.md) | 两个隔离容器、16 条映射及错误分支，共 29 项 |
| 历史板上模拟结果 | [板上测试记录](REPAIR_MICROSERVICE_BOARD_TEST_REPORT.md) | 2026-10-21 用户提供终端输出为 29/29；不是本次实测，也不代表真实硬件恢复 |
| 配置更新、上电检查 | [配置上板测试](CONFIG_BOARD_TEST.md) | 本次补齐；真实配置中心与板端结果仍需按表记录 |
| 配置协议详细约定 | [配置中心接口](CONFIG_SERVICE_SUBSCRIPTION.md) | 三类配置的主题、请求、返回、持久化和生效边界 |
| 新遥测与效果复检输入 | [数据中心接口](HEALTH_DATA_CENTER_INTERFACE.md) | 已有本机模拟验证；实际目录及真实板卡仍需确认 |

修复容器上板可先按隔离模拟流程验收，再分别验证真实电源/热控服务，最后验证新遥测闭环。配置部分只执行配置更新和上电检查；全局二进制配置查询、APP 路由登记、性能、长稳等不列入此次配置验收。

## 本次检查结果

- 配置订阅、上电同步、配置 Hub、运行时切换、三模块配置 RPC、修复客户端与微服务、两类配置请求工具的相关 Go 回归全部通过。
- 新增默认修复策略模板回归：补齐 `version` 前复现空 CRC，修正后启动校验及配置发布校验通过。
- 使用当前 SylixOS Go 1.25.0 工具链和板卡 overlay，13 个清单程序交叉编译成功；本次包位于 `build/board_interface_review/`，保留原 `build/board_fault_tolerance/` 的文件。
- 配置文档中的样本生成代码已执行，生成 `build/config_board_test/` 下 12 个基线/更新 JSON 和发布消息文件，供按文档上传。
- 本次未连接板卡、真实配置中心或真实控制服务；历史 29/29 记录仅按原始文档引用。
