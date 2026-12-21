# 修复服务使用的 VSOA server

此目录来自当前依赖 `github.com/acoinfo/vsoa v1.1.0` 的 `server/`，保留上游包名和许可证。仅修复微服务引用此副本；协议编解码仍使用原依赖。上游没有握手参数校验钩子，因此在本地维护 server 副本，使主机测试、直接运行与板端镜像都采用同一修复。

`server.go` 的 `servInfoHandler` 在启用密码时明确拒绝空认证参数；空参数或非法 JSON 均生成 `StatusPassword` 失败应答，避免原来 `unexpected end of JSON input` 和未正确标记的应答。正确密码、错误密码及未启用密码时的握手语义保持一致。回归测试见 `server_auth_test.go`。
