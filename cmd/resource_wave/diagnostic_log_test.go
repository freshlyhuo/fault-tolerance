package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type brokenConsole struct{}

func (brokenConsole) Write([]byte) (int, error) { return 0, errors.New("console disconnected") }

func TestDiagnosticLog_RotatesAndBoundsDiskUse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data_center.log")
	var console bytes.Buffer
	w, err := newDiagnosticLog(path, 64, &console)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for range 30 {
		if _, err := w.Write([]byte("stage=heartbeat cpu_target=20%\n")); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{path, path + ".1"} {
		info, err := os.Stat(name)
		if err != nil || info.Size() > 64 {
			t.Fatalf("log cap failed: %s info=%v err=%v", name, info, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 || strings.Count(console.String(), "stage=heartbeat") != 30 {
		t.Fatalf("rotation lost console logs or kept extra files: entries=%d error=%v", len(entries), err)
	}
	if _, err := w.Write(bytes.Repeat([]byte{'x'}, 100)); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != 64 {
		t.Fatalf("oversized record escaped cap: info=%v err=%v", info, err)
	}
}

func TestDiagnosticLog_BrokenConsoleStillWritesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data_center.log")
	w, err := newDiagnosticLog(path, 64, brokenConsole{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	_, _ = w.Write([]byte("startup stage=running\n"))
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("stage=running")) {
		t.Fatalf("console failure hid file logs: %s, %v", data, err)
	}
}

func TestDiagnosticLog_FileFailureKeepsConsoleAndReportsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data_center.log")
	var console bytes.Buffer
	w, err := newDiagnosticLog(path, 64, &console)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	// Force a write failure without relying on a real full filesystem.
	if err := w.file.Close(); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		n, err := io.WriteString(w, "still running\n")
		if err != nil || n != len("still running\n") {
			t.Fatalf("file failure interrupted application: n=%d error=%v", n, err)
		}
	}
	if strings.Count(console.String(), "stage=log_disabled") != 1 || strings.Count(console.String(), "still running") != 3 {
		t.Fatal(console.String())
	}
}
