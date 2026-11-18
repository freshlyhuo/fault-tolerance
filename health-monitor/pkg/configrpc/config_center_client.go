package configrpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
)

const (
	RecMicroServiceRPCPath = "/configCenter_server/rec_microservice"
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
	CompactConfig string `json:"compact_config"`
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

// FetchMicroServiceConfigContext returns the decoded compact_config string.
// A nil result means the local file matches. Cancellation closes an established
// RPC connection to release pending calls.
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

	payload, err := c.callContext(ctx, RecMicroServiceRPCPath, c.method, req)
	if err != nil {
		return nil, err
	}
	var response struct {
		CompactConfig json.RawMessage `json:"compact_config"`
	}
	if err := json.Unmarshal(payload, &response); err != nil {
		return nil, fmt.Errorf("decode rec_microservice response: %w", err)
	}
	if len(response.CompactConfig) == 0 {
		return nil, fmt.Errorf("rec_microservice missing compact_config")
	}
	if string(response.CompactConfig) == "null" {
		return nil, nil
	}
	var compact string
	if err := json.Unmarshal(response.CompactConfig, &compact); err != nil {
		return nil, fmt.Errorf("decode compact_config: %w", err)
	}
	if compact == "" {
		return nil, nil
	}
	if !json.Valid([]byte(compact)) || strings.TrimSpace(compact) == "null" {
		return nil, fmt.Errorf("rec_microservice compact_config is not a configuration JSON")
	}
	return []byte(compact), nil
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
