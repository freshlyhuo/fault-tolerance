package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeChecksumAutoUsesCRC16CCITTFalse(t *testing.T) {
	got, err := computeChecksum("auto", "", "123456789")
	if err != nil {
		t.Fatalf("computeChecksum returned error: %v", err)
	}
	if got != "29B1" {
		t.Fatalf("CRC-16/CCITT-FALSE mismatch, got=%s want=29B1", got)
	}
}

func TestBuildRequest_CompactsFileBeforeChecksummingAndSending(t *testing.T) {
	const formatted = "{\n  \"label\": \"two words 中文\", \"escaped\": \"\\u4e2d\", \"n\": 1.00, \"e\": 1e+03\n}\n"
	const compact = `{"label":"two words 中文","escaped":"\u4e2d","n":1.00,"e":1e+03}`
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(formatted), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, raw, err := buildRequest("health", "", "set", "", "V2", "", path, "auto", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var req updateRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	if req.ConfigData != compact || req.Checksum != checksumHex(compact) {
		t.Fatalf("request=%+v", req)
	}
	got, err := computeChecksum("auto", "", formatted)
	if err != nil || got != req.Checksum {
		t.Fatalf("checksum=%s err=%v", got, err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed; Go request compaction passed")
	}
	script := "../../scripts/make_config_center_response.py"
	output := filepath.Join(t.TempDir(), "compact.json")
	cmd := exec.Command(python, script, path, "--compact", "--output", output)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("converter: %v: %s", err, out)
	}
	body, err := os.ReadFile(output)
	if err != nil || string(body) != compact {
		t.Fatalf("converted body=%s err=%v", body, err)
	}
	body, err = exec.Command(python, script, path, "--compact").Output()
	if err != nil || string(body) != compact {
		t.Fatalf("converter stdout body=%s err=%v", body, err)
	}
	pub, err := exec.Command(python, script, path, "--publication").Output()
	if err != nil {
		t.Fatal(err)
	}
	var publication updateRequest
	if err := json.Unmarshal(pub, &publication); err != nil {
		t.Fatal(err)
	}
	if publication.ConfigData != compact || publication.Checksum != strings.ToLower(req.Checksum) {
		t.Fatalf("Python publication differs from Go: %+v", publication)
	}
	rpcReply, err := exec.Command(python, script, path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var response updateRequest
	if err := json.Unmarshal(rpcReply, &response); err != nil {
		t.Fatal(err)
	}
	if response.ConfigData != compact || response.Checksum != "0x"+strings.ToLower(req.Checksum) {
		t.Fatalf("Python startup response differs from Go: %+v", response)
	}
}

func TestBuildRequest_InvalidJSONRequiresRawPayload(t *testing.T) {
	if _, _, _, err := buildRequest("health", "", "set", "", "V2", `{"node":`, "", "auto", "", ""); err == nil {
		t.Fatal("accepted malformed configuration")
	}
	const raw = `{"module_name":"fault_tolerance/health_monitor","version":"V2","checksum":"1234","config_data":"{"}`
	_, _, got, err := buildRequest("health", "", "set", "", "", "", "", "auto", "", raw)
	if err != nil || string(got) != raw {
		t.Fatalf("raw negative-test payload changed: %s err=%v", got, err)
	}
}

func TestConfigResponseTool_UnchangedHasZeroBodyBytes(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	script := "../../scripts/make_config_center_response.py"
	stdout, err := exec.Command(python, script, "--unchanged").Output()
	if err != nil || len(stdout) != 0 {
		t.Fatalf("unchanged stdout=%q err=%v", stdout, err)
	}
	output := filepath.Join(t.TempDir(), "response.empty")
	if err := os.WriteFile(output, []byte("old content"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(python, script, "--unchanged", "--output", output).CombinedOutput(); err != nil {
		t.Fatalf("unchanged file: %v: %s", err, out)
	}
	body, err := os.ReadFile(output)
	if err != nil || len(body) != 0 {
		t.Fatalf("unchanged file=%q err=%v", body, err)
	}
	stdout, err = exec.Command(python, script, "--unchanged-json").Output()
	if err != nil || strings.TrimSpace(string(stdout)) != `{"compact_config":null}` {
		t.Fatalf("compatible unchanged JSON=%q err=%v", stdout, err)
	}
	stdout, err = exec.Command(python, script, "--unchanged-object").Output()
	if err != nil || strings.TrimSpace(string(stdout)) != `{}` {
		t.Fatalf("unchanged object=%q err=%v", stdout, err)
	}
}
