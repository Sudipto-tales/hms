package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"hms/internal/mailer"
)

// Outgoing is one message as a provider sends it.
type Outgoing struct {
	To       string // an email address, or a phone number as +91…
	Subject  string
	Body     string
	Ref      string // the approved template's name or ID at the provider
	Language string
	Vars     []Var // in the order they appear in the text
}

type Var struct{ Name, Value string }

// An adapter sends through one provider. settings holds every field of the provider's form, secrets included.
type adapter func(ctx context.Context, settings map[string]string, m Outgoing) (ref string, err error)

// Providers knows how to reach each provider. Tests point the addresses at fakes.
type Providers struct {
	HTTP  *http.Client
	MSG91 string
	Meta  string
	// Local development may send to Mailpit on a private address; live, a hospital's settings must not reach inside our network.
	AllowPrivate bool
}

func LiveProviders(local bool) *Providers {
	return &Providers{HTTP: &http.Client{Timeout: 20 * time.Second}, MSG91: "https://control.msg91.com", Meta: "https://graph.facebook.com", AllowPrivate: local}
}

func (p *Providers) adapter(key string) (adapter, bool) {
	switch key {
	case "smtp":
		return p.smtp, true
	case "msg91":
		return p.msg91, true
	case "meta_whatsapp":
		return p.meta, true
	}
	return nil, false
}

var errPrivate = errors.New("this server is on a private network address")

// publicAddr resolves host once and refuses private, loopback and link-local addresses.
func (p *Providers) publicAddr(ctx context.Context, host string, port int) (string, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("the server %s can't be found", host)
	}
	ip := ips[0].Unmap()
	if !p.AllowPrivate && !public(ip) {
		return "", errPrivate
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

func public(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

func (p *Providers) smtp(ctx context.Context, s map[string]string, m Outgoing) (string, error) {
	port, _ := strconv.Atoi(s["port"])
	addr, err := p.publicAddr(ctx, s["host"], port)
	if err != nil {
		return "", err
	}
	from := s["from_email"]
	if s["from_name"] != "" {
		from = fmt.Sprintf("%q <%s>", s["from_name"], s["from_email"])
	}
	// The address is the resolved one, so a changed DNS answer can't redirect us; the name is kept for TLS.
	send := mailer.SMTP{Addr: addr, ServerName: s["host"], User: s["username"], Pass: s["password"], From: from, RequireTLS: !p.AllowPrivate}
	return "", send.Send(ctx, mailer.Message{To: m.To, Subject: m.Subject, Text: m.Body})
}

func (p *Providers) msg91(ctx context.Context, s map[string]string, m Outgoing) (string, error) {
	to := map[string]string{"mobiles": strings.TrimPrefix(m.To, "+")}
	for _, v := range m.Vars {
		to[v.Name] = v.Value
	}
	body := map[string]any{"template_id": m.Ref, "sender": s["sender_id"], "short_url": "0", "recipients": []any{to}}
	var answer struct{ Type, Message string }
	err := p.post(ctx, p.MSG91+"/api/v5/flow", map[string]string{"authkey": s["auth_key"]}, body, &answer)
	if err == nil && answer.Type != "success" {
		err = fmt.Errorf("MSG91 refused it: %s", short(answer.Message))
	}
	return answer.Message, err
}

func (p *Providers) meta(ctx context.Context, s map[string]string, m Outgoing) (string, error) {
	template := map[string]any{"name": m.Ref, "language": map[string]string{"code": m.Language}}
	if len(m.Vars) > 0 {
		params := []map[string]string{}
		for _, v := range m.Vars {
			params = append(params, map[string]string{"type": "text", "text": v.Value})
		}
		template["components"] = []any{map[string]any{"type": "body", "parameters": params}}
	}
	body := map[string]any{"messaging_product": "whatsapp", "to": strings.TrimPrefix(m.To, "+"), "type": "template", "template": template}
	var answer struct {
		Messages []struct{ ID string } `json:"messages"`
	}
	url := p.Meta + "/v21.0/" + s["phone_number_id"] + "/messages"
	if err := p.post(ctx, url, map[string]string{"Authorization": "Bearer " + s["access_token"]}, body, &answer); err != nil {
		return "", err
	}
	if len(answer.Messages) == 0 {
		return "", errors.New("WhatsApp gave no message ID")
	}
	return answer.Messages[0].ID, nil
}

// post sends JSON. Its errors never contain the request, which holds the secret.
func (p *Providers) post(ctx context.Context, url string, headers map[string]string, body, answer any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return errors.New("bad provider address")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := p.HTTP.Do(req)
	if err != nil {
		return errors.New("the provider can't be reached")
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return errors.New("the provider's answer was cut off")
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error   struct{ Message string } `json:"error"`
			Message string                   `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		why := e.Error.Message
		if why == "" {
			why = e.Message
		}
		return fmt.Errorf("the provider answered %d: %s", res.StatusCode, short(why))
	}
	if err := json.Unmarshal(data, answer); err != nil {
		return errors.New("the provider's answer can't be read")
	}
	return nil
}

func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
