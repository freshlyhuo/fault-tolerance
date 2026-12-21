# 配置上板测试：配置更新与上电检查

本次配置验收只包含两项：三类配置的更新，以及启动时与配置中心的一致性检查。上电检查指配置一致性，不是设备供电状态检查。无需运行 global 配置查询或 APP 路由登记；使用完整集成程序的 `-config-only` 模式，不依赖硬件遥测、数据中心采集、修复容器或真实硬件动作。

协议见 [配置中心接口与动态配置订阅](CONFIG_SERVICE_SUBSCRIPTION.md)，总体接口状态见 [接口梳理](REPAIR_CONFIG_INTERFACE_STATUS.md)。本流程需要实际配置中心或由对接方提供的等价 VSOA 测试服务；本仓库不包含配置中心服务端和通用发布命令，不能用本地配置 Hub 冒充配置中心。

## 构建、样本与部署

开发机使用支持 SylixOS 的 Go 1.25.0，在仓库根目录执行：

```sh
sh scripts/build_board_test.sh
```

新包包含 `configcenter-request-sylixos`。已有 12 程序旧包需重新构建；该工具只查询一致性，不负责安装更新。可设置 `GO_BIN` 指定工具链，或用 `BOARD_BUNDLE_DIR=/绝对路径` 将新包输出到另一个目录，避免覆盖现有部署包的配置模板。

三类现成测试样本位于仓库 `testdata/config_board_test/`，无需自行编写或在板端生成。构建时自动复制到部署包的 `config-test/`；完整说明见该目录的 `README.md`，清单和预期结果见 `manifest.json`。

### 不同文件的作用

以下文件名均相对于测试样本目录。`health`、`diagnosis`、`recovery` 分别代表健康阈值、故障树、修复策略；`base` 表示初始基线，`next` 表示准备更新到的新配置。

| 配置正文文件 | 配置 ID | 文件内容与作用 | 使用位置 |
| --- | --- | --- | --- |
| `health-base.json` | `0x0F` | 健康阈值基线，用于准备板端初始阈值 | 复制为板端 `active/thresholds.json`；也可交给配置中心作为初始正文 |
| `health-next.json` | `0x0F` | 有效阈值更新，将蓄电池电压下限改为 `22.0 V` | 交给配置中心作为新正文，检查板端更新后该值是否生效 |
| `diagnosis-base.json` | `0x10` | 故障树基线，保留现有事件和故障码映射 | 复制为板端 `active/fault-trees.json`；也可交给配置中心作为初始正文 |
| `diagnosis-next.json` | `0x10` | 有效故障树更新，在首棵树的描述中追加 `[BOARD-CONFIG-UPDATE]` | 交给配置中心作为新正文，检查板端落盘和引擎更新；不改变故障路由 |
| `recovery-base.json` | `0x11` | 修复策略基线，包含必需的根级 `version` | 复制为板端 `active/recovery-plans.json`；也可交给配置中心作为初始正文 |
| `recovery-next.json` | `0x11` | 有效策略更新，将根级 `version` 和 `RP-015.description` 改为 `BOARD-CONFIG-UPDATE` | 交给配置中心作为新正文，检查板端落盘和策略切换；不增加硬件动作 |

上述六个文件是实际配置内容。下面的文件用于传输、调试或核对，按测试方式选择使用：

| 文件类型与示例 | 内容/作用 | 由谁使用、放在哪里 | 预期结果 |
| --- | --- | --- | --- |
| `*-base.publication.json`、`*-next.publication.json`，例如 `health-next.publication.json` | 发布消息信封，包含 `checksum` 和字符串形式的 `config_data` | 配置中心发布工具使用，将完整文件内容放在对应主题的 VSOA `Param` | 板端订阅处理成功，应用其 `config_data` 中的正文 |
| `*-base.rpc.json`、`*-next.rpc.json`，例如 `health-next.rpc.json` | 本地更新 RPC 完整请求，包含 `module_name`、`version`、`checksum`、`config_data` | 本地 RPC 调试客户端/SDK 使用，发送到对应 `update_config_rpc` 的 `Param` | 返回 `status_code=0`；具体调用方法见下文本地 RPC 检查 |
| `*-base.response.json`、`*-next.response.json`，例如 `health-next.response.json` | 上电不一致时的配置中心响应，包含 checksum 和字符串形式的 config_data | 配置中心维护人员核对返回格式，或由模拟配置中心作为 RPC 响应返回 | 板端验证 CRC 后自动应用正文；这些响应文件不作为板端活动配置加载 |
| `unchanged.response.empty` | 实际上电一致响应正文，文件为 0 字节；RPC 状态成功，Param/Data 均为空 | 配置中心维护人员或模拟服务使用；不是省略整个 RPC 应答 | 板端直接判定一致，跳过更新 |
| `unchanged.response.object.json` | 一致时的空 JSON 对象 `{}`；RPC 状态成功 | 配置中心维护人员或模拟服务使用 | 板端跳过更新 |
| `unchanged.response.json` | 兼容的 JSON 响应示例，内容为 `{"compact_config":null}` | 配置中心维护人员或模拟服务核对兼容形式 | 同样跳过更新，保留当前配置 |
| `manifest.json` | 列出各模块的 ID、主题、文件名、CRC 和本地 RPC 预期状态码 | 开发机、配置中心和板端测试人员核对材料 | 确认没有选错模块、消息类型或预期结果 |
| `SHA256SUMS` | 样本文件的 SHA256 校验清单 | 交付前后核对样本是否完整；与配置协议使用的 CRC16 是两种用途 | 文件传输后内容一致 |
| `README.md` | 样本包的独立使用说明 | 开发机或板端离线阅读 | 无需运行该文件 |

例如 `health-next.json` 是健康阈值正文，`health-next.publication.json` 是用于发布这份正文的消息，`health-next.response.json` 是上电检查返回这份正文的两字段响应。配置中心导入正文时选择 `.json` 正文文件，不能把 `.publication.json`、`.rpc.json` 或 `.response.json` 当成正文导入。

### 错误文件的作用

`negative/` 中每个模块均有下列错误样本。表内 `*` 替换为 `health`、`diagnosis` 或 `recovery`。先成功应用 next，再发送错误样本，检查活动配置是否保持 next。

| 错误样本 | 故意制造的问题 | 使用方法 | 预期结果 |
| --- | --- | --- | --- |
| `*-bad-checksum.publication.json`、`*-bad-checksum.rpc.json` | 正文仍为对应 `*-next.json`，但 CRC 故意错误；不另生成一份正文 | 发布测试选择 `.publication.json`；本地 RPC 测试选择 `.rpc.json` | 拒绝更新；本地 RPC 返回 `status_code=1` |
| `*-invalid-schema.json` 及同名前缀的 `.publication.json`、`.rpc.json` | JSON 语法正确，但字段类型或必需结构错误：阈值的数值字段为字符串，故障树列表为空，修复计划为数组 | `.json` 是错误正文，完整发布/RPC 消息已配好正确 CRC，以便专门测试结构校验 | 拒绝更新；本地 RPC 返回 `status_code=2` |
| `*-invalid-json.txt` 及同名前缀的 `.publication.json`、`.rpc.json` | `.txt` 中的配置正文 JSON 语法错误；消息外层 JSON 合法且正文 CRC 正确 | 发送配套消息，验证正文解析失败处理；`.txt` 不作为正常 JSON 配置加载 | 拒绝更新；本地 RPC 返回 `status_code=2` |

PubSub 没有 `status_code` 应答，应检查更新失败日志，以及活动文件、版本和 CRC 保持不变。错误样本不用于正常启动或配置中心正式配置。

### 板端活动文件与上传范围

`config-test/active/` 下的三个文件由下面的 `cp` 命令创建，是程序实际读取、持久化更新的文件；`*-base.json`、`*-next.json` 是测试输入副本。重复复制 base 会将活动文件恢复为基线，只在测试初始化或准备上电不一致场景时执行。

- 按本文 `-config-only` 流程，板端至少需要三个 `*-base.json`，复制到 `active/` 后由程序使用；配置中心需要对应的正文和发布材料。
- 通过本地 `-config-file` 测更新时，板端还需要待提交的 `*-next.json` 或相应错误正文。使用 SDK 发送完整请求时，选择对应 `.rpc.json`。
- 发布消息和上电响应示例可保留在配置中心侧，板端业务程序不会自动扫描、发送或加载这些消息文件。整包上传是为了方便取用，不代表所有文件都要执行或加载。
- 测上电不一致：板端活动文件使用 base，配置中心保存 next，启动后应从 checksum/config_data 两字段响应中校验并应用 next。测上电一致：保持同步后的双方 next 不变并重启，配置中心返回 RPC 成功及 `{}` 或零字节正文，板端跳过更新；同时兼容 `compact_config:null` 和空字符串字段。

将基线/更新正文交给配置中心维护人员即可；对方管理工具若自动生成发布消息及 CRC，可只使用正文。错误样本仅用于专门的拒绝更新测试，不作正常启动基线。已有正式配置也可直接作为基线，不要求先替换为示例配置。

按当前源模板重新生成是可选操作，在开发机执行：

```sh
python3 scripts/prepare_config_board_test.py
```

默认输出 `testdata/config_board_test/`。如要延续先前独立上传目录的方式，可用 `python3 scripts/prepare_config_board_test.py --output build/config_board_test`。
将 `build/board_fault_tolerance/` 下这些文件保持目录结构上传：

```text
integration-health-diagnosis-pubsub-sylixos
```

仅配置测试不需要上传或启动硬件仿真发布器，也不需要 `docs/sampling.md`。如执行下文本地 RPC 或手动一致性查询，再上传 `configrpc-hub-sylixos`、`configrpc-request-sylixos`、`configcenter-request-sylixos`。旧集成二进制可能不认识 `-config-only`，需使用本次重新构建的版本。

上传到板上 `/apps/fault_tolerance/`，并上传部署包内 `config-test/` 为 `/apps/fault_tolerance/config-test/`；若已执行独立目录生成命令，也可上传 `build/config_board_test/` 到该路径。板上准备独立活动文件：

```sh
cd /apps/fault_tolerance
chmod 755 *-sylixos
mkdir logs
mkdir config-test
mkdir config-test/active
cp config-test/health-base.json config-test/active/thresholds.json
cp config-test/diagnosis-base.json config-test/active/fault-trees.json
cp config-test/recovery-base.json config-test/active/recovery-plans.json
HM_THRESHOLD_CONFIG=/apps/fault_tolerance/config-test/active/thresholds.json
FD_FAULT_TREE_CONFIG=/apps/fault_tolerance/config-test/active/fault-trees.json
FR_RECOVERY_PLAN_CONFIG=/apps/fault_tolerance/config-test/active/recovery-plans.json
```



目录已存在时跳过对应的 `mkdir` 命令。SylixOS 原生 Shell 逐条执行 `名称=值` 设置环境变量，不加 `export`。

所有活动路径及父目录须可写；不要让 Hub 和集成程序同时更新同一活动文件。下文配置中心地址 `192.168.1.10:3005` 为示例，替换为实际地址；有认证时业务入口加 `-config-center-password`，一致性查询工具加 `-password`。

| 模块 | config_id | 配置中心精确发布主题 |
| --- | --- | --- |
| health | `0x0F` | `/configCenter/server/fault_tolerance/health_monitor` |
| diagnosis | `0x10` | `/configCenter/server/fault_tolerance/fault_diagnosis` |
| recovery | `0x11` | `/configCenter/server/fault_tolerance/fault_recovery` |

配置中心持有的权威正文应为相应 `*-base.json` 或 `*-next.json`；发布负载则是 `*.publication.json`。两者不能混淆：正文不带消息信封；上电不一致响应使用 checksum/config_data 两字段，将正文放入 config_data 字符串。

一致性比较使用紧凑 JSON 正文的 CRC，配置中心接口没有消息版本号字段。双方都应对同一紧凑正文计算 CRC；样本正文已经紧凑化且无尾部换行。自行准备带缩进的配置时，可在开发机生成紧凑正文后交给配置中心：

```sh
python3 scripts/make_config_center_response.py /path/to/config.json --compact --output /tmp/config.compact.json
python3 scripts/make_config_center_response.py /tmp/config.compact.json --publication --output /tmp/config.publication.json
```

前一文件是可导入的纯正文，后一文件是发布消息。程序在本地 RPC、订阅和启动同步链路中也会紧凑化后计算/校验 CRC；不能用带缩进原文件的 CRC 配合紧凑正文发布。转换保留字符串内空格、字段顺序、数字表示和转义，不通过对象重新序列化。

## 测试一：配置更新

### 实际配置中心订阅链路

1. 使用本样本包时，由配置中心维护人员将三个 ID 保存的配置正文分别设为对应 `*-base.json`，使双方先从相同基线开始。配置中心已有正式配置时，也可用现有配置作为基线，无需替换成样本。具体导入、替换和发布操作使用对接方提供的配置中心工具；本仓库不假定其后台命令或界面。
2. 在设置上面三个活动路径的终端，使用完整集成程序的配置测试模式：

   ```sh
   exec ./integration-health-diagnosis-pubsub-sylixos -config-only -diagnosis-config ./config-test/active/fault-trees.json -recovery-plan-config ./config-test/active/recovery-plans.json -config-center-addr 192.168.1.10:3005 -config-sync=true
   ```

   该模式保留三类配置订阅、上电同步和真实运行时配置处理器，跳过硬件 PubSub、数据中心采集和仿真修复反馈。无需启动遥测发布器，无需额外设置 `-plan-only`、`-exit-after-diagnoses 0` 或 `-timeout 0`。
3. 等三个精确主题均出现 `[配置订阅] 已连接`、`RPC补同步完成`。然后逐个模块将配置中心权威正文替换为对应 `*-next.json`，并在对应主题发布 `*-next.publication.json` 的内容。将 JSON 放在 VSOA `Param`，不要将发布消息发往 `update_config_rpc`。
4. 每个模块均应出现 `[配置订阅] 更新成功 module=fault_tolerance/... active_version=UNVERSIONED`。`UNVERSIONED` 是程序内部适配标识，接口不传输版本号，一致性以校验和为准；修复配置文件本身仍有必需的根级 `version`。
5. 检查活动文件：阈值的蓄电池最小值为 `22`，故障树首项描述含 `[BOARD-CONFIG-UPDATE]`，修复文件根级 `version` 和 `RP-015.description` 为 `BOARD-CONFIG-UPDATE`。阈值文件会带本地 `_meta`，不能要求其字节与发布正文完全相同。

`-config-only` 的行为如下：

| 项目 | 配置测试模式行为 |
| --- | --- |
| 遥测连接 | 关闭硬件 PubSub 和数据中心采集，即使同时指定 `-enable-data-center` 也以配置测试模式为准 |
| 仿真反馈和修复动作 | 关闭仿真反馈，按计划模式初始化恢复服务；没有遥测输入，不触发修复 |
| 诊断数量 | 不按诊断数量自动退出，也不产生“诊断数量不足”错误 |
| 默认时长 | 持续等待配置，按 Ctrl+C 正常结束；自动取消原默认 30 秒诊断超时 |
| 显式 `-timeout 60s` | 运行到指定时长正常结束，不将没有诊断结果视为失败 |
| 真实配置错误 | 缺失/非法本地配置、配置中心连接或更新失败仍按原规则报告，不能因使用此模式而算作验收通过 |

结束时打印“配置测试模式已结束”，不输出诊断性能统计。是否验收通过，仍依据更新成功日志、文件内容和一致性应答。

集成入口成功处理后：阈值缓存切换，诊断引擎切换，恢复计划注册表替换。只看到远端“发布成功”或本地“已连接”不算更新成功。诊断和修复没有 GET 状态接口，应保留更新成功日志、活动文件和必要的业务观察证据。

更新失败子项仍属于配置更新测试：使用相同合法正文但错误 CRC 发布，必须记录更新失败，保留前一活动文件和运行状态；随后恢复合法发布。CRC 正确但结构非法时也应拒绝，不得覆盖旧配置。不要把业务失败当作正常更新。

### 可选：本地更新 RPC 单独检查

不具备配置中心时，可先检查三条本地更新 RPC；这只能完成本地接口检查，不能代替上面的真实订阅链路和下文上电同步。先停止配置测试进程，在使用同一活动路径环境变量的终端启动独立 Hub；此处不指定配置中心地址，以便单独检查本地 RPC：

```sh
./configrpc-hub-sylixos -addr 127.0.0.1:3001
```

另一个终端运行：

```sh
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target health -version BOARD-UPDATE -config-file ./config-test/health-next.json
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target diagnosis -version BOARD-UPDATE -config-file ./config-test/diagnosis-next.json
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target recovery -version BOARD-UPDATE -config-file ./config-test/recovery-next.json
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target health -version BOARD-BAD-CRC -checksum-mode bad -config-file ./config-test/health-next.json
```

前三条 `response body.status_code` 应为 `0`，第四条为 `1`，且不改变活动文件。解析或格式错误为 `2`。工具退出码 0 只代表 RPC 调用完成，必须检查业务状态码。独立 Hub 没有业务诊断引擎或恢复实例，落盘成功不表示其他进程已刷新配置。

## 测试二：上电一致性检查

上电一致性检查只调用一个 RPC URL：**VSOA RPC SET `/rec_microservice`**，URL 不附加服务名前缀。三类配置共用该 URL，通过 `config_id`（`0x0F`、`0x10`、`0x11`）区分，请求只含 `config_id` 和紧凑正文的 `checksum`。不调用 `get_global_config`、`rec_routing` 或本地 `update_config_rpc`。现有集成程序先完成配置主题订阅，再发起此 RPC；测试本项无需发布配置更新消息。

### 不一致：启动后自动拉取并应用

1. 停止本地 Hub 或配置测试进程；保持配置中心三个权威正文为 `*-next.json`。将三个活动文件重新复制为上面的 `*-base.json`，重新设置活动路径变量。
2. 重新运行测试一中的 `-config-only` 启动命令，保持 `-config-sync=true`；不要发布任何更新消息。
3. 配置中心应收到三个配置 ID 的 RPC SET `/rec_microservice`，请求只含 `config_id`、`checksum`，不含 `server_name/version`。`checksum` 为本地活动正文的 CRC。
4. 配置不一致时返回 `{"checksum":"0x<正文CRC>","config_data":"<完整紧凑配置正文>"}`；客户端校验 CRC 后，程序应出现更新成功及三个 `RPC补同步完成`，三个活动文件变为 next 内容。业务程序使用新配置，不需要再发送发布消息。

恢复策略模板现已提供必需的根级 `version`；旧模板缺此字段时会导致本地 CRC 不可用或远端更新被拒绝，应先更新模板格式，不要以重试代替修正。

### 一致：启动后保留当前配置

不改配置中心和活动文件，再以相同 `-config-only` 参数重启集成程序。配置中心对三个 ID 应返回 RPC 成功及 `{}` 或空正文（Param/Data 长度均为 0）；同时兼容 `{"compact_config":null}`、`{"compact_config":""}`。各主题出现 `RPC补同步完成`，不应产生该次同步对应的“更新成功”，也不应仅因一致性检查切换引擎或替换策略。保留配置中心请求/应答日志，避免把未启用订阅误认为“一致”。

空正文是一个已收到的成功 RPC 应答，不是超时、断线或没有发送应答。新版客户端不会再对成功空正文报 `unexpected end of JSON input`；非空但截断的 JSON、失败状态和 `connection reset by peer` 仍然报告错误，需要继续定位。

默认三类配置独立订阅和重试。若只有 `0x0F` 每 3 秒报错，表示当前失败的是健康阈值同步；另外两类是否成功，应查找各自主题的 `RPC补同步完成`，不能只凭其没有重试日志判定。旧客户端只识别 compact_config，会将实际 checksum/config_data 应答误报为 missing compact_config；新版已识别并验证两字段更新，也接受成功 `{}`。其他缺字段对象仍报告错误，日志的 response_bytes/response_prefix 给出长度及最多 160 字节的应答片段。

当前交付样本 `health-base.json` 的 CRC 为 `8078`；当前程序内置默认阈值的 CRC 为 `b72b`。若板端报告 `b72b`，优先检查本地阈值是否加载成功：`HM_THRESHOLD_CONFIG` 是否在启动程序的同一终端设置，路径是否存在、可读，内容是否可解析，以及是否仍使用旧程序或旧元数据。新版日志会输出实际加载路径、活动版本和 CRC；回退默认时明确输出 `version=DEFAULT checksum=B72B` 及各路径的读取/解析错误。

若配置中心为 `8078`、请求为 `b72b`，双方确实不一致，应返回 checksum/config_data 更新正文；服务端若在该分支返回 `{}`，仍需对接方修正，客户端无法从空对象独立复核远端 CRC。新版可从内置默认值接收并应用有效更新，不需要先手动把 CRC 改成一致。应确认活动路径可写；阈值 `_meta.active_checksum` 保存接收正文的 CRC，不对整个元数据包装文件重新计算。

以上用进程重启触发与上电相同的启动同步路径；若验收要求真实断电上电，还需由板方启动机制设置相同参数、环境和持久路径，冷启动后重复检查。仓库构建包本身不安装板卡自启动任务。

可补测仅格式变化：同一正文只增加缩进/尾部换行，仍按紧凑正文计算 CRC，重复发布或本地 RPC 应被成功接收，但不重复落盘、不切换诊断引擎、不改变内部版本标识。使用带缩进原文直接计算的不同 CRC 则应拒绝，保留旧配置；仅消息版本号变化不作为更新依据。

### 可选：一致性 RPC 独立查询

配置测试进程不提供本地 RPC 监听。先停止该进程，再在同一活动路径下启动本地 Hub，即可读取阈值当前正文 CRC：

```sh
./configrpc-request-sylixos -addr 127.0.0.1:3001 -target health -method get -path /fault_tolerance/health_monitor/get_status_rpc -raw '{}'
```

把返回 `current_checksum` 填入下面 `-checksum`。示例 `ABCD` 必须替换为实际值：

```sh
./configcenter-request-sylixos -addr 192.168.1.10:3005 -operation check -config-id 0x0F -checksum ABCD
./configcenter-request-sylixos -addr 192.168.1.10:3005 -operation check -config-id 0x10 -config-file ./config-test/active/fault-trees.json
./configcenter-request-sylixos -addr 192.168.1.10:3005 -operation check -config-id 0x11 -config-file ./config-test/active/recovery-plans.json
```

配置中心成功空应答或 `{}` 时，查询工具统一显示 `{}`；不一致时显示已验证的 checksum/config_data 两字段 JSON。兼容旧格式响应时也按此格式统一显示。该工具不自动安装返回配置，因此其成功不能代替前两节的业务入口启动同步。阈值本地文件包含 `_meta`，不要对其重新紧凑化计算 CRC 来代替活动正文 CRC。

## 验收记录

| 模块 | 合法更新并落盘 | 错误更新保留旧值 | 上电不一致自动应用 | 上电一致跳过 | 日志及结果 |
| --- | --- | --- | --- | --- | --- |
| 阈值 `0x0F` | 待实测 | 待实测 | 待实测 | 待实测 | 待填写 |
| 故障树 `0x10` | 待实测 | 待实测 | 待实测 | 待实测 | 待填写 |
| 修复策略 `0x11` | 待实测 | 待实测 | 待实测 | 待实测 | 待填写 |

记录板卡/内核、二进制 `SHA256SUMS`、配置中心地址及版本、实际启动命令、各配置 ID 的请求/应答、更新前后文件和日志。CRC 不区分大小写；配置中心请求和发布生成器输出小写，本地状态可输出大写。

本机已有配置路由、CRC、无效配置保留旧值、运行时切换及模拟 VSOA 上电 RPC 的回归；本文不宣称已在真实配置中心或板端完成这两项验收。测试完成后停止测试进程，业务进程按正式配置路径启动，避免继续使用 `config-test/active`。
