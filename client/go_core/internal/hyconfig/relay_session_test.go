package hyconfig

import (
	"errors"
	"net"
	"testing"

	"github.com/apernet/hysteria/core/v2/client"
	coreerrors "github.com/apernet/hysteria/core/v2/errors"
)

type stubRelay struct {
	client.Client
	tcpError error
	closes   int
}

func (s *stubRelay) TCP(string) (net.Conn, error)   { return nil, s.tcpError }
func (s *stubRelay) UDP() (client.HyUDPConn, error) { return nil, s.tcpError }
func (s *stubRelay) Close() error                   { s.closes++; return nil }

func TestRelaySessionRecoversClosedTransport(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		t.Run(network, func(t *testing.T) {
			stale := &stubRelay{tcpError: coreerrors.ClosedError{}}
			healthy := &stubRelay{}
			dials := 0
			session := &relaySession{current: &relayGeneration{stale}, dial: func() (client.Client, error) { dials++; return healthy, nil }}
			var err error
			if network == "tcp" {
				_, err = session.TCP("example.test:443")
			} else {
				_, err = session.UDP()
			}
			if err != nil || dials != 1 || stale.closes != 1 {
				t.Fatalf("err=%v dials=%d retired=%d", err, dials, stale.closes)
			}
			if err = session.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err = session.UDP(); !errors.Is(err, net.ErrClosed) || dials != 1 {
				t.Fatalf("closed session was reused: err=%v dials=%d", err, dials)
			}
		})
	}
}

func TestRelaySessionPreservesDestinationError(t *testing.T) {
	originError := errors.New("destination refused")
	relay := &stubRelay{tcpError: originError}
	session := &relaySession{current: &relayGeneration{relay}, dial: func() (client.Client, error) { t.Fatal("unexpected relay handshake"); return nil, nil }}
	if _, err := session.TCP("example.test:443"); !errors.Is(err, originError) {
		t.Fatalf("TCP error=%v", err)
	}
	if relay.closes != 0 {
		t.Fatal("healthy relay was retired")
	}
}
