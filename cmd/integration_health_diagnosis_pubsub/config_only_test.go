package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

func TestConfigOnlyHelperProcess(t *testing.T) {
	if os.Getenv("FT_CONFIG_ONLY_HELPER") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{os.Args[0]}, os.Args[i+1:]...)
			flag.CommandLine = flag.NewFlagSet("integration", flag.ExitOnError)
			main()
			return
		}
	}
	t.Fatal("missing child arguments")
}

type configOnlyOutput struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *configOnlyOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *configOnlyOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

func configOnlyCommand(t *testing.T, extra ...string) (*exec.Cmd, *configOnlyOutput, map[string]string) {
	t.Helper()
	fixtures, err := filepath.Abs("../../testdata/config_board_test")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	paths := make(map[string]string)
	for _, name := range []string{"health", "diagnosis", "recovery"} {
		raw, err := os.ReadFile(filepath.Join(fixtures, name+"-base.json"))
		if err != nil {
			t.Fatal(err)
		}
		paths[name] = filepath.Join(dir, name+".json")
		if err := os.WriteFile(paths[name], raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	args := []string{"-test.run=^TestConfigOnlyHelperProcess$", "--", "-config-only",
		"-diagnosis-config", paths["diagnosis"], "-recovery-plan-config", paths["recovery"],
		"-hardware-pubsub-addr", "not-a-hardware-address", "-data-center-addr", "not-a-data-center-address",
		"-exit-after-diagnoses", "99"}
	cmd := exec.CommandContext(ctx, os.Args[0], append(args, extra...)...)
	cmd.Env = append(os.Environ(), "FT_CONFIG_ONLY_HELPER=1", "HM_THRESHOLD_CONFIG="+paths["health"],
		"FD_FAULT_TREE_CONFIG="+paths["diagnosis"], "FR_RECOVERY_PLAN_CONFIG="+paths["recovery"],
		"FR_REPAIR_CONTAINER_ADDR=not-a-repair-address")
	output := &configOnlyOutput{}
	cmd.Stdout, cmd.Stderr = output, output
	return cmd, output, paths
}

func assertConfigOnlyOutput(t *testing.T, output string) {
	t.Helper()
	for _, expected := range []string{"运行模式: config-only", "遥测采集: 已关闭", "配置测试模式已结束"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("missing %q in output:\n%s", expected, output)
		}
	}
	for _, unexpected := range []string{"FAIL:", "PubSub客户端失败", "采集失败", "等待硬件指标", "PASS: 已输出", "P-001"} {
		if strings.Contains(output, unexpected) {
			t.Fatalf("unexpected %q in output:\n%s", unexpected, output)
		}
	}
}

func TestConfigOnly_ExplicitDurationNeedsNoTelemetryOrDiagnosis(t *testing.T) {
	for _, dataCenter := range []string{"false", "true"} {
		t.Run("data-center="+dataCenter, func(t *testing.T) {
			cmd, output, _ := configOnlyCommand(t, "-timeout", "80ms", "-enable-data-center="+dataCenter)
			if err := cmd.Run(); err != nil {
				t.Fatalf("config-only failed: %v\n%s", err, output.String())
			}
			assertConfigOnlyOutput(t, output.String())
		})
	}
}

func TestConfigOnly_InvalidConfigurationStillFails(t *testing.T) {
	cmd, output, _ := configOnlyCommand(t, "-diagnosis-config", filepath.Join(t.TempDir(), "missing.json"))
	if err := cmd.Run(); err == nil || !strings.Contains(output.String(), "初始化故障诊断失败") {
		t.Fatalf("invalid configuration was hidden: %v\n%s", err, output.String())
	}
}

func waitConfigOnly(t *testing.T, output *configOnlyOutput, condition func() bool) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !condition() {
		select {
		case <-timer.C:
			t.Fatalf("config-only condition timed out:\n%s", output.String())
		case <-ticker.C:
		}
	}
}

// Exercise the complete executable, real VSOA subscriptions/startup RPCs and
// all three file updates, while every telemetry/repair address is invalid.
func TestConfigOnly_StartupAndPublicationsRemainActive(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		update, missingThreshold bool
	}{
		{"startup-two-field-update", true, false},
		{"default-threshold-then-update", true, true},
		{"unchanged-empty-object-or-body", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) { testConfigOnlyStartupAndPublications(t, tc.update, tc.missingThreshold) })
	}
}

func testConfigOnlyStartupAndPublications(t *testing.T, startupUpdate, missingThreshold bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fixtures, _ := filepath.Abs("../../testdata/config_board_test")
	modules := map[string]string{"0x0F": "health", "0x10": "diagnosis", "0x11": "recovery"}
	var mu sync.Mutex
	subscribers := make(map[string]net.Conn)
	var connections []net.Conn
	var workers sync.WaitGroup
	stopAccept := make(chan struct{})
	go func() {
		defer close(stopAccept)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connections = append(connections, conn)
			mu.Unlock()
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(7 * time.Second))
				reader := bufio.NewReader(conn)
				for {
					req := protocol.NewMessage()
					if err := req.Decode(reader); err != nil {
						return
					}
					res := req.CloneHeader()
					res.SetReply(true)
					switch req.MessageType() {
					case protocol.TypeServInfo:
						(protocol.ServInfoResParam{Info: "config-only-test"}).NewGoodMessage(protocol.ServInfoResAsString, res, 1)
					case protocol.TypeSubscribe:
						mu.Lock()
						subscribers[string(req.URL)] = conn
						mu.Unlock()
					case protocol.TypeRPC:
						var request map[string]string
						if json.Unmarshal(req.Param, &request) != nil || len(request) != 2 || string(req.URL) != "/rec_microservice" || req.MessageRpcMethod() != protocol.RpcMethodSet {
							t.Errorf("unexpected startup request: %s %s", req.URL, req.Param)
							return
						}
						name, ok := modules[request["config_id"]]
						if !ok || request["checksum"] == "" {
							t.Errorf("invalid startup config ID/checksum: %s", req.Param)
							return
						}
						if missingThreshold && name == "health" && request["checksum"] != "b72b" {
							t.Errorf("missing local thresholds should report default CRC b72b: %s", req.Param)
							return
						}
						if startupUpdate {
							payload, readErr := os.ReadFile(filepath.Join(fixtures, name+"-next.response.json"))
							if readErr != nil {
								t.Error(readErr)
								return
							}
							res.Param = payload
						} else {
							base, readErr := os.ReadFile(filepath.Join(fixtures, name+"-base.publication.json"))
							var publication struct {
								Checksum string `json:"checksum"`
							}
							if readErr != nil || json.Unmarshal(base, &publication) != nil || request["checksum"] != publication.Checksum {
								t.Errorf("unchanged check requires matching base CRC: %s err=%v", req.Param, readErr)
								return
							}
							if name == "health" {
								res.Param = []byte(`{}`)
							}
						}
					default:
						t.Errorf("unexpected config center message type %v", req.MessageType())
						return
					}
					raw, err := res.Encode(protocol.ChannelNormal)
					if err != nil {
						t.Error(err)
						return
					}
					if _, err := conn.Write(raw); err != nil {
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-stopAccept
		mu.Lock()
		for _, conn := range connections {
			_ = conn.Close()
		}
		mu.Unlock()
		workers.Wait()
	})
	cmd, output, paths := configOnlyCommand(t, "-config-center-addr", listener.Addr().String())
	if missingThreshold {
		if err := os.Remove(paths["health"]); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	waitConfigOnly(t, output, func() bool { return strings.Count(output.String(), "RPC补同步完成") >= 3 })
	if !strings.Contains(output.String(), "配置测试时长: 不限") {
		t.Fatalf("default config-only duration should be unlimited:\n%s", output.String())
	}
	check := func(next bool) bool {
		for name, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				return false
			}
			if name == "health" {
				var config struct {
					Power map[string]struct {
						Min float64 `json:"min"`
					} `json:"power"`
				}
				want := 21.0
				if next {
					want = 22
				}
				if json.Unmarshal(raw, &config) != nil || config.Power["TMEZD01095cjb_BatteryVoltage"].Min != want {
					return false
				}
			} else if strings.Contains(string(raw), "BOARD-CONFIG-UPDATE") != next {
				return false
			}
		}
		return true
	}
	waitConfigOnly(t, output, func() bool { return check(startupUpdate) })
	if missingThreshold && !strings.Contains(output.String(), "checksum=B72B") {
		t.Fatalf("default fallback diagnostic missing:\n%s", output.String())
	}
	if !startupUpdate && strings.Contains(output.String(), "[配置订阅] 更新成功") {
		t.Fatalf("empty success response reapplied configuration:\n%s", output.String())
	}
	for suffix, name := range map[string]string{"health_monitor": "health", "fault_diagnosis": "diagnosis", "fault_recovery": "recovery"} {
		topic := "/configCenter/server/fault_tolerance/" + suffix
		mu.Lock()
		conn := subscribers[topic]
		mu.Unlock()
		if conn == nil {
			t.Fatalf("missing subscription %s", topic)
		}
		message := protocol.NewMessage()
		message.SetMessageType(protocol.TypePublish)
		message.URL = []byte(topic)
		variant := "base"
		if !startupUpdate {
			variant = "next"
		}
		message.Param, err = os.ReadFile(filepath.Join(fixtures, name+"-"+variant+".publication.json"))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := message.Encode(protocol.ChannelNormal)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	waitConfigOnly(t, output, func() bool { return check(!startupUpdate) })
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(fmt.Errorf("config-only exit: %w\n%s", err, output.String()))
	}
	assertConfigOnlyOutput(t, output.String())
}
