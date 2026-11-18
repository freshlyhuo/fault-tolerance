package recovery

import (
	"encoding/json"
	"testing"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
)

func TestResponseBodyUsesCompletedReplyPayload(t *testing.T) {
	fallback := protocol.NewMessage()
	completed := &client.Call{
		Reply: protocol.NewMessage(),
	}
	completed.Reply.Param = json.RawMessage(`{"ok":true,"data":{"sent":true,"bytes":15}}`)

	reply := fallback
	if completed.Reply != nil {
		reply = completed.Reply
	}

	body, err := responseBody(reply)
	if err != nil {
		t.Fatalf("responseBody returned error: %v", err)
	}
	if string(body) != `{"ok":true,"data":{"sent":true,"bytes":15}}` {
		t.Fatalf("unexpected body: %s", body)
	}
}
