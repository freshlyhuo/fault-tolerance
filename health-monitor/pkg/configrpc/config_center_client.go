package configrpc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
)

const (
	RecMicroServiceRPCPath = "/rec_microservice"
	GetGlobalConfigRPCPath = "/configCenter_server/get_global_config"
	RecRoutingRPCPath      = "/configCenter_server/rec_routing"
)

type RecMicroServiceRequest struct {
	// Deprecated: retained for source compatibility; the current RPC has no server_name.
	ServerName string `json:"-"`
	ConfigID   string `json:"config_id"`
	// Deprecated: message version is not part of the current consistency RPC.
	Version  string `json:"-"`
	Checksum string `json:"checksum"`
}

type RecMicroServiceResponse struct {
	Checksum      string `json:"checksum,omitempty"`
	ConfigData    string `json:"config_data,omitempty"`
	CompactConfig string `json:"compact_config,omitempty"` // Legacy response format.
}

type configCenterRPC interface {
	Connect(vsoaOrURL, addressOrURL string) (string, error)
	Call(url string, mt protocol.MessageType, flags any, req *protocol.Message) (*protocol.Message, error)
	Close() error
}

type ConfigCenterClient struct {
	addr   string
	rpc    configCenterRPC
	newRPC func() configCenterRPC
	method protocol.RpcMessageType

	mu        sync.Mutex
	connected bool
}

func NewConfigCenterClient(addr string) *ConfigCenterClient {
	return NewConfigCenterClientWithOptions(addr, client.Option{}, protocol.RpcMethodSet)
}

// NewConfigCenterClientWithOptions supports the publisher's password and RPC
// method. The default constructor retains the previous client's SET method.
func NewConfigCenterClientWithOptions(addr string, option client.Option, method protocol.RpcMessageType) *ConfigCenterClient {
	c := newConfigCenterClientWithRPC(addr, nil)
	c.newRPC = func() configCenterRPC { return client.NewClient(option) }
	c.method = method
	return c
}

func newConfigCenterClientWithRPC(addr string, rpc configCenterRPC) *ConfigCenterClient {
	return &ConfigCenterClient{
		addr:   addr,
		rpc:    rpc,
		method: protocol.RpcMethodSet,
		newRPC: func() configCenterRPC {
			if rpc != nil {
				return rpc
			}
			return client.NewClient(client.Option{})
		},
	}
}

func (c *ConfigCenterClient) FetchMicroServiceConfig(req RecMicroServiceRequest) ([]byte, error) {
	return c.FetchMicroServiceConfigContext(context.Background(), req)
}

// FetchMicroServiceConfigContext verifies checksum/config_data and returns the
// compact configuration body. Empty successful replies and {} mean no update;
// legacy compact_config replies remain compatible. RPC errors are never no-ops.
func (c *ConfigCenterClient) FetchMicroServiceConfigContext(ctx context.Context, req RecMicroServiceRequest) ([]byte, error) {
	if ctx == nil {
		return nil, fmt.Errorf("configuration RPC context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := req.validate(); err != nil {
		return nil, err
	}
	// Match the configuration center's calculate_file_checksum (%04x), while
	// allowing existing runtime status to retain uppercase checksum tokens.
	req.Checksum = strings.ToLower(strings.TrimSpace(req.Checksum))

	payload, err := c.callContext(ctx, RecMicroServiceRPCPath, c.method, req)
	if err != nil {
		return nil, err
	}
	// The deployed center sends no Param or Data when the checksums match.
	// callContext has already verified the RPC success status, so an empty body
	// here is distinct from a missing reply, transport failure or RPC error.
	if len(payload) == 0 {
		return nil, nil
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, fmt.Errorf("decode rec_microservice response: %w", err)
	}
	if response != nil && len(response) == 0 {
		return nil, nil
	}
	dataField, hasData := response["config_data"]
	checksumField, hasChecksum := response["checksum"]
	if hasData || hasChecksum {
		var data, checksum string
		if !hasData || !hasChecksum || json.Unmarshal(dataField, &data) != nil || json.Unmarshal(checksumField, &checksum) != nil || data == "" || checksum == "" {
			return nil, fmt.Errorf("rec_microservice update requires non-empty checksum/config_data strings")
		}
		body, err := compactMicroServiceConfig(data)
		if err != nil {
			return nil, err
		}
		token := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(checksum)), "0x")
		provided, err := strconv.ParseUint(token, 16, 16)
		actual := microServiceConfigCRC16(body)
		if err != nil || uint16(provided) != actual {
			return nil, fmt.Errorf("rec_microservice checksum mismatch: provided=%q computed=%04x", checksum, actual)
		}
		return body, nil
	}
	compactField, hasCompact := response["compact_config"]
	if !hasCompact {
		// Keep a bounded excerpt to identify an unrelated response without
		// printing a full configuration file in deployment logs.
		preview := payload[:min(len(payload), 160)]
		return nil, fmt.Errorf("rec_microservice missing checksum/config_data or legacy compact_config (response_bytes=%d response_prefix=%q)", len(payload), preview)
	}
	if string(compactField) == "null" {
		return nil, nil
	}
	var compact string
	if err := json.Unmarshal(compactField, &compact); err != nil {
		return nil, fmt.Errorf("decode compact_config: %w", err)
	}
	if compact == "" {
		return nil, nil
	}
	return compactMicroServiceConfig(compact)
}

func compactMicroServiceConfig(data string) ([]byte, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(data)); err != nil || compact.String() == "null" {
		return nil, fmt.Errorf("rec_microservice configuration body is not valid JSON")
	}
	return compact.Bytes(), nil
}

func microServiceConfigCRC16(data []byte) uint16 {
	crc := uint16(0xffff)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for bit := 0; bit < 8; bit++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// GetGlobalConfigContext returns the C ABI snapshot without reinterpreting its
// layout. expectedSize must be sizeof of the item from the supplied C header.
func (c *ConfigCenterClient) GetGlobalConfigContext(ctx context.Context, itemID, expectedSize int) ([]byte, error) {
	if itemID < 0 || itemID >= ConfigItemMax || expectedSize <= 0 {
		return nil, fmt.Errorf("invalid item_id or expected structure size")
	}
	payload, err := c.callContext(ctx, GetGlobalConfigRPCPath, protocol.RpcMethodGet, struct {
		ItemID int `json:"item_id"`
	}{itemID})
	if err != nil {
		return nil, err
	}
	var response struct {
		Ret    *int    `json:"ret"`
		Length *int    `json:"len"`
		Data   *string `json:"data"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, fmt.Errorf("decode global config: %w", err)
	}
	if response.Ret == nil {
		return nil, fmt.Errorf("global config missing ret")
	}
	if *response.Ret != 0 {
		return nil, fmt.Errorf("global config ret=%d", *response.Ret)
	}
	if response.Length == nil || *response.Length != expectedSize || response.Data == nil {
		return nil, fmt.Errorf("global config ABI length mismatch or missing data (expected %d)", expectedSize)
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(*response.Data)
	if err != nil {
		return nil, fmt.Errorf("decode global config base64: %w", err)
	}
	if len(raw) != expectedSize {
		return nil, fmt.Errorf("global config decoded length=%d expected=%d", len(raw), expectedSize)
	}
	return raw, nil
}

type RecRoutingRequest struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// RegisterRoutingContext is called after an APP has been installed successfully.
func (c *ConfigCenterClient) RegisterRoutingContext(ctx context.Context, req RecRoutingRequest) error {
	if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.URL) == "" {
		return fmt.Errorf("routing id and url are required")
	}
	payload, err := c.callContext(ctx, RecRoutingRPCPath, protocol.RpcMethodSet, req)
	if err != nil {
		return err
	}
	var response struct {
		OK *bool `json:"ok"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		return fmt.Errorf("decode routing response: %w", err)
	}
	if response.OK == nil || !*response.OK {
		return fmt.Errorf("routing update rejected or missing ok")
	}
	return nil
}

func (c *ConfigCenterClient) callContext(ctx context.Context, path string, method protocol.RpcMessageType, req any) ([]byte, error) {
	if ctx == nil {
		return nil, fmt.Errorf("configuration RPC context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if method != protocol.RpcMethodGet && method != protocol.RpcMethodSet {
		return nil, fmt.Errorf("unsupported configuration RPC method: %d", method)
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal %s request: %w", path, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.connectLocked(); err != nil {
		return nil, err
	}
	rpc := c.rpc
	closed := make(chan struct{})
	stopClose := context.AfterFunc(ctx, func() { _ = rpc.Close(); close(closed) })
	defer func() {
		if !stopClose() {
			<-closed
		}
		if ctx.Err() != nil {
			_ = c.closeLocked()
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	message := protocol.NewMessage()
	message.Param = payload
	reply, err := rpc.Call(path, protocol.TypeRPC, method, message)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		_ = c.closeLocked()
		return nil, fmt.Errorf("call %s: %w", path, err)
	}
	if reply == nil {
		return nil, fmt.Errorf("%s returned nil response", path)
	}
	if reply.StatusType() != protocol.StatusSuccess {
		return nil, fmt.Errorf("%s failed: %s", path, reply.StatusTypeText())
	}
	if len(reply.Param) > 0 {
		return reply.Param, nil
	}
	return reply.Data, nil
}

func (c *ConfigCenterClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

func (c *ConfigCenterClient) closeLocked() error {
	c.connected = false
	if c.rpc == nil {
		return nil
	}
	err := c.rpc.Close()
	c.rpc = nil
	return err
}

func (c *ConfigCenterClient) connectLocked() error {
	if c.connected {
		return nil
	}
	if strings.TrimSpace(c.addr) == "" {
		return fmt.Errorf("config center address is empty")
	}
	if c.rpc == nil {
		c.rpc = c.newRPC()
	}
	if _, err := c.rpc.Connect("vsoa", c.addr); err != nil {
		c.closeLocked()
		return fmt.Errorf("connect config center failed: %w", err)
	}
	c.connected = true
	return nil
}

func (r RecMicroServiceRequest) validate() error {
	if strings.TrimSpace(r.ConfigID) == "" {
		return fmt.Errorf("config_id is required")
	}
	if strings.TrimSpace(r.Checksum) == "" {
		return fmt.Errorf("checksum is required")
	}
	return nil
}
