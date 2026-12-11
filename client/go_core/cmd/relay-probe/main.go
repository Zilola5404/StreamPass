// Command relay-probe checks the same Hysteria handshake used by the apps.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/apernet/hysteria/core/v2/client"
	"streampass/go_core/internal/hyconfig"
)

func main() {
	os.Exit(run())
}

func run() int {
	var request struct {
		ConnectionConfig string `json:"connection_config"`
		Auth             string `json:"auth"`
		ExpectedEgressIP string `json:"expected_egress_ip"`
	}
	if err := json.NewDecoder(io.LimitReader(os.Stdin, 4096)).Decode(&request); err != nil {
		return 1
	}
	cfg, _, err := hyconfig.BuildClientConfig(request.ConnectionConfig, "", 0)
	if err != nil {
		return 1
	}
	if request.Auth != "" {
		cfg.Auth = request.Auth
	}
	if cfg.Auth == "" {
		return 1
	}
	start := time.Now()
	relay, _, err := client.NewClient(cfg)
	if err != nil {
		return 1
	}
	defer relay.Close()
	handshakeMillis := max(1, time.Since(start).Milliseconds())
	if request.ExpectedEgressIP != "" && !checkEgress(relay, request.ExpectedEgressIP) {
		return 1
	}
	fmt.Println(handshakeMillis)
	return 0
}

func checkEgress(relay client.Client, expected string) bool {
	want, err := netip.ParseAddr(expected)
	if err != nil {
		return false
	}
	transport := &http.Transport{
		DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
			return relay.TCP(addr)
		},
	}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{
		Transport: transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := httpClient.Get("https://api.ipify.org/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil || resp.StatusCode != http.StatusOK {
		return false
	}
	got, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	return err == nil && got == want
}
