package settings_test

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
)

const pan = "AAACS1234F"

// gstin makes a GSTIN with the right last character, for a state code and PAN.
func gstin(state, pan string) string {
	const abc = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	g := state + pan + "1Z"
	sum := 0
	for i, c := range g {
		v := strings.IndexRune(abc, c) * (1 + i%2)
		sum += v/36 + v%36
	}
	return g + string(abc[(36-sum%36)%36])
}

func pic(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (w *world) adminEmail() string { return w.admin.UserID.String() + "@sun.com" }

func (w *world) buyer() (gst, state, city, address string) {
	w.t.Helper()
	if err := w.Deps.DB.QueryRow(ctx, "SELECT coalesce(gstin, ''), coalesce(state, ''), coalesce(city, ''), coalesce(address, '') FROM tenants WHERE id = $1", w.id).
		Scan(&gst, &state, &city, &address); err != nil {
		w.t.Fatal(err)
	}
	return
}

var goodOrg = body{"legalName": "Sun Hospitals Pvt Ltd", "businessType": "private_limited", "pan": pan, "gstin": gstin("19", pan),
	"cin": "U85110WB2019PTC123456", "regNo": "WB/CE/2019/0042", "website": "https://sun.example.in"}

var goodContact = body{"name": "Ritu Sen", "designation": "Finance Manager", "email": "accounts@sun.example.in", "mobile": "98300 12345", "alt": "033 2456 7890",
	"line1": "12 Park Street", "line2": "Near Metro", "city": "Kolkata", "state": "West Bengal", "pin": "700016"}

func with(b body, k string, v any) body {
	out := body{}
	for x, y := range b {
		out[x] = y
	}
	out[k] = v
	return out
}

func TestAccountDetails(t *testing.T) {
	w := newWorld(t)
	if r := w.admin.Do("GET", app+"/account", nil).Want(t, 200, ""); r.Body["bank"] != nil || len(r.Body["docs"].([]any)) != 0 {
		t.Fatal(r.Raw)
	}
	for field, b := range map[string]body{
		"pan":          with(goodOrg, "pan", "AAACS1234"),
		"gstin":        with(goodOrg, "gstin", "19AAACS1234F1Z"),
		"businessType": with(goodOrg, "businessType", "company"),
		"cin":          with(goodOrg, "cin", "123"),
		"website":      with(goodOrg, "website", "http://sun.example.in"),
		"legalName":    with(goodOrg, "legalName", ""),
		"regNo":        with(goodOrg, "regNo", "WB#1"),
	} {
		if r := w.admin.Do("PUT", app+"/account/org", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	// Well formed, but its last character is a typing mistake; or it holds another PAN.
	wrong := gstin("19", pan)
	wrong = wrong[:14] + map[bool]string{true: "A", false: "B"}[wrong[14] != 'A']
	for name, g := range map[string]string{"checksum": wrong, "pan": gstin("19", "AAACS9999F")} {
		if r := w.admin.Do("PUT", app+"/account/org", with(goodOrg, "gstin", g)); r.Field("gstin") == "" {
			t.Errorf("%s: %s", name, r.Raw)
		}
	}
	w.admin.Do("PUT", app+"/account/org", with(goodOrg, "pan", strings.ToLower(pan))).Want(t, 204, "")
	if g, _, _, _ := w.buyer(); g != gstin("19", pan) {
		t.Error("tenant GSTIN not changed:", g)
	}
	if p := w.admin.Do("GET", app+"/settings/profile", nil).Body["profile"].(map[string]any); p["legalName"] != "Sun Hospitals Pvt Ltd" || p["regNo"] != "WB/CE/2019/0042" {
		t.Error(p)
	}

	// The GSTIN is registered in West Bengal: the billing state must be too.
	if r := w.admin.Do("PUT", app+"/account/contact", with(goodContact, "state", "Bihar")); r.Field("state") == "" {
		t.Error(r.Raw)
	}
	for field, v := range map[string]string{"email": "nope", "mobile": "12345", "pin": "070016", "line1": "", "city": "", "state": "Wakanda", "alt": "abc"} {
		if r := w.admin.Do("PUT", app+"/account/contact", with(goodContact, field, v)); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	w.admin.Do("PUT", app+"/account/contact", goodContact).Want(t, 204, "")
	if _, st, city, addr := w.buyer(); st != "West Bengal" || city != "Kolkata" || addr != "12 Park Street, Near Metro, 700016" {
		t.Error(st, city, addr)
	}
	r := w.admin.Do("GET", app+"/account", nil).Want(t, 200, "")
	c := r.Body["contact"].(map[string]any)
	if c["mobile"] != "+919830012345" || c["line2"] != "Near Metro" || r.Body["org"].(map[string]any)["pan"] != pan {
		t.Error(r.Raw)
	}
	if w.audited("settings.account.org_saved") != 1 || w.audited("settings.account.contact_saved") != 1 {
		t.Error("not audited")
	}
}

var goodBank = body{"holder": "Sun Hospitals Pvt Ltd", "number": "5010 0123 4567 89", "confirm": "50100123456789", "ifsc": "hdfc0000052", "type": "current"}

func TestBankAccount(t *testing.T) {
	w := newWorld(t)
	stale := w.Admin(w.slug)
	w.Ahead += 6 * time.Minute
	stale.Do("PUT", app+"/account/bank", goodBank).Want(t, 403, "reauth_required")
	w.Ahead -= 6 * time.Minute

	for field, b := range map[string]body{
		"number":  with(goodBank, "number", "12ab"),
		"confirm": with(goodBank, "confirm", "50100123456788"),
		"ifsc":    with(goodBank, "ifsc", "HDFC1000052"),
		"type":    with(goodBank, "type", "fixed"),
		"holder":  with(goodBank, "holder", ""),
	} {
		if r := w.admin.Do("PUT", app+"/account/bank", b); r.Code != 422 || r.Field(field) == "" {
			t.Errorf("%s: %s", field, r.Raw)
		}
	}
	w.admin.Do("PUT", app+"/account/bank", goodBank).Want(t, 204, "")
	r := w.admin.Do("GET", app+"/account", nil).Want(t, 200, "")
	b := r.Body["bank"].(map[string]any)
	if b["last4"] != "6789" || b["status"] != "pending" || b["ifsc"] != "HDFC0000052" || strings.Contains(r.Raw, "50100123456789") {
		t.Fatal(r.Raw)
	}
	// Stored sealed: the number isn't in the row, and isn't in the audit log.
	var raw []byte
	if err := w.Deps.DB.QueryRow(ctx, "SELECT number_box FROM settings_bank WHERE tenant_id = $1", w.id).Scan(&raw); err != nil || bytes.Contains(raw, []byte("50100123456789")) {
		t.Fatal("number not sealed", err)
	}
	var logged int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND details::text LIKE '%50100123456789%'", w.id).Scan(&logged); err != nil || logged != 0 {
		t.Fatal("number in the audit log", err)
	}
	mail := w.Mail.To(w.adminEmail())
	if len(mail) != 1 || !strings.Contains(mail[0].Text, "ending 6789") || strings.Contains(mail[0].Text, "50100123456789") {
		t.Fatal(mail)
	}

	// The console verifies it; a change after that makes it Pending again.
	finance := w.As("finance")
	changed := b["changedAt"].(string)
	finance.Do("POST", console+"/tenants/"+w.id+"/bank/review", body{"status": "verified", "seen": changed}).Want(t, 204, "")
	if b := w.admin.Do("GET", app+"/account", nil).Body["bank"].(map[string]any); b["status"] != "verified" {
		t.Fatal(b)
	}
	again := with(with(goodBank, "number", "123456789012"), "confirm", "123456789012")
	w.admin.Do("PUT", app+"/account/bank", again).Want(t, 204, "")
	if b := w.admin.Do("GET", app+"/account", nil).Body["bank"].(map[string]any); b["status"] != "pending" || b["last4"] != "9012" {
		t.Fatal(b)
	}
	finance.Do("POST", console+"/tenants/"+w.id+"/bank/review", body{"status": "verified", "seen": changed}).Want(t, 409, "changed")
	if len(w.Mail.To(w.adminEmail())) != 2 {
		t.Error("second change not emailed")
	}
	if w.audited("settings.account.bank_changed") != 2 || w.audited("account.bank_reviewed") != 1 {
		t.Error("not audited")
	}
}

func TestKYCReview(t *testing.T) {
	w := newWorld(t)
	doc := pic(t)
	w.admin.Do("PUT", app+"/account/kyc/passport", doc).Want(t, 404, "not_found")
	w.admin.Do("GET", app+"/account/kyc/pan/file", nil).Want(t, 404, "not_found")
	if r := w.admin.Do("PUT", app+"/account/kyc/pan", apitest.Upload("not a picture")); r.Code != 422 || r.Field("file") == "" {
		t.Error(r.Raw)
	}
	big := append(append([]byte{}, doc...), make([]byte, 5<<20)...)
	w.admin.Do("PUT", app+"/account/kyc/pan", apitest.Upload(big)).Want(t, 413, "too_large")

	w.admin.Do("PUT", app+"/account/kyc/pan?name=pan%20card.png", doc).Want(t, 204, "")
	docs := w.admin.Do("GET", app+"/account", nil).Body["docs"].([]any)
	d := docs[0].(map[string]any)
	if len(docs) != 1 || d["kind"] != "pan" || d["status"] != "pending" || d["fileName"] != "pan card.png" {
		t.Fatal(docs)
	}
	if w.steps()["account"] {
		t.Error("account step done with one paper and no details")
	}
	if u := w.admin.Do("GET", app+"/account/kyc/pan/file", nil).Want(t, 200, "").Body["url"]; u == "" {
		t.Error("no link")
	}

	support, finance, owner := w.As("support"), w.As("finance"), w.As("owner")
	path := console + "/tenants/" + w.id
	support.Do("GET", path+"/account", nil).Want(t, 403, "forbidden")
	support.Do("POST", path+"/kyc/pan/review", body{"status": "verified", "seen": d["uploadedAt"]}).Want(t, 403, "forbidden")
	finance.Do("GET", path+"/kyc/pan/file", nil).Want(t, 200, "")
	if r := finance.Do("POST", path+"/kyc/pan/review", body{"status": "rejected", "reason": " ", "seen": d["uploadedAt"]}); r.Field("reason") == "" {
		t.Error(r.Raw)
	}
	if r := finance.Do("POST", path+"/kyc/pan/review", body{"status": "maybe", "seen": d["uploadedAt"]}); r.Field("status") == "" {
		t.Error(r.Raw)
	}
	finance.Do("POST", path+"/kyc/pan/review", body{"status": "rejected", "reason": "Blurred: the PAN can't be read.", "seen": d["uploadedAt"]}).Want(t, 204, "")
	if m := w.Mail.To(w.adminEmail()); len(m) != 1 || !strings.Contains(m[0].Text, "Blurred") {
		t.Fatal(m)
	}
	d = w.admin.Do("GET", app+"/account", nil).Body["docs"].([]any)[0].(map[string]any)
	if d["status"] != "rejected" || d["reason"] != "Blurred: the PAN can't be read." || d["reviewedBy"] != nil {
		t.Fatal(d)
	}

	// A new upload is Pending again; a review of the old one is refused.
	old := d["uploadedAt"]
	w.Ahead += time.Second
	w.admin.Do("PUT", app+"/account/kyc/pan", doc).Want(t, 204, "")
	owner.Do("POST", path+"/kyc/pan/review", body{"status": "verified", "seen": old}).Want(t, 409, "changed")
	d = w.admin.Do("GET", app+"/account", nil).Body["docs"].([]any)[0].(map[string]any)
	if d["status"] != "pending" {
		t.Fatal(d)
	}
	owner.Do("POST", path+"/kyc/pan/review", body{"status": "verified", "seen": d["uploadedAt"]}).Want(t, 204, "")
	r := owner.Do("GET", path+"/account", nil).Want(t, 200, "")
	if cd := r.Body["docs"].([]any)[0].(map[string]any); cd["status"] != "verified" || !strings.HasPrefix(cd["reviewedBy"].(string), "Test ") {
		t.Fatal(r.Raw)
	}
	w.admin.Do("PUT", app+"/account/org", goodOrg).Want(t, 204, "")
	w.admin.Do("PUT", app+"/account/contact", goodContact).Want(t, 204, "")
	w.admin.Do("PUT", app+"/account/bank", goodBank).Want(t, 204, "")
	w.admin.Do("PUT", app+"/account/kyc/registration", doc).Want(t, 204, "")
	w.admin.Do("PUT", app+"/account/kyc/cheque", doc).Want(t, 204, "")
	if !w.steps()["account"] {
		t.Error("account step not done")
	}
	var files int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM files WHERE tenant_id = $1", w.id).Scan(&files); err != nil || files != 3 {
		t.Errorf("%d files kept after a replace, %v", files, err)
	}
	if w.audited("settings.account.kyc_uploaded") != 4 || w.audited("account.kyc_reviewed") != 2 || w.audited("account.kyc_opened") != 1 {
		t.Error("not audited")
	}
	var platform int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log WHERE action = 'platform.account.kyc_reviewed' AND target_id = $1", w.id).Scan(&platform); err != nil || platform != 2 {
		t.Errorf("platform log %d, %v", platform, err)
	}
}

// Another hospital's admin can't read this one's papers or bank; the console needs a real hospital.
func TestAccountIsTheHospitals(t *testing.T) {
	w := newWorld(t)
	w.admin.Do("PUT", app+"/account/kyc/pan", pic(t)).Want(t, 204, "")
	w.admin.Do("PUT", app+"/account/bank", goodBank).Want(t, 204, "")
	slug := "m" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	w.AddHospital(slug, "Moon")
	moon := w.Admin(slug)
	moon.Do("GET", app+"/account/kyc/pan/file", nil).Want(t, 404, "not_found")
	if r := moon.Do("GET", app+"/account", nil).Want(t, 200, ""); r.Body["bank"] != nil || len(r.Body["docs"].([]any)) != 0 {
		t.Error(r.Raw)
	}
	w.As("owner").Do("GET", console+"/tenants/"+uuid.NewString()+"/account", nil).Want(t, 404, "not_found")
	if m := w.Mail.To(moon.UserID.String() + "@sun.com"); len(m) != 0 {
		t.Error("Moon was told of Sun's bank", m)
	}
}
