package lab_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) sent(template string) int {
	return w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = $2", w.id, template)
}

// channels gives the hospital a WhatsApp channel for alerts and reports; nothing is delivered in tests.
func (w *world) channels() {
	w.t.Helper()
	base := console + "/tenants/" + w.id
	owner := w.As("owner")
	ch := owner.Do("POST", base+"/channels", body{"channel": "whatsapp", "provider": "meta_whatsapp", "label": "Main",
		"fields": body{"phone_number_id": "1234567890", "access_token": "test-token-value", "waba_id": "998877665"}}).Want(w.t, 201, "").Body["channel"].(map[string]any)["id"]
	owner.Do("PUT", base+"/routing", body{"routes": []body{{"purpose": "alert", "primary": ch}, {"purpose": "report", "primary": ch}}}).Want(w.t, 204, "")
}

func (w *world) adult(name, sex string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("96%08d", phones.Add(1)), "sex": sex,
		"dob": "1986-05-10", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

func values(v ...string) []string { return v }

// Client demo: Dr. Rao's CBC for Rahul. Hb 5.9 is critical: the doctor is alerted at entry. The tech
// re-enters 12 (low), the pathologist verifies; the report reaches Rahul when ESR is released too.
func TestResults(t *testing.T) {
	w := newWorld(t)
	w.channels()
	cbcID, esrID, _ := w.catalogue()
	rahul := w.adult("Test Rahul", "M")
	enc := w.consultation(rahul)
	order := w.doc.Do("POST", app+"/lab/orders", order(rahul, enc, cbcID, esrID)).Want(t, 201, "").Body["id"].(string)
	wl := items(w.tech, t, "worklist")
	cbc, esr := byCode(wl, "CBC")["id"].(string), byCode(wl, "ESR")["id"].(string)
	path := w.as(w.main, "patient:read", "lab:read", "lab:result", "lab:verify")

	// Results wait for the sample and processing.
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/results", body{"version": 0, "values": values("13", "200"), "remark": ""}).Want(t, 409, "moved_on")
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/collect", nil).Want(t, 200, "")
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/start", nil).Want(t, 204, "")

	got := w.tech.Do("GET", app+"/lab/items/"+cbc+"/result", nil).Want(t, 200, "").Body
	lines := got["lines"].([]any)
	if l := lines[0].(map[string]any); l["name"] != "Haemoglobin" || l["ref"] != "13–17" || l["critLow"] != "7" || got["canEnter"] != true || got["canVerify"] != false {
		t.Fatal(got)
	}

	// Critical at entry: the ordering doctor is alerted before verification.
	r := w.tech.Do("POST", app+"/lab/items/"+cbc+"/results", body{"version": 0, "values": values("5.9", "200"), "remark": "Rechecked"}).Want(t, 200, "").Body
	if r["version"] != 1.0 || r["critical"] != true || r["alerted"] != true || w.sent("lab_critical") != 1 {
		t.Fatal(r, w.sent("lab_critical"))
	}
	if n := w.count("SELECT count(*) FROM notification_log WHERE tenant_id = $1 AND template = 'lab_critical' AND purpose = 'alert' AND phone <> ''", w.id); n != 1 {
		t.Fatal(n)
	}
	crit := w.doc.Do("GET", app+"/lab/critical", nil).Want(t, 200, "").Body
	cs := crit["criticals"].([]any)
	if len(cs) != 1 || cs[0].(map[string]any)["lines"].([]any)[0].(map[string]any)["flag"] != "LL" || crit["canAck"] != true {
		t.Fatal(crit)
	}
	// The same form sent twice: the second is stale.
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/results", body{"version": 0, "values": values("5.9", "200"), "remark": ""}).Want(t, 409, "stale")
	if it := byCode(items(w.tech, t, "worklist"), "CBC"); it["status"] != "review" || it["version"] != 1.0 || it["verified"] != false || it["critical"] != true {
		t.Fatal(it)
	}

	// Unverified results are never in a report.
	rep := w.doc.Do("GET", app+"/lab/orders/"+order+"/report", nil).Want(t, 200, "").Body
	if len(rep["tests"].([]any)) != 0 || rep["pending"] != 2.0 || rep["link"] != nil {
		t.Fatal(rep)
	}

	// A re-check: version 2, low but not critical; the critical list follows the newest version.
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/results", body{"version": 1, "values": values("12", "200"), "remark": ""}).Want(t, 200, "")
	if cs := w.doc.Do("GET", app+"/lab/critical", nil).Want(t, 200, "").Body["criticals"].([]any); len(cs) != 0 {
		t.Fatal(cs)
	}

	// Verification needs lab:verify and the newest version.
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/verify", body{"version": 2}).Want(t, 403, "forbidden")
	path.Do("POST", app+"/lab/items/"+cbc+"/verify", body{"version": 1}).Want(t, 409, "stale")
	if v := path.Do("POST", app+"/lab/items/"+cbc+"/verify", body{"version": 2}).Want(t, 200, "").Body; v["sent"] != false {
		t.Fatal(v) // ESR is still in the lab: no message yet
	}
	path.Do("POST", app+"/lab/items/"+cbc+"/verify", body{"version": 2}).Want(t, 409, "moved_on")
	path.Do("POST", app+"/lab/items/"+cbc+"/results", body{"version": 2, "values": values("13", "200"), "remark": ""}).Want(t, 409, "moved_on")

	rep = w.doc.Do("GET", app+"/lab/orders/"+order+"/report", nil).Want(t, 200, "").Body
	tests := rep["tests"].([]any)
	link, _ := rep["link"].(string)
	if len(tests) != 1 || rep["pending"] != 1.0 || !strings.Contains(link, "/report#") || rep["orderedBy"] != "Test Doctor Rao" {
		t.Fatal(rep)
	}
	hbLine := tests[0].(map[string]any)["lines"].([]any)[0].(map[string]any)
	if hbLine["value"] != "12" || hbLine["flag"] != "L" || tests[0].(map[string]any)["verifiedBy"] == "" {
		t.Fatal(tests[0])
	}

	// The patient's link: no sign-in; only released tests.
	token := link[strings.Index(link, "#")+1:]
	patient := w.Hospital(w.slug)
	pub := patient.Do("POST", app+"/lab/report", body{"token": token}).Want(t, 200, "")
	if len(pub.Body["tests"].([]any)) != 1 || pub.Body["patient"].(map[string]any)["name"] != "Test Rahul" || pub.Head.Get("Cache-Control") != "no-store" {
		t.Fatal(pub.Raw)
	}
	if w.count("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = 'lab.report_opened'", w.id) != 1 {
		t.Fatal("not audited")
	}
	patient.Do("POST", app+"/lab/report", body{"token": token[:len(token)-2] + "xx"}).Want(t, 404, "not_found")
	patient.Do("POST", app+"/lab/report", body{"token": "nope"}).Want(t, 404, "not_found")
	patient.Do("POST", app+"/lab/report", body{"token": ""}).Want(t, 422, "invalid_input")

	// ESR released: the order is complete and the patient's message goes, once.
	w.tech.Do("POST", app+"/lab/items/"+esr+"/start", nil).Want(t, 204, "")
	w.tech.Do("POST", app+"/lab/items/"+esr+"/results", body{"version": 0, "values": values("x"), "remark": ""}).Want(t, 422, "invalid_input")
	w.tech.Do("POST", app+"/lab/items/"+esr+"/results", body{"version": 0, "values": values("10", "1"), "remark": ""}).Want(t, 422, "invalid_input")
	w.tech.Do("POST", app+"/lab/items/"+esr+"/results", body{"version": 0, "values": values("10"), "remark": ""}).Want(t, 200, "")
	if v := path.Do("POST", app+"/lab/items/"+esr+"/verify", body{"version": 1}).Want(t, 200, "").Body; v["sent"] != true || w.sent("lab_report") != 1 {
		t.Fatal(v, w.sent("lab_report"))
	}

	// A correction after release: lab:verify and a reason; a new verified version, the old one kept.
	fix := body{"version": 2, "values": values("6.5", "200"), "remark": "", "reason": ""}
	w.tech.Do("POST", app+"/lab/items/"+cbc+"/correct", fix).Want(t, 403, "forbidden")
	path.Do("POST", app+"/lab/items/"+cbc+"/correct", fix).Want(t, 422, "invalid_input")
	fix["reason"] = "Sample re-run on a new analyser"
	c := path.Do("POST", app+"/lab/items/"+cbc+"/correct", fix).Want(t, 200, "").Body
	if c["version"] != 3.0 || c["critical"] != true || c["alerted"] != true || w.sent("lab_critical") != 2 || w.sent("lab_report") != 1 {
		t.Fatal(c)
	}
	path.Do("POST", app+"/lab/items/"+cbc+"/correct", fix).Want(t, 409, "stale")
	vs := w.doc.Do("GET", app+"/lab/items/"+cbc+"/result", nil).Want(t, 200, "").Body["versions"].([]any)
	if len(vs) != 3 || vs[0].(map[string]any)["reason"] != fix["reason"] || vs[0].(map[string]any)["verifiedAt"] == nil || vs[2].(map[string]any)["remark"] != "Rechecked" {
		t.Fatal(vs)
	}
	if v := patient.Do("POST", app+"/lab/report", body{"token": token}).Want(t, 200, "").Body["tests"].([]any)[0].(map[string]any); v["version"] != 3.0 || v["reason"] == "" {
		t.Fatal(v)
	}

	// The doctor acknowledges the critical correction; the tech can't.
	cs = w.doc.Do("GET", app+"/lab/critical", nil).Want(t, 200, "").Body["criticals"].([]any)
	if len(cs) != 1 {
		t.Fatal(cs)
	}
	res := cs[0].(map[string]any)["resultId"].(string)
	w.tech.Do("POST", app+"/lab/results/"+res+"/ack", nil).Want(t, 403, "forbidden")
	w.doc.Do("POST", app+"/lab/results/"+res+"/ack", nil).Want(t, 204, "")
	w.doc.Do("POST", app+"/lab/results/"+res+"/ack", nil).Want(t, 204, "")
	w.doc.Do("POST", app+"/lab/results/"+uuid.NewString()+"/ack", nil).Want(t, 404, "not_found")
	if cs := w.doc.Do("GET", app+"/lab/critical", nil).Want(t, 200, "").Body["criticals"].([]any); len(cs) != 0 {
		t.Fatal(cs)
	}

	// The link stops after 30 days.
	clock := w.Lab.Now
	w.Lab.Now = func() time.Time { return clock().AddDate(0, 0, 30).Add(time.Hour) }
	patient.Do("POST", app+"/lab/report", body{"token": token}).Want(t, 404, "not_found")
	w.Lab.Now = func() time.Time { return clock().AddDate(0, 0, 29) }
	patient.Do("POST", app+"/lab/report", body{"token": token}).Want(t, 200, "")
	w.Lab.Now = clock

	// A saved version never changes, even through SQL.
	for _, sql := range []string{
		"UPDATE lab_results SET lines = '[]' WHERE item_id = $1",
		"UPDATE lab_results SET verified_at = now() WHERE item_id = $1 AND version = 1",
		"DELETE FROM lab_results WHERE item_id = $1",
		"UPDATE lab_orders SET reported_at = now() WHERE id = (SELECT order_id FROM lab_order_items WHERE id = $1)",
	} {
		if _, err := w.Deps.DB.Exec(ctx, sql, cbc); err == nil {
			t.Fatal(sql)
		}
	}
}

func TestResultsIsolation(t *testing.T) {
	w := newWorld(t)
	cbcID, _, _ := w.catalogue()
	rahul := w.adult("Test Rahul", "M")
	order := w.desk.Do("POST", app+"/lab/orders", order(rahul, "", cbcID)).Want(t, 201, "").Body["id"].(string)
	x := items(w.tech, t, "worklist")[0]["id"].(string)
	w.tech.Do("POST", app+"/lab/items/"+x+"/collect", nil).Want(t, 200, "")
	w.tech.Do("POST", app+"/lab/items/"+x+"/start", nil).Want(t, 204, "")
	w.tech.Do("POST", app+"/lab/items/"+x+"/results", body{"version": 0, "values": values("14", "200"), "remark": ""}).Want(t, 200, "")
	w.admin.Do("POST", app+"/lab/items/"+x+"/verify", body{"version": 1}).Want(t, 200, "")
	link := w.admin.Do("GET", app+"/lab/orders/"+order+"/report", nil).Want(t, 200, "").Body["link"].(string)
	token := link[strings.Index(link, "#")+1:]

	o := newWorld(t)
	o.catalogue()
	o.tech.Do("GET", app+"/lab/items/"+x+"/result", nil).Want(t, 404, "not_found")
	o.tech.Do("POST", app+"/lab/items/"+x+"/results", body{"version": 1, "values": values("1", "1"), "remark": ""}).Want(t, 404, "not_found")
	o.admin.Do("POST", app+"/lab/items/"+x+"/correct", body{"version": 1, "values": values("1", "1"), "reason": "x"}).Want(t, 404, "not_found")
	o.admin.Do("GET", app+"/lab/orders/"+order+"/report", nil).Want(t, 404, "not_found")
	// Another hospital's link opens nothing here.
	o.Hospital(o.slug).Do("POST", app+"/lab/report", body{"token": token}).Want(t, 404, "not_found")

	// Another branch of the same hospital.
	var far string
	if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name) VALUES ($1, 'Far') RETURNING id::text", w.id).Scan(&far); err != nil {
		t.Fatal(err)
	}
	away := w.as(far, "patient:read", "lab:read", "lab:result", "lab:verify", "lab:order")
	away.Do("GET", app+"/lab/items/"+x+"/result", nil).Want(t, 404, "not_found")
	away.Do("GET", app+"/lab/orders/"+order+"/report", nil).Want(t, 404, "not_found")
	if cs := away.Do("GET", app+"/lab/critical", nil).Want(t, 200, "").Body["criticals"].([]any); len(cs) != 0 {
		t.Fatal(cs)
	}
}
