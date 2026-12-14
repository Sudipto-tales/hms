package appointments_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/platformauth"
	"hms/internal/tenant"
)

const (
	app     = tenant.Prefix
	console = platformauth.Prefix
)

type body = apitest.Body

var (
	ctx    = context.Background()
	phones atomic.Int64
	ist    = time.FixedZone("IST", 5*3600+1800)
)

type world struct {
	*apitest.Server
	t           *testing.T
	id, slug    string
	main, north string
	admin       *apitest.Browser
	doc         string
	monday      time.Time // the test's "today", 09:00 in India
}

// newWorld sets the clock to a Monday 09:00 in India and adds a doctor seeing patients at Main,
// Monday to Friday 10:00–14:00 in 15-minute slots.
func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	n := time.Now().In(ist).AddDate(0, 0, 3)
	for n.Weekday() != time.Monday {
		n = n.AddDate(0, 0, 1)
	}
	monday := time.Date(n.Year(), n.Month(), n.Day(), 9, 0, 0, 0, ist)
	s.Ahead = time.Until(monday)
	w := &world{Server: s, t: t, slug: "a" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16], monday: monday}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Standard'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	for name, at := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(at); err != nil {
			t.Fatal(err)
		}
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.doc = w.doctor("Test Doctor Rao")
	return w
}

func (w *world) doctor(name string) string {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "Cardiology", "regNo": fmt.Sprintf("TEST%06d", phones.Add(1)),
		"feePaise": 50000, "followupPaise": 30000, "followupDays": 7, "room": "OPD 3"}).Want(w.t, 201, "")
	var s []body
	for d := range 5 {
		s = append(s, body{"weekday": d, "starts": "10:00", "ends": "14:00", "slotMinutes": 15})
	}
	w.admin.Do("PUT", app+"/doctors/"+id+"/schedule/"+w.main, body{"sessions": s}).Want(w.t, 200, "")
	return id
}

func (w *world) patient(name string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("96%08d", phones.Add(1)),
		"sex": "F", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

// at is h:m on the test's Monday plus days, in India.
func (w *world) at(days, h, m int) string {
	d := w.monday.AddDate(0, 0, days)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, ist).Format(time.RFC3339)
}

func (w *world) booking(patient, at string, kv ...any) body {
	b := body{"key": uuid.NewString(), "patientId": patient, "doctorId": w.doc, "startsAt": at, "visit": "opd", "channel": "desk", "notes": "", "notify": true}
	for i := 0; i+1 < len(kv); i += 2 {
		b[kv[i].(string)] = kv[i+1]
	}
	return b
}

func (w *world) book(b *apitest.Browser, patient, at string, kv ...any) apitest.Reply {
	w.t.Helper()
	return b.Do("POST", app+"/appointments", w.booking(patient, at, kv...))
}

// as signs in a staff member holding a role with perms at branch ("" = every branch).
func (w *world) as(branch string, perms ...string) *apitest.Browser {
	w.t.Helper()
	b := w.Staff(w.slug)
	var role string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO roles (tenant_id, name) VALUES ($1, $2) RETURNING id::text", w.id, "R "+uuid.NewString()[:8]).Scan(&role); err != nil {
		w.t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1, $2, $3)", w.id, role, p); err != nil {
			w.t.Fatal(err)
		}
	}
	var at any
	if branch != "" {
		at = branch
	}
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, at); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	if branch == "" {
		b.Branch = w.main
	}
	return b
}

func (w *world) count(sql string, args ...any) (n int) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) audited(action string) int {
	return w.count("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action)
}

func (w *world) sent(template string) int {
	return w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = $2", w.id, template)
}

// whatsapp gives the hospital a channel for appointment messages; nothing is delivered in tests.
func (w *world) whatsapp() {
	w.t.Helper()
	base := console + "/tenants/" + w.id
	owner := w.As("owner")
	ch := owner.Do("POST", base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": "Main",
		"fields": body{"phone_number_id": "1234567890", "access_token": "test-token-value", "waba_id": "998877665"}}).Want(w.t, 201, "").Body["channel"].(map[string]any)["id"]
	owner.Do("PUT", base+"/routing", body{"routes": []body{{"purpose": "appointment", "primary": ch}}}).Want(w.t, 204, "")
}

func (w *world) list(b *apitest.Browser, query string) []map[string]any {
	w.t.Helper()
	r := b.Do("GET", app+"/appointments"+query, nil).Want(w.t, 200, "")
	var out []map[string]any
	for _, x := range r.Body["appointments"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func token(r apitest.Reply) float64 {
	t, _ := r.Body["token"].(float64)
	return t
}

func TestBookAndRunQueue(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	rahul, meera, walkin := w.patient("Test Rahul"), w.patient("Test Meera"), w.patient("Test Walkin")

	r := w.admin.Do("GET", app+"/appointments/slots?doctor="+w.doc, nil).Want(t, 200, "")
	if n := len(r.Body["slots"].([]any)); n != 16 {
		t.Fatalf("%d slots today", n)
	}

	b := w.booking(rahul, w.at(0, 10, 0))
	r = w.admin.Do("POST", app+"/appointments", b).Want(t, 201, "")
	id := r.Body["id"].(string)
	if r.Body["notified"] != true || w.sent("appointment_booked") != 1 {
		t.Fatal("no confirmation:", r.Raw)
	}
	if again := w.admin.Do("POST", app+"/appointments", b).Want(t, 200, ""); again.Body["id"] != id {
		t.Fatal("replay made another:", again.Raw)
	}
	w.book(w.admin, meera, w.at(0, 10, 0)).Want(t, 409, "slot_taken")
	w.book(w.admin, meera, w.at(0, 10, 7)).Want(t, 409, "slot_unavailable")
	w.book(w.admin, meera, w.at(6, 10, 0)).Want(t, 409, "slot_unavailable") // Sunday
	w.book(w.admin, meera, w.at(0, 8, 0)).Want(t, 409, "slot_unavailable")  // before the session
	w.book(w.admin, meera, w.at(1, 10, 0), "channel", "walk_in").Want(t, 409, "not_today")

	r = w.admin.Do("GET", app+"/appointments/slots?doctor="+w.doc, nil).Want(t, 200, "")
	if first := r.Body["slots"].([]any)[0].(map[string]any); first["taken"] != true {
		t.Fatal("10:00 not taken:", first)
	}
	list := w.list(w.admin, "")
	if len(list) != 1 || list[0]["patient"].(map[string]any)["name"] != "Test Rahul" || list[0]["doctor"] != "Test Doctor Rao" || list[0]["status"] != "booked" {
		t.Fatal(list)
	}

	w.admin.Do("POST", app+"/appointments/"+id+"/call", nil).Want(t, 409, "wrong_status")
	if tk := token(w.admin.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 200, "")); tk != 1 {
		t.Fatal("token", tk)
	}
	w.admin.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 409, "wrong_status")
	m := w.book(w.admin, meera, w.at(0, 10, 15)).Want(t, 201, "").Body["id"].(string)
	if tk := token(w.admin.Do("POST", app+"/appointments/"+m+"/check-in", nil).Want(t, 200, "")); tk != 2 {
		t.Fatal("token", tk)
	}
	wr := w.book(w.admin, walkin, w.at(0, 10, 30), "channel", "walk_in", "notify", false).Want(t, 201, "")
	if token(wr) != 3 || w.sent("appointment_booked") != 2 {
		t.Fatal("walk-in:", wr.Raw)
	}

	call := body{"doctorId": w.doc, "branchId": w.main}
	if tk := token(w.admin.Do("POST", app+"/appointments/call-next", call).Want(t, 200, "")); tk != 1 {
		t.Fatal("called", tk)
	}
	if tk := token(w.admin.Do("POST", app+"/appointments/call-next", call).Want(t, 200, "")); tk != 2 {
		t.Fatal("called", tk)
	}
	statuses := map[string]string{}
	for _, a := range w.list(w.admin, "") {
		statuses[a["id"].(string)] = a["status"].(string)
	}
	if statuses[id] != "completed" || statuses[m] != "with_doctor" {
		t.Fatal(statuses)
	}
	w.admin.Do("POST", app+"/appointments/"+m+"/complete", nil).Want(t, 200, "")
	w.admin.Do("POST", app+"/appointments/"+m+"/complete", nil).Want(t, 409, "wrong_status")
	w.admin.Do("POST", app+"/appointments/"+wr.Body["id"].(string)+"/call", nil).Want(t, 200, "")
	w.admin.Do("POST", app+"/appointments/call-next", call).Want(t, 409, "queue_empty")

	// Display: tokens and doctors, never patients.
	link := w.admin.Do("GET", app+"/appointments/display-link", nil).Want(t, 200, "").Body["token"].(string)
	tv := w.Hospital(w.slug)
	d := tv.Do("GET", app+"/display/"+link, nil).Want(t, 200, "")
	serving := d.Body["serving"].([]any)
	if len(serving) != 1 || serving[0].(map[string]any)["token"] != 3.0 || serving[0].(map[string]any)["room"] != "OPD 3" {
		t.Fatal(d.Raw)
	}
	if strings.Contains(d.Raw, "Test Walkin") || strings.Contains(d.Raw, "Test Rahul") {
		t.Fatal("names on the display:", d.Raw)
	}
	for _, bad := range []string{"x", "k1.AAAA", strings.Replace(link, ".", ".A", 1)} {
		tv.Do("GET", app+"/display/"+bad, nil).Want(t, 404, "not_found")
	}

	// Move, then cancel; each is told to the patient and kept in the history.
	later := w.book(w.admin, rahul, w.at(0, 11, 0)).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/appointments/"+later+"/no-show", nil).Want(t, 409, "too_early")
	w.admin.Do("PUT", app+"/appointments/"+later+"/time", body{"startsAt": w.at(0, 10, 15)}).Want(t, 409, "slot_taken")
	w.admin.Do("PUT", app+"/appointments/"+later+"/time", body{"startsAt": w.at(2, 11, 15)}).Want(t, 200, "")
	w.admin.Do("POST", app+"/appointments/"+later+"/cancel", body{"reason": "Patient is travelling"}).Want(t, 200, "")
	w.admin.Do("POST", app+"/appointments/"+later+"/cancel", body{"reason": "Again"}).Want(t, 409, "wrong_status")
	w.admin.Do("PUT", app+"/appointments/"+later+"/time", body{"startsAt": w.at(2, 11, 30)}).Want(t, 409, "not_booked")
	if w.sent("appointment_moved") != 1 || w.sent("appointment_cancelled") != 1 {
		t.Fatal("moved/cancelled messages")
	}
	// The cancelled slot is free again.
	w.book(w.admin, meera, w.at(2, 11, 15)).Want(t, 201, "")
	g := w.admin.Do("GET", app+"/appointments/"+later, nil).Want(t, 200, "")
	evs := g.Body["events"].([]any)
	if len(evs) != 3 || evs[2].(map[string]any)["reason"] != "Patient is travelling" || evs[0].(map[string]any)["by"] == "" {
		t.Fatal(g.Raw)
	}

	for action, n := range map[string]int{"appointment.booked": 5, "appointment.checked_in": 2, "appointment.called": 3, "appointment.completed": 1,
		"appointment.moved": 1, "appointment.cancelled": 1, "appointment.display_opened": 1} {
		if got := w.audited(action); got != n {
			t.Errorf("%s audited %d times, want %d", action, got, n)
		}
	}
	if n := w.count("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND details::text ILIKE '%test %'", w.id); n != 0 {
		t.Error("patient names in the audit log")
	}
}

// Two clerks, the same slot, the same moment: exactly one booking.
func TestNoDoubleBooking(t *testing.T) {
	w := newWorld(t)
	clerks := []*apitest.Browser{w.as(w.main, "appointment:create", "patient:create"), w.as(w.main, "appointment:create")}
	ids := make([]string, 8)
	for i := range ids {
		ids[i] = w.patient(fmt.Sprintf("Test Race %d", i))
	}
	var wg sync.WaitGroup
	codes := make([]int, len(ids))
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = clerks[i%2].Do("POST", app+"/appointments", w.booking(ids[i], w.at(1, 10, 0))).Code
		}()
	}
	wg.Wait()
	made := 0
	for _, c := range codes {
		switch c {
		case 201:
			made++
		case 409:
		default:
			t.Error("code", c)
		}
	}
	if made != 1 || w.count("SELECT count(*) FROM appointments WHERE tenant_id = $1", w.id) != 1 {
		t.Fatal("bookings made:", made, codes)
	}
	// The same for check-in: tokens never repeat.
	for i := range 6 {
		w.book(w.admin, ids[i], w.at(0, 10, 15*i)).Want(t, 201, "")
	}
	var list []string
	for _, a := range w.list(w.admin, "") {
		list = append(list, a["id"].(string))
	}
	for _, id := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			clerks[0].Do("POST", app+"/appointments/"+id+"/check-in", nil)
		}()
	}
	wg.Wait()
	if n := w.count("SELECT count(DISTINCT token) FROM appointments WHERE tenant_id = $1 AND token IS NOT NULL", w.id); n != 6 {
		t.Fatal("distinct tokens:", n)
	}
}

func TestRemindersAndNoShows(t *testing.T) {
	w := newWorld(t)
	w.whatsapp()
	p, q := w.patient("Test Remind"), w.patient("Test Quiet")
	tue := w.book(w.admin, p, w.at(1, 10, 30)).Want(t, 201, "").Body["id"].(string) // 25.5 h ahead
	w.book(w.admin, q, w.at(1, 10, 45), "notify", false).Want(t, 201, "")
	soon := w.book(w.admin, q, w.at(0, 10, 0)).Want(t, 201, "").Body["id"].(string) // within 2 h: no reminder at all
	run := func() {
		t.Helper()
		if err := w.ApptJobs.Remind(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if n := w.sent("appointment_reminder"); n != 0 {
		t.Fatal("too early:", n)
	}
	w.Ahead += 2 * time.Hour // Monday 11:00: Tuesday 10:30 is 23.5 h away
	run()
	run()
	if n := w.sent("appointment_reminder"); n != 1 {
		t.Fatal("day-before reminders:", n)
	}
	w.Ahead += 22 * time.Hour // Tuesday 09:00
	run()
	if n := w.sent("appointment_reminder"); n != 2 {
		t.Fatal("2-hour reminders:", n)
	}
	var data string
	if err := w.Deps.DB.QueryRow(ctx, "SELECT data::text FROM notification_log WHERE tenant_id = $1 AND template = 'appointment_reminder' LIMIT 1", w.id).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data, "Test Remind") || !strings.Contains(data, "10:30 am") || !strings.Contains(data, "Test Doctor Rao") {
		t.Fatal(data)
	}

	// Monday's unseen booking becomes a no-show after midnight; Tuesday's stays.
	w.admin = w.Admin(w.slug) // the clock moved past the session
	w.admin.Branch = w.main
	if err := w.ApptJobs.Missed(ctx, nil); err != nil {
		t.Fatal(err)
	}
	st := map[string]string{}
	for _, a := range w.list(w.admin, "?from="+w.monday.Format(time.DateOnly)+"&days=2") {
		st[a["id"].(string)] = a["status"].(string)
	}
	if st[soon] != "no_show" || st[tue] != "booked" {
		t.Fatal(st)
	}
	g := w.admin.Do("GET", app+"/appointments/"+soon, nil).Want(t, 200, "")
	if evs := g.Body["events"].([]any); evs[len(evs)-1].(map[string]any)["by"] != "" {
		t.Fatal(g.Raw)
	}
}

func TestBadInput(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Input")
	for name, b := range map[string]body{
		"no key":      w.booking(p, w.at(1, 10, 0), "key", ""),
		"bad patient": w.booking(p, w.at(1, 10, 0), "patientId", "x"),
		"bad doctor":  w.booking(p, w.at(1, 10, 0), "doctorId", ""),
		"bad time":    w.booking(p, "tomorrow 10am"),
		"bad visit":   w.booking(p, w.at(1, 10, 0), "visit", "tele"),
		"online":      w.booking(p, w.at(1, 10, 0), "channel", "online"),
		"long notes":  w.booking(p, w.at(1, 10, 0), "notes", strings.Repeat("x", 301)),
	} {
		if r := w.admin.Do("POST", app+"/appointments", b); r.Code != 422 {
			t.Errorf("%s: %d %s", name, r.Code, r.Raw)
		}
	}
	w.admin.Do("POST", app+"/appointments", `{"key":`).Want(t, 400, "bad_json")
	w.book(w.admin, uuid.NewString(), w.at(1, 10, 0)).Want(t, 404, "not_found")
	w.book(w.admin, p, w.at(1, 10, 0), "doctorId", uuid.NewString()).Want(t, 404, "not_found")
	id := w.book(w.admin, p, w.at(1, 10, 0)).Want(t, 201, "").Body["id"].(string)
	w.admin.Do("POST", app+"/appointments/"+id+"/cancel", body{"reason": " "}).Want(t, 422, "invalid_input")
	w.admin.Do("PUT", app+"/appointments/"+id+"/time", body{"startsAt": ""}).Want(t, 422, "invalid_input")
	w.admin.Do("GET", app+"/appointments?days=9", nil).Want(t, 422, "invalid_input")
	w.admin.Do("GET", app+"/appointments?from=12-12-2026", nil).Want(t, 422, "invalid_input")
	w.admin.Do("GET", app+"/appointments/not-an-id", nil).Want(t, 404, "not_found")
	w.admin.Do("POST", app+"/appointments/call-next", body{"doctorId": w.doc}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 409, "not_today")
}

func TestRoles(t *testing.T) {
	w := newWorld(t)
	p := w.patient("Test Roles")
	id := w.book(w.admin, p, w.at(0, 10, 0)).Want(t, 201, "").Body["id"].(string)

	reader := w.as("", "appointment:read")
	if len(w.list(reader, "")) != 1 {
		t.Fatal("reader sees nothing")
	}
	w.book(reader, p, w.at(0, 10, 15)).Want(t, 403, "forbidden")
	reader.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 403, "forbidden")
	reader.Do("POST", app+"/appointments/"+id+"/cancel", body{"reason": "x"}).Want(t, 403, "forbidden")
	reader.Do("POST", app+"/appointments/call-next", body{"doctorId": w.doc, "branchId": w.main}).Want(t, 403, "forbidden")
	reader.Do("GET", app+"/appointments/display-link", nil).Want(t, 403, "forbidden")

	clerk := w.as(w.main, "appointment:read", "appointment:create")
	clerk.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 200, "")
	clerk.Do("POST", app+"/appointments/"+id+"/call", nil).Want(t, 403, "forbidden")
	clerk.Do("POST", app+"/appointments/"+id+"/cancel", body{"reason": "x"}).Want(t, 403, "forbidden")

	doctor := w.as(w.main, "appointment:read", "queue:run")
	doctor.Do("POST", app+"/appointments/call-next", body{"doctorId": w.doc, "branchId": w.main}).Want(t, 200, "")
	w.book(doctor, p, w.at(0, 10, 15)).Want(t, 403, "forbidden")

	// A North clerk can't see or touch Main's day.
	north := w.as(w.north, "appointment:read", "appointment:create", "appointment:cancel", "queue:run")
	north.Do("GET", app+"/appointments?branch="+w.main, nil).Want(t, 404, "not_found")
	north.Do("GET", app+"/appointments/"+id, nil).Want(t, 404, "not_found")
	north.Do("POST", app+"/appointments/"+id+"/complete", nil).Want(t, 404, "not_found")
	w.book(north, p, w.at(0, 10, 15)).Want(t, 404, "not_found") // the doctor's slot is at Main
	north.Do("GET", app+"/appointments/stream?branch="+w.main, nil).Want(t, 404, "not_found")
	north.Do("POST", app+"/appointments/call-next", body{"doctorId": w.doc, "branchId": w.main}).Want(t, 404, "not_found")
}

func TestIsolation(t *testing.T) {
	w := newWorld(t)
	other := newWorld(t)
	p := w.patient("Test Isolated")
	id := w.book(w.admin, p, w.at(1, 10, 0)).Want(t, 201, "").Body["id"].(string)
	link := w.admin.Do("GET", app+"/appointments/display-link", nil).Want(t, 200, "").Body["token"].(string)

	other.admin.Do("GET", app+"/appointments/"+id, nil).Want(t, 404, "not_found")
	other.admin.Do("POST", app+"/appointments/"+id+"/cancel", body{"reason": "x"}).Want(t, 404, "not_found")
	other.admin.Do("PUT", app+"/appointments/"+id+"/time", body{"startsAt": w.at(1, 10, 15)}).Want(t, 404, "not_found")
	other.book(other.admin, p, other.at(1, 10, 0)).Want(t, 404, "not_found")                                                     // this hospital's patient
	other.admin.Do("POST", app+"/appointments", w.booking(other.patient("Test Mine"), w.at(1, 10, 0))).Want(t, 404, "not_found") // that hospital's doctor
	other.Hospital(other.slug).Do("GET", app+"/display/"+link, nil).Want(t, 404, "not_found")
	if len(w.list(other.admin, "?from="+w.monday.AddDate(0, 0, 1).Format(time.DateOnly))) != 0 {
		t.Fatal("other hospital sees the booking")
	}
}

// Every open queue screen hears of a change at once.
func TestLiveUpdates(t *testing.T) {
	w := newWorld(t)
	w.Appts.StreamFor = 2 * time.Second
	p := w.patient("Test Live")
	id := w.book(w.admin, p, w.at(0, 10, 0)).Want(t, 201, "").Body["id"].(string)
	link := w.admin.Do("GET", app+"/appointments/display-link", nil).Want(t, 200, "").Body["token"].(string)

	var staff, tv apitest.Reply
	var wg sync.WaitGroup
	wg.Add(2)
	start := time.Now()
	go func() { defer wg.Done(); staff = w.admin.Do("GET", app+"/appointments/stream", nil) }()
	go func() { defer wg.Done(); tv = w.Hospital(w.slug).Do("GET", app+"/display/"+link+"/stream", nil) }()
	time.Sleep(500 * time.Millisecond)
	w.admin.Do("POST", app+"/appointments/"+id+"/check-in", nil).Want(t, 200, "")
	wg.Wait()
	if took := time.Since(start); took > 3*time.Second {
		t.Fatal("streams ran", took)
	}
	for name, r := range map[string]apitest.Reply{"staff": staff, "display": tv} {
		if r.Code != 200 || !strings.Contains(r.Raw, "event: ready") || !strings.Contains(r.Raw, "event: changed") {
			t.Errorf("%s stream: %d %q", name, r.Code, r.Raw)
		}
		if strings.Contains(r.Raw, "Test Live") {
			t.Errorf("%s stream carries patient data", name)
		}
	}
}
