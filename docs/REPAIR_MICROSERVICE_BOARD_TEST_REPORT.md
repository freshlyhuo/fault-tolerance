# 修复微服务镜像板上测试记录

闭环用例记录日期：2026-10-21；启动失败记录日期：2026-11-25。证据来源：用户提供的板端终端输出；本记录未直接访问板卡，也未回收 JSON 报告。

## 执行环境与命令

- 终端：`[root@fault_repair_microservice_test:/root]#`。
- 修复服务地址：`127.0.0.1:4552`。
- 集中模拟目标地址：`127.0.0.1:4553`。
- 运行 ID：`56554a502a2327726f2688fc`。
- 驱动报告输出路径：修复容器内 `/var/lib/repair/test-report.json`。
- 板卡型号、内核版本和部署镜像摘要未在本次输出中提供。

```sh
exec /apps/repair-microservice-test -repair-addr 127.0.0.1:4552 -target-addr 127.0.0.1:4553 -report /var/lib/repair/test-report.json
```

此前直接输入 `/apps/repair-microservice-test ...` 时，Shell 返回 `[sh]command not found.`。在同一容器中改为显式 `exec` 后，程序成功运行，全部用例通过；未据此要求修改镜像或 VSOA 配置。

## 用户提供的测试输出

```text
[PASS] fixture_identity_and_readiness (3 ms)
[PASS] reset_mock_state (1 ms)
[PASS] catalog_16_supported_13_pending (2 ms)
[PASS] reject_wrong_password (2 ms)
[PASS] dispatch_K50003 (16 ms)
[PASS] dispatch_K50004 (12 ms)
[PASS] dispatch_K52002 (11 ms)
[PASS] dispatch_K52130 (12 ms)
[PASS] dispatch_K50001 (11 ms)
[PASS] dispatch_K51001 (12 ms)
[PASS] dispatch_K51002 (14 ms)
[PASS] dispatch_K51003 (14 ms)
[PASS] dispatch_K51004 (14 ms)
[PASS] dispatch_K51005 (18 ms)
[PASS] dispatch_K51006 (14 ms)
[PASS] dispatch_K51007 (14 ms)
[PASS] dispatch_K51008 (14 ms)
[PASS] dispatch_K50011 (15 ms)
[PASS] dispatch_K50132 (14 ms)
[PASS] dispatch_K50005 (18 ms)
[PASS] production_recovery_client (15 ms)
[PASS] dry_run_has_no_target_call (7 ms)
[PASS] unsupported_13_have_no_target_call (29 ms)
[PASS] duplicate_request_has_one_target_call (16 ms)
[PASS] request_id_conflict_has_no_target_call (17 ms)
[PASS] business_failure_not_retried (17 ms)
[PASS] invalid_business_reply_is_unknown (17 ms)
[PASS] timeout_is_unknown_and_not_resent (1829 ms)
[PASS] all_documented_target_interfaces (11 ms)
29/29 passed; run=56554a502a2327726f2688fc
report: /var/lib/repair/test-report.json
```

## 结果与范围

本次板上模拟测试 29/29 通过，覆盖 16 条已适配指令、正式恢复客户端连接、认证、预览不下发、13 条待适配指令拒绝执行、去重、ID 冲突、业务失败、异常响应及超时后不重发。通信与飞轮接口的通过项仍是模拟接口桩，不表示待确认 K 指令已完成适配。

程序已能在当前板卡容器中启动并完成本次测试，修复容器和模拟目标的回环通信可用。测试效果状态仍为 `UNCONFIRMED`，没有据此宣称真实硬件故障已恢复。

后续仍需独立验证真实目标微服务及硬件遥测闭环、容器或板卡重启后的去重日志持久性，以及长时间运行和内存压力。45 位堆适配仍要求堆地址低于 `2^45`，换板卡、内核或工具链后需重新验证。

## 2026-11-25 启动即退出问题

用户提供日志如下，并说明容器启动后停止，无法进入容器执行排查命令：

```text
2000/01/01 00:47:33 read /etc/repair-services.json: function not implemented
environment variables load from /etc/profile fail, error: No such file or directory
```

第一条由配置读取失败触发程序退出，当时尚未进入监听端口阶段。第二条表示 Shell 缺少 profile 文件，不据此推断两者有因果关系。日志时间为板端提供的时间，不视作实际发生日期。

开发机检查发现配置正文存在于已有镜像；Go 1.25.0 SylixOS 工具链的 read/pread 包装在返回 0 时仍会查询 errno，存在 EOF 误判路径。已在局部 overlay 中把此分支限制为负返回值，并在两个镜像模板补充 `/etc/profile`。实际板端是否经过该 EOF 路径尚无直接证据，因此这项修正不记为板端故障已解决。新程序配置读取错误附带 `bytes_read`，启动错误标记具体阶段，便于仅通过容器日志继续定位。

本机验证已通过：抽取实际 overlay 的 read/pread 返回处理代码运行 EOF/非零 errno/真实负返回值回归、配置文件边界测试，以及三模块完整 Go 回归。生产修复镜像、测试修复镜像和模拟目标镜像均已通过 ECSC 重新打包及 manifest、配置、层和文件摘要核对。

新镜像仍待板端重新部署和启动验证；前述 2026-10-21 的 29/29 记录不用于证明本次新镜像已通过实机测试。容器无法进入时，应先替换部署为新 `.tar` 并收集启动日志，保留已有去重日志，不要求在已停止的容器中执行命令。
