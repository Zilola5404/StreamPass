// TCP ↔ UDP datagram bridge for Hysteria2 TCP underlay (ТЗ §10).
//
// Listens on TCP ports and forwards length-prefixed frames to a local
// Hysteria UDP listener (usually 127.0.0.1:443).
//
// Wire format (same as client hyconfig.tcpPacketConn):
//
//	[uint16 BE length][payload]
//
// Usage:
//
//	go run . -listen :8443,:24443 -udp 127.0.0.1:443
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxDatagramSize = 65507

func main() {
	listen := flag.String("listen", ":8443,:24443", "TCP listen addresses (comma-separated)")
	udpTarget := flag.String("udp", "127.0.0.1:443", "local Hysteria UDP address")
	maxSessions := flag.Int("max-connections", 256, "active TCP sessions across all listeners")
	maxPerIP := flag.Int("max-per-ip", 32, "active TCP sessions per remote IP")
	idle := flag.Duration("idle-timeout", 120*time.Second, "maximum wait for a new packet")
	frame := flag.Duration("frame-timeout", 15*time.Second, "maximum time to read or write a packet")
	flag.Parse()
	if *maxSessions < 1 || *maxPerIP < 1 || *maxPerIP > *maxSessions || *idle <= 0 || *frame <= 0 {
		log.Fatal("invalid connection limits or timeouts")
	}

	udpAddr, err := net.ResolveUDPAddr("udp", *udpTarget)
	if err != nil {
		log.Fatalf("resolve udp: %v", err)
	}
	if !udpAddr.IP.IsLoopback() || udpAddr.Port == 0 {
		log.Fatal("UDP target must be a loopback listener")
	}
	limits := &connectionLimits{max: *maxSessions, perIP: *maxPerIP, active: map[netip.Addr]int{}}

	var listeners []net.Listener
	for _, addr := range strings.Split(*listen, ",") {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			continue
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			log.Fatalf("listen %s: %v", addr, err)
		}
		listeners = append(listeners, ln)
		log.Printf("listening on %s → UDP %s", ln.Addr(), udpAddr)
		go acceptLoop(ln, udpAddr, limits, *idle, *frame)
	}
	if len(listeners) == 0 {
		log.Fatal("no listen addresses")
	}

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	for _, ln := range listeners {
		_ = ln.Close()
	}
}

type connectionLimits struct {
	mu     sync.Mutex
	total  int
	max    int
	perIP  int
	active map[netip.Addr]int
}

func (l *connectionLimits) acquire(ip netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total >= l.max || l.active[ip] >= l.perIP {
		return false
	}
	l.total++
	l.active[ip]++
	return true
}

func (l *connectionLimits) release(ip netip.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	l.active[ip]--
	if l.active[ip] == 0 {
		delete(l.active, ip)
	}
}

func acceptLoop(ln net.Listener, udpAddr *net.UDPAddr, limits *connectionLimits, idle, frame time.Duration) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Printf("accept: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		addr, ok := conn.RemoteAddr().(*net.TCPAddr)
		if !ok {
			_ = conn.Close()
			continue
		}
		ip := addr.AddrPort().Addr().Unmap()
		if !limits.acquire(ip) {
			_ = conn.Close()
			continue
		}
		go func() {
			defer limits.release(ip)
			handleConn(conn, udpAddr, idle, frame)
		}()
	}
}

func handleConn(tcp net.Conn, udpAddr *net.UDPAddr, idle, frame time.Duration) {
	defer tcp.Close()
	udp, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		log.Printf("udp dial %s: %v", udpAddr, err)
		return
	}
	defer udp.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = tcpToUDP(tcp, udp, idle, frame)
		_ = tcp.Close()
		_ = udp.Close()
	}()
	go func() {
		defer wg.Done()
		_ = udpToTCP(udp, tcp, idle, frame)
		_ = tcp.Close()
		_ = udp.Close()
	}()
	wg.Wait()
}

func tcpToUDP(tcp net.Conn, udp *net.UDPConn, idle, frame time.Duration) error {
	buf := make([]byte, maxDatagramSize)
	for {
		var hdr [2]byte
		if err := tcp.SetReadDeadline(time.Now().Add(idle)); err != nil {
			return err
		}
		if _, err := io.ReadFull(tcp, hdr[:]); err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(hdr[:]))
		if n > len(buf) {
			return errors.New("invalid datagram length")
		}
		if n == 0 {
			continue
		}
		if err := tcp.SetReadDeadline(time.Now().Add(frame)); err != nil {
			return err
		}
		if _, err := io.ReadFull(tcp, buf[:n]); err != nil {
			return err
		}
		if err := udp.SetWriteDeadline(time.Now().Add(frame)); err != nil {
			return err
		}
		if _, err := udp.Write(buf[:n]); err != nil {
			return err
		}
	}
}

func udpToTCP(udp *net.UDPConn, tcp net.Conn, idle, frame time.Duration) error {
	buf := make([]byte, maxDatagramSize)
	for {
		if err := udp.SetReadDeadline(time.Now().Add(idle)); err != nil {
			return err
		}
		n, err := udp.Read(buf)
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		var hdr [2]byte
		binary.BigEndian.PutUint16(hdr[:], uint16(n))
		if err := tcp.SetWriteDeadline(time.Now().Add(frame)); err != nil {
			return err
		}
		if _, err := tcp.Write(hdr[:]); err != nil {
			return err
		}
		if _, err := tcp.Write(buf[:n]); err != nil {
			return err
		}
	}
}

func init() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[tcpunderlay] ")
}
