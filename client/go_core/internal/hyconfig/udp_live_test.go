package hyconfig

import (
	"bytes"
	"os"
	"testing"
	"time"
)

func TestLiveRelayUDPDatagrams(t *testing.T) {
	config := os.Getenv("STREAMPASS_QA_RELAY")
	target := os.Getenv("STREAMPASS_QA_UDP_ECHO")
	if config == "" || target == "" {
		t.Skip("test relay or UDP echo not configured")
	}
	relay, err := ConnectWithFallback(config, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Client.Close()
	packets, err := relay.Client.UDP()
	if err != nil {
		t.Fatal(err)
	}
	defer packets.Close()
	for i, size := range []int{32, 1200, 1350} {
		payload := bytes.Repeat([]byte{byte(i + 1)}, size)
		if err := packets.Send(payload, target); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		data := make(chan []byte, 1)
		go func() {
			reply, _, err := packets.Receive()
			if err != nil {
				result <- err
				return
			}
			data <- reply
		}()
		select {
		case reply := <-data:
			if !bytes.Equal(reply, payload) {
				t.Fatalf("invalid echo for %d bytes: got %d bytes", size, len(reply))
			}
		case err := <-result:
			t.Fatal(err)
		case <-time.After(5 * time.Second):
			t.Fatalf("no UDP echo for %d bytes", size)
		}
	}
}
