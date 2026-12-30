// Command data_center_query reads one latest-value snapshot without starting monitoring.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"health-monitor/pkg/datacenter"
)

func main() {
	var c datacenter.Client
	flag.StringVar(&c.Address, "addr", datacenter.DefaultAddress, "数据中心 VSOA TCP 地址 host:port")
	flag.StringVar(&c.Password, "password", "", "数据中心 VSOA 密码")
	flag.DurationVar(&c.Timeout, "timeout", 3*time.Second, "连接、握手和查询的总超时")
	key := flag.String("metric-key", "", "精确匹配指标名，留空查询全部指标")
	instance := flag.String("instance", "", "指定指标的实例名，需同时指定 -metric-key")
	flag.Parse()
	if flag.NArg() != 0 || c.Timeout <= 0 || c.Address == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := query(context.Background(), &c, *key, *instance, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "查询失败 %s %s: %v\n", c.Address, datacenter.LatestPath, err)
		os.Exit(1)
	}
}

func query(ctx context.Context, c *datacenter.Client, key, instance string, out io.Writer) error {
	items, err := c.LatestFor(ctx, key, instance)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Count int                 `json:"count"`
		Items []datacenter.Sample `json:"items"`
	}{len(items), items})
}
