package hyconfig

import (
	"bufio"
	"net/http"
	"os"
	"testing"
	"time"
)

// Run against a development relay to exercise actual QUIC and HTTPS traffic.
func TestRelaySurvivesIdleAndReconnects(t *testing.T) {
	config := os.Getenv("STREAMPASS_QA_RELAY")
	host := os.Getenv("STREAMPASS_QA_RELAY_HTTP_HOST")
	if config == "" || host == "" {
		t.Skip("STREAMPASS_QA_RELAY is not configured")
	}
	result, err := ConnectWithFallback(config, "127.0.0.1", 8443)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Client.Close()
	session := result.Client.(*relaySession)
	probe := func() {
		t.Helper()
		stream, err := session.TCP(host + ":80")
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		stream.SetDeadline(time.Now().Add(10 * time.Second))
		req, err := http.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Close = true
		if err := req.Write(stream); err != nil {
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(stream), req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("test origin HTTP %d", resp.StatusCode)
		}
	}
	probe()
	original, err := session.get()
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(35 * time.Second)
	probe()
	afterIdle, err := session.get()
	if err != nil || afterIdle != original {
		t.Fatalf("relay changed during idle: %v", err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	probe()
	recovered, err := session.get()
	if err != nil || recovered == original {
		t.Fatalf("relay was not replaced: %v", err)
	}
}
