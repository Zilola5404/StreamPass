package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestConnectionLimits(t *testing.T) {
	first := netip.MustParseAddr("192.0.2.1")
	second := netip.MustParseAddr("192.0.2.2")
	third := netip.MustParseAddr("192.0.2.3")
	limits := &connectionLimits{max: 2, perIP: 1, active: map[netip.Addr]int{}}
	if !limits.acquire(first) || limits.acquire(first) || !limits.acquire(second) || limits.acquire(third) {
		t.Fatal("expected per-IP and global limits to be enforced")
	}
	limits.release(first)
	if !limits.acquire(third) {
		t.Fatal("closed connection did not release its slot")
	}
}

func TestBridgeForwardsDatagramsAndClosesIncompleteFrames(t *testing.T) {
	udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		buf := make([]byte, maxDatagramSize)
		for {
			n, from, err := udp.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = udp.WriteToUDP(buf[:n], from)
		}
	}()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	limits := &connectionLimits{max: 2, perIP: 1, active: map[netip.Addr]int{}}
	go acceptLoop(listener, udp.LocalAddr().(*net.UDPAddr), limits, 5*time.Second, 500*time.Millisecond)
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	data := []byte{0, 3, 10, 20, 30}
	if _, err := conn.Write(data); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(data))
	if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("frame was not relayed: %x, %v", got, err)
	}
	if _, err := conn.Write([]byte{0, 4, 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(got); !errors.Is(err, io.EOF) {
		if timeout, ok := err.(net.Error); err == nil || ok && timeout.Timeout() {
			t.Fatalf("incomplete frame did not close the connection: %v", err)
		}
	}
}
