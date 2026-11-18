# 板上故障闭环测试

当前可执行文件统一由 `sh scripts/build_board_test.sh` 生成；全部保留程序的启动、配置及验收方式见 [上板运行指南](BOARD_EXECUTABLES.md)。

本测试包用于在 SylixOS ARM64 板上实际跑通：

硬件遥测发布 -> health-monitor 状态入库 -> fault-diagnosis 诊断 -> fault-recovery 执行修复指令 -> repair container VSOA 下发。

## 产物

从仓库根目录执行：

```sh
scripts/build_board_test.sh
```

生成目录：

```sh
build/board_fault_tolerance
```

将该目录整体放到板上：

```sh
/apps/fault_tolerance
```

## 前置条件

修复容器需要先在板上启动，并监听：

```sh
127.0.0.1:4551
```

如果地址不同，运行场景前设置：

```sh
export FR_REPAIR_CONTAINER_ADDR=板卡IP:端口
```

## 运行场景

进入板上目录：

```sh
cd /apps/fault_tolerance
```

优先使用板上运行器执行，不依赖 `.sh` 脚本：

```sh
./board-fault-runner-sylixos s-001
```

默认同一场景运行 3 次，并输出平均端到端修复时间、平均值计算式和诊断准确度。指定运行次数：

```sh
./board-fault-runner-sylixos -runs 5 s-001
```

仿真指标按 `docs/sampling.md` 中的周期发布。该文件可用 Markdown 表格或普通文本描述指标周期，例如 `Communication_Telemetry_ExpectedState 无 1s`、`Com_No_telemetry_count 无 1min`。发布器只发送本周期到期的指标；健康监测订阅端会对同一组件未收到的指标沿用上一值。收到修复容器成功反馈后，异常指标不会立即发布为正常值，而是在对应指标的下一个采样周期发布正常指标。

`s-005` 至 `s-010` 涉及分钟级采样指标或重检链路，运行器默认自动将测试超时提升到 `240s`，修复结果等待时间提升到 `90s`。如果命令行或环境变量显式指定了 `-timeout` / `TEST_TIMEOUT`、`-recovery-drain-timeout` / `RECOVERY_DRAIN_TIMEOUT`，则以显式配置为准。

如果板上支持 `.sh`，也可以执行兼容脚本：

```sh
scripts/run_board_fault_scenario.sh s-001
```

可用场景：

```sh
./board-hardware-pubsub-sylixos -list
```

当前只保留以下 10 个测试场景。每个场景只触发目标故障树中满足对应 RP 要求的子树告警，其他指标保持正常；通信类场景的正确计数继续增长，非目标错误计数保持不增长。

| 场景 | 故障 | 诊断 | 修复计划 |
|------|------|------|----------|
| `s-001` | 蓄电池电压异常 | `TREE-003` | `RP-003` |
| `s-002` | AD模块异常 | `TREE-003` | `RP-004` |
| `s-003` | 热控开关打开异常 | `TREE-005` | `RP-008` |
| `s-004` | CAN指令接收异常 | `TREE-002` | `RP-002` |
| `s-005` | 故障计数异常 | `TREE-012` | `RP-015` |
| `s-006` | GNSS遥测异常 | `TREE-018` | `RP-023` |
| `s-007` | 陀螺仪遥测异常 | `TREE-020` | `RP-024` |
| `s-008` | MEMS遥测异常 | `TREE-021` | `RP-025` |
| `s-009` | 星敏遥测异常 | `TREE-023` | `RP-026` |
| `s-010` | 动量轮转速异常 | `TREE-026` | `RP-029` |

板上采样文件使用英文命名：

```sh
./board-fault-runner-sylixos -repair-addr 127.0.0.1:4551 -sampling-config ./docs/sampling.md s-006
```

日志输出在：

```sh
/apps/fault_tolerance/logs
```

## 故障排查

如果 `board-publisher-*-run*.log` 中出现：

```text
listen tcp 127.0.0.1:6551: bind: address already in use
```

说明板上已有旧的 `board-hardware-pubsub-sylixos` 发布器占用端口。此时测试会连接到旧发布器，场景数据可能不是当前运行的场景，`s-001`、`s-007` 等都会异常。先停止旧发布器，或使用空闲端口运行：

```sh
./board-fault-runner-sylixos -pubsub-addr 127.0.0.1:6552 s-007
```

## 常用命令

指定 PubSub 地址：

```sh
./board-fault-runner-sylixos -pubsub-addr 127.0.0.1:6551 s-010
```

手动覆盖分钟级采样场景等待时间：

```sh
./board-fault-runner-sylixos -recovery-drain-timeout 120s -timeout 300s s-006
```

指定修复容器地址：

```sh
./board-fault-runner-sylixos -repair-addr 127.0.0.1:4551 s-001
```

指定采样周期文件：

```sh
./board-fault-runner-sylixos -sampling-config ./docs/sampling.md s-007
```

## MEMS与星敏故障树合并

MEMS统一由TREE-021输出YW-O2-CS-11并关联RP-025；星敏统一由TREE-023输出YW-O2-CS-13并关联RP-026。移除TREE-022、TREE-024独立诊断入口。无遥测即可触发，错误计数继续监测，但不再单独触发相同处置。持续无遥测期间只产生一次触发诊断，恢复后再次无遥测允许重新触发；计划内部重试保持原配置。

板端验证：分别运行s-008和s-009，确认每次故障仅输出上述保留树的一次触发诊断；增加错误计数不再输出额外计划，恢复后再次注入可重新触发。本次仅完成主机测试及部署包构建，板端实测结果待记录。

## 热控开关CAN优先处置

TREE-005、TREE-006、TREE-009中，CAN接收异常激活时只输出CAN计划（RP-006、RP-009、RP-012）。收到CAN恢复告警后，若开关异常与CPU电压异常仍激活，则切换AD计划（RP-007、RP-010、RP-013），取消旧计划并保持顶层故障激活。相同分支不重复输出；开关恢复后输出恢复诊断。复检依据当前遥测告警状态，CAN异常持续时不进入AD分支。尚未收到CAN异常告警不等同于确认本次指令成功，当前不提供指令级关联。

板端待验证：注入开关异常、CAN计数不增长、CPU电压异常，确认仅CAN计划；恢复CAN计数增长并保持其余异常，确认一次AD计划；恢复开关，确认故障解除。

## RP-015/023/027故障复检新鲜度

三个计划的CTRL_RECHECK_error使用诊断携带的完整recheck_expression，等待最后一次指令成功返回之后、全部相关指标的新判定版本，然后按原故障树AND/OR条件求值。告警状态不变也记录判定版本，未采样的负载电流不会借助合并缓存推进版本。正常提前结束计划，异常继续；缺少表达式、缺少新鲜度接口、超时或取消均停止后续关机/切换/断电。该复检失败不按指令重试次数重复等待。

等待上限由RecoveryServiceConfig.FreshRecheckTimeout控制，默认5秒；轮询间隔FreshRecheckInterval默认100毫秒，同时受计划总超时约束。固定硬件等待保留。分钟级采样可能超过默认等待上限，需按实际采样周期同时配置复检等待与计划总超时，超时不会放行后续处置。

新鲜度目前指本地指令返回后完成的遥测判定版本，不是设备端指令关联或采样时间证明；发布端积压旧样本仍需后续通过源端序号/时间戳处理。独立恢复进程若未接入健康监控新鲜度接口，会明确失败，不回退到缓存故障状态。

板端待验证：分别模拟新遥测确认正常、仍异常、相关遥测缺失、仅无关遥测更新，确认后续危险指令仅在新判定仍异常时执行。当前已完成主机回归，未完成板端实测。

## 星敏共同重启的暂定指令语义

K51006暂定关闭全部星敏，K51005暂定开启全部星敏。TREE-023以OR连接星敏1、星敏2及旧版兼容无遥测告警，共用RP-026；任一异常激活期间不重复输出共同计划，全部无遥测告警解除后才恢复。RP-026依次确认两台断电状态，再共同上电并依次确认两台上电状态；未收到状态不视为复检成功。s-009同时注入两台无遥测，验证只输出一次共同计划。板端实测待完成。

## 重启重发后的最终目标复检

RP-017在K52519后执行CTRL_VERIFY_TransmissionState；RP-020在K50502后执行CTRL_VERIFY_TelemetryState；RP-022在K50504后执行CTRL_VERIFY_RemoteControlState；RP-029在K53029后执行CTRL_VERIFY_WheelSpeed。这些本地控制项不发往修复容器。

最终指令成功返回后，等待相关指标的新告警判定版本。通信目标与载荷优先、配置后备的期望值比较；期望值缺失时无法产生新的目标判定，最终复检超时失败。转速按现有三轴100±配置容差判据，需SendCmd_K53029启用检查，并且三轴全部更新。仅目标全部正常才报告SUCCESS；新判定仍异常、无新数据、超时或接口缺失均失败，不自动重发整套计划。即使顶层恢复消息先到，已执行中的计划仍需完成最终目标复检。

默认等待5秒、轮询100毫秒，并受计划总超时约束；按实际采样周期配置FreshRecheckTimeout及计划timeout_ms。本地判定版本不能证明源端采样发生在指令之后，源端积压样本识别仍需时间戳或序号支持。固定硬件等待保持原配置。

板端待验证四个目标正常、持续异常、无关遥测更新、缺少目标遥测及三轴仅部分更新，确认计划报告与实际目标一致。主机回归已覆盖这些判定边界，尚未板端实测。
