# 集中目标接口测试镜像

这是配合 Go 修复镜像使用的 SylixOS/ARM64 测试容器。单个服务提供电源、热控、通信和飞轮的 8 个接口，以及故障注入和调用记录查询。所有状态均为内存模拟，不访问硬件。

在仓库根目录构建两套配套镜像和测试驱动：

```sh
sh scripts/build_repair_microservice_test.sh
```

需要支持 SylixOS 的 Go 1.25.0、Python 3 和 ECSC。镜像按[官方 ECSC 打包流程](https://docs.acoinfo.com/cloudnative/basicdev/package/ecsc.html)生成，上传 `repair_target_mock.tar` 和 `fault_repair_microservice_test.tar`；旧 `.tar.gz` Bundle 归档不供镜像上传。

测试驱动同时放入修复测试镜像的 `/apps/repair-microservice-test`，只允许上传 `.tar` 时，也可在修复容器内执行测试，无需单独传输驱动文件。

主机上可先运行相同测试流程：

```sh
sh scripts/run_repair_microservice_test_host.sh
```

本容器默认监听 `0.0.0.0:4553`，固定测试密码为 `repair-test-target`，通过 `MOCK_VSOA_PASSWORD` 配置。配套修复测试镜像监听 4552，将 POWER、THERMAL 都连接到本容器。独立容器网络中需按实际可达地址调整配置。

控制接口使用 SET，查询接口使用 GET。`/test/state` 提供模拟状态和最近 2048 条控制调用；`/test/configure` 支持一次或多次注入 `business_failure`、`invalid_reply`、`delay`。示例 payload.param：

```json
{"path":"/power/set","mode":"business_failure","remaining":1}
```

延迟示例：

```json
{"path":"/power/set","mode":"delay","delay_ms":1800,"remaining":1}
```

延迟模式先更新模拟状态，再等待并回复，用来验证修复容器处理“已执行但响应超时”的行为。

`/power/params`、`/temp/params`、`/flywheel_parsed` 返回明确标记的测试结构；未提供真实查询结构的字段没有被推测为正式契约。通信及飞轮接口桩也不意味着待确认 K 指令已完成适配。

完整部署步骤、29 个用例及期望结果见 [测试说明](../../../docs/REPAIR_MICROSERVICE_TEST.md)。构建输出根目录也会复制该说明。
