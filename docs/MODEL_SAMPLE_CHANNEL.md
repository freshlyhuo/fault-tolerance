# 健康检测模型输入 channel

健康检测收到硬件 VSOA 遥测后，将本次实际采样的指标写入独立的 Go channel。
现有监测程序和集成程序使用 `pubsub.NewClient` 时会自动创建这个出口；当前不包含 Python 通信或模型推理。

## 记录格式

channel 的元素类型为 `health-monitor/pkg/models.MetricSample`，序列化后只有四个字段：

```json
{
  "hardware_type": "power",
  "metric": "TMEZD01095cjb_BatteryVoltage",
  "value": 24.5,
  "timestamp": 1792454400000
}
```

- `hardware_type` 使用客户端规范化后的组件名：`power`、`thermal`、`comm`、`momentum_wheel`、`attitude_orbit_control`。
- `metric` 保留上游指标名称，不自动转换为示例中的 `battery_voltage` 等别名。
- `value` 为数值或布尔值。数值字符串转换为数值，布尔字符串转换为布尔值；`null`、无法解析的字符串、非有限数、数组和对象不写入。
- 现有上游 `timestamp` 协议为 Unix **秒**，这里转换为 Unix **毫秒**。缺少上游时间戳时沿用接收时间回填逻辑，精度仍为秒；不会生成不存在的毫秒采样精度。

只有本次发布中存在且有效的指标才会写入。真实的 `0` 和 `false` 会保留，未采样字段不会补零，也不会重复发送历史补齐值。
记录按发布消息的接收顺序写入，同一消息内按组件名、指标名排序；不会对不同消息中的采样时间重新排序。

## Go 接口

```go
client := pubsub.NewClient(pubsub.Option{
    ModelSampleBuffer: 4096, // 可选；默认缓冲 1024 条指标记录
}, dispatcher)

// 在 Start 前取得 channel 并启动消费者，避免启动期间积压。
samples := client.ModelSamples() // <-chan model.MetricSample
go func() {
    for sample := range samples {
        // 在这里积累初始时间窗，之后逐条处理；也可接未来的 Python 转发层。
        // sample 的 Value 为标量，不引用客户端的历史缓存。
        handleSample(sample)
    }
}()

if err := client.Start(ctx); err != nil {
    _ = client.Close()
    return err
}
defer client.Close()
```

上面是接入片段，`dispatcher`、`ctx` 和 `handleSample` 由调用方提供。
`ModelSamples()` 返回只读 channel。应由一个消费者读取；多个消费者会分摊记录，而不是各获得一份副本。

## 缓冲与关闭

- 容量单位是指标记录数，一条 VSOA 发布消息可能产生多条记录。`ModelSampleBuffer <= 0` 时采用默认容量。
- 未接消费者或消费者过慢时，队列满后丢弃新记录，保留已排队记录，不阻塞健康检测和告警链路。
- `client.DroppedModelSamples()` 返回累计丢弃记录数。消费侧组装时间窗时应检查计数，不能将存在丢样的窗口视为完整数据。
- `client.Close()` 关闭 channel，消费者仍可读完已经排队的记录。调用方不得关闭 channel。重复关闭客户端是安全的；关闭后重新采集需创建新客户端。
- 这是实时 FIFO 队列，不是历史数据库。本次提供写入和读取出口；初始窗口需要由消费侧从接入时开始积累。若需要连接后立即获取接入前的历史窗口，还需另行实现历史回放及其与实时流的衔接。

## 验证

```sh
go test ./health-monitor/...
go test -race ./health-monitor/pkg/pubsub
```

回归测试覆盖多组件分流、增量采样、四字段 JSON、值转换与缺失值、时间戳、队列溢出后的告警生成，以及并发写入和关闭。
