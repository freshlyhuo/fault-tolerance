package main

import "testing"

func TestCRC16Hex_MatchesConfigurationCenter(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"empty", nil, "ffff"},
		{"standard", []byte("123456789"), "29b1"},
		{"binary", []byte{0, 128, 255}, "c9f4"},
		{"leading-zero", []byte{14}, "003e"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := crc16Hex(tc.data); got != tc.want {
				t.Fatalf("checksum=%s want=%s", got, tc.want)
			}
		})
	}
}
