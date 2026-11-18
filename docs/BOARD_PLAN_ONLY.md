# 板上仿真与修复计划输出

当前可执行文件统一由 `sh scripts/build_board_test.sh` 生成；全部保留程序的启动、配置及验收方式见 [上板运行指南](BOARD_EXECUTABLES.md)。

本模式使用板上仿真发布器提供遥测，不连接数据中心或 ECSM，不需要修复容器或调度模块。输出匹配的修复计划及有序指令，不执行指令、等待、复检或仿真修复反馈；输出不代表故障已恢复。

## 构建与安装

在具备 SylixOS Go 工具链的开发机运行 `sh scripts/build_board_test.sh`。
将 `build/board_fault_tolerance/` 整体复制到板卡 `/apps/fault_tolerance/`。
板卡不需要 Go 编译器，但必须提供匹配的 SylixOS ARM64 系统及运行库；当前构建依赖 `libfastlock.so`、`libvpmpdm.so`，还需核对它们的依赖。

## 启动

```sh
cd /apps/fault_tolerance
chmod 755 board-fault-runner-sylixos
chmod 755 board-hardware-pubsub-sylixos
chmod 755 integration-health-diagnosis-pubsub-sylixos
./board-fault-runner-sylixos -plan-only -runs 1 s-001
```

运行器自动启动本机仿真发布器和集成程序，输出计划后停止子进程。默认通信地址为 `127.0.0.1:6551`，需要板卡本机 TCP/IP，但不需要外网。如果存在遗留 `PUBSUB_ADDR` 环境变量，可显式加 `-pubsub-addr 127.0.0.1:6551`。

查看场景：

```sh
./board-fault-runner-sylixos -list
```

更换场景：

```sh
./board-fault-runner-sylixos -plan-only -runs 1 s-006
```

`s-005` 至 `s-010` 存在分钟级采样，默认允许更长测试时间。所有参数必须放在场景名之前。非默认安装目录需指定 `-app-dir`。

## 输出与验收

查找 `[recovery][plan-only]` 日志，其中包含目标、故障码和完整计划 JSON（计划 ID、说明、执行器、有序指令、超时及重试配置），并标记 `executed=false`。

运行器必须检测到计划输出才认为该轮通过。日志保存在 `logs/`，无计划输出、程序启动失败或超时均应排查。修复耗时不适用于此模式。

必须显式携带 `-plan-only`；不携带该参数仍使用原有真实修复模式。旧二进制不支持新参数，必须使用本次重新构建的程序。
