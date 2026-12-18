package deptuse_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/internal/inventory"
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
)

// world: Hospital Pro with Main and North, a central store, Ward B and Lab at Main, gloves
// (chargeable, 5% GST), reagent (not chargeable), a nurse, a store keeper and the patient Rahul.
type world struct {
	*apitest.Server
	t                        *testing.T
	id, slug, main, north    string
	admin, nurse, keeper     *apitest.Browser
	store, ward, lab, gloves string
	reagent, supplier, rahul string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return worldIn(t, apitest.New(t))
}

func worldIn(t *testing.T, s *apitest.Server) *world {
	t.Helper()
	w := &world{Server: s, t: t, slug: "d" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	for name, to := range map[string]*string{"Main": &w.main, "North": &w.north} {
		if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, name, name == "Main").Scan(to); err != nil {
			t.Fatal(err)
		}
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.store, w.ward, w.lab = w.place(w.main, "Central store", "store"), w.place(w.main, "Ward B", "ward"), w.place(w.main, "Lab", "lab")
	w.supplier = w.admin.Do("POST", app+"/suppliers", body{"key": uuid.NewString(), "name": "MedPlus", "gstin": "", "phone": "98300 12345", "address": ""}).Want(t, 201, "").Body["id"].(string)
	w.gloves = w.item("GLOVE", "Gloves", true, 500)
	w.reagent = w.item("REAG", "Glucose reagent", false, 500)
	w.nurse = w.as(w.main, "patient:read", "item:request", "item:use")
	w.keeper = w.as(w.main, "item:issue", "stock:view")
	w.rahul = w.patient("Rahul Das")
	return w
}

func (w *world) place(branch, name, kind string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/stock/places", body{"key": uuid.NewString(), "branchId": branch, "name": name, "kind": kind}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) item(code, name string, chargeable bool, gst int) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/items", body{"key": uuid.NewString(), "code": code, "name": name, "kind": "consumable", "generic": "", "manufacturer": "",
		"form": "", "strength": "", "hsn": "4015", "gstBp": gst, "schedule": "none", "barcode": "", "baseUnit": "piece", "batchTracked": true, "chargeable": chargeable,
		"units": []body{{"name": "box", "perBase": 10}}}).Want(w.t, 201, "").Body["id"].(string)
}

// receive puts boxes of ten into a place: cost ₹50, MRP ₹105 a box (₹10.50 a piece).
func (w *world) receive(place, item, batch string, boxes, months int) {
	w.t.Helper()
	w.admin.Do("POST", app+"/stock/grns", body{"key": uuid.NewString(), "placeId": place, "kind": "purchase", "supplierId": w.supplier,
		"invoiceNo": "INV-" + batch, "invoiceDate": time.Now().Format(time.DateOnly), "lines": []body{{"itemId": item, "batchNo": batch,
			"expiry": time.Now().AddDate(0, months, 0).Format("2006-01"), "unit": "box", "count": boxes, "ratePaise": 5000, "mrpPaise": 10500, "gstBp": 500}}}).Want(w.t, 201, "")
}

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
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, branch); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	return b
}

func (w *world) patient(name string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("95%08d", phones.Add(1)),
		"sex": "M", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) stock(place, item string) int {
	w.t.Helper()
	var n int
	if err := w.Deps.DB.QueryRow(ctx, "SELECT COALESCE(sum(qty), 0)::int FROM stock_balances WHERE tenant_id = $1 AND location_id = $2 AND item_id = $3", w.id, place, item).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) charges(patient string) []map[string]any {
	w.t.Helper()
	var out []map[string]any
	for _, c := range w.admin.Do("GET", app+"/billing/patients/"+patient, nil).Want(w.t, 200, "").Body["charges"].([]any) {
		out = append(out, c.(map[string]any))
	}
	return out
}

// bill issues everything the patient has unbilled.
func (w *world) bill(patient string) {
	w.t.Helper()
	w.admin.Do("PUT", app+"/settings/tax", body{"invoicePrefix": "INV-", "rounding": "rupee", "fyStart": 4, "rules": []body{
		{"service": "Consultation & treatment", "code": "9993", "exempt": true, "rate": ""}}}).Want(w.t, 200, "")
	var ls []body
	for _, c := range w.charges(patient) {
		if c["status"] == "unbilled" {
			ls = append(ls, body{"id": c["id"], "discountPaise": 0})
		}
	}
	w.admin.Do("POST", app+"/bills", body{"key": uuid.NewString(), "patientId": patient, "charges": ls, "discountNote": "", "template": "modern",
		"choices": body{"ageSex": true, "phone": false, "address": false, "mrn": true, "doctor": true, "department": true, "visitDate": true,
			"group": "detail", "logo": true, "signature": true, "words": true, "footer": true, "diagnosis": false}}).Want(w.t, 201, "")
}

func (w *world) ask(qty int) body {
	return body{"key": uuid.NewString(), "placeId": w.ward, "fromId": w.store, "urgent": true, "note": "Night shift", "lines": []body{{"itemId": w.gloves, "qty": qty}}}
}

func (w *world) use(qty int) body {
	return body{"key": uuid.NewString(), "placeId": w.ward, "patientId": w.rahul, "note": "Dressing", "lines": []body{{"itemId": w.gloves, "qty": qty}}}
}

func (w *world) request(id string) map[string]any {
	w.t.Helper()
	for _, x := range w.nurse.Do("GET", app+"/department/requests", nil).Want(w.t, 200, "").Body["requests"].([]any) {
		if r := x.(map[string]any); r["id"] == id {
			return r
		}
	}
	w.t.Fatal("request not listed")
	return nil
}

func with(b body, kv ...any) body {
	out := body{}
	for k, v := range b {
		out[k] = v
	}
	for pair := range slices.Chunk(kv, 2) {
		out[pair[0].(string)] = pair[1]
	}
	return out
}

func (w *world) ledgerOK() {
	w.t.Helper()
	id := uuid.MustParse(w.id)
	if n, err := inventory.CheckLedger(ctx, w.Deps.Data, tenant.Tenant{ID: id}, time.Now()); err != nil || n != 0 {
		w.t.Fatalf("ledger: %d mismatches, %v", n, err)
	}
}

// The client demo: Ward B asks for 50 gloves, the store issues them in two goes, the ward receives
// them, a nurse uses 2 on Rahul, and only those 2 appear among his charges.
func TestAskIssueUse(t *testing.T) {
	w := newWorld(t)
	w.receive(w.store, w.gloves, "LATE", 4, 20)
	w.receive(w.store, w.gloves, "SOON", 3, 6)

	ask := w.ask(50)
	id := w.nurse.Do("POST", app+"/department/requests", ask).Want(t, 201, "").Body["id"].(string)
	if again := w.nurse.Do("POST", app+"/department/requests", ask).Want(t, 200, "").Body["id"]; again != id {
		t.Fatal("a resend made a second request")
	}
	if got := w.keeper.Bells(); len(got) != 1 || !strings.HasPrefix(got[0], "item_request") || len(w.nurse.Bells()) != 0 {
		t.Fatal(got)
	}
	if w.stock(w.store, w.gloves) != 70 {
		t.Fatal("asking moved stock")
	}

	first := body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": 40}}}
	path := app + "/department/requests/" + id
	got := w.keeper.Do("POST", path+"/issue", first).Want(t, 201, "").Body
	if got["status"] != "partial" {
		t.Fatal(got)
	}
	if again := w.keeper.Do("POST", path+"/issue", first).Want(t, 200, "").Body; again["transferId"] != got["transferId"] {
		t.Fatal(again)
	}
	if w.stock(w.store, w.gloves) != 30 || w.stock(w.ward, w.gloves) != 0 {
		t.Fatal("issued stock is in transit until the ward receives it")
	}
	w.nurse.Do("POST", path+"/cancel", body{"reason": "Not needed"}).Want(t, 409, "partly_issued")
	w.keeper.Do("POST", path+"/issue", body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": 11}}}).Want(t, 422, "invalid_input")
	second := w.keeper.Do("POST", path+"/issue", body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": 10}}}).Want(t, 201, "").Body
	if second["status"] != "issued" {
		t.Fatal(second)
	}
	w.keeper.Do("POST", path+"/issue", body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": 1}}}).Want(t, 409, "request_closed")

	// The ward receives both; 2 of the second never arrived.
	r := w.request(id)
	issues := r["issues"].([]any)
	if len(issues) != 2 || r["status"] != "issued" {
		t.Fatal(r)
	}
	for n, x := range issues {
		i := x.(map[string]any)
		var lines []body
		for _, l := range i["lines"].([]any) {
			m := l.(map[string]any)
			lines = append(lines, body{"batchId": m["batchId"], "received": m["sent"]})
		}
		if n == 0 && (len(lines) != 2 || i["lines"].([]any)[0] == nil) {
			t.Fatal("40 pieces need both batches, the earlier expiry first", lines)
		}
		at := app + "/department/issues/" + i["id"].(string) + "/receive"
		if i["id"] == second["transferId"] {
			lines[0]["received"] = 8
			w.nurse.Do("POST", at, body{"lines": lines, "note": ""}).Want(t, 422, "invalid_input")
		}
		w.nurse.Do("POST", at, body{"lines": lines, "note": "Two torn"}).Want(t, 204, "")
		w.nurse.Do("POST", at, body{"lines": lines, "note": "Two torn"}).Want(t, 409, "already_received")
	}
	if n := w.stock(w.ward, w.gloves); n != 48 {
		t.Fatalf("ward has %d", n)
	}
	if len(w.charges(w.rahul)) != 0 {
		t.Fatal("issuing must never charge anyone")
	}

	use := w.use(2)
	u := w.nurse.Do("POST", app+"/department/usages", use).Want(t, 201, "").Body
	if u["chargedPaise"] != 2100.0 {
		t.Fatal(u)
	}
	if again := w.nurse.Do("POST", app+"/department/usages", use).Want(t, 200, "").Body; again["id"] != u["id"] || again["chargedPaise"] != 2100.0 {
		t.Fatal(again)
	}
	cs := w.charges(w.rahul)
	if len(cs) != 1 || cs[0]["source"] != "item_use" || cs[0]["ratePaise"] != 2000.0 || !strings.HasPrefix(cs[0]["description"].(string), "Gloves × 2") {
		t.Fatal(cs)
	}
	if w.stock(w.ward, w.gloves) != 46 {
		t.Fatal("a resend used stock twice")
	}

	if l := w.admin.Do("GET", app+"/stock/ledger?place="+w.ward+"&kind=use", nil).Want(t, 200, "").Body["moves"].([]any); len(l) != 1 {
		t.Fatal(l)
	}

	// The batch can be traced to Rahul, and the report shows Ward B's use.
	rec := w.admin.Do("GET", app+"/stock/recall?batch=SOON", nil).Want(t, 200, "").Body["patients"].([]any)
	if len(rec) != 1 || rec[0].(map[string]any)["patientId"] != w.rahul {
		t.Fatal(rec)
	}
	rows := w.admin.Do("GET", app+"/department/report", nil).Want(t, 200, "").Body["rows"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	if x := rows[0].(map[string]any); x["placeId"] != w.ward || x["qty"] != 2.0 || x["onPatients"] != 2.0 || x["costPaise"] != 1000.0 || x["chargedPaise"] != 2100.0 {
		t.Fatal(x)
	}
	w.ledgerOK()
}

func TestUseRules(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	w.receive(w.lab, w.reagent, "R1", 1, 12)
	post := func(b body) apitest.Reply { return w.nurse.Do("POST", app+"/department/usages", b) }

	// Not chargeable, and no patient: recorded, no charge.
	if u := post(with(w.use(3), "placeId", w.lab, "lines", []body{{"itemId": w.reagent, "qty": 3}})).Want(t, 201, "").Body; u["chargedPaise"] != 0.0 || len(u["unpriced"].([]any)) != 0 {
		t.Fatal(u)
	}
	post(with(w.use(1), "patientId", nil)).Want(t, 201, "")
	if len(w.charges(w.rahul)) != 0 {
		t.Fatal("nothing here is charged")
	}

	// Nothing is kept of a use that can't be done in full.
	if f := post(w.use(10)).Want(t, 422, "invalid_input").Field("lines.0.qty"); f == "" {
		t.Fatal("no message on the line")
	}
	if w.stock(w.ward, w.gloves) != 9 || len(w.charges(w.rahul)) != 0 {
		t.Fatal("a refused use left something behind")
	}

	for name, x := range map[string]struct {
		b     body
		field string
	}{
		"no key":          {with(w.use(1), "key", ""), "key"},
		"no place":        {with(w.use(1), "placeId", uuid.Nil), "placeId"},
		"no lines":        {with(w.use(1), "lines", []body{}), "lines"},
		"zero":            {w.use(0), "lines.0.qty"},
		"negative":        {w.use(-1), "lines.0.qty"},
		"huge":            {w.use(1000001), "lines.0.qty"},
		"twice":           {with(w.use(1), "lines", []body{{"itemId": w.gloves, "qty": 1}, {"itemId": w.gloves, "qty": 1}}), "lines.1.itemId"},
		"unknown item":    {with(w.use(1), "lines", []body{{"itemId": uuid.NewString(), "qty": 1}}), "lines.0.itemId"},
		"unknown patient": {with(w.use(1), "patientId", uuid.NewString()), "patientId"},
		"long note":       {with(w.use(1), "note", strings.Repeat("x", 201)), "note"},
	} {
		if f := post(x.b).Want(t, 422, "invalid_input").Field(x.field); f == "" {
			t.Errorf("%s: no message on %s", name, x.field)
		}
	}
	post(with(w.use(1), "placeId", w.store)).Want(t, 404, "not_found") // a store doesn't use items

	// Expired stock can't be used.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE stock_batches SET expiry = '2020-01-31' WHERE tenant_id = $1 AND batch_no = 'A1'", w.id); err != nil {
		t.Fatal(err)
	}
	post(w.use(1)).Want(t, 422, "invalid_input")
	w.ledgerOK()
}

// Two nurses take the last piece at once: one gets it.
func TestLastPieceOnce(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	w.nurse.Do("POST", app+"/department/usages", w.use(9)).Want(t, 201, "")
	var ok atomic.Int64
	var wg sync.WaitGroup
	for range 4 {
		b := w.use(1)
		wg.Go(func() {
			if w.nurse.Do("POST", app+"/department/usages", b).Code == 201 {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || w.stock(w.ward, w.gloves) != 0 || len(w.charges(w.rahul)) != 2 {
		t.Fatalf("%d got the last piece, %d charges", ok.Load(), len(w.charges(w.rahul)))
	}
	w.receive(w.ward, w.gloves, "A2", 1, 12)
	// The same click sent four times at once uses and charges once.
	same := w.use(1)
	for range 4 {
		wg.Go(func() { w.nurse.Do("POST", app+"/department/usages", same) })
	}
	wg.Wait()
	if w.stock(w.ward, w.gloves) != 9 || len(w.charges(w.rahul)) != 3 {
		t.Fatal("a double click used or charged twice")
	}
	w.ledgerOK()
}

func TestReverse(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	id := w.nurse.Do("POST", app+"/department/usages", w.use(4)).Want(t, 201, "").Body["id"].(string)
	path := app + "/department/usages/" + id + "/reverse"
	w.nurse.Do("POST", path, body{"reason": "x"}).Want(t, 422, "invalid_input")
	w.keeper.Do("POST", path, body{"reason": "Wrong patient"}).Want(t, 403, "forbidden")
	w.nurse.Do("POST", path, body{"reason": "Wrong patient"}).Want(t, 204, "")
	w.nurse.Do("POST", path, body{"reason": "Wrong patient"}).Want(t, 409, "already_reversed")
	if w.stock(w.ward, w.gloves) != 10 {
		t.Fatal("the gloves didn't come back")
	}
	for _, c := range w.charges(w.rahul) {
		if c["status"] == "unbilled" {
			t.Fatal("the charge stayed", c)
		}
	}
	if rows := w.admin.Do("GET", app+"/department/report", nil).Want(t, 200, "").Body["rows"].([]any); len(rows) != 0 {
		t.Fatal("a reversed use is in the report", rows)
	}

	// Once billed, it stays: Billing gives a credit note.
	id = w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "").Body["id"].(string)
	w.bill(w.rahul)
	w.nurse.Do("POST", app+"/department/usages/"+id+"/reverse", body{"reason": "Wrong patient"}).Want(t, 409, "already_billed")
	if w.stock(w.ward, w.gloves) != 9 {
		t.Fatal("a refused reversal moved stock")
	}
	u := w.nurse.Do("GET", app+"/department/usages?patient="+w.rahul, nil).Want(t, 200, "").Body["usages"].([]any)
	if len(u) != 2 || u[0].(map[string]any)["reversed"] != false || u[1].(map[string]any)["reverseReason"] != "Wrong patient" || u[0].(map[string]any)["patient"] != "Rahul Das" {
		t.Fatal(u)
	}
	w.ledgerOK()
}

func TestRequestRules(t *testing.T) {
	w := newWorld(t)
	w.receive(w.store, w.gloves, "A1", 1, 12)
	post := func(b body) apitest.Reply { return w.nurse.Do("POST", app+"/department/requests", b) }
	for name, x := range map[string]struct {
		b     body
		field string
	}{
		"no key":       {with(w.ask(1), "key", "x"), "key"},
		"no place":     {with(w.ask(1), "placeId", uuid.Nil), "placeId"},
		"no source":    {with(w.ask(1), "fromId", uuid.Nil), "fromId"},
		"ask a ward":   {with(w.ask(1), "fromId", w.lab), "fromId"},
		"no lines":     {with(w.ask(1), "lines", []body{}), "lines"},
		"zero":         {w.ask(0), "lines.0.qty"},
		"unknown item": {with(w.ask(1), "lines", []body{{"itemId": uuid.NewString(), "qty": 1}}), "lines.0.itemId"},
		"long note":    {with(w.ask(1), "note", strings.Repeat("x", 301)), "note"},
	} {
		if f := post(x.b).Want(t, 422, "invalid_input").Field(x.field); f == "" {
			t.Errorf("%s: no message on %s", name, x.field)
		}
	}
	post(with(w.ask(1), "placeId", w.store, "fromId", w.ward)).Want(t, 404, "not_found")

	// More than the store has: refused with nothing moved; the rest can be closed with a reason.
	id := post(w.ask(50)).Want(t, 201, "").Body["id"].(string)
	path := app + "/department/requests/" + id
	issue := func(qty int) apitest.Reply {
		return w.keeper.Do("POST", path+"/issue", body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": qty}}})
	}
	issue(11).Want(t, 422, "invalid_input")
	if l := w.request(id)["lines"].([]any)[0].(map[string]any); l["issued"] != 0.0 || w.stock(w.store, w.gloves) != 10 {
		t.Fatal(l)
	}
	issue(10).Want(t, 201, "")
	w.keeper.Do("POST", path+"/decline", body{"reason": ""}).Want(t, 422, "invalid_input")
	w.keeper.Do("POST", path+"/decline", body{"reason": "Out of stock"}).Want(t, 204, "")
	if r := w.request(id); r["status"] != "issued" || r["closeReason"] != "Out of stock" {
		t.Fatal(r)
	}

	id = post(w.ask(5)).Want(t, 201, "").Body["id"].(string)
	w.keeper.Do("POST", app+"/department/requests/"+id+"/decline", body{"reason": "Use the trolley"}).Want(t, 204, "")
	w.nurse.Do("POST", app+"/department/requests/"+id+"/cancel", body{"reason": "Not needed"}).Want(t, 409, "request_closed")
	id = post(w.ask(5)).Want(t, 201, "").Body["id"].(string)
	w.nurse.Do("POST", app+"/department/requests/"+id+"/cancel", body{"reason": "Not needed"}).Want(t, 204, "")
	if r := w.request(id); r["status"] != "cancelled" {
		t.Fatal(r)
	}
	w.ledgerOK()
}

func TestRolesBranchesAndHospitals(t *testing.T) {
	w := newWorld(t)
	w.receive(w.store, w.gloves, "A1", 1, 12)
	w.receive(w.ward, w.gloves, "A2", 1, 12)
	id := w.nurse.Do("POST", app+"/department/requests", w.ask(5)).Want(t, 201, "").Body["id"].(string)
	uid := w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "").Body["id"].(string)
	issue := func() body { return body{"key": uuid.NewString(), "lines": []body{{"itemId": w.gloves, "qty": 1}}} }
	why := body{"reason": "Not allowed"}

	w.nurse.Do("POST", app+"/department/requests/"+id+"/issue", issue()).Want(t, 403, "forbidden")
	w.nurse.Do("POST", app+"/department/requests/"+id+"/decline", why).Want(t, 403, "forbidden")
	w.nurse.Do("GET", app+"/department/report", nil).Want(t, 403, "forbidden")
	w.keeper.Do("POST", app+"/department/requests", w.ask(1)).Want(t, 403, "forbidden")
	w.keeper.Do("POST", app+"/department/usages", w.use(1)).Want(t, 403, "forbidden")
	w.keeper.Do("GET", app+"/department/usages", nil).Want(t, 403, "forbidden")
	none := w.as(w.main, "doctor:read")
	if b := none.Do("GET", app+"/department/places", nil).Want(t, 200, "").Body["places"].([]any); len(b) != 0 {
		t.Fatal(b)
	}
	if b := none.Do("GET", app+"/department/requests", nil).Want(t, 200, "").Body["requests"].([]any); len(b) != 0 {
		t.Fatal(b)
	}
	none.Do("GET", app+"/department/shelf?place="+w.ward, nil).Want(t, 404, "not_found")

	// Names need patient:read.
	blind := w.as(w.main, "item:use")
	if u := blind.Do("GET", app+"/department/usages", nil).Want(t, 200, "").Body["usages"].([]any)[0].(map[string]any); u["patient"] != "" || u["mrn"] != "" {
		t.Fatal(u)
	}
	blind.Do("GET", app+"/department/usages?patient="+w.rahul, nil).Want(t, 422, "invalid_input")

	// Another branch's staff, then another hospital's admin, see and touch nothing.
	far := w.as(w.north, "patient:read", "item:request", "item:use", "item:issue", "stock:view")
	other := worldIn(t, w.Server)
	for _, b := range []*apitest.Browser{far, other.admin} {
		b.Do("POST", app+"/department/requests", w.ask(1)).Want(t, 404, "not_found")
		b.Do("POST", app+"/department/usages", w.use(1)).Want(t, 404, "not_found")
		b.Do("POST", app+"/department/requests/"+id+"/issue", issue()).Want(t, 404, "not_found")
		b.Do("POST", app+"/department/requests/"+id+"/cancel", why).Want(t, 404, "not_found")
		b.Do("POST", app+"/department/usages/"+uid+"/reverse", why).Want(t, 404, "not_found")
		b.Do("GET", app+"/department/usages?place="+w.ward, nil).Want(t, 404, "not_found")
		b.Do("GET", app+"/department/shelf?place="+w.ward, nil).Want(t, 404, "not_found")
		if l := b.Do("GET", app+"/department/requests", nil).Want(t, 200, "").Body["requests"].([]any); len(l) != 0 {
			t.Fatal(l)
		}
		if l := b.Do("GET", app+"/department/report", nil).Want(t, 200, "").Body["rows"].([]any); len(l) != 0 {
			t.Fatal(l)
		}
	}
	sent := w.keeper.Do("POST", app+"/department/requests/"+id+"/issue", issue()).Want(t, 201, "").Body["transferId"].(string)
	lines := w.request(id)["issues"].([]any)[0].(map[string]any)["lines"].([]any)
	take := body{"lines": []body{{"batchId": lines[0].(map[string]any)["batchId"], "received": 1}}, "note": ""}
	far.Do("POST", app+"/department/issues/"+sent+"/receive", take).Want(t, 404, "not_found")
	other.admin.Do("POST", app+"/department/issues/"+sent+"/receive", take).Want(t, 404, "not_found")
	// Another hospital's patient can't be charged.
	w.nurse.Do("POST", app+"/department/usages", with(w.use(1), "patientId", other.rahul)).Want(t, 422, "invalid_input")
}

func TestModulesOff(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	set := func(key string, on bool) {
		w.As("owner").Do("PUT", console+"/tenants/"+w.id+"/modules/"+key, body{"enabled": on, "billed": false, "reason": "Test"}).Want(t, 204, "")
	}
	set("department_use", false)
	w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 403, "module_disabled")
	set("department_use", true)
	w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "")

	// Inventory paused: nothing here works until it is back.
	flip := func(what string) {
		w.As("owner").Do("POST", console+"/modules/inventory/"+what, body{"scope": "hospital", "tenantId": w.id, "reason": "Stock check"})
	}
	flip("pause")
	t.Cleanup(func() { flip("resume") })
	w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 503, "module_paused")
	w.nurse.Do("GET", app+"/department/requests", nil).Want(t, 503, "module_paused")
	flip("resume")
	w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "")

	// Without Billing the use is recorded and nobody is charged.
	w.As("owner").Do("POST", console+"/modules/billing/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "Stock check"})
	u := w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "").Body
	w.As("owner").Do("POST", console+"/modules/billing/resume", body{"scope": "hospital", "tenantId": w.id, "reason": "Stock check"})
	if u["chargedPaise"] != 0.0 || len(w.charges(w.rahul)) != 2 {
		t.Fatal(u)
	}
}

// An unknown emergency patient's uses move to the real record.
func TestMergeMovesUses(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	desk := w.as(w.main, "patient:read", "emergency:manage", "patient:merge")
	temp := desk.Do("POST", app+"/er", body{"key": uuid.NewString(), "branchId": w.main, "name": "", "age": 30, "sex": "M", "arrival": "ambulance", "triage": 2, "complaint": "Head injury"}).Want(t, 201, "").Body["patientId"].(string)
	w.nurse.Do("POST", app+"/department/usages", with(w.use(2), "patientId", temp)).Want(t, 201, "")
	desk.Do("POST", app+"/patients/"+temp+"/merge", body{"into": w.rahul, "reason": "Wife identified him"}).Want(t, 200, "")
	if u := w.nurse.Do("GET", app+"/department/usages?patient="+w.rahul, nil).Want(t, 200, "").Body["usages"].([]any); len(u) != 1 {
		t.Fatal(u)
	}
	if cs := w.charges(w.rahul); len(cs) != 1 {
		t.Fatal(cs)
	}
	w.nurse.Do("POST", app+"/department/usages", with(w.use(1), "patientId", temp)).Want(t, 422, "invalid_input")
}

// A use keeps its patient and is reversed once, whatever the app does.
func TestUsageIsFinal(t *testing.T) {
	w := newWorld(t)
	w.receive(w.ward, w.gloves, "A1", 1, 12)
	id := w.nurse.Do("POST", app+"/department/usages", w.use(1)).Want(t, 201, "").Body["id"].(string)
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE item_usages SET patient_id = NULL WHERE id = $1", id); err == nil {
		t.Fatal("the patient changed")
	}
}
