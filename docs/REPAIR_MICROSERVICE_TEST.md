# 修复镜像跨容器调用测试

当前可执行文件统一由 `sh scripts/build_board_test.sh` 生成；全部保留程序的启动、配置及验收方式见 [上板运行指南](BOARD_EXECUTABLES.md)。

## 测试目标与组件

用两个独立容器验证 Go 修复镜像的 VSOA 转发：

```text
repair-microservice-test-sylixos（板上测试驱动）
       │ SET /v1/dispatch
       ▼
容器 A：fault_repair_microservice_test（修复镜像测试配置，4552）
       │ SET /power/set 或 /temp/set
       ▼
容器 B：repair_target_mock（所有模拟目标接口集中在一个镜像，4553）
```

测试驱动核对容器 A 的返回和容器 B 的实际调用记录、模拟设备状态。两个容器均不访问真实硬件。测试不会触发真实遥测发布，也不把模拟接口应答当作实际故障恢复。

原串口镜像和生产微服务镜像模板保留。测试构建单独生成已启用 POWER、THERMAL 的修复副本；不要用这份测试配置替换生产服务连接配置。

## 集中目标镜像包含的接口

| 路径 | 测试定义的 RPC method | 模拟行为 |
| --- | --- | --- |
| `/power/set` | SET | 校验 hardware_id、value，更新模拟供电状态，返回 `{"result":0}` 或 `{"result":-1}` |
| `/temp/set` | SET | 校验热控设备 ID，更新模拟开关状态，同上 |
| `/power/params` | GET | 返回明确带 `mock`、`schema=test-only` 的 15 路电压、电流数组 |
| `/temp/params` | GET | 返回明确标记为测试数据的温度数组 |
| `/send_scomm_cmder` | SET | 校验测试 cmd 字节数组和 len，返回即时接收确认 `{"result":1}` |
| `/send_can_cmder` | SET | 同上 |
| `/flywheel_remote_cmd` | SET | 接受测试 JSON data 四元素数组，成功返回 JSON 字符串 `"0"`，失败为 `"1"` |
| `/flywheel_parsed` | GET | 要求 `payload.data` 为 `[wheel_id,0]` 两个二进制字节，返回标记为测试结构的响应及这两个字节 |

这些 GET/SET 是本测试服务的定义，不代表已确认真实部署服务的 RPC method。

电源和热控请求映射遵循[跨容器接口说明](../修复镜像跨容器接口调用说明.md)。接口说明没有给出完整电源、热控查询响应结构及 `Flywheel_Report` 的二进制布局，相关查询接口只提供带明确标记的测试数据，不宣称与真实服务返回布局兼容。通信 cmd 数组及飞轮测试数值也只是接口桩输入，不能用来启用 K52519、K53029 等待确认映射。

供电状态仅从测试管理接口 `/test/state` 查询，不用 `/power/params` 的零值推断设备是否断电。

附加管理接口仅存在于测试目标镜像：

| 路径 | method | 功能 |
| --- | --- | --- |
| `/health` | GET | 返回身份标记 `repair-target-mock-v1` |
| `/test/state` | GET | 返回控制调用总数、最近 2048 条调用、处理中数量、模拟开关及飞轮状态 |
| `/test/reset` | SET | 清空模拟状态和故障注入；仍有处理中调用时拒绝清空 |
| `/test/configure` | SET | 对指定控制路径注入指定次数的成功、业务失败、异常响应或延迟 |

延迟模式先更新模拟状态，再延迟返回，专门测试“动作可能已完成，但客户端未收到应答”。它不代表真实设备的执行时序。

## 在开发机上一条命令运行

在仓库根目录执行，需要 Go 1.25.0 和 Python 3：

```sh
sh scripts/run_repair_microservice_test_host.sh
```

脚本构建主机程序，启动两个独立服务进程，运行同一个测试驱动，最后停止本次启动的进程。测试的是实际 TCP/VSOA 调用，不是直接调用 Go 方法。

本次整理时默认并发运行复现了 VSOA v1.1.0 的 `serveQuickListener` 启动空指针；以 `GOMAXPROCS=1 sh scripts/run_repair_microservice_test_host.sh` 重跑 29/29 通过。此条件仅用于主机验证，没有修复依赖竞争，记录和报告路径见 [清理与验证记录](EXECUTABLE_CLEANUP.md)。

默认使用本机 `127.0.0.1:14552` 和 `127.0.0.1:14553`。可设置 `TEST_REPAIR_ADDR`、`TEST_TARGET_ADDR` 调整为其他本机空闲端口。目标只应指向隔离的测试模拟服务。

每次运行会创建独立目录 `build/repair_microservice_test_host/run.XXXXXX/`，保留：

- `report.json`：每个用例的通过状态、错误和耗时；任一用例失败时驱动退出码为 1。
- `repair.log`、`target.log`：两个服务的输出。
- `dispatch.jsonl`：修复服务的执行日志及去重依据。
- `repair-services.json`：本次实际生效的连接配置。

每次使用新的 request_id 前缀，避免已有去重记录使测试失效。目标模拟状态在测试开始时清空；因此同一组服务应仅运行一个测试驱动，不要同时手动注入其他调用。

## 构建板上容器镜像

```sh
sh scripts/build_repair_microservice_test.sh
```

需要支持 `GOOS=sylixos` 的 Go 1.25.0、Python 3 和 ECSC。按[官方说明](https://docs.acoinfo.com/cloudnative/basicdev/package/ecsc.html)安装 ECSC：

```sh
npm install -g ecsc
```

所有板上程序均使用原有构建 overlay：45 位堆地址覆盖、禁用 EL1 特性寄存器读取、`GOARM64=v8.0`、`CGO_ENABLED=0`，不修改全局工具链。

默认输出目录为 `build/repair_microservice_test/`，可用脚本第一个参数指定其他目录：

| 文件/目录 | 用途 |
| --- | --- |
| `repair_target_mock.tar` | 所有目标接口集中部署的模拟容器镜像包 |
| `fault_repair_microservice_test.tar` | 启用测试服务地址的修复镜像包 |
| `repair_target_mock/` | 模拟容器的展开目录和 OCI 配置 |
| `fault_repair_microservice_test/` | 修复测试容器的展开目录和 OCI 配置 |
| `repair-microservice-test-sylixos` | 在板上运行的自动测试驱动 |
| `fault_repair_microservice_test/rootfs/apps/repair-microservice-test` | 同一个驱动已放入修复测试镜像，支持只上传 `.tar` 的部署流程 |
| `REPAIR_MICROSERVICE_TEST.md` | 本测试说明 |
| `repair_build/overlay/` | 构建适配源码和工具链源文件哈希 |

两个 `.tar` 镜像均由实际 `ecsc pack` 命令生成，不是 Bundle 目录的普通 tar 压缩包。脚本校验生成镜像的 manifest、repositories、配置及层 SHA256，并核对启动参数、环境、设备权限和 rootfs 文件内容。当前核对工具版本为 ECSC 0.2.4。

打包命令等价于在输出目录执行：

```sh
ecsc pack repair_target_mock -t repair_target_mock:latest repair_target_mock.tar
ecsc pack fault_repair_microservice_test -t fault_repair_microservice_test:latest fault_repair_microservice_test.tar
```

旧 `.tar.gz` 文件只是历史 Bundle 归档，不是此流程生成的镜像，不能通过改后缀变为 ECSC 镜像。向 ECSM 上传新的 `.tar` 文件；不要在板上按 Bundle 布局解压它们。打包脚本不执行镜像上传或容器部署。

### 启动后立即退出，无法进入容器

若日志出现 `read /etc/repair-services.json: function not implemented`，先处理配置读取失败，服务还未监听 4552，无需尝试更换端口。新构建已通过 Go overlay 修正 read/pread 把零返回值 EOF 当作错误的路径；真实负返回值的读取错误仍保留。新错误日志包含启动阶段和配置读取字节数，实际板端原因仍需用新镜像验证。

修复镜像和模拟目标镜像均已补充 `/etc/profile`，用于解决 Shell 的 `environment variables load from /etc/profile fail` 缺文件提示。环境变量仍由镜像运行配置提供。

容器随主进程退出时，在开发机执行 `sh scripts/build_repair_microservice_test.sh`，重新上传并部署本节列出的两个 `.tar`，核对部署摘要后查看启动日志即可，不要求在已停止容器内执行命令。生产镜像使用 `sh scripts/build_repair_microservice.sh`。替换镜像前保留已有 `/var/lib/repair/dispatch.jsonl`，不得通过清空去重日志解决启动失败。

## 板上部署与运行

1. 确认两个容器间的可达地址。默认修复容器监听 `0.0.0.0:4552`，目标模拟容器监听 `0.0.0.0:4553`。
2. 如两个容器共享板上网络，且已确认回环地址可互通，可直接使用默认测试包。独立网络命名空间中，`127.0.0.1` 指本容器自身，必须修改目标地址。
3. 可在构建时生成正确配置，例如（替换为实际模拟容器地址）：

   ```sh
   TEST_TARGET_ADDR=192.168.1.103:4553 sh scripts/build_repair_microservice_test.sh
   ```

   也可在开发机修改展开目录中的 `fault_repair_microservice_test/rootfs/etc/repair-services.json`，将 POWER、THERMAL 的 address 都设为同一个模拟目标容器地址。保留 `enabled=true`、`method=SET`。修改后在输出目录重新执行上述 `ecsc pack` 命令，再上传新生成的 `.tar`，不要直接用普通 tar 命令打包。
4. 确认修复容器 `/var/lib/repair/` 可写。正常测试每次使用新 ID；测试服务重启时应保留日志，才可继续验证去重行为。
5. 将 `repair_target_mock.tar`、`fault_repair_microservice_test.tar` 分别上传到 ECSM 镜像仓库并部署，先启动模拟目标容器，再启动修复测试容器。
6. 测试驱动已包含在修复测试镜像中。通过板上容器终端或执行命令功能，在**修复测试容器内**运行（地址替换为从该容器可达的地址）：

   ```sh
   exec /apps/repair-microservice-test \
     -repair-addr 127.0.0.1:4552 \
     -target-addr 模拟容器可达IP:4553 \
     -report /var/lib/repair/test-report.json
   ```

   两个容器已确认共享回环网络时，`-target-addr` 可使用 `127.0.0.1:4553`。默认密码已匹配镜像配置，结果报告保存在修复容器内的 `/var/lib/repair/test-report.json`。使用板上 Docker 兼容命令时，可参考[官方 docker exec 文档](https://docs.acoinfo.com/cloudnative/reference/docker/command_reference/exec.html)，容器名称取实际部署名称。

   若允许单独传输文件，也可将外部驱动复制到板上可执行目录，在宿主终端运行：

   ```sh
   exec ./repair-microservice-test-sylixos \
     -repair-addr 修复容器可达IP:4552 \
     -target-addr 模拟容器可达IP:4553 \
     -report ./repair-microservice-test-report.json
   ```

测试配置使用公开的固定测试密码：修复服务 `repair-test-repair`，模拟目标 `repair-test-target`。驱动默认匹配这两个值；如果修改容器配置，可用 `FR_REPAIR_CONTAINER_PASSWORD`、`MOCK_VSOA_PASSWORD` 环境变量或对应命令行参数调整。修复容器的 POWER、THERMAL 目标密码也必须匹配模拟服务。

每次目标 RPC 超时为 500 ms，注入延迟默认 1800 ms。若修改超时，须让 `-delay-ms` 大于修复容器到目标服务的实际超时，同时保证驱动 `-rpc-timeout` 足够等待修复容器返回（默认 5 秒）。

## Shell 提示 command not found 时

`[sh]command not found.` 表示 Shell 尚未成功启动测试程序，不能据此认定是 VSOA 连接失败。在修复测试容器终端先执行：

```sh
ls /apps
exec /apps/repair-microservice-test -h
```

显式执行方式依据[官方 exec 命令说明](https://docs.acoinfo.com/sylixos/shell/shell_environment/exec.html)。若可以显示帮助，再在同一终端执行（下面是一整行）：

```sh
exec /apps/repair-microservice-test -repair-addr 127.0.0.1:4552 -target-addr 127.0.0.1:4553 -report /var/lib/repair/test-report.json
```

若 `/apps` 没有测试驱动，应核对当前运行容器的镜像版本；上传新镜像不会证明既有容器已切换到新版本。本地新包中驱动权限为 0755。若文件存在但 `exec ... -h` 仍失败，保留目录列表和完整执行错误，再区分路径、权限、加载器或运行时问题，避免直接重新修改网络或重打包。

## 自动用例及通过标准

驱动运行以下 29 个用例，逐项输出 PASS/FAIL：

| 用例 | 必须满足 |
| --- | --- |
| 服务身份与就绪 | 目标有模拟身份标记，修复容器 executor=microservice |
| 清空测试状态 | 无在途调用，模拟状态可清空 |
| 指令目录 | 共 29 条 K 指令，16 条可执行、13 条待适配 |
| 错误密码 | 两个服务均拒绝错误密码 |
| 16 条指令逐条测试 | POWER/THERMAL 路由正确，hardware_id、value 正确，参数位于 payload.param、无额外二进制请求；目标仅收到一次调用且状态正确 |
| 正式恢复客户端 | 现有 VSOAContainerClient 能连接修复容器并解析新响应 |
| 不执行预览 | DRY_RUN 且目标调用计数不增加 |
| 13 条待适配指令 | 全部返回 NOT_IMPLEMENTED，目标调用计数不增加 |
| 重复请求 | 同 ID 返回原始结果，目标只收到一次调用 |
| ID 冲突 | 同 ID 更换指令返回 REQUEST_ID_CONFLICT，无新目标调用 |
| 业务失败 | 注入 result=-1，返回 BUSINESS_FAILED，不更新模拟状态，同 ID 不重发 |
| 异常业务返回 | 缺少 result 时返回 RESULT_UNKNOWN，同 ID 不重发 |
| 超时与未知结果 | 模拟动作已应用但应答延迟；修复容器返回 UNKNOWN、retryable=false；重复同 ID 不增加调用，最后等待模拟在途调用结束 |
| 其余目标接口桩 | 电源、热控查询；两条通信发送的 result=1；飞轮字符串返回和二进制查询均可调用 |

所有正常的微服务调用成功都仍要求 `effect_status=UNCONFIRMED`，不把模拟状态变更写为真实硬件恢复。

这里的“正式恢复客户端”只验证恢复模块到修复容器的连接和响应解析，不包含健康监测、故障树诊断或实际遥测闭环；后者仍使用现有板级集成场景另行测试。

## 验证范围

2026-10-19 在 Linux 开发机上运行 `scripts/run_repair_microservice_test_host.sh`，两个独立进程通过实际 VSOA/TCP 交互，29/29 个用例通过，总耗时约 2.22 秒。运行 ID 为 `45e69ffdb3e3066719205c69`，原始报告和日志位于 `build/repair_microservice_test_host/run.hNBSBx/`。模拟服务单元测试及竞态检查通过。

2026-10-21 根据用户提供的板端终端输出，在 `fault_repair_microservice_test` 容器内用 `exec` 启动测试驱动，连接 `127.0.0.1:4552` 和 `127.0.0.1:4553`，29/29 个用例全部通过。运行 ID 为 `56554a502a2327726f2688fc`，驱动报告输出路径为容器内 `/var/lib/repair/test-report.json`。这项记录依据终端输出，尚未回收 JSON 报告文件。具体用例和启动问题处理见[板上测试记录](REPAIR_MICROSERVICE_BOARD_TEST_REPORT.md)。

主机和本次板上测试证明了模拟目标下的请求路由、参数、认证、去重和异常处理；本次板上记录也确认了程序启动及当前容器间的回环通信可用。尚未验证真实硬件控制、实际遥测恢复闭环、断电/重启后的日志持久性、长时间运行或内存压力。

45 位堆地址适配要求堆地址低于 `2^45`；更换板卡、内核或工具链需重新验证。
