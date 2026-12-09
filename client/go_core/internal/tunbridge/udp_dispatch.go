package tunbridge

import (
	"context"
	"io"
	"sync"

	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// The TUN stack groups packets by source socket. Route each destination
// independently so sharing a socket never mixes DNS, DIRECT or RELAY traffic.
func (h *routingHandler) NewPacketConnectionEx(ctx context.Context, conn N.PacketConn, _ M.Socksaddr, _ M.Socksaddr, onClose N.CloseHandlerFunc) {
	dispatchUDP(ctx, conn, onClose, h.serveUDPDestination)
}

func dispatchUDP(ctx context.Context, conn N.PacketConn, onClose N.CloseHandlerFunc, serve func(context.Context, N.PacketConn, M.Socksaddr)) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	var workers sync.WaitGroup
	defer func() {
		cancel()
		stop()
		_ = conn.Close()
		workers.Wait()
		if onClose != nil {
			onClose(nil)
		}
	}()

	const maxDestinations = 16
	flows := make(map[M.Socksaddr]*udpDestinationFlow)
	var packetSeq uint64
	buffer := buf.NewPacket()
	defer buffer.Release()
	for ctx.Err() == nil {
		destination, err := conn.ReadPacket(buffer)
		if err != nil {
			return
		}
		flow := flows[destination]
		if flow == nil || flow.ctx.Err() != nil {
			for address, existing := range flows {
				if existing.ctx.Err() != nil {
					delete(flows, address)
				}
			}
			if len(flows) >= maxDestinations {
				var oldest *udpDestinationFlow
				for _, existing := range flows {
					if oldest == nil || existing.lastPacket < oldest.lastPacket {
						oldest = existing
					}
				}
				_ = oldest.Close()
				delete(flows, oldest.destination)
			}
			flow = newUDPDestinationFlow(ctx, conn, destination)
			flows[destination] = flow
			workers.Add(1)
			go func(flow *udpDestinationFlow) {
				defer workers.Done()
				defer flow.Close()
				serve(flow.ctx, flow, flow.destination)
			}(flow)
		}
		packetSeq++
		flow.lastPacket = packetSeq
		flow.enqueue(buffer.Bytes())
		buffer.Reset()
	}
}

type udpDestinationFlow struct {
	N.PacketConn
	ctx         context.Context
	cancel      context.CancelFunc
	destination M.Socksaddr
	incoming    chan []byte
	lastPacket  uint64
}

func newUDPDestinationFlow(ctx context.Context, conn N.PacketConn, destination M.Socksaddr) *udpDestinationFlow {
	ctx, cancel := context.WithCancel(ctx)
	return &udpDestinationFlow{PacketConn: conn, ctx: ctx, cancel: cancel, destination: destination, incoming: make(chan []byte, 8)}
}

func (f *udpDestinationFlow) enqueue(packet []byte) {
	select {
	case <-f.ctx.Done():
	case f.incoming <- append([]byte(nil), packet...):
	default:
	}
}

func (f *udpDestinationFlow) ReadPacket(buffer *buf.Buffer) (M.Socksaddr, error) {
	select {
	case <-f.ctx.Done():
		return M.Socksaddr{}, io.ErrClosedPipe
	case packet := <-f.incoming:
		_, err := buffer.Write(packet)
		return f.destination, err
	}
}

func (f *udpDestinationFlow) Close() error {
	f.cancel()
	return nil
}
