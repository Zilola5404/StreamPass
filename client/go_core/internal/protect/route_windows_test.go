//go:build windows

package protect

import "testing"

func TestCleanupRejectsInvalidGateway(t *testing.T) {
	if deleteDefaultRouteViaGateway("invalid") == nil {
		t.Fatal("invalid gateway accepted")
	}
}

func TestRegisterSessionGatewayIsIdempotent(t *testing.T) {
	RegisterTunnelSessionGateway("10.10.0.2")
	RegisterTunnelSessionGateway("10.10.0.2")
	sessionMu.Lock()
	defer sessionMu.Unlock()
	defer func() { sessionGateways = nil }()
	if len(sessionGateways) != 1 {
		t.Fatal(sessionGateways)
	}
}
