package tunbridge

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	M "github.com/sagernet/sing/common/metadata"
	"streampass/go_core/internal/decision"
)

type testTCPRelay struct {
	client.Client
	stream net.Conn
}

func (r testTCPRelay) TCP(string) (net.Conn, error) { return r.stream, nil }

func TestIdleRelayStreamSurvivesFirstByteDelay(t *testing.T) {
	app, tunnel := net.Pipe()
	remote, origin := net.Pipe()
	defer app.Close()
	defer origin.Close()
	h := routingHandler{client: testTCPRelay{stream: remote}}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		done <- h.pipeTCP(ctx, tunnel, M.ParseSocksaddr("example.test:443"), "example.test", "", 443, decision.Decision{Mode: decision.ModeFallback}, false)
	}()
	select {
	case <-done:
		t.Fatal("idle stream terminated")
	case <-time.After(4500 * time.Millisecond):
	}
	app.SetReadDeadline(time.Now().Add(2 * time.Second))
	go func() { _, _ = origin.Write([]byte("ok")) }()
	var payload [2]byte
	if _, err := io.ReadFull(app, payload[:]); err != nil || string(payload[:]) != "ok" {
		t.Fatalf("delayed response %q: %v", payload, err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancel failed to release stream")
	}
}
