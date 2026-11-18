# 微服务调用版修复镜像（SylixOS/ARM64）

跨容器模拟测试及配套的集中目标接口镜像见[测试说明](../../../docs/REPAIR_MICROSERVICE_TEST.md)，可执行 `sh scripts/build_repair_microservice_test.sh` 一并构建。

本目录是新增的容器镜像模板，原串口镜像 `../fault_repair/` 和 Go 串口服务 `../faultcode-api/` 保留。

调用链：故障恢复程序 → 本容器 VSOA `/v1/dispatch` → POWER `/power/set` 或 THERMAL `/temp/set` → 对应微服务控制硬件。

契约依据：[修复镜像跨容器接口调用说明](../../../修复镜像跨容器接口调用说明.md)。本镜像不访问串口、不拼接串口帧，不把 K 代号直接传给目标控制服务。

## 构建

在仓库根目录执行：

```sh
sh scripts/build_repair_microservice.sh
```

需要 Python 3、支持 `GOOS=sylixos` 的 Go 1.25.0 工具链，以及 ECSC（`npm install -g ecsc`）。可通过 `GO_BIN`、`ECSC_BIN` 指定程序路径，脚本第一个参数可指定输出目录。

产物位于 `build/repair_microservice/`：

- `fault_repair_microservice.tar`：由 `ecsc pack` 生成的 ECS 镜像，包含镜像配置、manifest 和 rootfs 层，可用于 ECSM 镜像上传。
- `fault_repair_microservice/`：可供现有 SylixOS 容器管理流程导入的展开目录。
- `integration-health-diagnosis-pubsub-sylixos`：兼容新响应的主程序，同时支持原串口镜像。
- `repair-container-probe-sylixos`：接口探测工具。
- `overlay/`：构建使用的源码替换文件、映射 JSON 和工具链源文件 SHA256。

打包步骤遵循[官方 ECSC 文档](https://docs.acoinfo.com/cloudnative/basicdev/package/ecsc.html)。脚本调用 `ecsc pack`，并校验镜像标签、启动参数、环境、文件权限和层摘要。`config.json` 是打包输入，最终 `.tar` 的顶层是 `manifest.json`、`repositories`、镜像配置和层文件。旧 `.tar.gz` 仅为 Bundle 归档，不作为 ECSM 上传镜像使用。

脚本不会导入、启动或发布容器。向 ECSM 上传新的 `.tar` 镜像；修改展开目录的配置后需重新执行 ECSC 打包，不能直接用普通 tar 压缩目录代替。

## 板卡 Go 适配

每次构建生成局部 `-overlay`，不修改 GOROOT：

1. 在 SylixOS/ARM64 上将 `heapAddrBits` 从 48 降至 45，页摘要表虚拟地址预留约从 585 MiB 降至 73 MiB；其他目标的常量不变。
2. 将 SylixOS 的 CPU 特性初始化改为空实现，并将内部 CPU 探测汇编的三处 EL1 特性寄存器读取替换为零值返回。
3. 强制 `GOARM64=v8.0`、`CGO_ENABLED=0`，使用基础 ARM64 实现，避免启用依赖额外 CPU 特性的编译路径。

45 位方案要求 **Go 堆地址低于 `2^45`**。它是当前板卡适配方案，换板卡、内核或工具链后必须重新验证。生成器仅接受已核对的 Go 1.25.0 源码布局，不会对未知版本静默套用。

已有简单程序启动成功不代表本服务已在板上通过验证；本次构建也不替代长时间运行、内存压力、容器重启和接口实机测试。构建元数据不宣称已完成这些测试。

## 部署配置

模板在 `rootfs/etc/repair-services.json`。本容器默认监听 `0.0.0.0:4552`，原串口容器仍可使用 `4551`。主程序切换到新镜像时设置：

```sh
export FR_REPAIR_CONTAINER_ADDR=修复容器可达IP:4552
export FR_REPAIR_CONTAINER_TIMEOUT_MS=10000
```

运行匹配版本的集成程序时，真实设备联调应显式使用 `-sim-repair-feedback=false`。代码也会阻止微服务响应触发仿真恢复反馈。

POWER、THERMAL 默认均 `enabled=false`。对每个准备启用的目标：

1. 确认实际加载的硬件 ID 配置及动作执行条件。
2. 填写容器间可达的 `address`（IP/主机名和端口），不能把逻辑别名当成已确认 DNS 名称。
3. 将 `method` 填为接口开发者确认的 `GET` 或 `SET`。路径中的 `set` 不作为 RPC method 的推断依据。
4. 确认 `connect_timeout_ms`、`request_timeout_ms`。请求超时覆盖连接、VSOA 握手和业务 RPC，连接超时也约束握手。
5. 目标有认证时，通过对应 `password_env` 指定的环境变量传入密码；容器本身的密码由 `VSOA_PASSWORD` 提供。
6. 最后设置 `enabled=true`。缺少地址、明确 method 或有效超时会导致启动校验失败。

配置中的禁用状态允许服务启动用于探测，但实际下发会返回 `NOT_CONFIGURED`。`/health` 表示修复进程存活，不保证目标微服务已经就绪。

镜像配置只保留网络设备权限，不授予 `/dev/ttyS2`。必须保证 `/var/lib/repair/` 可写；正式部署应将该目录放在持久存储中，并保证同一日志只由一个修复进程使用。不要在替换镜像时丢弃执行日志。

本机可检查配置而不执行任何控制调用：

```sh
GOCACHE=/tmp/go-build go run ./cmd/repair_microservice \
  -config fault-recovery/test_container/fault_repair_microservice/rootfs/etc/repair-services.json \
  -check-config
```

## 已接入与未接入指令

已实现说明第 3 节的 16 条映射和返回解析：13 条电源指令、3 条热控指令。发送的 `payload.param` 是参数 JSON 的字节内容，例如 K50003：

```json
{"hardware_id":26,"value":1}
```

不另发原始指令码或二进制数据。仅 `{"result":0}` 判为接口业务成功；`{"result":-1}` 判为业务失败；缺少 result、返回 1、空响应及其他格式均不判成功。

以下 13 条保留目录条目，返回 `NOT_IMPLEMENTED`，不执行部分动作或推测参数：

- 部分对应：K50032、K50164、K53029。
- 通信参数待确认：K52519、K55501、K55502、K50502、K50504。
- 接口缺失：K50166、K50175、K50165、K500038、K500037。

组合计划仍由原恢复模块执行：`CTRL_WAIT_*`、`CTRL_RECHECK_*`、`CTRL_VERIFY_*` 不发往本容器。设备断电间隔、断电回读和启动确认要求必须先按接口说明补齐；本镜像没有新增未经确认的自动重启组合或非本星措施。

`metrics` 仅为兼容旧请求保留并记入日志，不作为已实现的容器放行策略。实际动作前提由现有恢复逻辑、部署配置和目标微服务保障；不能认为传入任意指标就会自动执行原串口镜像的策略检查。

## 上游接口和结果语义

保留 VSOA GET `/health`、GET `/v1/commands`、SET `/v1/dispatch`。写操作必须带稳定的 `request_id`：

```json
{
  "command_name":"K50003",
  "send":true,
  "request_id":"一次故障处置中这一步的唯一ID",
  "trace_id":"故障跟踪ID",
  "plan_id":"RP-015",
  "target_id":"目标组件",
  "step":0,
  "metrics":{}
}
```

新版恢复客户端自动生成 ID；同一步重试复用 ID，不同步骤和故障事件使用不同 ID。独立调用方也必须遵守此约定；新的 ID 表示新的操作。

成功响应的主要字段：

```json
{
  "ok":true,
  "retryable":false,
  "data":{
    "executor":"microservice",
    "decision":{"allow":true,"reason":"target service configured"},
    "transport_status":"REPLIED",
    "execution_status":"SUCCEEDED",
    "effect_status":"UNCONFIRMED",
    "business_reply":{"result":0}
  }
}
```

实际响应还包含指令映射、原始请求、目标地址、RPC method、实际参数和开始/结束时间。新响应不伪造串口 `sent`、`bytes`，因此必须配套部署新版主程序。

`SUCCEEDED` 只说明微服务业务接口返回成功，`effect_status` 始终为 `UNCONFIRMED`。主程序仍负责后续遥测复检；没有恢复确认步骤的微服务计划记录为 `UNCONFIRMED / DISPATCHED_AWAITING_TELEMETRY`，不会仅凭即时应答把恢复状态设为健康。现有串口响应规则保持兼容。

## 去重、超时和重启

控制调用在容器内串行执行；上游同一计划的等待和复检保持原顺序。此串行仅覆盖单条调用，多个独立编排器仍不得交错控制同一设备的组合流程。

每次调用先持久化执行意图，收到结果后再持久化最终记录，记录不含密码：

- 同一 ID 的已完成请求返回原结果，不再调用目标；更换指令或路由后重用 ID 返回 `REQUEST_ID_CONFLICT`。
- 确定尚未开始业务请求的连接失败可重试。
- 业务失败、未适配指令和配置缺失不自动重试。
- RPC 已发出但未收到可信结果时返回 `RESULT_UNKNOWN`，禁止自动重发。
- 进程重启后，只有意图而无最终记录的请求保持“结果未知”，需核对实际状态后再决定处置。
- 日志写入/同步失败时停止下发；损坏或不完整的日志阻止启动，避免丢失去重依据。
- `max_requests` 限制保留的唯一操作数。达到上限后拒绝新操作；不自动淘汰去重记录。重试记录会继续占用磁盘，需监测日志空间，核对所有未决操作后再安排归档。

日志可查询原始调用和结果，但本服务未提供远端硬件最终执行结果查询协议，也不承诺跨服务“恰好一次”执行。

## 探测与验证

先用已支持的指令进行不执行探测（探测器原默认 K50032 在新镜像中属于未适配指令）：

```sh
./repair-container-probe-sylixos -addr 修复容器IP:4552 -command K50003 -send=false
```

预期返回 `execution_status=DRY_RUN`，不连接目标服务、不写控制接口。部署未补齐时 `decision.allow=false`。

确认允许实际动作后，可带唯一 ID 测试：

```sh
./repair-container-probe-sylixos -addr 修复容器IP:4552 \
  -command K50003 -send=true -request-id 本次操作唯一ID
```

探测工具打印原始返回，退出码不能替代检查 `ok`、`error_code`、`execution_status` 和 `effect_status`。重复测试同一操作应复用 ID，想执行另一操作才使用新 ID。

主机测试覆盖 16 条映射、13 条未适配指令、业务失败/异常响应、请求去重、重启后未决意图、日志损坏、认证参数、VSOA framing、握手及 RPC 超时、客户端兼容和重试分类：

```sh
go test ./cmd/... ./pkg/... ./fault-recovery/...
go test ./fault-diagnosis/... ./health-monitor/...
```

板上仍需验证实际服务 RPC method、认证与响应格式、16 条映射对应的真实设备、持久存储同步行为、遥测闭环，以及长期运行和内存压力。
