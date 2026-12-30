package microrepair

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig_HandlesFileEndAndRejectsInvalidContent(t *testing.T) {
	const valid = "{\n  \"listen\": \"0.0.0.0:4552\", \"journal_path\": \"/var/lib/repair/dispatch.jsonl\", \"max_requests\": 100, \"services\": {}\n}\n"
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"valid-with-newline", valid, true},
		{"valid-without-newline", strings.TrimSpace(valid), true},
		{"empty", "", false},
		{"truncated", valid[:len(valid)-3], false},
		{"two-objects", valid + "{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "repair-services.json")
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := LoadConfig(path)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
			if tc.valid && cfg.Listen != "0.0.0.0:4552" {
				t.Fatalf("listen=%q", cfg.Listen)
			}
		})
	}
	_, err := LoadConfig(filepath.Join(t.TempDir(), "missing.json"))
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "bytes_read=0") {
		t.Fatalf("missing file lost diagnostic or cause: %v", err)
	}
}
