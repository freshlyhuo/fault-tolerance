package microrepair

import (
	"context"
	"encoding/json"
	"os"

	server "fault-tolerance/internal/vsoaserver"

	"github.com/acoinfo/vsoa/protocol"
)

func (s *Service) NewServer() (*server.Server, error) {
	srv := server.NewServer("fault-repair-microservice", server.Option{Password: os.Getenv(s.cfg.PasswordEnv)})
	routes := []struct {
		path    string
		method  protocol.RpcMessageType
		handler func(*protocol.Message, *protocol.Message)
	}{
		{"/health", protocol.RpcMethodGet, func(req, res *protocol.Message) {
			writeReply(res, map[string]interface{}{"ok": true, "data": map[string]interface{}{"status": "ok", "executor": "microservice"}})
		}},
		{"/v1/commands", protocol.RpcMethodGet, func(req, res *protocol.Message) {
			writeReply(res, map[string]interface{}{"ok": true, "data": map[string]interface{}{"commands": Commands(), "count": len(Commands())}})
		}},
		{"/v1/dispatch", protocol.RpcMethodSet, func(req, res *protocol.Message) {
			var body DispatchRequest
			if err := json.Unmarshal(req.Param, &body); err != nil {
				writeReply(res, map[string]interface{}{"ok": false, "error_code": "INVALID_REQUEST", "error": err.Error(), "retryable": false})
				return
			}
			writeReply(res, s.Dispatch(context.Background(), body))
		}},
	}
	for _, route := range routes {
		if err := srv.On(route.path, route.method, route.handler); err != nil {
			return nil, err
		}
	}
	return srv, nil
}

func writeReply(res *protocol.Message, body interface{}) {
	res.Param, _ = json.Marshal(body)
	res.Data = nil
}
