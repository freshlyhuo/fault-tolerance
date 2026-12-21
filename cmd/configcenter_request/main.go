// configcenter_request exercises the three configuration-center RPC interfaces.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
	"health-monitor/pkg/configrpc"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "", "配置中心地址 host:port")
	password := flag.String("password", "", "VSOA密码")
	operation := flag.String("operation", "check", "check/global/routing")
	timeout := flag.Duration("timeout", 5*time.Second, "RPC超时")
	configID := flag.String("config-id", "0x0F", "配置ID")
	configFile := flag.String("config-file", "", "用于上电一致性检查的本地JSON文件")
	checksum := flag.String("checksum", "", "本地配置CRC16；与config-file二选一")
	itemID := flag.Int("item-id", configrpc.ConfigItemAll, "globalconfig.h中的配置项ID")
	size := flag.Int("size", 0, "与服务端ABI一致的C结构体sizeof")
	id := flag.String("id", "", "安装成功APP的服务ID，例如0x90")
	url := flag.String("url", "", "APP指令接收URL")
	flag.Parse()
	if *addr == "" || *timeout <= 0 {
		return fmt.Errorf("addr is required and timeout must be positive")
	}
	c := configrpc.NewConfigCenterClientWithOptions(*addr, client.Option{Password: *password, ConnectTimeout: *timeout}, protocol.RpcMethodSet)
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	var response any
	switch *operation {
	case "check":
		if (*configFile == "") == (*checksum == "") {
			return fmt.Errorf("specify exactly one of config-file and checksum")
		}
		if *configFile != "" {
			raw, err := os.ReadFile(*configFile)
			if err != nil {
				return err
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, raw); err != nil {
				return err
			}
			*checksum = crc16Hex(compact.Bytes())
		}
		raw, err := c.FetchMicroServiceConfigContext(ctx, configrpc.RecMicroServiceRequest{ConfigID: *configID, Checksum: *checksum})
		if err != nil {
			return err
		}
		if raw == nil {
			response = struct{}{}
		} else {
			response = struct {
				Checksum   string `json:"checksum"`
				ConfigData string `json:"config_data"`
			}{"0x" + crc16Hex(raw), string(raw)}
		}
	case "global":
		raw, err := c.GetGlobalConfigContext(ctx, *itemID, *size)
		if err != nil {
			return err
		}
		// encoding/json encodes []byte as Base64, preserving the binary snapshot.
		response = struct {
			Ret    int    `json:"ret"`
			Length int    `json:"len"`
			Data   []byte `json:"data"`
		}{0, len(raw), raw}
	case "routing":
		if err := c.RegisterRoutingContext(ctx, configrpc.RecRoutingRequest{ID: *id, URL: *url}); err != nil {
			return err
		}
		response = struct {
			OK bool `json:"ok"`
		}{true}
	default:
		return fmt.Errorf("unsupported operation %q", *operation)
	}
	return json.NewEncoder(os.Stdout).Encode(response)
}

func crc16Hex(raw []byte) string {
	crc := uint16(0xffff)
	for _, b := range raw {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return fmt.Sprintf("%04x", crc)
}
