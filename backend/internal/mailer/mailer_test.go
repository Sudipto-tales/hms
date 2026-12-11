package mailer

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/mail"
	"strings"
	"testing"
)

// fakeSMTP accepts one message and hands over what it received.
func fakeSMTP(t *testing.T) (addr string, got <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	out := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		var data strings.Builder
		inData := false
		_, _ = fmt.Fprint(c, "220 test\r\n")
		for s := bufio.NewScanner(c); s.Scan(); {
			line := s.Text()
			switch {
			case inData && line == ".":
				inData = false
				out <- data.String()
				_, _ = fmt.Fprint(c, "250 ok\r\n")
			case inData:
				data.WriteString(line + "\r\n")
			case line == "DATA":
				inData = true
				_, _ = fmt.Fprint(c, "354 go\r\n")
			case line == "QUIT":
				_, _ = fmt.Fprint(c, "221 bye\r\n")
			default:
				_, _ = fmt.Fprint(c, "250 ok\r\n")
			}
		}
	}()
	return l.Addr().String(), out
}

func TestSend(t *testing.T) {
	addr, got := fakeSMTP(t)
	text := strings.Repeat("নমস্কার open the link\n", 20)
	err := SMTP{Addr: addr, From: "HMS <no-reply@hms.com>"}.Send(context.Background(),
		Message{To: "a@b.in", Subject: "Hi\r\nBcc: x@y.in", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(<-got))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" || m.Header.Get("To") != "<a@b.in>" {
		t.Fatalf("headers: %v", m.Header)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, m.Body))
	if err != nil || strings.ReplaceAll(string(body), "\r\n", "\n") != text {
		t.Fatalf("body: %q %v", body, err)
	}
}

func TestRequireTLS(t *testing.T) {
	addr, _ := fakeSMTP(t)
	err := SMTP{Addr: addr, From: "no-reply@hms.com", RequireTLS: true}.Send(context.Background(), Message{To: "a@b.in"})
	if err == nil || !strings.Contains(err.Error(), "encryption") {
		t.Fatal(err)
	}
}
