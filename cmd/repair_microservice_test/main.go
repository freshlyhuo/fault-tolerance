package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"fault-tolerance/fault-recovery/pkg/repairtest"
)

func main() {
	repair := flag.String("repair-addr", "127.0.0.1:4552", "repair test container VSOA address")
	target := flag.String("target-addr", "127.0.0.1:4553", "isolated all-in-one target mock VSOA address")
	repairPassword := flag.String("repair-password", env("FR_REPAIR_CONTAINER_PASSWORD", "repair-test-repair"), "test repair password (or FR_REPAIR_CONTAINER_PASSWORD)")
	targetPassword := flag.String("target-password", env("MOCK_VSOA_PASSWORD", "repair-test-target"), "test mock password (or MOCK_VSOA_PASSWORD)")
	timeout := flag.Duration("rpc-timeout", 5*time.Second, "per RPC timeout")
	wait := flag.Duration("wait-timeout", 10*time.Second, "wait for test services to become ready")
	delay := flag.Int("delay-ms", 1800, "injected delay; must exceed repair-to-target timeout (test profile: 500ms)")
	reportPath := flag.String("report", "repair-microservice-test-report.json", "JSON report output path")
	flag.Parse()
	if *timeout <= 0 || *wait <= 0 || *delay < 1 || *delay > 10000 {
		fmt.Fprintln(os.Stderr, "positive timeouts and delay-ms in 1..10000 are required")
		os.Exit(2)
	}
	report := repairtest.Run(context.Background(), repairtest.Options{
		Repair:  repairtest.Endpoint{Address: *repair, Password: *repairPassword, Timeout: *timeout},
		Target:  repairtest.Endpoint{Address: *target, Password: *targetPassword, Timeout: *timeout},
		DelayMS: *delay, WaitTimeout: *wait,
	})
	passed := 0
	for _, c := range report.Cases {
		status := "PASS"
		if c.Passed {
			passed++
		} else {
			status = "FAIL"
		}
		fmt.Printf("[%s] %s (%d ms) %s\n", status, c.Name, c.DurationMS, c.Error)
	}
	fmt.Printf("%d/%d passed; run=%s\n", passed, len(report.Cases), report.RunID)
	b, err := json.MarshalIndent(report, "", "  ")
	if err == nil {
		err = os.WriteFile(*reportPath, append(b, '\n'), 0600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "write report:", err)
		os.Exit(1)
	}
	fmt.Printf("report: %s\n", *reportPath)
	if !report.Passed {
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
