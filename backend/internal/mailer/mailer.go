// Package mailer sends the platform's own email (gap G8).
package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

type Message struct{ To, Subject, Text string }

type Mailer interface {
	Send(ctx context.Context, m Message) error
}

type SMTP struct {
	Addr, User, Pass, From string
	// ServerName is the name for TLS when Addr is an IP address already looked up.
	ServerName string
	// RequireTLS refuses to send over an unencrypted connection. Off only for the local Mailpit.
	RequireTLS bool
}

const timeout = 15 * time.Second

func (s SMTP) Send(ctx context.Context, m Message) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("send email: %w", err)
		}
	}()
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return err
	}
	c, conn, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(encode(from, m)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func encode(from *mail.Address, m Message) []byte {
	var b bytes.Buffer
	// mail.Address and mime.QEncoding also neutralise line breaks in the values.
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from, &mail.Address{Address: m.To},
		mime.QEncoding.Encode("utf-8", m.Subject), time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	body := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(m.Text, "\n", "\r\n")))
	for len(body) > 76 {
		b.WriteString(body[:76] + "\r\n")
		body = body[76:]
	}
	b.WriteString(body + "\r\n")
	return b.Bytes()
}

// connect dials, encrypts and signs in: everything before the first message.
func (s SMTP) connect(ctx context.Context) (*smtp.Client, net.Conn, error) {
	host, _, err := net.SplitHostPort(s.Addr)
	if err != nil {
		return nil, nil, err
	}
	if s.ServerName != "" {
		host = s.ServerName
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", s.Addr)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (*smtp.Client, net.Conn, error) { _ = conn.Close(); return nil, nil, err }
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return fail(err)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fail(err)
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return fail(err)
		}
	} else if s.RequireTLS {
		return fail(errors.New("the mail server doesn't offer encryption"))
	}
	if s.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Pass, host)); err != nil {
			return fail(err)
		}
	}
	return c, conn, nil
}

// Hello connects and signs in without sending anything: the System Check's email probe.
func (s SMTP) Hello(ctx context.Context) error {
	c, conn, err := s.connect(ctx)
	if err != nil {
		return fmt.Errorf("mail server: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return c.Quit()
}
