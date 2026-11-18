package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"fault-tolerance/pkg/confighub"
	"fault-tolerance/pkg/configsub"
	"fault-tolerance/pkg/configsync"
)

func main() {
	configSubscription := configsub.RegisterFlags(flag.CommandLine)
	addr := flag.String("addr", "127.0.0.1:3001", "统一配置RPC服务监听地址")
	flag.Parse()

	hub := confighub.NewConfigHubServer(*addr)
	if err := hub.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "start config hub failed: %v\n", err)
		os.Exit(1)
	}
	defer hub.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := configsync.StartSubscriptions(ctx, *configSubscription, hub.HandlePublishPayload); err != nil {
		fmt.Fprintf(os.Stderr, "start config subscription failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("config hub started on %s\n", *addr)
	fmt.Println("registered URLs:")
	fmt.Println("- /fault_tolerance/health_monitor/update_config_rpc")
	fmt.Println("- /fault_tolerance/health_monitor/get_status_rpc")
	fmt.Println("- /fault_tolerance/fault_diagnosis/update_config_rpc")
	fmt.Println("- /fault_tolerance/fault_recovery/update_config_rpc")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigCh:
		fmt.Println("shutdown signal received")
	case err := <-hub.Errors():
		fmt.Fprintf(os.Stderr, "config hub exited with error: %v\n", err)
		os.Exit(1)
	}
}
