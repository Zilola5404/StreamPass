package dnscache

import (
	"context"
	"errors"
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestRelayDNSDoesNotFallBackToPlaintext(t *testing.T) {
	calls := 0
	resolver := NewRelayResolver(func(address string) (net.Conn, error) {
		calls++
		if address != "1.1.1.1:443" {
			t.Errorf("unexpected DoH address: %s", address)
		}
		return nil, errors.New("relay unavailable")
	})
	defer resolver.CloseIdleConnections()
	SetRouteHint(func(string) (string, string, string) { return "test", "RELAY", "test" })
	defer SetRouteHint(nil)
	query, err := buildAQuery("example.test")
	if err != nil {
		t.Fatal(err)
	}
	blob, err := resolver.HandleQuery(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	var response dnsmessage.Message
	if err := response.Unpack(blob); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || response.RCode != dnsmessage.RCodeServerFailure || len(response.Answers) != 0 {
		t.Fatalf("unexpected DNS result: calls=%d rcode=%v answers=%d", calls, response.RCode, len(response.Answers))
	}
}
