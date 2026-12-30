// Package datacenter consumes the data center v1.10 latest-value RPC contract.
package datacenter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

const (
	DefaultAddress = "127.0.0.1:33001"
	LatestPath     = "/dc/query/latest"
	LatestLimit    = 1000
)

// Sample preserves the source's millisecond timestamp until business dispatch.
type Sample struct {
	MetricKey   string          `json:"metric_key"`
	Source      string          `json:"source"`
	Instance    string          `json:"instance"`
	SourceTSMS  int64           `json:"source_ts_ms"`
	ReceiveTSMS int64           `json:"receive_ts_ms"`
	ValueType   int             `json:"value_type"`
	Value       json.RawMessage `json:"value"`
	Quality     int             `json:"quality"`
}

// Client opens one TCP session per poll. Dial, handshake, and RPC share a single
// deadline; a failed session cannot poison the next poll's connection.
type Client struct {
	Address  string
	Password string
	Timeout  time.Duration
}

func (c *Client) Latest(ctx context.Context) ([]Sample, error) {
	return c.LatestFor(ctx, "", "")
}

// LatestFor queries an exact metric_key and optionally a single instance.
// The server only applies instance when metric_key is present.
func (c *Client) LatestFor(ctx context.Context, metricKey, instance string) ([]Sample, error) {
	if instance != "" && metricKey == "" {
		return nil, fmt.Errorf("instance requires metric_key")
	}
	if len(metricKey) >= 128 {
		return nil, fmt.Errorf("metric_key must be shorter than 128 bytes")
	}
	if ctx == nil {
		return nil, fmt.Errorf("data center context is nil")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	address := c.Address
	if address == "" {
		address = DefaultAddress
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("connect data center: %w", err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	reader := bufio.NewReader(conn)

	// Only the normal TCP channel is used. No publish/quick-channel subscription
	// is requested. Use the SDK's service-info and frame encoders.
	handshake := protocol.NewMessage()
	(protocol.ServInfoReqParam{Password: c.Password}).NewMessage(handshake, conn.LocalAddr().String())
	if _, err := exchange(conn, reader, handshake); err != nil {
		return nil, fmt.Errorf("data center handshake: %w", err)
	}
	req := protocol.NewMessage()
	req.SetMessageType(protocol.TypeRPC)
	req.SetMessageRpcMethod(protocol.RpcMethodGet)
	req.SetSeqNo(1)
	req.URL = []byte(LatestPath)
	req.Param, err = json.Marshal(struct {
		Limit     int    `json:"limit"`
		MetricKey string `json:"metric_key,omitempty"`
		Instance  string `json:"instance,omitempty"`
	}{LatestLimit, metricKey, instance})
	if err != nil {
		return nil, err
	}
	reply, err := exchange(conn, reader, req)
	if err != nil {
		return nil, fmt.Errorf("data center latest: %w", err)
	}
	return decodeLatest(reply.Param)
}

func exchange(conn net.Conn, reader *bufio.Reader, req *protocol.Message) (*protocol.Message, error) {
	raw, err := req.Encode(protocol.ChannelNormal)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write(raw); err != nil {
		return nil, err
	}
	reply := protocol.NewMessage()
	if err := reply.Decode(reader); err != nil {
		return nil, err
	}
	if !reply.IsReply() || reply.SeqNo() != req.SeqNo() || reply.MessageType() != req.MessageType() {
		return nil, fmt.Errorf("unexpected VSOA reply")
	}
	if reply.StatusType() != protocol.StatusSuccess {
		return nil, fmt.Errorf("VSOA status: %s", reply.StatusTypeText())
	}
	return reply, nil
}

func decodeLatest(raw []byte) ([]Sample, error) {
	var reply struct {
		Result *int     `json:"result"`
		Count  *int     `json:"count"`
		Items  []Sample `json:"items"`
		Error  string   `json:"error"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, fmt.Errorf("decode data center latest: %w", err)
	}
	if reply.Result == nil {
		return nil, fmt.Errorf("data center latest missing result")
	}
	if *reply.Result != 0 {
		return nil, fmt.Errorf("data center result=%d: %s", *reply.Result, reply.Error)
	}
	if reply.Count == nil || *reply.Count != len(reply.Items) || reply.Items == nil {
		return nil, fmt.Errorf("data center latest count/items mismatch")
	}
	// This API has no pagination. Never silently monitor a truncated snapshot.
	if len(reply.Items) >= LatestLimit {
		return nil, fmt.Errorf("data center latest reached %d items; snapshot may be truncated", LatestLimit)
	}
	return reply.Items, nil
}
