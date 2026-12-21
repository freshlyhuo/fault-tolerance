# data_center 周期资源负载镜像

`data_center:startupfix` 是 SylixOS/ARM64 常驻负载容器，启动方式以仓库的 `fault_repair_microservice` 镜像为基准：由 ECS 直接运行 Go 主程序，启动信息写入标准错误；`/etc/startup.sh` 只设置 Shell 栈，避免启动第二份负载。

## 此次启动兼容修改

旧镜像使用了精简的挂载、设备权限、内核对象配额和终端服务配置，且只有启动时输出一条标准输出日志。本版改为：

- 挂载、设备、资源配额、命令权限、网络服务与 `fault_repair_microservice/config.json` 对齐，包括 `/bin/uname`、`/bin/tar`、`/lib`、`/usr`、`/etc/lic` 和 `/dev/net/vnd`。
- 与参考镜像一样开启 Telnet、FTP，关闭 SSH；服务端口由板端容器引擎分配，不在负载程序中固定监听端口。
- `LD_LIBRARY_PATH` 包含 `/lib/vsoa`，沿用同一个 Go 1.25.0 ARM64 板卡 overlay。
- 启动信息写到标准错误，每 5 秒输出一条心跳，并保存有大小上限的文件日志。
- 使用新的镜像标签 `data_center:startupfix`，避免继续选择原 `data_center:latest` 部署。

这些差异是本地对比确认的事实，但目前没有板端部署错误或引擎日志，不能把其中某一项确定为“待运行”的根因，也不能宣称已完成板端启动修复。

参考镜像资源配额为 `memoryLimitMB=4096`、`kheapLimit=2147483648`，默认线程优先级 200。本版保留这些相同的运行时配置；这是允许使用的上限，不会主动预分配 4 GB 内存。应用负载仍受下表的限制，Go 管理内存软限制仍为 32 MiB，`GOMAXPROCS=1`。配额的字段和单位见翼辉[容器配置](https://docs.acoinfo.com/sylixos/ecs/configuration.html)。板端成功启动后，可根据实际峰值另行收紧容器配额。

## 重新构建与部署

在仓库根目录执行：

```sh
sh scripts/build_resource_wave.sh
```

需要支持 SylixOS 的 Go 1.25.0、Python 3、Node.js 和 ECSC，打包流程见翼辉[官方说明](https://docs.acoinfo.com/cloudnative/basicdev/package/ecsc.html)。工具路径通过 `GO_BIN`、`ECSC_BIN` 指定；`IMAGE_TAG` 可覆盖镜像标签。

| 产物 | 用途 |
| --- | --- |
| `build/data_center/data_center.tar` | 上传 ECSM 的 `data_center:startupfix` 镜像 |
| `build/data_center/data_center/` | 展开的 Bundle |
| `build/data_center/data_center/rootfs/apps/resource-wave` | SylixOS/ARM64 Go 可执行文件 |
| `build/data_center/SHA256SUMS` | 镜像校验和 |
| `build/data_center/image-info.json` | 标签、构建编号、摘要及日志路径 |

在 ECSM 上传新包，选择 **`data_center:startupfix`**，新建或更新部署，核对实际使用的镜像版本及启动参数。只上传镜像不会自动替换已有容器；已有资源模板可能继续覆盖镜像中的配置。启动命令应为：

```sh
/apps/resource-wave
```

检查页面中的环境变量和资源设置是否仍覆盖了新镜像配置。默认 `-duration 0` 表示持续运行，先部署一个实例。

## 查看日志与定位“待运行”

容器执行 `/etc/startup.sh` 时先输出 `startup stage=container_init`，并覆盖保存简短启动标记 `/var/log/data_center_boot.log`。该脚本不启动负载进程，负载仍由 ECS 主入口启动。程序到达 `main` 后立即向标准错误输出：

```text
[data_center] startup stage=main build=<构建编号> pid=<进程号> go=go1.25.0
```

随后可见 `stage=log_ready`、`stage=runtime_ready`、`stage=running`；之后每 5 秒输出 `stage=heartbeat`，包含阶段、单核 CPU 目标、已持有负载内存、目标内存及是否降载。

在 ECSM 日志中查看上述输出。如果控制台没有显示程序日志，但能够进入容器，可直接执行：

```sh
cat /var/log/data_center.log
cat /var/log/data_center.log.1
cat /var/log/data_center_boot.log
```

运行日志每份最多 256 KiB，只保留当前文件和一个备份，总量最多约 512 KiB；启动标记文件仅一行、每次启动覆盖。文件日志打开或写入失败时会向标准错误报告并继续运行。`load_memory_mib` 只代表负载映射，不是整个容器的物理内存占用。

如果仍处于“待运行”，并且看不到 `stage=main`，先查看 **ECSM 部署记录中的错误、目标节点状态和镜像摘要**。此时不能假设应用已经开始执行；日志文件也可能尚未创建。应在宿主机终端查看 ECS/ECSD 的启动错误，而不是要求进入尚未运行的容器。

板端宿主机可用 `ecs` 列出容器，确认容器 ID 后手动启动注册好的容器并观察终端错误（不要对已经运行的实例再启动第二份）：

```sh
ecs
ecs start <容器ID> /apps/resource-wave
```

`ecs start` 支持临时指定入口及标准错误输出，详见翼辉[启动命令](https://docs.acoinfo.com/sylixos/ecs/operator/start.html)。如果出现 Go 装载或运行时错误，它可能发生在 `stage=main` 之前，不能由应用自己的文件日志捕获。此类情况请保留宿主机启动命令返回的完整文字错误。

## 周期与安全边界

默认每个阶段持续 10 秒，60 秒重复一轮。一个负载循环每 100 ms 执行短时计算后休眠；内存每次最多增减 1 MiB。

| 阶段 | 单核 CPU 目标 | 额外负载内存 |
| --- | --- | --- |
| 0 | 5% | 4 MiB |
| 1 | 10% | 6 MiB |
| 2 | 15% | 9 MiB |
| 3 | 20% | 12 MiB |
| 4 | 15% | 9 MiB |
| 5 | 10% | 6 MiB |

CPU 是占空比目标，不是实时测量值；在四核节点上，20% 单核约相当于整机 5%。调度、计时和日志开销会影响实际数值。内存不包含程序代码、Go 运行时、线程栈及容器服务开销；新增 Telnet/FTP 后也需要重新观察容器总占用。

| 参数 | 默认值 | 约束 |
| --- | --- | --- |
| `-cpu-min` / `-cpu-max` | 5 / 20 | 0～25，最小值不超过最大值；单核百分比 |
| `-memory-min-mib` / `-memory-max-mib` | 4 / 12 | 0～32，最小值不超过最大值 |
| `-phase-duration` | `10s` | 单阶段 1 秒～1 小时，一轮为六个阶段 |
| `-duration` | `0` | 0 一直运行；如 `180s` 表示运行三分钟 |
| `-log-interval` | `5s` | 心跳间隔 1 秒～1 小时；0 关闭心跳 |
| `-log-phases` | `false` | 是否额外打印阶段切换 |
| `-log-file` | `/var/log/data_center.log` | 有大小上限的文件日志；空字符串关闭文件日志 |

更低负载启动示例：

```sh
/apps/resource-wave -cpu-min 2 -cpu-max 10 -memory-min-mib 2 -memory-max-mib 6
```

负载内存使用独立的 `mmap/munmap`，逐页写入以产生物理内存变化，避免依赖当前 SylixOS Go 工具链的空 `sysUnusedOS` 回收实现。申请失败后降低负载上限和 CPU；释放失败后保留记录并停止后续内存变化，避免映射累积。每个窗口都休眠，调度延迟不会导致补偿式连续忙循环。SIGTERM/SIGINT 结束循环并尝试释放映射。

## 验证范围

```sh
GOCACHE=/tmp/go-build go test ./cmd/resource_wave
GOCACHE=/tmp/go-build go vet ./cmd/resource_wave
```

测试覆盖负载上限、周期边界、反复内存增减、申请/释放失败、退出清理，以及心跳、日志轮换、控制台断开和文件写入失败。镜像由真实 `ecsc pack` 生成并校验清单、架构、入口、环境、挂载、设备和文件摘要。

本次 Linux 主机验证运行 24 秒（每阶段 1 秒，共四轮），标准错误和文件日志均持续输出心跳，常驻内存峰值约 14.8 MiB，后续低谷未观察到增长；文件日志路径不可写时，仍正常运行并退出。报告位于 `build/data_center/startupfix-host-verification.json`，控制台和文件日志分别为同目录的 `host-stderr.log`、`data_center-host.log`。这不包含板端容器服务的内存开销。

旧版 Linux 主机验证观察到内存周期回落，原始结果保留在 `build/resource_wave/`；它不能证明本次容器运行时配置在板上有效。本次新镜像仍需用户上板部署确认。先验证启动和日志，再观察至少三个完整周期，最后进行长期运行测试。
