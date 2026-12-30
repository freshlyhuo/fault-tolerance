# 智能化卫星开发的软件容错系统

本项目用于卫星业务系统的故障闭环处理，当前主链路为：

```text
硬件遥测发布 -> 健康监测 -> 故障诊断 -> 故障修复 -> 修复容器 VSOA 指令下发
```

项目依赖 SylixOS ARM64 目标环境运行板上测试程序，故障修复指令通过修复容器的 VSOA 接口下发。

当前保留 13 个上板程序，统一构建目录为 `build/board_fault_tolerance/`。逐个程序的用途、配置、启动和验收命令见 [可执行文件与上板运行指南](docs/BOARD_EXECUTABLES.md)，历史产物清理记录见 [清理清单](docs/EXECUTABLE_CLEANUP.md)。

## 模块组成

- `health-monitor`：通过 VSOA Pub/Sub 接收硬件遥测，或通过数据中心 RPC 拉取最新值，写入内存状态并按阈值生成告警。
- `fault-diagnosis`：加载故障树配置，根据告警事件进行故障树推理，输出故障码和诊断结果。
- `fault-recovery`：加载故障码到修复方案的映射，按诊断结果执行修复动作。
- `cmd/board_hardware_pubsub`：板上硬件遥测场景发布器。
- `cmd/integration_health_diagnosis_pubsub`：监测、诊断、修复闭环集成测试程序。
- `cmd/board_fault_runner`：板上闭环测试运行器，不依赖 `.sh` 脚本，负责拉起发布器和集成程序并统计平均端到端修复时间。
- `cmd/repair_container_probe`：修复容器 VSOA 接口自检工具。

修复容器、配置与其他模块的接口现状及未完成项见 [接口梳理](docs/REPAIR_CONFIG_INTERFACE_STATUS.md)；配置上板只需按 [配置更新与上电检查](docs/CONFIG_BOARD_TEST.md) 验收。

三类配置的基线、有效更新、错误样本和上电响应已提供于 [配置测试样本](testdata/config_board_test/README.md)，构建时自动放入部署包 `config-test/`。

完整集成程序支持 `-config-only`：只测试配置更新与上电检查，关闭遥测采集和仿真反馈，默认持续运行，无需硬件模拟发布器，也不按诊断数量判定失败。

前端只读展示范围为告警、故障信息和修复执行状态，字段来源、状态含义及待实现接口见 [前端展示信息清单](docs/FRONTEND_FEATURES.md)。

## 关键配置

健康检测与数据中心的启动参数、样本筛选规则及逐项指标名称对应表见 [健康检测与数据中心接口说明](docs/HEALTH_DATA_CENTER_INTERFACE.md)。该表列出本接口支持的键名；真实数据中心完整目录仍需通过 `/dc/catalog/list` 核对。

阈值、故障树和修复策略按配置发布映射表分别使用 ID `0x0F`、`0x10`、`0x11`，订阅 `/configCenter/server/fault_tolerance/` 下对应模块主题，并在启动和重连后通过 SET `/rec_microservice` 检查配置一致性。发布消息只有 `checksum` 和 `config_data`，配置中心接口没有消息版本号字段，一致性以校验和为准。配置消息、RPC 请求响应样例、启动参数与更新生效范围见 [动态服务配置订阅](docs/CONFIG_SERVICE_SUBSCRIPTION.md)。

| 配置 | 路径 | 说明 |
|------|------|------|
| 告警阈值 | `health-monitor/pkg/config/thresholds.json` | 健康监测阈值，板上包会复制为 `thresholds.json` |
| 故障树 | `fault-diagnosis/configs/fault_trees_multi_template.json` | 告警到故障码的诊断规则 |
| 修复方案 | `fault-recovery/configs/recovery_plan_mapping_template.json` | 故障码到修复指令的映射 |
| 采样周期 | `docs/sampling.md` | 板上仿真发布器按该文件中的指标周期发布测试指标 |

常用环境变量：

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `HM_THRESHOLD_CONFIG` | `./thresholds.json` | 指定阈值配置文件 |
| `FR_REPAIR_CONTAINER_ADDR` | `127.0.0.1:4551` | 修复容器 VSOA 地址 |
| `FR_REPAIR_CONTAINER_PASSWORD` | 空 | 修复容器 VSOA 密码 |
| `FR_REPAIR_CONTAINER_TIMEOUT_MS` | `10000` | 修复容器调用超时时间 |
| `FR_RECOVERY_PLAN_CONFIG` | `./fault-recovery/configs/recovery_plan_mapping_template.json` | 修复方案配置文件 |
| `BOARD_SAMPLING_CONFIG` | `./docs/sampling.md` | 板上仿真采样周期文件 |

## 板上部署

### 方式 A：使用构建脚本

在仓库根目录构建 SylixOS ARM64 板上测试包：

```sh
scripts/build_board_test.sh
```

生成目录：

```text
build/board_fault_tolerance
```

将该目录整体放到板上 `/apps/fault_tolerance`。目录内包含以下闭环程序和配置，完整的 13 程序清单见 [上板运行指南](docs/BOARD_EXECUTABLES.md)：

- `integration-health-diagnosis-pubsub-sylixos`
- `board-hardware-pubsub-sylixos`
- `board-fault-runner-sylixos`
- `repair-container-probe-sylixos`
- `fault-diagnosis/configs/fault_trees_multi_template.json`
- `fault-recovery/configs/recovery_plan_mapping_template.json`
- `docs/sampling.md`
- `thresholds.json`
- `scripts/run_board_fault_scenario.sh`

### 上传与运行

构建脚本按 `scripts/board_programs.tsv` 编译全部 13 个程序，使用与修复镜像相同的 SylixOS ARM64 板卡适配。若脚本没有执行权限，使用 `sh scripts/build_board_test.sh`。工具链可通过 `GO_BIN` 指定。

将整个 `build/board_fault_tolerance/` 上传到板上 `/apps/fault_tolerance/`，保持配置文件的相对路径。支持 SCP 的板卡可参考：

```sh
scp -r build/board_fault_tolerance/. root@板卡IP:/apps/fault_tolerance/
```

上板后：

```sh
cd /apps/fault_tolerance
chmod 755 *-sylixos
mkdir -p logs repair-test
export HM_THRESHOLD_CONFIG=/apps/fault_tolerance/thresholds.json
./board-fault-runner-sylixos -plan-only -runs 1 s-001
```

包内 `BOARD_EXECUTABLES.md` 提供全部程序的离线指南，`SHA256SUMS` 用于核对二进制。配置管理、独立模块调试和修复微服务测试均有单独运行说明；上面的计划模式只输出修复计划。

## 运行闭环场景

进入板上目录：

```sh
cd /apps/fault_tolerance
```

如果修复容器不在默认地址，先设置：

```sh
export FR_REPAIR_CONTAINER_ADDR=127.0.0.1:4551
```

推荐直接使用板上运行器执行单个场景，不依赖 `.sh` 脚本。默认同一场景运行 3 次，并输出端到端修复时间平均值、平均值计算式和诊断准确度：

```sh
./board-fault-runner-sylixos s-001
```

指定运行次数：

```sh
./board-fault-runner-sylixos -runs 5 s-001
```

如果板上可以运行 `.sh`，也可以使用兼容脚本：

```sh
scripts/run_board_fault_scenario.sh s-001
```

运行器或脚本会启动硬件遥测发布器，并运行集成程序完成健康监测、故障诊断和故障修复。日志输出到：

```text
/apps/fault_tolerance/logs
```

查看当前可用场景：

```sh
./board-hardware-pubsub-sylixos -list
```

当前只保留以下 10 个板上闭环测试场景。场景数据只触发目标故障树中满足对应修复计划要求的子树告警，其他指标保持正常；通信类场景的正确计数继续增长，非目标错误计数保持不增长。

| 场景 | 故障 | 诊断 | 修复计划 |
|------|------|------|----------|
| `s-001` | 蓄电池电压异常 | `TREE-003` | `RP-003` |
| `s-002` | AD模块异常 | `TREE-003` | `RP-004` |
| `s-003` | 热控开关打开异常 | `TREE-005` | `RP-008` |
| `s-004` | CAN指令接收异常 | `TREE-002` | `RP-002` |
| `s-005` | 故障计数异常 | `TREE-012` | `RP-015` |
| `s-006` | GNSS遥测异常 | `TREE-018` | `RP-023` |
| `s-007` | 陀螺仪遥测异常 | `TREE-020` | `RP-024` |
| `s-008` | MEMS遥测异常 | `TREE-022` | `RP-025` |
| `s-009` | 星敏遥测异常 | `TREE-024` | `RP-026` |
| `s-010` | 动量轮转速异常 | `TREE-026` | `RP-029` |

`s-005` 至 `s-010` 涉及分钟级采样指标或重检链路，运行器和兼容脚本默认自动将测试超时提升到 `240s`，修复结果等待时间提升到 `90s`。如果命令行或环境变量显式指定了 `-timeout` / `TEST_TIMEOUT`、`-recovery-drain-timeout` / `RECOVERY_DRAIN_TIMEOUT`，则以显式配置为准。

常用运行参数：

```sh
./board-fault-runner-sylixos -pubsub-addr 127.0.0.1:6551 s-005
./board-fault-runner-sylixos -recovery-drain-timeout 120s -timeout 300s s-006
./board-fault-runner-sylixos -repair-addr 127.0.0.1:4551 s-001
./board-fault-runner-sylixos -sampling-config ./docs/sampling.md s-007
```

`docs/sampling.md` 可用 Markdown 表格或普通文本描述指标周期，例如 `Communication_Telemetry_ExpectedState 无 1s`、`Com_No_telemetry_count 无 1min`。仿真发布器只发送本周期到期的指标；健康监测订阅端会对同一组件未收到的指标沿用上一值。仿真发布器收到修复容器成功反馈后只更新内部仿真状态，正常指标会在对应指标的下一个采样周期发出。

如果运行脚本不可用，也可以手动启动两个程序。先启动硬件遥测发布器：

```sh
cd /apps/fault_tolerance
mkdir -p logs
export HM_THRESHOLD_CONFIG=./thresholds.json
export FR_REPAIR_CONTAINER_ADDR=127.0.0.1:4551

./board-hardware-pubsub-sylixos \
  -addr 127.0.0.1:6551 \
  -url /hardware/metrics \
  -interval 2s \
  -scenario s-001 \
  -warmup-count 3 \
  -repeat=true \
  > logs/board-publisher-s-001.log 2>&1 &
```

再启动闭环集成程序：

```sh
./integration-health-diagnosis-pubsub-sylixos \
  -hardware-pubsub-addr 127.0.0.1:6551 \
  -hardware-pubsub-url /hardware/metrics \
  -diagnosis-config ./fault-diagnosis/configs/fault_trees_multi_template.json \
  -recovery-plan-config ./fault-recovery/configs/recovery_plan_mapping_template.json \
  -scenario s-001 \
  -exit-after-diagnoses 1 \
  -recovery-drain-timeout 45s \
  -timeout 120s \
  2>&1 | tee logs/integration-s-001.log
```

集成程序结束后，停止后台发布器：

```sh
ps
kill 发布器进程号
```

## 单程序调试

启动硬件遥测发布器：

```sh
./board-hardware-pubsub-sylixos \
  -addr 127.0.0.1:6551 \
  -url /hardware/metrics \
  -interval 2s \
  -scenario s-001 \
  -warmup-count 3 \
  -repeat=true
```

启动闭环集成程序：

```sh
./integration-health-diagnosis-pubsub-sylixos \
  -hardware-pubsub-addr 127.0.0.1:6551 \
  -hardware-pubsub-url /hardware/metrics \
  -diagnosis-config ./fault-diagnosis/configs/fault_trees_multi_template.json \
  -recovery-plan-config ./fault-recovery/configs/recovery_plan_mapping_template.json \
  -scenario s-001 \
  -exit-after-diagnoses 1 \
  -recovery-drain-timeout 45s \
  -timeout 120s
```

修复容器接口自检：

```sh
./repair-container-probe-sylixos -addr 127.0.0.1:4551 -command K50032
```

如需实际下发 RS422 帧，增加 `-send=true`。

## 本地开发测试

使用 Go 1.25.0 在仓库根目录执行以下命令，覆盖根模块、健康监测和故障诊断两个独立模块。

```sh
go test ./cmd/... ./pkg/... ./internal/... ./fault-recovery/...
go test ./health-monitor/...
go test ./fault-diagnosis/...
go build ./cmd/...
```

更多板上测试说明见 `docs/BOARD_FAULT_TEST.md`，软件测试报告见 `docs/SOFTWARE_FAULT_TOLERANCE_TEST_REPORT.md`。
