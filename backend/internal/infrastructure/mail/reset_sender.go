package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	stdmail "net/mail"
	"net/smtp"
	"strconv"
)

type ResetSender struct {
	host, addr, from, username, password string
}

func NewResetSender(host string, port int, from, username, password string) (*ResetSender, error) {
	addr, err := stdmail.ParseAddress(from)
	if err != nil || addr.Address != from || host == "" || port < 1 || port > 65535 || username == "" || password == "" {
		return nil, errors.New("invalid password recovery SMTP configuration")
	}
	return &ResetSender{host, net.JoinHostPort(host, strconv.Itoa(port)), from, username, password}, nil
}

func (s *ResetSender) SendResetCode(ctx context.Context, email, code string) error {
	to, err := stdmail.ParseAddress(email)
	if err != nil || to.Address != email {
		return errors.New("invalid password recovery recipient")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return errors.New("password recovery SMTP connection failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return errors.New("password recovery SMTP greeting failed")
	}
	defer client.Close()
	if err := client.StartTLS(&tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}); err != nil {
		return errors.New("password recovery SMTP TLS failed")
	}
	if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
		return errors.New("password recovery SMTP authentication failed")
	}
	if err := client.Mail(s.from); err != nil {
		return errors.New("password recovery SMTP sender rejected")
	}
	if err := client.Rcpt(email); err != nil {
		return errors.New("password recovery SMTP recipient rejected")
	}
	data, err := client.Data()
	if err != nil {
		return errors.New("password recovery SMTP message rejected")
	}
	if _, err := fmt.Fprintf(data, "From: %s\r\nTo: %s\r\nSubject: StreamPass password reset\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"+
		"Код восстановления StreamPass:\r\n\r\n%s\r\n\r\n"+
		"Код действует один час. Если вы не запрашивали сброс, проигнорируйте письмо.\r\n", s.from, email, code); err != nil {
		return errors.New("password recovery SMTP message write failed")
	}
	if err := data.Close(); err != nil {
		return errors.New("password recovery SMTP message rejected")
	}
	return nil
}
