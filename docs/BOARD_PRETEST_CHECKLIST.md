# 上板前待确认事项与配置检查清单

本清单用于两种输入方式的板卡实测：板方提供真实遥测，或使用项目仿真遥测。两种方式均以目标串口接收端收到指定完整指令帧作为输出验收依据。

测试链路：真实数据／仿真数据 → 健康监测 → 故障诊断 → 修复计划 → 修复容器 → 板卡串口 → 接收端抓包。

下文当前值来自仓库代码和配置，不代表板端实际值。每项填写实际值及确认人后再勾选；不适用项填写原因。密码只记录配置是否一致，不在本文填写明文。

## 1. 本次测试基本信息

| 项目 | 填写内容 |
| --- | --- |
| 测试日期、负责人 | 待填写 |
| 板卡型号、编号 | 待填写 |
| 系统版本、CPU 架构 | 待填写 |
| 软件提交号、构建工具链版本、部署包校验值 | 待填写 |
| 输入方式：真实数据／仿真数据 | 待填写 |
| 安装目录、日志目录 | 待填写 |
| 板方接口联系人、串口协议确认人 | 待填写 |
| 测试接收端：电脑／实际设备／分析仪 | 待填写 |

## 2. 向板方确认的信息

| 完成 | 项目 | 必须确认的内容 | 实际值／结论、确认人 |
| --- | --- | --- | --- |
| [ ] | 板卡环境 | 是否为 SylixOS ARM64，系统版本、运行库版本 | 待填写 |
| [ ] | 部署方式 | 上传方式、安装目录、执行权限、容器启动方式 | 待填写 |
| [ ] | 数据来源 | 真实数据或仿真数据，真实数据何时可用 | 待填写 |
| [ ] | 数据接口 | 协议、IP、端口、订阅 URL／调用方法、认证方式、实际数据样例 | 待填写 |
| [ ] | 指标定义 | 组件标识、字段名、类型、单位、正常范围、异常条件 | 待填写 |
| [ ] | 数据时序 | 采样周期、时间戳单位及含义、缺失值、断流和积压旧数据的处理方式 | 待填写 |
| [ ] | 故障注入 | 真实数据模式下如何可控地触发异常及恢复 | 待填写 |
| [ ] | 物理端口 | 连接器编号与板端 `/dev/ttyS*` 的对应关系 | 待填写 |
| [ ] | 电气接口 | RS422／RS485／RS232、引脚定义及接线要求 | 待填写 |
| [ ] | 串口参数 | 波特率、数据位、停止位、校验位、流控 | 待填写 |
| [ ] | 指令协议 | 指令编号、完整帧、长度、帧头帧尾、校验规则、顺序和间隔 | 待填写 |
| [ ] | 指令语义 | 指令对应设备及动作；尤其核实 K51005／K51006 当前暂定的全部星敏开／关语义 | 待填写 |
| [ ] | 应答规则 | 是否有设备应答，应答格式、超时及关联方式 | 待填写 |
| [ ] | 端口路由 | 全部指令走同一串口，或不同指令分别走指定串口 | 待填写 |
| [ ] | 验收标准 | 预期帧、次数、时限、记录格式及通过条件 | 待填写 |

真实遥测字段需求可同时参考 [数据中心遥测需求](DATA_CENTER_TELEMETRY_REQUIREMENTS.md)。

## 3. 输出链路配置

主要文件：

- [修复容器配置](../fault-recovery/test_container/fault_repair/config.json)
- [修复容器发送代码](../fault-recovery/test_container/fault_repair/rootfs/apps/main.py)
- [恢复模块 VSOA 客户端](../fault-recovery/pkg/recovery/container_client.go)

| 完成 | 配置项／位置 | 当前值或行为 | 上板前处理 | 实际值／结论 |
| --- | --- | --- | --- | --- |
| [ ] | 容器环境变量 `RS422_PORT` | `/dev/ttyS2` | 改为目标设备路径，核对物理端口 | 待填写 |
| [ ] | 容器 `sylixos.devices` | `/dev/ttyS2`，权限 `rw` | 与输出路径一致，确认容器内可访问 | 待填写 |
| [ ] | 容器 `VSOA_ADDR` | 配置文件为 `0.0.0.0:4551` | 确认监听地址、端口及网络可达性 | 待填写 |
| [ ] | 客户端 `FR_REPAIR_CONTAINER_ADDR`／运行器 `-repair-addr` | 默认 `127.0.0.1:4551` | 指向容器实际可达地址 | 待填写 |
| [ ] | `VSOA_PASSWORD`、`FR_REPAIR_CONTAINER_PASSWORD` | 默认空 | 启用认证时保证两端一致 | 待填写 |
| [ ] | `FR_REPAIR_CONTAINER_TIMEOUT_MS` | 默认 10000 毫秒 | 根据板端 RPC 响应时间调整 | 待填写 |
| [ ] | 串口初始化 | 当前 Python 写函数不设置波特率等参数 | 在板端初始化，或补充初始化代码，并记录具体方式 | 待填写 |
| [ ] | `RAW_COMMAND_TABLE`、`PROTOCOL_HEADER`、`PROTOCOL_TAIL` | 使用仓库内定义 | 按板方确认的协议核对指令载荷及完整帧 | 待填写 |
| [ ] | 多串口路由 | 当前容器使用单个 `RS422_PORT` | 如需按指令选择端口，补充配置和实现 | 待填写 |

直接启动 Python 且未设置环境变量时，默认监听 `0.0.0.0:3001`；使用当前容器配置时监听 `0.0.0.0:4551`。必须按实际启动方式统一地址。容器与客户端不共享网络环境时，不应直接假定 `127.0.0.1` 可达。

## 4. 输入链路配置

| 完成 | 项目 | 真实数据输入 | 仿真数据输入 | 实际值／结论 |
| --- | --- | --- | --- | --- |
| [ ] | 启动入口 | 直接启动集成程序 | 使用 `board-fault-runner-sylixos` | 待填写 |
| [ ] | 数据地址 | `-hardware-pubsub-addr` 指向真实服务 | 运行器 `-pubsub-addr`，默认 `127.0.0.1:6551` | 待填写 |
| [ ] | 订阅路径 | `-hardware-pubsub-url` 按提供方配置 | 运行器 `-pubsub-url` 与发布器一致 | 待填写 |
| [ ] | 数据源认证 | 集成程序 `-hardware-pubsub-password` | 核对仿真发布器及订阅端是否支持并启用认证 | 待填写 |
| [ ] | 数据格式 | 映射到 `component`、`timestamp`、`values`，协议或格式不同时实现适配 | 使用已有场景数据 | 待填写 |
| [ ] | 仿真修复反馈 | 设置 `-sim-repair-feedback=false` | 按场景需要使用仿真反馈 | 待填写 |
| [ ] | 采样周期 | 核对真实采样周期 | `-sampling-config ./docs/sampling.md` | 待填写 |
| [ ] | 测试场景 | 确定故障注入方式与预期结果 | 选择 `s-001`～`s-010`，首次建议 `-runs 1` | 待填写 |

集成程序的 VSOA 输入默认地址为 `127.0.0.1:3002`，默认 URL 为 `/hardware/metrics`；场景运行器默认使用 `127.0.0.1:6551`。建议显式填写地址，避免混用默认值。

场景运行器会自动启动仿真发布器。真实数据模式应使用集成程序配置真实数据源。仿真反馈只用于驱动测试状态，不证明硬件实际恢复。

## 5. 诊断、修复与时间配置

| 完成 | 配置项 | 上板前核对内容 | 实际值／结论 |
| --- | --- | --- | --- |
| [ ] | 板端 `thresholds.json`、`HM_THRESHOLD_CONFIG` | 阈值、单位、启用条件及实际加载路径；运行器可用 `-threshold-config` 指定 | 待填写 |
| [ ] | 集成程序 `-diagnosis-config` | 故障树配置与测试对象一致 | 待填写 |
| [ ] | 集成程序 `-recovery-plan-config` | 计划 ID、指令编号、执行顺序、重试及等待时间 | 待填写 |
| [ ] | 计划 `timeout_ms` | 覆盖指令执行、固定等待和遥测复检 | 待填写 |
| [ ] | `RecoveryServiceConfig.FreshRecheckTimeout` | 默认 5 秒；按实际采样周期设置复检等待上限 | 待填写 |
| [ ] | `RecoveryServiceConfig.FreshRecheckInterval` | 默认 100 毫秒；确认轮询间隔 | 待填写 |
| [ ] | `-timeout` | 整轮时间足够，分钟级采样场景需更长等待 | 待填写 |
| [ ] | `-recovery-drain-timeout` | 自动退出前留足修复执行时间 | 待填写 |
| [ ] | `-exit-after-diagnoses` | 按场景决定退出条件；持续观测可设为 `0`，并同时配置整体超时 | 待填写 |
| [ ] | `-plan-only` | 验证真实串口输出时不启用，此模式不执行发送 | 待填写 |

复检字段是恢复服务配置字段，必须核实当前启动入口如何赋值和加载，不能假定修改任意 JSON 即可生效。检查启动日志或代码中的实际配置路径。

涉及复检的计划需要分别准备新遥测正常、持续异常、相关遥测缺失及仅无关遥测更新的测试。对于需要设备状态反馈才能继续的计划，仅收到串口指令并不足以驱动其后续步骤。

## 6. 部署准备

在板卡安装目录逐条设置执行权限。当前实测板端 `chmod` 要求八进制模式，`chmod +x` 会报 `newmode error`，应使用 `755`：

```sh
cd /apps/fault_tolerance
chmod 755 board-fault-runner-sylixos
chmod 755 board-hardware-pubsub-sylixos
chmod 755 integration-health-diagnosis-pubsub-sylixos
chmod 755 repair-container-probe-sylixos
ls -l /apps/fault_tolerance
```

- [ ] 使用 Go 1.25.0 及支持 `GOOS=sylixos` 的工具链构建 ARM64 产物，记录具体工具链版本。
- [ ] 核对板端运行库。现有部署文档列出 `libfastlock.so`、`libvpmpdm.so`，同时检查其依赖。
- [ ] 运行 `scripts/build_board_test.sh`，准备集成程序、仿真发布器、运行器和修复容器探测工具。
- [ ] 单独准备修复容器、Python 和 VSOA 依赖；当前构建脚本不打包该容器。
- [ ] 核对部署包内阈值、故障树、修复计划及采样周期配置与本次测试版本一致。
- [ ] 默认安装目录为 `/apps/fault_tolerance`，非默认目录设置运行器 `-app-dir`。
- [ ] 核对可执行权限、配置路径、日志目录写权限及存储空间。
- [ ] 检查端口无旧发布器或旧服务占用，记录本次进程及启动命令。
- [ ] 执行主机回归并记录结果；主机验证不能代替板端验收。
- [ ] 将本清单和已确认的协议表另行复制到板上测试资料中；当前构建脚本未自动复制本清单。

主机回归命令：

```sh
go test ./cmd/... ./pkg/... ./fault-recovery/...
go test ./fault-diagnosis/...
go test ./health-monitor/...
go build ./cmd/...
go run ./cmd/board_hardware_pubsub -list
```

## 7. 串口接收与验收准备

- [ ] 准备与电气接口匹配的转换器、线缆和接收电脑，或用于实际链路监听的串口分析仪。
- [ ] 按设备手册确认发送对与接收对接线，以及物理端口对应关系。
- [ ] 接收端通信参数与板端一致，记录参数截图或配置文件。
- [ ] 接收工具保存 HEX 原始字节和时间戳，不以文本显示替代二进制比较。
- [ ] 预期完整帧依据板方确认的协议表生成，不能仅以发送程序自身输出作为正确性依据。
- [ ] 自动验帧时按协议重组字节流，支持分次读入一帧或一次读入多帧。
- [ ] 判定端口、完整帧、顺序、次数、接收时限；重试次数按实际计划要求核对。
- [ ] 保留输入、诊断、修复执行及接收端原始记录，并关联到同一轮测试。

当前恢复客户端检查容器返回的 `sent` 和 `bytes`，这不证明接收端收到正确完整帧。已有 `repair-container-probe-sylixos` 用于发送探测；接收端自动采集、分帧、比较和报告工具仍需另行准备。电脑代替实际设备接收时，结果只证明测试接收端收到。

建议先用探测工具验证一条协议已确认的指令，再运行仿真完整链路，最后切换真实数据。探测工具默认不发送，实际写串口需显式加 `-send`；测试前先启动接收记录。

用例记录表可按场景复制填写：

| 用例／轮次 | 输入变化 | 预期故障树／计划 | 预期物理端口 | 预期完整帧及顺序 | 预期次数／时限 | 实际结果及日志位置 | 通过／失败 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 待填写 | 待填写 | 待填写 | 待填写 | 待填写 | 待填写 | 待填写 | 待填写 |

除目标故障场景外，覆盖正常输入无误发、持续异常无非预期重复发送，以及恢复后再次异常可重新触发。

## 8. 在板卡上查看参数的方法

以下命令在板端终端执行，安装目录以 `/apps/fault_tolerance` 为例。先运行 `help` 核对当前镜像支持的命令；不同 SylixOS 镜像和容器可能裁剪工具或限制命令权限。命令不存在时记录缺项，不直接套用 Linux 的 `/proc` 路径、`systemctl` 或命令参数。

区分三个位置：宿主板卡终端用于查看系统和物理设备；修复容器终端用于查看容器内设备和依赖；集成程序的启动终端用于查看客户端环境变量。配置文件是预期配置，当前终端变量是该终端的环境，运行中进程实际配置需结合其启动命令和日志确认。

### 8.1 系统、网络和运行环境

#### 板卡信息快速查询

在**宿主板卡终端**先执行 `help` 和 `ls /proc`，确认命令及节点存在，再逐条执行下面的查询。建议在电脑终端开启会话记录，保存命令、输出和查询时间；不支持的条目记录错误并按下表处理。

```sh
help
uname -a
ls /proc
cat /proc/version
cat /proc/cpuinfo
free
mems
df
showmount
ifconfig
netstat -a
ps
devs
drvs
modules
date
```

| 命令 | 可以查看的信息 | 应记录的内容／不可用时的处理 |
| --- | --- | --- |
| `help` | 当前 Shell 可用命令 | 可用时通过 `help free`、`help df` 等查看具体命令用法 |
| `uname -a` | 系统标识、版本和机器架构，取决于工具实现 | 若未提供该工具或不支持选项，查看 `/proc/version`、CPU 信息及系统启动输出 |
| `ls /proc` | 本机实际提供的 PROC 节点 | 后续只读取实际存在的节点，不假定镜像包含全部节点 |
| `cat /proc/version` | 内核版本；内容可包含 BSP 版本、构建时间和内核编译器信息 | 完整保存输出；其中编译器版本不是本项目 Go 工具链版本 |
| `cat /proc/cpuinfo` | 镜像所提供的 CPU 信息 | 按实际字段记录型号、架构、核数等；未输出的字段向板方确认，不能由 CPU 型号推断完整板卡型号 |
| `free` | 当前系统内存信息；支持虚拟内存时还包括相应物理内存信息 | 记录物理内存总量、可用量及堆使用情况，以实际字段为准 |
| `mems` | 系统堆及内核堆使用情况 | 记录 `TOTAL`、`USED`、`MAX USED`；堆总量不等于板卡全部 RAM 容量 |
| `df` | 已挂载卷容量、空闲空间、只读标记和文件系统类型 | 确认安装目录和日志目录所在卷；可在安装目录执行 `df .` 查看当前目录对应信息 |
| `showmount` | 当前挂载情况 | 核对安装目录是否依赖外部或网络挂载；不可用时先保存 `df` 输出 |
| `ifconfig` | 网络接口及地址信息 | 保存 IP、掩码及输出中提供的 MAC；不能用 MAC 代替板卡出厂序列号 |
| `netstat -a` | 网络监听及连接 | 核对遥测和修复服务端口 |
| `ps` | 当前进程 | 保存测试前进程状态，识别遗留测试程序 |
| `devs`、`drvs` | 已注册设备及驱动信息（命令可用时） | 保存串口相关条目；不可用时用 `ls -l /dev` 查看可见设备，并向板方核对驱动 |
| `modules` | 已加载模块信息 | 保存相关模块名称，版本以输出或发布资料为准 |
| `date` | 当前系统时间 | 与接收电脑时间比较并记录偏差，便于关联日志；这里只查询，不设置时间 |

内核及 BSP 版本查询依据 [SylixOS `/proc/version` 说明](https://docs.acoinfo.com/sylixos/sysusage/detailed_explanation_of_proc_directory/procversion.html)；内存查询依据 [free](https://docs.acoinfo.com/sylixos/shell/memory_management/free.html) 和 [mems](https://docs.acoinfo.com/sylixos/shell/memory_management/mems.html)；卷信息查询依据 [df](https://docs.acoinfo.com/sylixos/shell/file_system/df.html)。这些是 SylixOS 的查询入口，是否可用仍以板端镜像裁剪情况为准。

如果版本文件不可用，还可在支持变量展开的终端查看 BSP 初始化的版本相关环境变量：

```sh
echo "$SYSTEM"
echo "$VERSION"
```

这两个变量仅作为辅助信息，可能为空或被覆盖，含义参考 [SylixOS BSP 系统环境说明](https://docs.acoinfo.com/sylixos/drv/board_support_package/board_support_packaging_function.html)。

板卡商品型号、硬件修订号、出厂序列号、具体 SoC 型号及物理接口映射不一定有统一 Shell 查询命令。优先核对铭牌、板卡手册、已有启动日志和 BSP 发布说明；若板方提供 EEPROM 或板卡管理查询工具，记录其准确命令与输出。不要假定 `uname` 能返回这些信息，也无需为获取启动信息中断当前测试或重启板卡。

#### 项目运行环境补充检查

| 查看内容 | 命令／方法 | 如何判断 |
| --- | --- | --- |
| 可用命令 | `help` | 确认下列工具存在，具体选项以板端帮助为准 |
| 系统版本、架构 | `uname -a`（工具支持时）；不支持时查看 `uname` 帮助和系统启动信息 | 记录系统版本及架构，并与构建目标核对；板卡具体型号仍需铭牌或板方资料 |
| IP、掩码、网络接口 | `ifconfig` | 分别在宿主与容器查看，确认客户端访问地址所属的网络环境 |
| 监听及连接 | `netstat -a`；仅查看 TCP 可用 `netstat -t` | 检查修复服务 `4551` 和本次遥测端口；监听存在不等于服务协议及认证正确 |
| 运行进程 | `ps` | 检查集成程序、仿真发布器和容器服务是否运行；端口归属需结合启动日志，不能仅凭端口号推断 |
| 当前目录和部署文件 | `pwd`、`ls -l /apps/fault_tolerance` | 确认目录、二进制及配置文件存在，核对执行权限 |
| Python | 在修复容器内执行 `python3 --version` | 与容器代码和依赖要求核对 |
| VSOA Python 模块 | 在修复容器内执行 `python3 -c 'import vsoa; print(vsoa.__file__)'` | 确认可导入，并记录实际模块位置；导入成功不代替 RPC 验证 |
| 动态库文件 | `ls -l /lib`、`ls -l /usr/lib`，以及实际 `LD_LIBRARY_PATH` 指向的目录 | 查找所需库；文件存在不能证明版本或依赖兼容，还需检查启动报错 |
| 已加载模块 | `modules`（板端支持时） | 辅助记录加载状态，不能替代完整动态依赖检查 |

`ifconfig` 无参数查看全部接口，`netstat` 查看监听和连接的方法依据 [SylixOS 官方网络工具说明](https://docs.acoinfo.com/sylixos/app/network_communication/network_tools.html)。

使用 ECS 时，按板方给定的容器 ID 执行 `ecs attach <容器ID>` 进入容器，再执行设备、环境和网络检查；具体终端接入方式参考 [ECS 官方启动说明](https://docs.acoinfo.com/sylixos/ecs/operator/start.html)。不要将占位符原样执行，也不要为查看参数重新创建或启动一个重复容器。

板卡未安装 `ldd`、`file`、`sha256sum` 等工具时，在开发机使用匹配工具链检查二进制架构和依赖，并保存构建版本及校验清单。若板端提供 `sha256sum`，可在部署目录执行 `sha256sum -c SHA256SUMS`，前提是已随包提供与当前文件一致的清单。

### 8.2 串口设备、通信参数和接线

先在宿主板卡查看设备目录，再在修复容器内查看同一目标路径：

```sh
ls -l /dev
ls -l /dev/ttyS2
```

将 `/dev/ttyS2` 替换为本次目标路径。宿主存在而容器内不存在时，检查实际部署容器的 `config.json` 中 `sylixos.devices` 及访问权限。目录项存在只说明设备节点可见，不证明通信参数、驱动或接线正确。

如果板端安装了支持终端查询的 `stty`，且终端支持输入重定向，可查询目标设备：

```sh
stty -a < /dev/ttyS2
```

这是有条件使用的查询示例，不保证当前 SylixOS 镜像自带 `stty`。不要只运行 `stty -a`，否则可能查看到当前登录终端。该查询用法参考 [GNU stty 文档](https://www.gnu.org/software/coreutils/manual/html_node/stty-invocation.html)，具体可用参数及显示格式以板端实现为准。

| 查询输出项（支持时） | 应记录的内容 |
| --- | --- |
| `speed` 或输入／输出速度 | 波特率，例如 `115200`；示例值不是项目要求 |
| `cs5`／`cs6`／`cs7`／`cs8` | 数据位数 |
| `parenb`、`parodd` | 常规奇偶校验：`-parenb` 为无校验；启用后结合奇偶位判断；特殊校验需另外核实 |
| `cstopb` | 常见配置中 `-cstopb` 为一位停止位，`cstopb` 为两位；特殊数据位组合需按驱动说明确认 |
| `ixon`、`ixoff` | 软件流控是否启用 |
| `crtscts` 或驱动对应选项 | 硬件流控是否启用；未显示不能直接推断为关闭 |
| `opost`、`onlcr`、`icanon`、`echo` | 记录输出处理和终端模式，核对是否适合二进制协议 |

没有 `stty` 时，请板方提供串口驱动查询工具，或使用匹配 SylixOS SDK 构建查询程序，通过驱动支持的 `tcgetattr`／查询接口读取速度、数据位、校验、停止位和流控。查询工具需另行准备，现有修复容器探测工具不查询这些参数。若驱动不支持标准接口，以 BSP 的查询方法为准；不要通过写入一组参数来代替读取当前状态。

应在业务完成串口初始化后、正式发送前记录参数。仅检查启动脚本不能证明驱动当前设置，其他程序也可能随后改变设置。

以下信息无法仅从 `/dev/ttyS2` 名称或 `stty` 结果得出，须在记录表中附确认来源：

- 物理连接器编号、引脚定义：查板卡手册、接线图及 BSP 端口映射。
- RS422／RS485／RS232 电气类型及可切换模式：查板卡硬件配置、跳线或板方专用工具。
- 目标接收端是否收到数据：接收端抓包；读取板端同一串口通常读取的是接收方向，不能用 `cat /dev/ttyS2` 证明该口发送了什么。

### 8.3 修复容器与客户端配置

在修复容器的启动环境中查看非密码变量：

```sh
echo "$RS422_PORT"
echo "$VSOA_ADDR"
echo "$VSOA_NAME"
echo "$LD_LIBRARY_PATH"
```

在运行集成程序或场景运行器的启动终端查看：

```sh
echo "$FR_REPAIR_CONTAINER_ADDR"
echo "$FR_REPAIR_CONTAINER_TIMEOUT_MS"
echo "$HM_THRESHOLD_CONFIG"
echo "$PUBSUB_ADDR"
echo "$PUBSUB_URL"
```

空输出可能表示变量未设置，也可能为空值；需要按当前程序的默认值规则判断。新进入容器的终端也不一定完整复现服务进程的环境。结合实际容器 `config.json` 的 `process.env`、启动脚本和服务启动日志核对，不以当前 shell 的 `echo` 作为运行进程配置的唯一证据。认证变量仅核对是否配置及两端是否一致，不将明文密码贴入记录。

现有 Python 服务启动日志会打印监听地址、串口路径、Python 版本和 VSOA 模块位置。以实际部署的容器目录为准查看 `config.json`；容器内运行代码路径为 `/apps/main.py`，不要假定源码仓库路径也存在于板上。

可使用已有探测工具查询服务与命令表，并生成一条候选帧，保持不发送：

```sh
cd /apps/fault_tolerance
./repair-container-probe-sylixos -addr 127.0.0.1:4551 -command K50032 -send=false
```

地址和指令按本次配置替换；启用密码时由启动环境提供 `FR_REPAIR_CONTAINER_PASSWORD`。工具会请求 `/health`、`/v1/commands` 和 `/v1/dispatch`，最后一个请求显式不写串口。检查返回的 `ok`、`decision`、`port`、`frame_hex`、`sent`、`bytes`；此模式预期 `sent=false`、`bytes=0`。该工具退出码不能代替业务字段检查，此步骤也不能证明串口可写或接收端收到。

### 8.4 输入、阈值、计划及等待参数

查看本次板端二进制实际支持的选项：

```sh
cd /apps/fault_tolerance
./board-fault-runner-sylixos -h
./integration-health-diagnosis-pubsub-sylixos -h
./board-hardware-pubsub-sylixos -h
```

帮助输出用于核对选项及默认值，不是运行中进程的最终参数。保存本次启动命令；集成程序启动日志会打印故障树配置路径、修复计划路径、硬件 PubSub 地址及 URL，并在启用仿真修复反馈时打印反馈地址。

查看默认部署位置的配置文件，若启动时覆盖路径则查看实际路径：

```sh
cat /apps/fault_tolerance/thresholds.json
cat /apps/fault_tolerance/fault-diagnosis/configs/fault_trees_multi_template.json
cat /apps/fault_tolerance/fault-recovery/configs/recovery_plan_mapping_template.json
cat /apps/fault_tolerance/docs/sampling.md
ls -l /apps/fault_tolerance/logs
```

从计划 JSON 核对目标计划的有序指令、`timeout_ms`、重试和等待配置；从启动命令核对 `-timeout`、`-recovery-drain-timeout`、`-exit-after-diagnoses`、`-plan-only` 等开关。文件内容与实际生效配置需结合加载路径核实。

`FreshRecheckTimeout`、`FreshRecheckInterval` 当前不能通过上述 `-h` 直接读取运行值，现有入口也未提供通用的运行配置查询命令。需按该板端二进制对应提交检查恢复服务构造时的赋值及默认值；若验收要求板端直接显示有效值，应补充启动日志或查询接口后重新部署。

仿真采样配置只描述仿真发布周期，不能代表真实数据源周期。真实数据的字段、单位、时间戳语义和采样周期需结合提供方协议及连续原始样本核对；日志接收间隔只能说明到达间隔，不能独立证明设备采样时间。

### 8.5 查看结果记录

| 参数 | 执行位置：宿主／容器／接收电脑 | 查询命令或资料来源 | 查询时间、结果及日志位置 | 是否与要求一致 |
| --- | --- | --- | --- | --- |
| 待填写 | 待填写 | 待填写 | 待填写 | 待填写 |

## 9. 未解决事项交接

| 问题 | 影响的测试 | 负责人 | 预计解决时间 | 处理结果 |
| --- | --- | --- | --- | --- |
| 待填写 | 待填写 | 待填写 | 待填写 | 待填写 |

操作步骤参考 [板上故障闭环测试](BOARD_FAULT_TEST.md)；只检查计划输出时参考 [板上仿真与修复计划输出](BOARD_PLAN_ONLY.md)。勾选完成仅表示准备工作已确认，板端实测结果应另行记录。
