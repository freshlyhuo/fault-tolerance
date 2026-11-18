package confighub

import (
	"testing"
)

func TestRegisterRouteKeepsConfigHubOpenForExtensions(t *testing.T) {
	hub := NewConfigHubServer("127.0.0.1:0")
	hub.RegisterRoute("/extra", 0, nil)

	if len(hub.routes) != 1 {
		t.Fatalf("expected one extra route, got %d", len(hub.routes))
	}
}
