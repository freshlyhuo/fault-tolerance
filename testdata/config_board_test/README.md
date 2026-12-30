# 配置更新与上电检查测试样本

这些文件已生成，可直接交给配置中心对接人员或复制到板端，无需在板上运行 Python。
文件基于仓库当前阈值、故障树和修复策略模板；只用于配置更新与上电一致性测试。

| 配置类型 | 文件前缀 | config_id | 精确发布主题 |
| --- | --- | --- | --- |
| 健康阈值 | health | 0x0F | /configCenter/server/fault_tolerance/health_monitor |
| 故障树 | diagnosis | 0x10 | /configCenter/server/fault_tolerance/fault_diagnosis |
| 修复策略 | recovery | 0x11 | /configCenter/server/fault_tolerance/fault_recovery |

## 文件用途

| 文件 | 用法 |
| --- | --- |
| `*-base.json` | 基线配置正文：可放到板端，也可由配置中心导入为该 ID 的初始内容 |
| `*-next.json` | 有效更新正文：交给配置中心作为新内容；具体改动见下表 |
| `*.publication.json` | VSOA 发布负载，放入对应主题的 Param；只有 checksum/config_data 两字段 |
| `*.rpc.json` | 本地 update_config_rpc 的完整请求；包含 module_name/version；不能作为配置中心正文导入 |
| `*-base.response.json`、`*-next.response.json` | 配置中心 rec_microservice 的更新响应，包含 checksum 和字符串形式的 config_data |
| `unchanged.response.empty` | 实际配置中心的校验和一致应答：0 字节正文；RPC 状态必须成功，Param/Data 均为空 |
| `unchanged.response.object.json` | 校验和一致时返回的空 JSON 对象 {}；RPC 状态必须成功 |
| `unchanged.response.json` | 兼容的 JSON 应答示例：compact_config 为 null；不是空应答正文 |
| `manifest.json` | 所有配置 ID、主题、文件、CRC 和本地 RPC 预期状态码 |
| `negative/` | 专门用于验证拒绝更新的错误样本，不作正常启动基线或配置中心正式正文 |

## 正常更新改动

- `health`：蓄电池电压下限由基线值改为 22.0 V。
- `diagnosis`：首棵故障树描述追加 [BOARD-CONFIG-UPDATE]；事件和故障码保持原映射。
- `recovery`：根级 version 和 RP-015.description 改为 BOARD-CONFIG-UPDATE。

故障树和修复策略主要修改可观察的描述/版本字段，用于验证更新和落盘；不以这些修改宣称验证了新的故障路由或硬件动作。

## 错误样本

每个模块都提供以下三类完整发布消息和本地 RPC 请求。先成功应用 next，再发送错误样本，预期保留 next 的活动文件和状态。

| 名称 | 内容 | 本地 RPC 预期 status_code |
| --- | --- | --- |
| bad-checksum | next 正文不变，CRC 故意错误 | 1 |
| invalid-schema | JSON 语法正确，字段类型/必需结构不合法，CRC 正确 | 2 |
| invalid-json | config_data 内的正文语法非法，外层消息 JSON 合法，CRC 正确 | 2 |

PubSub 没有上述 RPC 返回值，应观察更新失败日志和旧配置保持不变。invalid-json 的原始正文保存在 .txt，不能按有效 JSON 导入。

## 交付与使用

1. 将本目录作为配置中心测试材料交给对接人员；导入使用 base/next 正文，发布使用 publication 文件，响应文件仅用于模拟/核对服务端响应。
2. 本目录可以整体上传为 /apps/fault_tolerance/config-test/。板端仅需 base 等配置正文；发布消息可留在配置中心侧，其他文件供调试核对。
3. 测上电不一致：板端活动文件用 base，配置中心保存 next，启动容错程序，预期自动应用 next。
4. 测上电一致：上一步同步后保持双方 next 不变，重启容错程序，预期 RPC 成功且正文为 {} 或 0 字节，不重复应用；同时兼容 compact_config:null 或空字符串字段。不一致则返回 checksum/config_data 两字段。
5. CRC-16/CCITT-FALSE 对正文 UTF-8 字节计算；正文文件是无尾部换行的紧凑 JSON。配置中心导入时若重新编码正文，应重新计算其实际发布内容的 CRC。
6. 阈值落盘后包含本地 _meta，检查活动 CRC 时使用健康配置状态接口，不对包装后的文件重新计算。发布样本不带消息版本，本地显示 UNVERSIONED 属正常行为。

可选的本地 RPC 调试：先启动使用独立活动路径的 configrpc-hub，再从 configrpc-request 复制对应 .rpc.json 内容到 -raw；若只测正常更新，可直接用 -target health/diagnosis/recovery -config-file 对应正文。传错消息类型不会完成预期测试。

重新按当前模板生成：在仓库根目录执行 python3 scripts/prepare_config_board_test.py。默认输出 testdata/config_board_test/；也可用 --output 指定目录。生成器不会连接配置中心、启动板端程序或覆盖正式配置。
