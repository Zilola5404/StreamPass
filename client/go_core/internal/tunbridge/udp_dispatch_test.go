package tunbridge

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type testUDPPacket struct {
	address M.Socksaddr
	body    string
}

type testUDPSource struct {
	N.PacketConn
	packets chan testUDPPacket
	stop    context.CancelFunc
	ctx     context.Context
}

func (s *testUDPSource) ReadPacket(b *buf.Buffer) (M.Socksaddr, error) {
	select {
	case <-s.ctx.Done():
		return M.Socksaddr{}, io.EOF
	case packet := <-s.packets:
		_, err := b.WriteString(packet.body)
		return packet.address, err
	}
}
func (s *testUDPSource) Close() error { s.stop(); return nil }

func TestDispatchUDPSeparatesDestinationsOnOneSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	source := &testUDPSource{packets: make(chan testUDPPacket, 4), ctx: ctx, stop: cancel}
	direct := M.ParseSocksaddr("192.0.2.1:443")
	relay := M.ParseSocksaddr("192.0.2.2:443")
	dns := M.ParseSocksaddr("192.0.2.3:53")
	packetList := []testUDPPacket{{direct, "direct 1"}, {relay, "relay 1"}, {dns, "dns 1"}, {direct, "direct 2"}}
	for _, packet := range packetList {
		source.packets <- packet
	}
	results := make(chan testUDPPacket, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		dispatchUDP(ctx, source, nil, func(_ context.Context, flow N.PacketConn, destination M.Socksaddr) {
			buffer := buf.NewPacket()
			defer buffer.Release()
			for {
				addr, err := flow.ReadPacket(buffer)
				if err != nil {
					return
				}
				if addr != destination {
					t.Errorf("got %s in flow for %s", addr, destination)
				}
				results <- testUDPPacket{addr, string(buffer.Bytes())}
				buffer.Reset()
			}
		})
	}()
	got := make(map[testUDPPacket]bool)
	for range packetList {
		select {
		case packet := <-results:
			got[packet] = true
		case <-ctx.Done():
			t.Fatal("did not receive all four packets")
		}
	}
	for _, packet := range packetList {
		if !got[packet] {
			t.Errorf("missing packet %+v", packet)
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("UDP workers did not stop")
	}
}
