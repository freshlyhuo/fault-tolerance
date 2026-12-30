package main

import (
	"fmt"
	"time"

	// 引入 Acoinfo VSOA 的真实依赖包
	"github.com/acoinfo/vsoa/protocol"
	"github.com/acoinfo/vsoa/server"
)

// =================================================================
// 📍 【修改点 1】：在这里填入你要测试的 JSON 内容。
// 如果你想传空 JSON，就保持 "{}"。
// 建议后期填入大量假字符（如 {"data":"xxxx..."}）来测试大包性能。
// =================================================================
const customJSONData = `{"TMEZD01095cjb_BatteryVoltage": {
      "value": null,
      "min": 21.0,
      "max": 29.4,
      "unit": "V"
    },
    "TMEZD01096cjb_BusVoltage": {
      "value": null,
      "min": 21.0,
      "max": 29.4,
      "unit": "V"
    },
    "TMEZD01011cjb_CPUVoltage": {
      "value": null,
      "min": 3.1,
      "max": 3.5,
      "unit": "V"
    },
    "TMEZD01100cjb_ThermalRefVoltage": {
      "value": null,
      "min": 4.5,
      "max": 5.5,
      "unit": "V"
    },
    "TMEZD01247_LoadCurrent": {
      "value": null,
      "min": null,
      "max": null,
      "unit": "A"
    },
    "Communication_power_status":null,
    "GNSSA_power_status":null,
    "GNSSB_power_status":null,
    "Gyroscope_power_status":null,
    "MEMS_power_status":null,
    "StarTrackerl_power_status":null,
    "MomentumWheel_power_status":null}`

// =================================================================
// 📍 【修改点 2】：在这里调整“变速器”的档位 (频率，单位：Hz)
// 1   = 每秒1次 (慢速监控)
// 50  = 每秒50次 (中速姿态数据)
// 200 = 每秒200次 (极速报警压测)
// =================================================================
const publishRateHz = 50

// 全局性能统计计数器
var sendCount int64 = 0

// publishFunc：这是 VSOA 框架内部定时器到期时，会自动调用的回调函数。
// VSOA 负责控制频率，我们只负责在这个函数里“填入数据”。
func publishFunc(req, _ *protocol.Message) {
	// 将我们定义的 JSON 字符串转为字节数组，赋值给 Param
	req.Param = []byte(customJSONData)

	// 每次 VSOA 触发发送，计数器 +1
	sendCount++
}

func main() {
	// 1. 初始化 VSOA 服务端选项
	serverOption := server.Option{
		Password: "123456",
		AutoAuth: true,
	}

	// 2. 创建 Server 实例
	s := server.NewServer("Satellite Telemetry Server", serverOption)

	// 3. 计算发布间隔 (这就是你们的变速器)
	// 比如 50Hz，算出来就是 20 Millisecond
	interval := time.Second / time.Duration(publishRateHz)

	// 4. 向 VSOA 注册周期性发布任务
	// 这里的 "/telemetry/test" 是 Topic (主题 URL)
	s.Publish("/telemetry/test", interval, publishFunc)

	// 打印启动信息
	fmt.Printf("🚀 VSOA 遥测服务端已准备启动 (端口: 3001)\n")
	fmt.Printf("⚙️ 当前变速器档位: %d Hz (每隔 %v 发送一次)\n", publishRateHz, interval)
	fmt.Printf("📦 发送的数据内容: %s\n", customJSONData)
	fmt.Printf("--------------------------------------------------\n")

	// 5. 启动一个后台协程，每秒打印一次发送量（绝不在高频 publishFunc 里打印，以免影响 CPU）
	go func() {
		var lastCount int64 = 0
		statTicker := time.NewTicker(1 * time.Second)
		for range statTicker.C {
			current := sendCount
			fmt.Printf("[性能监控] 过去 1 秒内，VSOA 成功打包发布了 %d 次数据\n", current-lastCount)
			lastCount = current
		}
	}()

	// 6. 启动服务，阻塞运行
	// 使用 "0.0.0.0:3001" 允许局域网内其他设备订阅测试
	err := s.Serve("0.0.0.0:6501")
	if err != nil {
		fmt.Printf("VSOA 服务启动失败: %v\n", err)
	}
}
