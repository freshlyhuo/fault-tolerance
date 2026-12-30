package server

import (
	"testing"

	"github.com/acoinfo/vsoa/protocol"
)

func TestServInfoHandler_HandshakeReplies(t *testing.T) {
	cases := []struct {
		name, password, body string
		ok                   bool
	}{
		{"empty", "secret", "", false},
		{"whitespace", "secret", " \n\t", false},
		{"truncated", "secret", `{"passwd":`, false},
		{"wrong-type", "secret", `[]`, false},
		{"null", "secret", `null`, false},
		{"missing-password", "secret", `{}`, false},
		{"wrong-password", "secret", `{"passwd":"wrong"}`, false},
		{"correct-password", "secret", `{"passwd":"secret"}`, true},
		{"no-password-empty", "", "", true},
		{"no-password-object", "", `{}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewServer("repair-test", Option{Password: tc.password})
			s.clients[1] = &client{beforeServInfo: true}
			req := protocol.NewMessage()
			req.SetMessageType(protocol.TypeServInfo)
			req.Param = []byte(tc.body)
			res := req.CloneHeader()
			err := s.servInfoHandler(req, res, 1)
			if (err == nil) != tc.ok || s.clients[1].Active != tc.ok {
				t.Fatalf("ok=%v active=%v err=%v", tc.ok, s.clients[1].Active, err)
			}
			if !res.IsReply() || res.MessageType() != protocol.TypeServInfo {
				t.Fatalf("invalid handshake response header: %+v", res)
			}
			want := protocol.StatusPassword
			if tc.ok {
				want = protocol.StatusSuccess
			}
			if res.StatusType() != want {
				t.Fatalf("status=%v want=%v", res.StatusType(), want)
			}
			if !tc.ok && (len(res.Param) != 0 || len(res.Data) != 0) {
				t.Fatal("authentication failure must not expose service data")
			}
		})
	}
}
