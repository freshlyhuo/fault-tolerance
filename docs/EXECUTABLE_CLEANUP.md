# 可执行产物清理记录

本文记录当时重新构建 12 个 SylixOS ARM64 程序的清理过程；当前发布清单已增加配置中心检查工具，共 13 个。统一目录为 `build/board_fault_tolerance/`。发布源码映射见 `scripts/board_programs.tsv`，逐项运行指南见 [上板运行指南](BOARD_EXECUTABLES.md)。

清理范围为已确认的 ELF 构建产物、重复副本和旧 gzip 部署快照。历史示例源码、当前配置、测试报告、运行日志、去重日志，以及串口容器模板均保留。删除前检查文件魔数并记录 SHA256；没有按修改时间或整个目录批量删除。

共删除 21 个独立二进制和 5 个旧归档，合计 159,263,117 字节（不含重新构建覆盖的容器产物）。

下表“统一包”指 `build/board_fault_tolerance/`。

| 删除路径 | 原因或替代项 | 删除前 SHA256 |
| --- | --- | --- |
| `configrpc_hub` | 统一包/configrpc-hub-sylixos（替换 Linux x86-64 产物） | `0676b4c50d83410c429675aaa992ef9a0979d430739b65b26a5d1d77a3e3f9d5` |
| `configrpc_request` | 统一包/configrpc-request-sylixos（替换 Linux x86-64 产物） | `1f26481fc9b499a670da15363c430280f307ba9a3afc929a6f545b806a4b56a3` |
| `configrpc_recovery` | 统一包/configrpc-request-sylixos -target recovery（替换旧专用演示客户端） | `1edbeeb503c39a4d6b4778ae38615e15cf419414201e6d1a0cddffba1387b341` |
| `test` | 统一包/board-hardware-pubsub-sylixos（替换临时遥测发布测试） | `bd371fd729ef65b014d40ed3ce33ed6ab8836c538856f25509faee48b1955fdd` |
| `build/test` | 统一包/board-hardware-pubsub-sylixos（删除无明确发布用途的旧测试产物） | `9e89d7d2ccc5ea103f558445d33669640a9d794a2420dc3c3bfb2bd4d8f50807` |
| `build/integration-test` | 统一包/integration-health-diagnosis-pubsub-sylixos（当前闭环入口） | `863c1783d4ac66b8e363f1badaaf87654466de071205b4157fbbdbdad7e3d89e` |
| `build/health-monitor-sylixos` | 统一包/health-monitor-sylixos | `7c51916b8258c7d8c7bf50b74600d98bc213d33f0440a56866e07cb70ef7b119` |
| `build/hardware-pubsub-server-sylixos` | 统一包/board-hardware-pubsub-sylixos（当前 10 场景发布器） | `df7414bac159fdfd4f14264393eab76e86eef3d68c87418a94fd12e2ab4c592b` |
| `build/diagnosis-alert-test-sylixos` | 统一包/diagnosis-alert-test-sylixos | `153476ca6cc03ad24c98ce8edc51325bfab81f85b8bebc0f8e2ce02d870270c0` |
| `build/configrpc-hub-sylixos` | 统一包/configrpc-hub-sylixos | `2c970b30d7d884c2cf17d1597f7ced5f75f1e327dc25f6c2bc21952dc793f7b2` |
| `health-monitor/build/health-monitor` | 统一包/health-monitor-sylixos（删除旧无平台标识版本） | `ba727a1ae0999e6f41ec34c937968dccc984dc5095e559f0051bf1fc63f52dfa` |
| `health-monitor/build/health-monitor-sylixos` | 统一包/health-monitor-sylixos | `999b8712a2ce430c74bc14f82e8a6c86a415fd8e6538934a23bcd7d32dd098cf` |
| `health-monitor/build/hardware-pubsub-server-sylixos` | 统一包/board-hardware-pubsub-sylixos | `457eaa08465c40fe3fa9463d5c7a575bab7cb609948dc64ba6dc2367a4280f5d` |
| `fault-diagnosis/build/fault-diagnosis-sylixos` | 统一包/fault-diagnosis-sylixos | `e15a3f526649f52563cfa5f9855a2056da3efeda47ac95b5a5335014998b1672` |
| `build/board-fault-runner-sylixos` | 统一包/board-fault-runner-sylixos（删除平级重复副本） | `d116d177d45d71ba9956882f12f9e52ccdc4f5f1e491ac7df60aed4f86db3c0f` |
| `build/board-hardware-pubsub-sylixos` | 统一包/board-hardware-pubsub-sylixos（删除平级重复副本） | `3be6be54d3b5b38b73968475436048af180cab4f90daf514eee5b38f807c744b` |
| `build/integration-health-diagnosis-pubsub-sylixos` | 统一包/integration-health-diagnosis-pubsub-sylixos（删除平级重复副本） | `e7bcd245f3cea48f38ea756d61bf684a8b8f7e486542e4451f7da7a42ffcad2b` |
| `build/repair-container-probe-sylixos` | 统一包/repair-container-probe-sylixos（删除平级重复副本） | `e00e90e9977339d541e483fb124d2b1f7a7194f907ed3fea607a69af98764c34` |
| `build/repair_microservice_test_host/repair_target_mock` | 主机测试脚本改用临时目录编译，结束后自动清理；报告、日志和去重记录保留 | `846e109f1e7e40e4a9ece644c16caa7c43867e2e6a747f0e8b2d8dbd0f0903aa` |
| `build/repair_microservice_test_host/repair_microservice` | 主机测试脚本改用临时目录编译，结束后自动清理；报告、日志和去重记录保留 | `1ad948c870ba558fc0537fb2c13f48ca7c9b5c9bfac227ea5fa09e8989b998ec` |
| `build/repair_microservice_test_host/repair_microservice_test` | 主机测试脚本改用临时目录编译，结束后自动清理；报告、日志和去重记录保留 | `85dc2efe77ab31ed270dea69461986fec254df5d97bf45ddb6ce3d25e660a491` |
| `build/board_fault_tolerance_plan_only.tar.gz` | 直接部署统一目录，或使用经过 ECSC 校验的 .tar 镜像；旧快照不再发布 | `91c9c4604716ccc20ba3889579d11da1277960e2fe8707362f1b025b19fcf079` |
| `build/repair_microservice/fault_repair_microservice.tar.gz` | 直接部署统一目录，或使用经过 ECSC 校验的 .tar 镜像；旧快照不再发布 | `5ea06eaca403015ba24bed42551f6e394f2caaab9d82b5dc4a2698922a36ed95` |
| `build/repair_microservice_test/repair_build/fault_repair_microservice.tar.gz` | 直接部署统一目录，或使用经过 ECSC 校验的 .tar 镜像；旧快照不再发布 | `0875a6bb15ba8e6b522f6cfd4fa34c1a648f149e731455fdb9f4cb5bf0f07246` |
| `build/repair_microservice_test/fault_repair_microservice_test.tar.gz` | 直接部署统一目录，或使用经过 ECSC 校验的 .tar 镜像；旧快照不再发布 | `95e8357480842fce76d4734e100d2768781d373d3f333ca6156cd40c6821c331` |
| `build/repair_microservice_test/repair_target_mock.tar.gz` | 直接部署统一目录，或使用经过 ECSC 校验的 .tar 镜像；旧快照不再发布 | `183880c4101dc4ba6f1a41a441df328c5355f40db610652ec3457d8f44d5210d` |

## 保留目录

| 路径 | 用途 |
| --- | --- |
| `build/board_fault_tolerance/` | 当前 13 程序、配置、逐程序指南、发布清单和 SHA256SUMS |
| `build/repair_microservice/` | 生产修复镜像、展开目录、配套闭环程序和探测工具 |
| `build/repair_microservice_test/` | 两个测试容器镜像、测试驱动及打包中间目录 `repair_build/` |
| `build/repair_microservice_test_host/run.*/` | 主机测试报告、日志、实际配置和执行去重记录；非上板程序 |
| `build/board_overlay/` | 统一构建使用的局部工具链适配与源文件哈希 |

容器中的 `repair-microservice`、`repair-target-mock`、`repair-microservice-test` 分别对应统一清单中的同名 `-sylixos` 程序。镜像内配套客户端是部署副本，按同一运行指南使用；`repair_build/` 是镜像构建中间目录，不单独上板。

生成目录和根目录旧产物名已加入 `.gitignore`，防止再次混入源码。历史已跟踪产物的删除仍保留在本次工作区差异中；未修改 Git 索引。

## 本次验证记录（2026-11-04）

| 验证 | 结果 |
| --- | --- |
| `sh scripts/build_board_test.sh` | 12 个清单程序全部交叉编译成功；统一采用当前板卡 overlay |
| `sh scripts/build_repair_microservice.sh` | 生产微服务镜像重新生成，manifest、配置及 rootfs 摘要校验通过 |
| `sh scripts/build_repair_microservice_test.sh` | 两个测试镜像重新生成，ECSC 镜像校验通过 |
| 发布包检查 | 12/12 ELF 为 AArch64、SylixOS，构建参数、执行权限、SHA256、指南条目及离线链接一致 |
| `go test ./cmd/... ./pkg/... ./fault-recovery/...` | 通过；网络用例需在允许本机 TCP 监听的环境运行 |
| `go test ./fault-diagnosis/... ./health-monitor/...` | 通过 |
| `go run ./fault-diagnosis/cmd/diagnosis_alert_test -config ./fault-diagnosis/configs/fault_trees_multi_template.json` | 触发、恢复及未知告警验证通过 |
| overlay 生成器的 2 个现有 Python 测试及 Shell 语法检查 | 通过 |
| `sh scripts/run_repair_microservice_test_host.sh` 首次运行 | 失败；VSOA v1.1.0 启动快速通道时访问尚未赋值的 `s.ln`，两个服务均空指针退出；报告为 `build/repair_microservice_test_host/run.pGbLY9/report.json` |
| `GOMAXPROCS=1 sh scripts/run_repair_microservice_test_host.sh` | 29/29 通过；报告为 `build/repair_microservice_test_host/run.8SPyHU/report.json`；临时 ELF 已清理 |

主机重跑只验证该调度条件下的模拟接口调用和脚本清理行为；没有修复或替换 VSOA 依赖中的启动竞争。服务 `Serve` 在启动 UDP 协程后才由另一条执行路径赋值 TCP 监听器，默认并发调度下本次已复现空指针。上板遇到同样堆栈时需单独处理该依赖问题，不能用本次单线程主机通过结果宣称已经修复。

本次没有连接板卡执行新产物，也没有验证真实设备控制、遥测恢复闭环或长时间运行。历史板上记录仍保留在原测试报告中。
