package tunbridge

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"streampass/go_core/internal/decision"
)

type blockedEndpoint struct {
	once   sync.Once
	closed chan struct{}
}

func (e *blockedEndpoint) Close() error { e.once.Do(func() { close(e.closed) }); return nil }

type packetStub struct {
	N.PacketConn
	end     *blockedEndpoint
	failure string
}

func (p packetStub) Close() error { return p.end.Close() }
func (p packetStub) ReadPacket(b *buf.Buffer) (M.Socksaddr, error) {
	if p.failure == "send" {
		b.WriteByte(1)
		return M.Socksaddr{}, nil
	}
	if p.failure != "tun" {
		<-p.end.closed
	}
	return M.Socksaddr{}, io.EOF
}
func (p packetStub) WritePacket(*buf.Buffer, M.Socksaddr) error { return io.ErrClosedPipe }

type datagramStub struct {
	*blockedEndpoint
	failure string
}

func (d datagramStub) Send([]byte, string) error { return io.ErrClosedPipe }
func (d datagramStub) Receive() ([]byte, string, error) {
	if d.failure == "write" {
		return []byte{1}, "192.0.2.1:443", nil
	}
	if d.failure != "relay" {
		<-d.closed
	}
	return nil, "", io.EOF
}

type udpRelayStub struct {
	client.Client
	datagram datagramStub
}

func (r udpRelayStub) UDP() (client.HyUDPConn, error) { return r.datagram, nil }

func TestRelayDatagramShutdown(t *testing.T) {
	for _, failure := range []string{"cancel", "send", "write", "tun", "relay"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			local := packetStub{end: &blockedEndpoint{closed: make(chan struct{})}, failure: failure}
			remote := datagramStub{&blockedEndpoint{closed: make(chan struct{})}, failure}
			h := routingHandler{client: udpRelayStub{datagram: remote}}
			done := make(chan struct{})
			go func() {
				defer close(done)
				h.relayUDP(ctx, local, M.ParseSocksaddr("192.0.2.1:443"), false, "", "192.0.2.1", 443, decision.Decision{Mode: decision.ModeRelay})
			}()
			if failure == "cancel" {
				cancel()
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("blocked packet pump")
			}
			for _, end := range []*blockedEndpoint{local.end, remote.blockedEndpoint} {
				select {
				case <-end.closed:
				default:
					t.Fatal("endpoint left open")
				}
			}
		})
	}
}
