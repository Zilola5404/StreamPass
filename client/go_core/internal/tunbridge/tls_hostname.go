package tunbridge

import (
	"bytes"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"time"
)

type readConn struct {
	net.Conn
	reader io.Reader
}

func (c readConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

type helloConn struct{ readConn }

// Suppress the TLS parser's alert. The real server receives the original bytes.
func (helloConn) Write(p []byte) (int, error) { return len(p), nil }

func readTLSHostname(conn net.Conn) (string, net.Conn) {
	if err := conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		return "", conn
	}
	defer conn.SetReadDeadline(time.Time{})

	var consumed bytes.Buffer
	reader := io.TeeReader(io.LimitReader(conn, 64*1024), &consumed)
	var host string
	parser := tls.Server(helloConn{readConn{Conn: conn, reader: reader}}, &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			host = hello.ServerName
			return nil, errors.New("ClientHello parsed")
		},
	})
	_ = parser.Handshake()
	if consumed.Len() == 0 {
		return host, conn
	}
	return host, readConn{Conn: conn, reader: io.MultiReader(&consumed, conn)}
}
