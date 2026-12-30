# 可执行文件清单与上板运行指南

当前发布清单为 `scripts/board_programs.tsv` 中的 14 个 Go 程序。统一运行目录为板卡 `/apps/fault_tolerance`，统一构建产物为 `build/board_fault_tolerance/`。本文同时复制到部署包根目录，离线可查。

修复容器及配置与各模块的接口状态见 [接口梳理](REPAIR_CONFIG_INTERFACE_STATUS.md)；配置上板验收仅包含 [配置更新与上电检查](CONFIG_BOARD_TEST.md)。

## 1. 构建、上传与公共约定

开发机需要支持 SylixOS 的 Go 1.25.0 和 Python 3。普通 Linux Go 工具链不能替代 SylixOS 工具链。执行：

```sh
sh scripts/build_board_test.sh
```

可用 `GO_BIN=/实际路径/go` 指定工具链。构建自动应用当前板卡的 45 位堆和 ARM64 CPU 探测 overlay，使用 `CGO_ENABLED=0`、`GOARM64=v8.0`；不修改 GOROOT。适配信息写入 `board-adaptation.json`，二进制 SHA256 写入 `SHA256SUMS`。45 位堆要求 Go 堆地址低于 `2^45`；换板卡或内核后需重新验证。

将 `build/board_fault_tolerance/` 的全部内容上传至 `/apps/fault_tolerance/`，保持目录结构。使用板方支持的文件传输方式；上传不要求板卡安装 Go。板卡需为 SylixOS ARM64，并提供工具链要求的运行库（包括 `libfastlock.so`、`libvpmpdm.so` 及其依赖）。

```sh
cd /apps/fault_tolerance
chmod 755 *-sylixos
mkdir -p logs repair-test
export HM_THRESHOLD_CONFIG=/apps/fault_tolerance/thresholds.json
```

如果板上支持 `sha256sum`，执行 `sha256sum -c SHA256SUMS` 核对二进制。所有命令默认在此工作目录执行；参数放在场景名等位置参数之前。部分 SylixOS Shell 需要显式使用 `exec ./程序名 参数` 加载二进制，已有修复测试板记录采用这种方式。后台重定向语法以板方 Shell 为准，也可分别开终端前台运行。

长驻程序前台运行时用 Ctrl+C 停止，或根据 `ps` 的实际 PID 执行 `kill PID`。一次性工具以退出码判断是否成功；各节另外说明业务验收条件。

重建会覆盖构建目录内的配置模板，请先保存手工调整的部署配置。构建脚本保留已有 `logs/` 和 `repair-test/dispatch.jsonl`；不要把新包覆盖部署理解为配置热更新。配置 RPC 生效范围见第 10 节。

## 2. 保留的程序

| 程序 | 用途 | 运行说明 |
| --- | --- | --- |
| `board-fault-runner-sylixos` | 自动拉起仿真发布器和闭环程序，重复场景并统计结果 | [场景运行器](#board-fault-runner) |
| `board-hardware-pubsub-sylixos` | 发布当前 10 个板上遥测场景 | [遥测发布器](#board-hardware-pubsub) |
| `integration-health-diagnosis-pubsub-sylixos` | 同进程运行健康监测、诊断和修复 | [闭环程序](#integration) |
| `repair-container-probe-sylixos` | 修复容器接口探测和指令预览 | [接口探测](#repair-container-probe) |
| `health-monitor-sylixos` | 独立遥测监测及配置 RPC 调试 | [健康监测](#health-monitor) |
| `data-center-query-sylixos` | 只读查询数据中心最新值 | [数据中心查询](#data-center-query) |
| `fault-diagnosis-sylixos` | 独立故障树加载及配置重载调试 | [故障诊断](#fault-diagnosis) |
| `diagnosis-alert-test-sylixos` | 注入告警并验证诊断触发、恢复和未知告警 | [诊断自检](#diagnosis-alert-test) |
| `configrpc-hub-sylixos` | 独立配置更新服务 | [配置 Hub](#configrpc-hub) |
| `configrpc-request-sylixos` | 配置更新、状态查询请求客户端 | [配置客户端](#configrpc-request) |
| `configcenter-request-sylixos` | 向配置中心发起上电一致性检查 | [上电检查客户端](#configcenter-request) |
| `repair-microservice-sylixos` | 将修复指令转发至 POWER、THERMAL 微服务 | [修复微服务](#repair-microservice) |
| `repair-target-mock-sylixos` | 隔离的电源、热控、通信、飞轮接口模拟服务 | [模拟目标](#repair-target-mock) |
| `repair-microservice-test-sylixos` | 跨进程或跨容器修复接口自动测试驱动 | [修复测试](#repair-microservice-test) |

同一源码在 ECS 镜像中的文件名会去掉 `-sylixos`，例如 `/apps/repair-microservice`。这些是容器打包副本，使用本文对应章节；镜像构建见第 14 节。历史演示源码保留供开发参考，不属于此发布清单。

<a id="board-fault-runner"></a>
## 3. board-fault-runner-sylixos：自动运行场景

源码：`cmd/board_fault_runner`。依赖同目录的发布器、闭环程序，以及 `thresholds.json`、故障树、修复方案和 `docs/sampling.md`。

只查看修复计划，不调用修复容器：

```sh
./board-fault-runner-sylixos -list
./board-fault-runner-sylixos -plan-only -runs 1 s-001
```

执行修复需要先启动真实修复容器。以下示例指向原串口容器 `4551`，会实际下发修复动作：

```sh
export FR_REPAIR_CONTAINER_ADDR=127.0.0.1:4551
./board-fault-runner-sylixos -runs 3 s-001
```

非默认目录加 `-app-dir /实际目录`；修改遥测端口使用 `-pubsub-addr 127.0.0.1:6551`。`s-005` 至 `s-010` 有分钟级采样，默认自动延长测试时间。日志写入 `logs/`。计划模式应出现 `[recovery][plan-only]` 和 `executed=false`；修复模式检查修复完成、复检结果和统计值，不能只依据诊断数量验收。运行器结束时回收它启动的子进程。

完整场景对照见 [板上场景测试](BOARD_FAULT_TEST.md) 和 [计划输出模式](BOARD_PLAN_ONLY.md)。

<a id="board-hardware-pubsub"></a>
## 4. board-hardware-pubsub-sylixos：遥测发布器

源码：`cmd/board_hardware_pubsub`。依赖 `docs/sampling.md`，监听地址默认 `127.0.0.1:6551`，发布 URL 默认 `/hardware/metrics`。

```sh
./board-hardware-pubsub-sylixos -list
./board-hardware-pubsub-sylixos -addr 127.0.0.1:6551 -url /hardware/metrics -sampling-config ./docs/sampling.md -scenario s-001 -warmup-count 3 -repeat=true
```

默认等待首个客户端连接及订阅后再发布，可用 `-wait-client=false` 改变该行为。该程序发布仿真数据，并提供 `/hardware/repair-feedback` 仿真反馈接口；不用于采集真实设备。验收需由订阅端确认收到指标，单有监听日志不代表完成遥测传输。修改采样文件后重启发布器。停止方式见第 1 节。

<a id="integration"></a>
## 5. integration-health-diagnosis-pubsub-sylixos：完整处理链路

源码：`cmd/integration_health_diagnosis_pubsub`。依赖外部遥测发布服务、阈值、故障树和修复方案。执行模式还依赖修复容器；计划模式不需要修复容器。

仅测试配置更新和上电检查时，使用 `-config-only`，可跳过遥测服务和数据中心采集，保留三类配置运行时切换；默认持续运行，不因诊断结果为零而失败。显式 `-timeout` 到时也正常结束，实际配置错误仍报告。板端启动命令、活动配置路径及验收见 [配置上板测试](CONFIG_BOARD_TEST.md)，无需运行第 4 节发布器。

先在另一个终端启动第 4 节发布器，再运行一次性计划验证：

```sh
./integration-health-diagnosis-pubsub-sylixos -hardware-pubsub-addr 127.0.0.1:6551 -diagnosis-config ./fault-diagnosis/configs/fault_trees_multi_template.json -recovery-plan-config ./fault-recovery/configs/recovery_plan_mapping_template.json -plan-only -exit-after-diagnoses 1 -timeout 120s
```

连接真实遥测并持续处理时，替换遥测地址；以下地址 `192.168.1.10:3002` 仅为示例。需要真实修复服务，指令会实际执行：

```sh
export FR_REPAIR_CONTAINER_ADDR=127.0.0.1:4552
./integration-health-diagnosis-pubsub-sylixos -hardware-pubsub-addr 192.168.1.10:3002 -hardware-pubsub-url /hardware/metrics -diagnosis-config ./fault-diagnosis/configs/fault_trees_multi_template.json -recovery-plan-config ./fault-recovery/configs/recovery_plan_mapping_template.json -sim-repair-feedback=false -exit-after-diagnoses 0 -timeout 0
```

认证按实际部署设置 `-hardware-pubsub-password` 和 `FR_REPAIR_CONTAINER_PASSWORD`。原串口容器通常用 `4551`，微服务模板用 `4552`。微服务镜像仅支持当前已完成的 16 条映射，不能直接运行所有串口修复场景。

默认只等 1 条诊断，测试超时 30 秒；分钟级场景手动运行时应增大 `-timeout`、`-recovery-drain-timeout`。输出诊断、修复计划和修复结果；`PASS: 已输出…条诊断结果` 只说明诊断数达到要求，实际恢复还需复检和新遥测确认。本入口没有启动配置 RPC；指定 `-config-center-addr` 后，支持三类配置订阅、上电一致性检查及运行时切换，详见 [配置上板测试](CONFIG_BOARD_TEST.md)。直接编辑文件仍不会自动重载。

<a id="repair-container-probe"></a>
## 6. repair-container-probe-sylixos：容器接口探测

源码：`cmd/repair_container_probe`。先启动修复容器。默认地址 `127.0.0.1:4551`，默认 `send=false`，依次访问 `/health`、`/v1/commands` 和 `/v1/dispatch`：

```sh
./repair-container-probe-sylixos -addr 127.0.0.1:4551 -command K50032
./repair-container-probe-sylixos -addr 127.0.0.1:4552 -command K50003
```

第一条用于串口实现，第二条用于微服务实现。实际执行微服务指令时，增加 `-send=true -request-id 该次操作的唯一ID`；同一次操作重试沿用 ID。该参数会触发真实控制动作。

密码可用 `FR_REPAIR_CONTAINER_PASSWORD` 或 `-password`，单次超时用 `-timeout`。程序打印原始响应后退出；还需检查响应 JSON 中的 `ok`、`decision.allow`、`execution_status` 等业务字段。探测工具只检查 RPC 传输和响应体存在，不会因所有业务拒绝自动返回失败，退出码 0 不能单独证明指令成功。

<a id="health-monitor"></a>
## 7. health-monitor-sylixos：独立健康监测

源码：`health-monitor/cmd/monitor`。依赖阈值文件和遥测服务。可复用第 4 节发布器：

```sh
./health-monitor-sylixos -hardware-pubsub-addr 127.0.0.1:6551 -hardware-pubsub-url /hardware/metrics -config-rpc-addr 127.0.0.1:3001
```

健康监测默认订阅地址为 `3002`，此处显式改成板上仿真发布器的 `6551`。启动后输出指标及告警；配置 RPC 默认开启，包含三个模块更新路径和健康监测状态查询路径。本入口没有连接诊断接收器，所以不会独立完成诊断与修复。需要闭环时使用第 5 节。

与独立配置 Hub 同机运行时，关闭此处配置服务（`-enable-config-rpc=false`）或给两者不同端口。阈值 RPC 必须发给本进程才能刷新它的阈值缓存。停止方式见第 1 节。

<a id="data-center-query"></a>
### 7.1 data-center-query-sylixos 独立查询数据中心

只需启动数据中心。地址改为板端可达的服务地址，每次执行查询一次。

```sh
./data-center-query-sylixos -addr 127.0.0.1:33001
./data-center-query-sylixos -addr 127.0.0.1:33001 -metric-key power.TMEZD01095cjb_BatteryVoltage -instance default
```

成功时输出 JSON，`count` 为返回条数，`items` 包含各样本。无匹配时返回 0 条。失败时输出错误并以非零状态退出。详见 [数据中心接口说明](HEALTH_DATA_CENTER_INTERFACE.md)。

<a id="fault-diagnosis"></a>
## 8. fault-diagnosis-sylixos：独立诊断与配置重载调试

源码：`fault-diagnosis/cmd/diagnosis`，使用默认构建标签。仅依赖故障树文件，以下示例用 `3003` 避开健康监测和 Hub 的 `3001`：

```sh
./fault-diagnosis-sylixos -config ./fault-diagnosis/configs/fault_trees_multi_template.json -config-rpc-addr 127.0.0.1:3003 -output ./logs/diagnoses.json
```

本入口的告警接收器是进程内 Channel，没有提供外部告警注入网络接口，不能和独立健康监测进程自动拼成闭环。它适合检查故障树启动加载和配置 RPC 重载；完整业务验证使用第 5、9 节。

配置 RPC 成功后会重新创建本进程诊断引擎；直接改文件不会自动重载。`-output` 在有诊断时追加格式化 JSON（不是严格的逐行 JSONL），日志不能仅按一行一个 JSON 对象解析。停止方式见第 1 节。

<a id="diagnosis-alert-test"></a>
## 9. diagnosis-alert-test-sylixos：离线诊断自检

源码：`fault-diagnosis/cmd/diagnosis_alert_test`。只需故障树，不需网络或修复容器：

```sh
./diagnosis-alert-test-sylixos -config ./fault-diagnosis/configs/fault_trees_multi_template.json
```

默认注入 `YW-comm-noresponse`，检查 `TREE-002`、`YW-RG-ZD-2`、`T2-TOP-001`、`T2-EVT-001`，再验证恢复告警和未知告警行为。成功输出 `PASS: fault diagnosis alert flow is working` 后退出；失败退出码为 1。修改故障树对应标识后，需同步 `-alert-id`、`-expected-tree`、`-expected-fault-code`、`-expected-top-event`、`-expected-basic-event`。

<a id="configrpc-hub"></a>
## 10. configrpc-hub-sylixos：统一配置服务

源码：`cmd/configrpc_hub`。从应用目录启动，确保更新文件路径指向本部署包：

```sh
export HM_THRESHOLD_CONFIG=/apps/fault_tolerance/thresholds.json
export FD_FAULT_TREE_CONFIG=/apps/fault_tolerance/fault-diagnosis/configs/fault_trees_multi_template.json
export FR_RECOVERY_PLAN_CONFIG=/apps/fault_tolerance/fault-recovery/configs/recovery_plan_mapping_template.json
./configrpc-hub-sylixos -addr 127.0.0.1:3001
```

需目录可写，以完成临时文件写入与原子替换；程序常驻，停止方式见第 1 节。接口如下：

| 方法 | 路径 |
| --- | --- |
| SET | `/fault_tolerance/health_monitor/update_config_rpc` |
| GET | `/fault_tolerance/health_monitor/get_status_rpc` |
| SET | `/fault_tolerance/fault_diagnosis/update_config_rpc` |
| SET | `/fault_tolerance/fault_recovery/update_config_rpc` |

Hub 更新文件和本进程配置状态，不向其他进程发送重载通知。独立健康监测的阈值缓存、独立诊断的引擎，以及完整闭环进程都不会因另一个 Hub 落盘而自动刷新。第 7 节健康监测自己的 RPC 可以更新它的阈值；第 8 节诊断自己的 RPC 可以更新它的故障树并切换引擎；集成入口订阅更新可以切换三类运行状态，已提交的修复任务保留原策略，新任务采用新策略。独立 Hub 不持有业务恢复实例。

健康阈值把配置版本写入文件 `_meta`；故障树和修复方案的 RPC 请求版本主要保存在进程内，重启后的状态按文件重新初始化。更新是整体配置替换，不能假设省略字段会保留旧配置。多模块更新没有跨文件事务。

<a id="configrpc-request"></a>
## 11. configrpc-request-sylixos：配置客户端

源码：`cmd/configrpc_request`。依赖第 7、8 或 10 节对应 RPC 服务。客户端代码默认地址仍是 `6551`，配置服务默认 `3001`，因此每次显式传 `-addr`。

读取健康监测配置状态：

```sh
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target health -method get -path /fault_tolerance/health_monitor/get_status_rpc -raw '{}'
```

提交配置文件（会更新目标文件及对应进程状态）：

```sh
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target health -version V2.0 -config-file ./thresholds.json
./configrpc-request-sylixos -addr 127.0.0.1:3003 -target diagnosis -version V2.0 -config-file ./fault-diagnosis/configs/fault_trees_multi_template.json
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target recovery -version V2.0 -config-file ./fault-recovery/configs/recovery_plan_mapping_template.json
```

诊断示例发送给第 8 节进程，其余地址按目标服务实际监听值填写。工具自动生成 `module_name` 和 CRC16-CCITT-FALSE，`config_data` 编码为 JSON 字符串。返回 `status_code=0` 才算更新成功，`1` 为校验和错误，`2` 为解析或其他更新错误；工具会打印业务失败响应，但退出码 0 只代表 RPC 请求完成。只有健康监测提供状态查询，诊断和修复没有同名 GET 路由。

<a id="configcenter-request"></a>
### 11.1 configcenter-request-sylixos：上电一致性检查客户端

源码：`cmd/configcenter_request`。本工具调用远端配置中心，不调用本地配置 Hub。以下 `192.168.1.10:3005` 是示例，替换为实际配置中心地址：

```sh
./configcenter-request-sylixos -addr 192.168.1.10:3005 -operation check -config-id 0x10 -config-file ./fault-diagnosis/configs/fault_trees_multi_template.json
./configcenter-request-sylixos -addr 192.168.1.10:3005 -operation check -config-id 0x11 -config-file ./fault-recovery/configs/recovery_plan_mapping_template.json
```

程序发送 SET `/rec_microservice`，请求只有 `config_id` 和 `checksum` 两个字段；校验和一致时返回 RPC 成功及 `{}` 或空正文，工具统一显示 `{}`。不一致时接收 checksum/config_data 两字段 JSON，验证 CRC 后显示该配置。兼容历史 compact_config 响应。它只检查和显示结果，不更新本地文件或业务实例。真正的上电同步由业务入口指定 `-config-center-addr` 并保持 `-config-sync=true` 自动完成。

阈值落盘包含本地 `_meta`，检查该模块时应从 `/fault_tolerance/health_monitor/get_status_rpc` 读取 `current_checksum`，再使用 `-checksum`，不要直接对已持久化的 `thresholds.json` 计算 CRC。认证用 `-password`，超时用 `-timeout`。配置测试仅需 `-operation check`，不需要 global/routing；完整步骤和验收表见 [配置更新与上电检查](CONFIG_BOARD_TEST.md)。

<a id="repair-microservice"></a>
## 12. repair-microservice-sylixos：修复转发服务

源码：`cmd/repair_microservice`。容器内同一程序名为 `/apps/repair-microservice`。默认读取 `/etc/repair-services.json`，也可用 `FR_MICROSERVICE_CONFIG` 或 `-config` 指定。

无需容器，使用统一包内的隔离测试配置时：

```sh
./repair-microservice-sylixos -config ./repair-test/repair-services.json -check-config
export VSOA_PASSWORD=repair-test-repair
export POWER_VSOA_PASSWORD=repair-test-target
export THERMAL_VSOA_PASSWORD=repair-test-target
./repair-microservice-sylixos -config ./repair-test/repair-services.json
```

先运行第 13 节模拟目标；此配置只连接 `127.0.0.1:4553` 的模拟服务，监听 `4552`，去重日志为 `repair-test/dispatch.jsonl`。配置检查只校验配置，不打开日志、不调用目标服务。

生产容器使用 `fault-recovery/test_container/fault_repair_microservice/rootfs/etc/repair-services.json` 模板，POWER、THERMAL 默认禁用。必须填实际目标地址、经对端确认的 GET/SET 方法、超时和认证环境变量，再启用。保证 `journal_path` 的父目录已存在且可写；生产默认目录为 `/var/lib/repair`，应使用持久存储。配置只在启动时加载。

检查 `/health` 只能确认进程存活；实际请求还需 `execution_status=SUCCEEDED` 和 `transport_status=REPLIED`，硬件恢复继续等待遥测复检。执行日志是幂等依据，不随重建或故障排查删除。该服务常驻，停止方式见第 1 节。

<a id="repair-target-mock"></a>
## 13. repair-target-mock-sylixos：隔离模拟目标

源码：`cmd/repair_target_mock`。无需真实设备、遥测或阈值。容器内名称为 `/apps/repair-target-mock`。在单独终端先运行：

```sh
export MOCK_VSOA_PASSWORD=repair-test-target
./repair-target-mock-sylixos -addr 127.0.0.1:4553
```

服务常驻；测试容器模板默认监听 `0.0.0.0:4553`。`/health` 应返回身份标记 `repair-target-mock-v1`。该服务实现电源、热控、通信、飞轮接口桩及 `/test/state`、`/test/reset`、`/test/configure`，供下一节驱动验收。测试会清空模拟状态，同一组服务只运行一个驱动。停止方式见第 1 节。

<a id="repair-microservice-test"></a>
## 14. repair-microservice-test-sylixos：修复自动测试

源码：`cmd/repair_microservice_test`。先在两个终端依次运行第 13、12 节服务，然后在第三个终端运行：

```sh
./repair-microservice-test-sylixos -repair-addr 127.0.0.1:4552 -target-addr 127.0.0.1:4553 -repair-password repair-test-repair -target-password repair-test-target -report ./logs/repair-microservice-test-report.json
```

测试会向模拟服务实际发送控制请求，目标应为专用 mock。服务间请求超时应保持测试配置的 `500ms`，驱动默认注入 `1800ms` 延迟；生产默认 `3000ms` 超时不适合此超时用例。成功应看到 `29/29 passed`，并写出逐用例 JSON 报告；失败退出码为 1。该工具运行结束自动退出，两个服务需自行停止。

**容器方式**：执行 `sh scripts/build_repair_microservice_test.sh`，把 `build/repair_microservice_test/repair_target_mock.tar` 和 `fault_repair_microservice_test.tar` 通过板方 ECSM 导入并启动。在修复测试容器中执行：

```sh
exec /apps/repair-microservice-test -repair-addr 127.0.0.1:4552 -target-addr 127.0.0.1:4553 -report /var/lib/repair/test-report.json
```

以上回环地址仅适用于容器共享网络或对端确实通过回环可达的环境；独立网络需填写可达地址。可在构建时通过 `TEST_TARGET_ADDR=实际模拟服务IP:4553` 修改修复测试镜像目标，同时修改驱动 `-target-addr`。

生产微服务镜像用 `sh scripts/build_repair_microservice.sh` 构建，上传 `build/repair_microservice/fault_repair_microservice.tar`。两类镜像都需要 ECSC；`.tar` 是经过校验的 ECS 镜像，不是普通目录归档。打包副本中的集成程序和探测工具分别按第 5、6 节运行。容器内修复服务、模拟目标按其 `config.json` 启动，默认用户无需手动再启动第二份服务。

容器部署细节和日志保留见 [修复跨容器测试](REPAIR_MICROSERVICE_TEST.md)。本机验证使用 `sh scripts/run_repair_microservice_test_host.sh`，生成的主机 ELF 不可上板。若复现 VSOA v1.1.0 的 `serveQuickListener` 启动空指针，本次在 `GOMAXPROCS=1 sh scripts/run_repair_microservice_test_host.sh` 条件下重跑 29/29 通过；这是主机验证条件，不代表依赖竞争已修复，详见 [验证记录](EXECUTABLE_CLEANUP.md)。

## 15. 串口实现与历史产物

串口容器仍保留 `fault-recovery/test_container/fault_repair/rootfs/apps/main.py`，由容器解释器执行；启动参数和环境在容器 `config.json` 中，重点是 `RS422_PORT`、`VSOA_ADDR`、`VSOA_PASSWORD`。它与第 12 节是不同执行器，指令表不同；探测和闭环运行分别参考第 6、5 节。`faultcode-api/main.go` 和 `fault-recovery/configs/main.py` 是保留的串口实现源码，本次不发布其单独二进制。

本次删除的旧产物与替代关系见 [清理记录](EXECUTABLE_CLEANUP.md)。后续应通过发布清单重建；不要再次从根目录 `test`、旧 `build/integration-test` 或子模块 `build/` 选择版本。宿主机脚本、构建用 Python、容器启动脚本属于构建或启动辅助文件，其使用方式在相应章节中说明。
