package notify_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"

	"hms/internal/apitest"
	"hms/internal/notify"
	"hms/internal/platformauth"
)

type body = apitest.Body

const token = "EAAGsecret-token-9876"

var ctx = context.Background()

type world struct {
	s         *apitest.Server
	owner     *apitest.Browser
	meta, sms *provider
	mail      *mailbox
	id, slug  string
	base      string
}

func newWorld(t *testing.T) *world {
	s := apitest.New(t)
	w := &world{s: s, owner: s.As("owner"), meta: fakeProvider(t), sms: fakeProvider(t), mail: fakeSMTP(t)}
	s.Notify.Providers.Meta, s.Notify.Providers.MSG91 = w.meta.URL, w.sms.URL
	w.slug = "n" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	w.id = s.AddHospital(w.slug, "Sun")
	w.base = platformauth.Prefix + "/tenants/" + w.id
	return w
}

func (w *world) whatsapp(t *testing.T, label string) string {
	t.Helper()
	r := w.owner.Do("POST", w.base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": label,
		"fields": body{"phone_number_id": "1234567890", "access_token": token, "waba_id": "998877665"}}).Want(t, 201, "")
	return r.Body["channel"].(map[string]any)["id"].(string)
}

func (w *world) email(t *testing.T) string {
	t.Helper()
	r := w.owner.Do("POST", w.base+"/channels", body{"channel": "email", "provider": "smtp", "label": "Main",
		"fields": body{"host": "127.0.0.1", "port": w.mail.port(), "from_email": "no-reply@sun.example", "from_name": "Sun"}}).Want(t, 201, "")
	return r.Body["channel"].(map[string]any)["id"].(string)
}

func (w *world) template(t *testing.T, channel string) {
	t.Helper()
	b := body{"key": "appointment_booked", "channel": channel, "body": "Hi {{name}}, see you at {{time}}.", "ref": "appt_v1", "approved": true}
	if channel == "email" {
		b["subject"] = "Your appointment, {{name}}"
	}
	w.owner.Do("POST", w.base+"/templates", b).Want(t, 201, "")
}

// work is the worker taking every queued message once.
func (w *world) work() (retry int) {
	jobs := w.s.Sends
	w.s.Sends = nil
	for _, j := range jobs {
		b, _ := json.Marshal(j)
		if err := w.s.Notify.Handle(ctx, asynq.NewTask(notify.Task, b)); err != nil {
			w.s.Sends = append(w.s.Sends, j) // asynq would run it again
			retry++
		}
	}
	return retry
}

func (w *world) messages(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range w.owner.Do("GET", w.base+"/messages", nil).Want(t, 200, "").Body["messages"].([]any) {
		out = append(out, m.(map[string]any))
	}
	return out
}

func (w *world) channel(t *testing.T, id string) map[string]any {
	t.Helper()
	for _, c := range w.owner.Do("GET", w.base+"/channels", nil).Want(t, 200, "").Body["channels"].([]any) {
		if c.(map[string]any)["id"] == id {
			return c.(map[string]any)
		}
	}
	t.Fatal("no channel", id)
	return nil
}

func TestChannelsKeepSecrets(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	w := newWorld(t)
	providers := w.owner.Do("GET", platformauth.Prefix+"/channel-providers", nil).Want(t, 200, "").Raw
	for _, p := range []string{"smtp", "msg91", "meta_whatsapp", `"secret":true`} {
		if !strings.Contains(providers, p) {
			t.Error("providers lack", p)
		}
	}
	w.s.As("owner").Stale().Do("POST", w.base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": "X", "fields": body{}}).Want(t, 403, "reauth_required")
	id := w.whatsapp(t, "Transactional")
	c := w.channel(t, id)
	if c["secrets"].(map[string]any)["access_token"] != "••••9876" || c["status"] != "unverified" || c["settings"].(map[string]any)["waba_id"] != "998877665" {
		t.Error(c)
	}

	// Changed without retyping the token: the old one is kept.
	w.owner.Do("PUT", w.base+"/channels/"+id, body{"provider": "meta_whatsapp", "label": "Transactional",
		"fields": body{"phone_number_id": "1234567899", "access_token": "", "waba_id": "998877665"}}).Want(t, 200, "")
	r := w.owner.Do("POST", w.base+"/channels/"+id+"/test", body{"to": "98300 12345", "template": "hello_world", "language": "en_US"}).Want(t, 200, "")
	if r.Body["ok"] != true {
		t.Fatal(r.Raw)
	}
	got := w.meta.all()[0]
	if got.Path != "/v21.0/1234567899/messages" || got.Auth != "Bearer "+token || got.Body["to"] != "919830012345" {
		t.Error(got)
	}
	if w.channel(t, id)["status"] != "verified" {
		t.Error("not verified")
	}
	w.meta.answer = 401
	r = w.owner.Do("POST", w.base+"/channels/"+id+"/test", body{"to": "9830012345", "template": "hello_world"}).Want(t, 200, "")
	if c := w.channel(t, id); r.Body["ok"] != false || c["status"] != "failing" || !strings.Contains(c["lastError"].(string), "Invalid OAuth access token") {
		t.Error(r.Raw, c)
	}

	// Nowhere but sealed in its row.
	var sealed []byte
	var audit string
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT secrets FROM tenant_channels WHERE id = $1", id).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT coalesce(string_agg(details::text, ' '), '') FROM platform_audit_log WHERE target_id = $1", w.id).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	all := string(sealed) + audit + logs.String() + w.owner.Do("GET", w.base+"/channels", nil).Raw + w.s.Admin(w.slug).Do("GET", "/api/v1/app/channels", nil).Raw
	if strings.Contains(all, token) || strings.Contains(all, "EAAGsecret") {
		t.Error("the token shows somewhere")
	}
	if !strings.Contains(audit, "Meta Cloud API") || !strings.Contains(audit, "failing") {
		t.Error("audit:", audit)
	}
	// Another hospital's row can't be opened with this one's: the ID is sealed in.
	if _, err := w.s.Notify.Box.Open(sealed, "k1", uuid.NewString()); err == nil {
		t.Error("opened as another channel")
	}
}

func TestRetriesThenFallback(t *testing.T) {
	w := newWorld(t)
	wa, mail := w.whatsapp(t, "Transactional"), w.email(t)
	w.template(t, "whatsapp")
	w.template(t, "email")
	w.owner.Do("PUT", w.base+"/routing", body{"routes": []body{{"purpose": "appointment", "primary": wa, "fallback": mail}}}).Want(t, 204, "")
	tid := uuid.MustParse(w.id)

	// A healthy send.
	if _, err := w.s.Notify.Send(ctx, tid, notify.Message{Purpose: "appointment", Template: "appointment_booked", Phone: "+919830012345", Email: "ravi@example.com",
		Data: map[string]string{"name": "Ravi", "time": "10:30"}}); err != nil {
		t.Fatal(err)
	}
	if w.work() != 0 {
		t.Fatal("retried")
	}
	sent := w.meta.all()[0].Body["template"].(map[string]any)
	if sent["name"] != "appt_v1" || !strings.Contains(mustJSON(sent), `"text":"Ravi"`) || !strings.Contains(mustJSON(sent), `"text":"10:30"`) {
		t.Error(sent)
	}

	// WhatsApp is down: three more tries, then email.
	w.meta.answer = 500
	if _, err := w.s.Notify.Send(ctx, tid, notify.Message{Purpose: "appointment", Template: "appointment_booked", Phone: "+919830012345", Email: "ravi@example.com",
		Data: map[string]string{"name": "Ravi", "time": "11:00"}}); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if w.work() != 1 {
			t.Fatal("try", i+1, "didn't fail")
		}
	}
	if w.work() != 0 {
		t.Fatal("the fallback failed:", w.messages(t)[0])
	}
	if n := len(w.meta.all()); n != 5 {
		t.Error(n, "WhatsApp calls")
	}
	mails := w.mail.all()
	if len(mails) != 1 || !strings.Contains(mails[0], "Subject: Your appointment, Ravi") || !strings.Contains(decoded(mails[0]), "see you at 11:00") {
		t.Fatal(mails)
	}
	m := w.messages(t)
	if m[0]["status"] != "sent" || m[0]["fallback"] != true || m[0]["channel"] != "email" || m[0]["to"] != "r•••@example.com · ••••••2345" {
		t.Error(m[0])
	}
	if w.channel(t, wa)["status"] != "failing" {
		t.Error("WhatsApp not marked failing")
	}
	// Nothing personal stays once it is sent.
	var left int
	if err := w.s.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND (email <> '' OR phone <> '' OR data <> '{}')", w.id).Scan(&left); err != nil || left != 0 {
		t.Error(left, err)
	}
	// Running a finished job again sends nothing.
	w.meta.answer = 0
	if _, err := w.s.Notify.Send(ctx, tid, notify.Message{Purpose: "appointment", Template: "appointment_booked", Phone: "+919830012345",
		Data: map[string]string{"name": "Ravi", "time": "12:00"}}); err != nil {
		t.Fatal(err)
	}
	jobs := append([]notify.Job(nil), w.s.Sends...)
	w.work()
	w.s.Sends = jobs
	w.work()
	if n := len(w.meta.all()); n != 6 {
		t.Error("sent twice:", n)
	}
	if w.channel(t, wa)["status"] != "verified" {
		t.Error("a send that works should clear failing")
	}
}

func TestEverythingFails(t *testing.T) {
	w := newWorld(t)
	sms := w.owner.Do("POST", w.base+"/channels", body{"channel": "sms", "provider": "msg91", "label": "OTP",
		"fields": body{"auth_key": "msg91-key-1234", "sender_id": "sunhos"}}).Want(t, 201, "").Body["channel"].(map[string]any)["id"].(string)
	w.owner.Do("POST", w.base+"/templates", body{"key": "login_code", "channel": "sms", "body": "Your code is {{code}}", "ref": "flow-1", "approved": true}).Want(t, 201, "")
	w.owner.Do("PUT", w.base+"/routing", body{"routes": []body{{"purpose": "otp", "primary": sms}}}).Want(t, 204, "")
	w.sms.refusal = "Invalid template"
	if _, err := w.s.Notify.Send(ctx, uuid.MustParse(w.id), notify.Message{Purpose: "otp", Template: "login_code", Phone: "+919830012345", Data: map[string]string{"code": "123456"}}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		w.work()
	}
	if w.work() != 0 || len(w.s.Sends) != 0 {
		t.Fatal("kept trying")
	}
	got := w.sms.all()[0]
	if got.Auth != "msg91-key-1234" || got.Body["sender"] != "SUNHOS" || !strings.Contains(mustJSON(got.Body), `"code":"123456"`) || !strings.Contains(mustJSON(got.Body), `"mobiles":"919830012345"`) {
		t.Error(got)
	}
	m := w.messages(t)[0]
	if m["status"] != "failed" || m["attempts"] != 4.0 || !strings.Contains(m["error"].(string), "Invalid template") {
		t.Error(m)
	}
}

func TestSendRules(t *testing.T) {
	w := newWorld(t)
	tid := uuid.MustParse(w.id)
	wa, mail := w.whatsapp(t, "Transactional"), w.email(t)
	other := w.whatsapp(t, "Marketing")
	msg := notify.Message{Purpose: "appointment", Template: "appointment_booked", Phone: "+919830012345", Data: map[string]string{"name": "Ravi", "time": "9"}}
	if _, err := w.s.Notify.Send(ctx, tid, msg); !errors.Is(err, notify.ErrNoRoute) {
		t.Error(err)
	}
	if _, err := w.s.Notify.Send(ctx, tid, notify.Message{Purpose: "marketing", Template: "x", Phone: "+919830012345"}); !errors.Is(err, notify.ErrNoConsent) {
		t.Error(err)
	}
	// Promotions can't use the OTP sender.
	r := w.owner.Do("PUT", w.base+"/routing", body{"routes": []body{{"purpose": "otp", "primary": wa}, {"purpose": "marketing", "primary": other, "fallback": wa}}}).Want(t, 422, "invalid_input")
	if r.Field("marketing") == "" {
		t.Error(r.Raw)
	}
	w.owner.Do("PUT", w.base+"/routing", body{"routes": []body{{"purpose": "appointment", "primary": wa, "fallback": mail}}}).Want(t, 204, "")
	// A template not yet approved by Meta goes straight to the fallback, which has none: no pointless retries.
	w.owner.Do("POST", w.base+"/templates", body{"key": "appointment_booked", "channel": "whatsapp", "body": "Hi {{name}} {{time}}", "ref": "a"}).Want(t, 201, "")
	if _, err := w.s.Notify.Send(ctx, tid, msg); err != nil {
		t.Fatal(err)
	}
	w.work()
	w.work()
	if len(w.s.Sends) != 0 || len(w.meta.all()) != 0 {
		t.Fatal("tried to send an unapproved template")
	}
	if m := w.messages(t)[0]; m["status"] != "failed" || m["fallback"] != true || !strings.Contains(m["error"].(string), "no email template") {
		t.Error(m)
	}
	if w.channel(t, wa)["status"] != "unverified" {
		t.Error("a template problem isn't the channel's fault")
	}
	// The routed channel can't be removed; an unrouted one can.
	w.owner.Do("DELETE", w.base+"/channels/"+wa, nil).Want(t, 409, "in_use")
	w.owner.Do("DELETE", w.base+"/channels/"+other, nil).Want(t, 204, "")
	w.owner.Do("DELETE", w.base+"/channels/"+other, nil).Want(t, 404, "not_found")

	// A sample goes through the same path.
	w.owner.Do("PUT", w.base+"/templates/"+templateID(t, w, "whatsapp"), body{"key": "appointment_booked", "channel": "whatsapp", "body": "Hi {{name}} {{time}}", "ref": "a", "approved": true}).Want(t, 200, "")
	w.owner.Do("POST", w.base+"/messages/sample", body{"purpose": "appointment", "template": "appointment_booked", "phone": "98300 12345"}).Want(t, 202, "")
	w.owner.Do("POST", w.base+"/messages/sample", body{"purpose": "billing", "template": "appointment_booked", "phone": "98300 12345"}).Want(t, 409, "no_route")
	w.work()
	if calls := w.meta.all(); len(calls) != 1 || !strings.Contains(mustJSON(calls[0].Body), `"text":"Test"`) {
		t.Error(calls)
	}
}

func templateID(t *testing.T, w *world, channel string) string {
	t.Helper()
	for _, x := range w.owner.Do("GET", w.base+"/channels", nil).Body["templates"].([]any) {
		if x.(map[string]any)["channel"] == channel {
			return x.(map[string]any)["id"].(string)
		}
	}
	t.Fatal("no template")
	return ""
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	add := func(channel, provider string, fields body) apitest.Reply {
		return w.owner.Do("POST", w.base+"/channels", body{"channel": channel, "provider": provider, "label": "L", "fields": fields})
	}
	good := body{"host": "smtp.example.com", "port": "587", "from_email": "a@b.com"}
	for field, v := range map[string]any{"host": "", "port": "70000", "from_email": "x", "username": strings.Repeat("a", 201), "nope": "1"} {
		f := body{}
		for k, x := range good {
			f[k] = x
		}
		f[field] = v
		if r := add("email", "smtp", f); r.Code != 422 || r.Field(field) == "" {
			t.Error(field, r.Code, r.Raw)
		}
	}
	for field, v := range map[string]string{"sender_id": "SUN1", "auth_key": ""} {
		f := body{"auth_key": "k", "sender_id": "SUNHOS"}
		f[field] = v
		if r := add("sms", "msg91", f); r.Code != 422 || r.Field(field) == "" {
			t.Error(field, r.Code, r.Raw)
		}
	}
	if r := add("whatsapp", "meta_whatsapp", body{"phone_number_id": "12ab", "access_token": "t", "waba_id": "1"}); r.Field("phone_number_id") == "" || r.Field("waba_id") == "" {
		t.Error(r.Raw)
	}
	add("sms", "smtp", good).Want(t, 422, "invalid_input")
	add("email", "nope", good).Want(t, 422, "invalid_input")
	if r := w.owner.Do("POST", w.base+"/channels", body{"channel": "email", "provider": "smtp", "label": "", "fields": good}); r.Field("label") == "" {
		t.Error(r.Raw)
	}
	add("email", "smtp", good).Want(t, 201, "")
	if r := add("email", "smtp", good); r.Field("label") == "" {
		t.Error("same label twice:", r.Raw)
	}
	for field, v := range map[string]any{"key": "Bad Key", "channel": "fax", "body": "", "language": "english"} {
		b := body{"key": "k1", "channel": "sms", "body": "x", "ref": "r", field: v}
		if r := w.owner.Do("POST", w.base+"/templates", b); r.Code != 422 || r.Field(field) == "" {
			t.Error(field, r.Raw)
		}
	}
	if r := w.owner.Do("POST", w.base+"/templates", body{"key": "k1", "channel": "sms", "body": "x"}); r.Field("ref") == "" {
		t.Error("sms needs the DLT template:", r.Raw)
	}
	for _, routes := range []any{[]body{{"purpose": "fax", "primary": uuid.NewString()}}, []body{{"purpose": "otp", "primary": uuid.NewString()}}, "x"} {
		w.owner.Do("PUT", w.base+"/routing", body{"routes": routes}).Want(t, 422, "invalid_input")
	}
	w.owner.Do("POST", w.base+"/channels/"+uuid.NewString()+"/test", body{"to": "a@b.com"}).Want(t, 404, "not_found")
	w.owner.Do("POST", w.base+"/messages/sample", body{"purpose": "otp", "template": "k1"}).Want(t, 422, "invalid_input")
}

func TestDoubleSubmit(t *testing.T) {
	w := newWorld(t)
	var wg sync.WaitGroup
	codes := make([]int, 5)
	for i := range codes {
		wg.Go(func() {
			codes[i] = w.owner.Do("POST", w.base+"/templates", body{"key": "same", "channel": "sms", "body": "x", "ref": "r"}).Code
		})
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == 201 {
			created++
		}
	}
	if created != 1 {
		t.Error(codes)
	}
}

func TestRolesAndHospitals(t *testing.T) {
	w := newWorld(t)
	id := w.whatsapp(t, "Transactional")
	// Another hospital in the same server.
	otherSlug := "o" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	other := platformauth.Prefix + "/tenants/" + w.s.AddHospital(otherSlug, "Moon")
	w.owner.Do("PUT", other+"/channels/"+id, body{"provider": "meta_whatsapp", "label": "X", "fields": body{}}).Want(t, 404, "not_found")
	w.owner.Do("DELETE", other+"/channels/"+id, nil).Want(t, 404, "not_found")
	w.owner.Do("PUT", other+"/routing", body{"routes": []body{{"purpose": "otp", "primary": id}}}).Want(t, 422, "invalid_input")
	if r := w.owner.Do("GET", other+"/channels", nil).Want(t, 200, ""); strings.Contains(r.Raw, id) {
		t.Error("another hospital's channel")
	}
	w.owner.Do("GET", platformauth.Prefix+"/tenants/"+uuid.NewString()+"/channels", nil).Want(t, 404, "not_found")

	for _, role := range platformauth.Roles {
		br := w.s.As(role)
		if r := br.Do("GET", w.base+"/channels", nil); r.Code != 200 { // every role reads, Developer too (G5)
			t.Error(role, "read", r.Code)
		}
		if role == "owner" || role == "support" {
			continue
		}
		br.Do("POST", w.base+"/templates", body{"key": "kk", "channel": "sms", "body": "x", "ref": "r"}).Want(t, 403, "forbidden")
		br.Do("PUT", w.base+"/routing", body{"routes": []body{}}).Want(t, 403, "forbidden")
		br.Do("POST", w.base+"/channels/"+id+"/test", body{"to": "x"}).Want(t, 403, "forbidden")
		br.Do("DELETE", w.base+"/channels/"+id, nil).Want(t, 403, "forbidden")
	}
	w.s.As("support").Do("POST", w.base+"/templates", body{"key": "kk", "channel": "sms", "body": "x", "ref": "r"}).Want(t, 201, "")

	// The hospital sees its own channels' state, nothing secret, and not its neighbour's.
	r := w.s.Admin(w.slug).Do("GET", "/api/v1/app/channels", nil).Want(t, 200, "")
	if !strings.Contains(r.Raw, id) || strings.Contains(r.Raw, "1234567890") || strings.Contains(r.Raw, "••••") {
		t.Error(r.Raw)
	}
	if r := w.s.Admin(otherSlug).Do("GET", "/api/v1/app/channels", nil).Want(t, 200, ""); strings.Contains(r.Raw, id) {
		t.Error("neighbour's channel")
	}
	w.s.Hospital(w.slug).Do("GET", "/api/v1/app/channels", nil).Want(t, 401, "not_signed_in")
}

// decoded is the body of a mail the mailer wrote in base64.
func decoded(mail string) string {
	_, b64, _ := strings.Cut(mail, "\r\n\r\n")
	out, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(b64, "\r\n", ""))
	return string(out)
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
