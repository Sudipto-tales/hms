package notify_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// provider is a fake MSG91 or Meta: it records what it was sent and answers as told.
type provider struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []call
	answer  int    // HTTP status; 0 = 200
	refusal string // MSG91 "type": "error"
}

type call struct {
	Path, Auth string
	Body       map[string]any
}

func fakeProvider(t *testing.T) *provider {
	p := &provider{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.calls = append(p.calls, call{r.URL.Path, r.Header.Get("Authorization") + r.Header.Get("authkey"), body})
		if p.answer != 0 {
			w.WriteHeader(p.answer)
			_, _ = w.Write([]byte(`{"error":{"message":"Invalid OAuth access token."}}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v5/flow") {
			if p.refusal != "" {
				_, _ = w.Write([]byte(`{"type":"error","message":"` + p.refusal + `"}`))
				return
			}
			_, _ = w.Write([]byte(`{"type":"success","message":"req-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"messages":[{"id":"wamid.1"}]}`))
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *provider) all() []call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]call(nil), p.calls...)
}

// mailbox is a fake SMTP server without encryption, as Mailpit is.
type mailbox struct {
	net.Listener
	mu   sync.Mutex
	mail []string
}

func fakeSMTP(t *testing.T) *mailbox {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &mailbox{Listener: l}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m
}

func (m *mailbox) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	say("220 fake")
	var data strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			say("250 fake")
		case cmd == "DATA":
			say("354 go on")
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			m.mu.Lock()
			m.mail = append(m.mail, data.String())
			m.mu.Unlock()
			say("250 queued")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (m *mailbox) all() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.mail...)
}

func (m *mailbox) port() string {
	return m.Addr().(*net.TCPAddr).AddrPort().String()[len("127.0.0.1:"):]
}
