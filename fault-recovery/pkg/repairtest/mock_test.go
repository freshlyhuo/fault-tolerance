package repairtest

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/acoinfo/vsoa/protocol"
)

func controlRequest(path, param string) *protocol.Message {
	req := protocol.NewMessage()
	req.SetMessageType(protocol.TypeRPC)
	req.SetMessageRpcMethod(protocol.RpcMethodSet)
	req.URL = []byte(path)
	req.Param = json.RawMessage(param)
	return req
}

func TestMock_ValidatesSwitchParametersAndServiceDeviceIDs(t *testing.T) {
	mock := NewMock()
	for _, tc := range []struct {
		path, param string
		want        int
	}{
		{"/power/set", `{"hardware_id":26,"value":1}`, 0},
		{"/temp/set", `{"hardware_id":30,"value":1}`, 0},
		{"/power/set", `{"hardware_id":30,"value":1}`, -1},
		{"/temp/set", `{"hardware_id":26,"value":1}`, -1},
		{"/power/set", `{"hardware_id":26,"value":2}`, -1},
		{"/power/set", `{"hardware_id":26}`, -1},
	} {
		res := protocol.NewMessage()
		mock.control(controlRequest(tc.path, tc.param), res)
		var body struct {
			Result int `json:"result"`
		}
		if err := json.Unmarshal(res.Param, &body); err != nil || body.Result != tc.want {
			t.Fatalf("%s %s: %s", tc.path, tc.param, res.Param)
		}
	}
	state := mock.Snapshot()
	if state.Power[26] != 1 || state.Thermal[30] != 1 || state.Total != 6 {
		t.Fatalf("%+v", state)
	}
	// Snapshot mutation must not mutate mock state.
	state.Power[26] = 0
	if mock.Snapshot().Power[26] != 1 {
		t.Fatal("snapshot exposes live state")
	}
}

func TestMock_FailureInjectionExpiresAndNeverApplies(t *testing.T) {
	mock := NewMock()
	if err := mock.Configure(Behavior{Path: "/power/set", Mode: "business_failure", Remaining: 1}); err != nil {
		t.Fatal(err)
	}
	req := controlRequest("/power/set", `{"hardware_id":26,"value":1}`)
	mock.control(req, protocol.NewMessage())
	first := mock.Snapshot()
	if first.Calls[0].Applied || len(first.Power) != 0 {
		t.Fatal("failed request changed state")
	}
	mock.control(req, protocol.NewMessage())
	second := mock.Snapshot()
	if !second.Calls[1].Applied || second.Power[26] != 1 {
		t.Fatal("one-shot injection did not expire")
	}
}

func TestMock_ConcurrentControlAndSnapshots(t *testing.T) {
	mock := NewMock()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mock.control(controlRequest("/power/set", `{"hardware_id":26,"value":1}`), protocol.NewMessage())
			_ = mock.Snapshot()
		}()
	}
	wg.Wait()
	if state := mock.Snapshot(); state.Total != 20 || state.InFlight != 0 {
		t.Fatalf("%+v", state)
	}
}

func TestMock_CommunicationAckAndFlywheelStringAreDistinct(t *testing.T) {
	mock := NewMock()
	for _, tc := range []struct{ path, param, reply string }{
		{"/send_scomm_cmder", `{"cmd":[1,2],"len":2}`, `{"result":1}`},
		{"/send_can_cmder", `{"cmd":[1,2],"len":1}`, `{"result":-1}`},
		{"/flywheel_remote_cmd", `{"data":[17,88,1,0]}`, `"0"`},
		{"/flywheel_remote_cmd", `{"data":[18,88,1,0]}`, `"1"`},
	} {
		res := protocol.NewMessage()
		mock.control(controlRequest(tc.path, tc.param), res)
		if string(res.Param) != tc.reply {
			t.Fatalf("%s: %s", tc.path, res.Param)
		}
	}
	req, res := protocol.NewMessage(), protocol.NewMessage()
	req.Data = []byte{17, 0}
	mock.flywheelParsed(req, res)
	if len(res.Data) != 2 || res.Data[0] != 17 {
		t.Fatal("binary query fixture mismatch")
	}
	req.Param = json.RawMessage(`[17,0]`)
	mock.flywheelParsed(req, res)
	if len(res.Data) != 0 {
		t.Fatal("accepted JSON in place of binary query")
	}
}
