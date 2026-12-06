package tunbridge

import (
	"crypto/tls"
	"io"
	"net"
	"testing"

	M "github.com/sagernet/sing/common/metadata"
	"streampass/go_core/internal/decision"
)

func TestReadTLSHostnameKeepsClientHello(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = tls.Client(client, &tls.Config{ServerName: "chatgpt.com"}).Handshake()
	}()
	t.Cleanup(func() { <-done })

	host, replay := readTLSHostname(server)
	if host != "chatgpt.com" {
		t.Fatalf("hostname = %q", host)
	}
	engine := decision.NewEngine(decision.MergeWithDefaults(nil), nil, decision.ModeDirect)
	handler := routingHandler{engine: decision.NewAtomicEngine(engine, 0)}
	target := M.ParseSocksaddr("203.0.113.8:443")
	if got := handler.decideDest(target, host).Mode; got != decision.ModeRelay {
		t.Fatalf("ChatGPT route with no DNS mapping = %s", got)
	}
	if got := handler.decideDest(target, "example.ru").Mode; got != decision.ModeDirect {
		t.Fatalf("local HTTPS route with no DNS mapping = %s", got)
	}
	var header [5]byte
	if _, err := io.ReadFull(replay, header[:]); err != nil || header[0] != 22 {
		t.Fatalf("TLS record header = %x, err = %v", header, err)
	}
}
