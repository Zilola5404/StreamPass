package hyconfig

import (
	"errors"
	"net"
	"sync"

	"github.com/apernet/hysteria/core/v2/client"
	coreerrors "github.com/apernet/hysteria/core/v2/errors"
)

// relaySession replaces a closed QUIC session before opening a new flow.
// Existing streams remain bound to their original session.
type relaySession struct {
	mu      sync.Mutex
	current *relayGeneration
	dial    func() (client.Client, error)
	closed  bool
}

type relayGeneration struct{ client.Client }

func (s *relaySession) get() (*relayGeneration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, net.ErrClosed
	}
	if s.current == nil {
		relay, err := s.dial()
		if err != nil {
			return nil, err
		}
		s.current = &relayGeneration{relay}
	}
	return s.current, nil
}

func (s *relaySession) retire(generation *relayGeneration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || (generation != nil && s.current != generation) {
		return
	}
	_ = s.current.Close()
	s.current = nil
}

// ResetRelay invalidates the transport in response to a physical network change.
func ResetRelay(relay client.Client) bool {
	session, ok := relay.(*relaySession)
	if ok {
		session.retire(nil)
	}
	return ok
}

func openRelayFlow[T any](s *relaySession, open func(client.Client) (T, error)) (T, error) {
	generation, err := s.get()
	if err != nil {
		var zero T
		return zero, err
	}
	flow, err := open(generation.Client)
	var closed coreerrors.ClosedError
	if !errors.As(err, &closed) {
		return flow, err
	}

	s.retire(generation)
	generation, err = s.get()
	if err != nil {
		var zero T
		return zero, err
	}
	flow, err = open(generation.Client)
	if errors.As(err, &closed) {
		s.retire(generation)
	}
	return flow, err
}

func (s *relaySession) TCP(addr string) (net.Conn, error) {
	return openRelayFlow(s, func(relay client.Client) (net.Conn, error) { return relay.TCP(addr) })
}

func (s *relaySession) UDP() (client.HyUDPConn, error) {
	return openRelayFlow(s, client.Client.UDP)
}

func (s *relaySession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.current == nil {
		return nil
	}
	err := s.current.Close()
	s.current = nil
	return err
}
