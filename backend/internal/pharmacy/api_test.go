package pharmacy_test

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

// world: Hospital Pro with one branch, a central store and a pharmacy place, a supplier, Dolo 650
// (OTC, strip of 15), Alprax (Schedule H1), Dr. Rao, a front desk and a counter login.
type world struct {
	*apitest.Server
	t                      *testing.T
	id, slug, main         string
	admin, doc, desk, shop *apitest.Browser
	docID                  string
	store, place, supplier string
	dolo, alprax, pharmacy string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	s := apitest.New(t)
	w := &world{Server: s, t: t, slug: "f" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]}
	w.id = s.AddHospital(w.slug, "Sun Hospital")
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = 'Hospital Pro'").Scan(&planID); err != nil {
		t.Fatal(err)
	}
	s.As("owner").Do("POST", console+"/tenants/"+w.id+"/plan", body{"planId": planID}).Want(t, 204, "")
	if err := s.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, 'Main', true) RETURNING id::text", w.id).Scan(&w.main); err != nil {
		t.Fatal(err)
	}
	w.admin = s.Admin(w.slug)
	w.admin.Branch = w.main
	w.store = w.addPlace("Central store", "store")
	w.place = w.addPlace("Main pharmacy", "pharmacy")
	w.supplier = w.admin.Do("POST", app+"/suppliers", body{"key": uuid.NewString(), "name": "MedPlus Distributors", "gstin": "",
		"phone": "98300 12345", "address": "Kolkata"}).Want(t, 201, "").Body["id"].(string)
	w.dolo = w.item("DOLO650", "Dolo 650", "otc", "8901000000011", 500)
	w.alprax = w.item("ALPRAX", "Alprax 0.25", "h1", "8901000000028", 500)
	w.docID, w.doc = w.doctor("Test Doctor Rao")
	w.desk = w.as(w.main, "patient:read", "prescription:read")
	w.shop = w.as(w.main, "pharmacy:manage", "pos:sell", "pos:return", "schedule_h:read", "stock:view")
	w.pharmacy = w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "Main Pharmacy", "locationId": w.place,
		"counterUserId": w.shop.UserID}).Want(t, 201, "").Body["id"].(string)
	return w
}

func (w *world) addPlace(name, kind string) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/stock/places", body{"key": uuid.NewString(), "branchId": w.main, "name": name, "kind": kind}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) item(code, name, schedule, barcode string, gst int) string {
	w.t.Helper()
	return w.admin.Do("POST", app+"/items", body{"key": uuid.NewString(), "code": code, "name": name, "kind": "medicine", "generic": "Generic " + name,
		"manufacturer": "Micro Labs", "form": "Tablet", "strength": "", "hsn": "3004", "gstBp": gst, "schedule": schedule, "barcode": barcode,
		"baseUnit": "tablet", "batchTracked": true, "chargeable": true, "units": []body{{"name": "strip", "perBase": 10}}}).Want(w.t, 201, "").Body["id"].(string)
}

// receive puts strips of an item into the pharmacy place: MRP ₹30 a strip (₹3 a tablet).
func (w *world) receive(item, batch string, strips, months int) {
	w.t.Helper()
	w.admin.Do("POST", app+"/stock/grns", body{"key": uuid.NewString(), "placeId": w.place, "kind": "purchase", "supplierId": w.supplier,
		"invoiceNo": "INV-" + batch, "invoiceDate": time.Now().Format(time.DateOnly), "lines": []body{{"itemId": item, "batchNo": batch,
			"expiry": time.Now().AddDate(0, months, 0).Format("2006-01"), "unit": "strip", "count": strips, "ratePaise": 2000, "mrpPaise": 3000, "gstBp": 500}}}).Want(w.t, 201, "")
}

func (w *world) doctor(name string) (string, *apitest.Browser) {
	w.t.Helper()
	id := w.admin.Do("POST", app+"/staff", body{"jobType": "doctor", "name": name, "phone": fmt.Sprintf("97%08d", phones.Add(1)),
		"branchId": w.main, "login": body{"mode": "none"}}).Want(w.t, 201, "").Body["id"].(string)
	w.admin.Do("PUT", app+"/doctors/"+id+"/profile", body{"specialty": "General Medicine", "regNo": fmt.Sprintf("WBMC%06d", phones.Add(1)), "qualification": "MBBS",
		"feePaise": 50000, "followupPaise": 30000, "followupDays": 7, "room": "OPD 3"}).Want(w.t, 201, "")
	b := w.SignInAs(w.slug, id)
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) SELECT $1, $2, id, $3 FROM roles WHERE tenant_id = $1 AND system_key = 'doctor'",
		w.id, id, w.main); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = w.main
	return id, b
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
	return w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name, "phone": fmt.Sprintf("96%08d", phones.Add(1)),
		"sex": "M", "consent": body{"care": true}}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) rx(patient string, items ...string) string {
	w.t.Helper()
	var ls []body
	for _, it := range items {
		ls = append(ls, body{"itemId": it, "drug": "Medicine", "frequency": "1-0-1", "duration": "5 days", "note": ""})
	}
	return w.doc.Do("POST", app+"/prescriptions", body{"key": uuid.NewString(), "patientId": patient, "encounterId": "", "diagnosis": "Fever",
		"advice": "", "lines": ls}).Want(w.t, 201, "").Body["id"].(string)
}

func (w *world) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.Deps.DB.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// onShelf is the usable stock of an item at the pharmacy, by batch number.
func (w *world) onShelf(b *apitest.Browser, q string) map[string]float64 {
	w.t.Helper()
	out := map[string]float64{}
	for _, x := range b.Do("GET", app+"/pharmacy/shelf?q="+q, nil).Want(w.t, 200, "").Body["items"].([]any) {
		for _, bt := range x.(map[string]any)["batches"].([]any) {
			bm := bt.(map[string]any)
			out[bm["no"].(string)] = bm["qty"].(float64)
		}
	}
	return out
}

func line(item string, qty int, kv ...any) body {
	l := body{"itemId": item, "qty": qty, "discountBp": 0}
	for i := 0; i+1 < len(kv); i += 2 {
		l[kv[i].(string)] = kv[i+1]
	}
	return l
}

func cash(paise int) []body { return []body{{"method": "cash", "amountPaise": paise, "reference": ""}} }

func (w *world) mismatches() int32 {
	w.t.Helper()
	n, err := inventory.CheckLedger(ctx, w.Deps.Data, tenant.Tenant{ID: uuid.MustParse(w.id), Slug: w.slug}, time.Now())
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *world) audited(action string) int {
	return w.count("SELECT count(*) FROM tenant_audit_log WHERE tenant_id = $1 AND action = $2", w.id, action)
}

// Client demo: Dr. Rao's prescription arrives at the Main Pharmacy; the earliest-expiry batch is used
// and the slip is paid. A walk-in buys Dolo by barcode at the POS. Every batch balance adds up.
func TestPharmacyJourney(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "LATE", 5, 20)
	w.receive(w.dolo, "SOON", 2, 6)
	rahul := w.patient("Test Rahul")
	rx := w.rx(rahul, w.dolo)

	// The counter login sees only its own pharmacy.
	cs := w.shop.Do("GET", app+"/pharmacy/counters", nil).Want(t, 200, "").Body["pharmacies"].([]any)
	if len(cs) != 1 || cs[0].(map[string]any)["own"] != true {
		t.Fatal(cs)
	}
	q := w.shop.Do("GET", app+"/pharmacy/queue", nil).Want(t, 200, "").Body["queue"].([]any)
	if len(q) != 1 || q[0].(map[string]any)["sentHere"] != false {
		t.Fatal(q)
	}
	if open := w.desk.Do("GET", app+"/pharmacy/open?branch="+w.main, nil).Want(t, 200, "").Body["pharmacies"].([]any); len(open) != 1 {
		t.Fatal(open)
	}
	w.desk.Do("POST", app+"/pharmacy/rx/"+rx+"/send", body{"pharmacyId": w.pharmacy}).Want(t, 200, "")
	w.desk.Do("POST", app+"/pharmacy/rx/"+rx+"/send", body{"pharmacyId": w.pharmacy}).Want(t, 200, "")
	q = w.shop.Do("GET", app+"/pharmacy/queue", nil).Want(t, 200, "").Body["queue"].([]any)
	if q[0].(map[string]any)["sentHere"] != true || q[0].(map[string]any)["status"] != "sent" {
		t.Fatal(q)
	}
	view := w.shop.Do("GET", app+"/pharmacy/rx/"+rx, nil).Want(t, 200, "").Body
	if sh := view["shelf"].([]any); len(sh) != 1 || sh[0].(map[string]any)["qty"] != float64(70) {
		t.Fatal(view["shelf"])
	}
	// 25 tablets at ₹3: 20 come from the batch expiring first, 5 from the next. ₹75 with 5% GST inside.
	key := uuid.NewString()
	d := body{"key": key, "settle": "counter", "lines": []body{line(w.dolo, 25)}, "payments": cash(7500)}
	sale := w.shop.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", d).Want(t, 201, "").Body
	if sale["totalPaise"] != float64(7500) || !strings.HasPrefix(sale["number"].(string), "PHB-") {
		t.Fatal(sale)
	}
	if again := w.shop.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", d).Want(t, 200, "").Body; again["id"] != sale["id"] {
		t.Fatal("double submit made a second sale")
	}
	d["key"] = uuid.NewString()
	w.shop.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", d).Want(t, 409, "dispensed")
	if got := w.onShelf(w.shop, "dolo"); got["SOON"] != 0 || got["LATE"] != 45 {
		t.Fatal("not earliest expiry first:", got)
	}
	if n := w.count("SELECT count(*) FROM prescriptions WHERE id = $1 AND status = 'dispensed'", rx); n != 1 {
		t.Fatal("prescription not dispensed")
	}
	full := w.shop.Do("GET", app+"/pharmacy/sales/"+sale["id"].(string), nil).Want(t, 200, "").Body["sale"].(map[string]any)
	ls := full["lines"].([]any)
	if len(ls) != 2 || ls[0].(map[string]any)["batchNo"] != "SOON" || ls[0].(map[string]any)["qty"] != float64(20) || full["paidPaise"] != float64(7500) {
		t.Fatal(full)
	}
	if full["taxPaise"].(float64)+full["taxablePaise"].(float64) != 7500 || full["prescriber"] != "Test Doctor Rao" {
		t.Fatal(full)
	}
	if q = w.shop.Do("GET", app+"/pharmacy/queue", nil).Want(t, 200, "").Body["queue"].([]any); len(q) != 0 {
		t.Fatal("dispensed prescription still waiting")
	}

	// Walk-in: barcode scan, 1 strip, paid by UPI.
	found := w.shop.Do("GET", app+"/pharmacy/shelf?q=8901000000011", nil).Want(t, 200, "").Body["items"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["id"] != w.dolo {
		t.Fatal(found)
	}
	pos := w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "customer": "Walk-in", "lines": []body{line(w.dolo, 10)},
		"payments": []body{{"method": "upi", "amountPaise": 3000, "reference": "UPI123"}}}).Want(t, 201, "").Body
	if pos["totalPaise"] != float64(3000) {
		t.Fatal(pos)
	}

	// H1: prescriber and patient name, then the register.
	w.receive(w.alprax, "ALP1", 3, 12)
	w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "lines": []body{line(w.alprax, 10)}, "payments": cash(3000)}).
		Want(t, 422, "invalid_input")
	w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "customer": "Test Meena", "phone": "98300 55555", "prescriber": "Dr. Outside",
		"prescriberReg": "WB123", "lines": []body{line(w.alprax, 10)}, "payments": cash(3000)}).Want(t, 201, "")
	reg := w.shop.Do("GET", app+"/pharmacy/h1", nil).Want(t, 200, "").Body["rows"].([]any)
	if len(reg) != 1 || reg[0].(map[string]any)["patient"] != "Test Meena" || reg[0].(map[string]any)["prescriber"] != "Dr. Outside" ||
		reg[0].(map[string]any)["batchNo"] != "ALP1" {
		t.Fatal(reg)
	}
	csv := w.shop.Do("GET", app+"/pharmacy/h1?format=csv", nil).Want(t, 200, "")
	if !strings.Contains(csv.Raw, "Test Meena") || w.audited("pharmacy.h1_export") != 1 {
		t.Fatal(csv.Raw)
	}

	// Return 5 tablets of the walk-in sale: ₹15 back in cash, 5 tablets back on the shelf.
	ret := w.shop.Do("POST", app+"/pharmacy/sales/"+pos["id"].(string)+"/returns", body{"key": uuid.NewString(), "reason": "Bought too many",
		"method": "cash", "lines": []body{{"position": 0, "qty": 5}}}).Want(t, 201, "").Body
	if ret["totalPaise"] != float64(1500) {
		t.Fatal(ret)
	}
	w.shop.Do("POST", app+"/pharmacy/sales/"+pos["id"].(string)+"/returns", body{"key": uuid.NewString(), "reason": "Again",
		"method": "cash", "lines": []body{{"position": 0, "qty": 6}}}).Want(t, 422, "invalid_input")
	if got := w.onShelf(w.shop, "dolo"); got["LATE"] != 40 {
		t.Fatal(got)
	}

	// Held bill: park, list, charge it (which drops it).
	held := w.shop.Do("POST", app+"/pharmacy/held", body{"key": uuid.NewString(), "label": "Lady in blue", "lines": []body{line(w.dolo, 2)}}).Want(t, 201, "").Body["id"].(string)
	if h := w.shop.Do("GET", app+"/pharmacy/held", nil).Want(t, 200, "").Body["held"].([]any); len(h) != 1 {
		t.Fatal(h)
	}
	w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "heldId": held, "lines": []body{line(w.dolo, 2)}, "payments": cash(600)}).Want(t, 201, "")
	if h := w.shop.Do("GET", app+"/pharmacy/held", nil).Want(t, 200, "").Body["held"].([]any); len(h) != 0 {
		t.Fatal("held bill not dropped on charge")
	}

	day := w.shop.Do("GET", app+"/pharmacy/sales", nil).Want(t, 200, "").Body
	if len(day["sales"].([]any)) != 4 || day["money"].(map[string]any)["refund"].(map[string]any)["cash"] != float64(1500) {
		t.Fatal(day)
	}
	list := w.admin.Do("GET", app+"/pharmacies", nil).Want(t, 200, "").Body["pharmacies"].([]any)
	if p := list[0].(map[string]any); p["todaySales"] != float64(4) || p["monthRefundPaise"] != float64(1500) || p["counterUserId"] != w.shop.UserID.String() {
		t.Fatal(p)
	}
	if n := w.mismatches(); n != 0 {
		t.Fatalf("%d ledger mismatches", n)
	}
	if n := w.count("SELECT count(*) FROM stock_movements WHERE tenant_id = $1 AND kind = 'sale' AND patient_id = $2", w.id, rahul); n != 2 {
		t.Fatal("recall can't find the patient:", n)
	}
	if w.audited("pharmacy.sale") != 4 || w.audited("pharmacy.return") != 1 || w.audited("prescription.send") != 1 {
		t.Fatal("not audited")
	}
}

// A prescription can go on the patient's bill instead; a return then withdraws the unbilled charge.
func TestDispenseToCharges(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "B1", 5, 12)
	rahul := w.patient("Test Rahul")
	rx := w.rx(rahul, w.dolo)
	d := body{"key": uuid.NewString(), "settle": "charges", "lines": []body{line(w.dolo, 10)}, "payments": cash(3000)}
	w.shop.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", d).Want(t, 422, "invalid_input")
	d["payments"] = []body{}
	sale := w.shop.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", d).Want(t, 201, "").Body["id"].(string)
	if n := w.count("SELECT count(*) FROM charges WHERE tenant_id = $1 AND source = 'pharmacy' AND patient_id = $2 AND status = 'unbilled'", w.id, rahul); n != 1 {
		t.Fatal("no charge posted")
	}
	if n := w.count("SELECT count(*) FROM pharmacy_payments WHERE sale_id = $1", sale); n != 0 {
		t.Fatal("charged sale took money at the counter")
	}
	ret := body{"key": uuid.NewString(), "reason": "Not needed", "lines": []body{{"position": 0, "qty": 4}}}
	w.shop.Do("POST", app+"/pharmacy/sales/"+sale+"/returns", ret).Want(t, 422, "invalid_input")
	ret["lines"] = []body{{"position": 0, "qty": 10}}
	w.shop.Do("POST", app+"/pharmacy/sales/"+sale+"/returns", ret).Want(t, 201, "")
	if n := w.count("SELECT count(*) FROM charges WHERE tenant_id = $1 AND source = 'pharmacy' AND status = 'cancelled'", w.id); n != 1 {
		t.Fatal("charge not withdrawn")
	}
	if n := w.mismatches(); n != 0 {
		t.Fatal(n)
	}
}

// A full return refunds what was paid, never the unrounded amount.
func TestReturnNeverRefundsMoreThanPaid(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "B1", 1, 12)
	// 7 tablets at ₹3 = ₹21; set a price with paise: 1 tablet at ₹3, discount 15% → ₹2.55 → paid ₹3 (rounded).
	w.admin.Do("POST", app+"/pharmacy/sales", body{"pharmacyId": w.pharmacy, "key": uuid.NewString(), "lines": []body{line(w.dolo, 1, "discountBp", 1500)},
		"payments": cash(300)}).Want(t, 201, "")
	s := w.admin.Do("GET", app+"/pharmacy/sales?pharmacy="+w.pharmacy, nil).Want(t, 200, "").Body["sales"].([]any)[0].(map[string]any)
	if s["totalPaise"] != float64(300) || s["roundPaise"] != float64(45) {
		t.Fatal(s)
	}
	r := w.admin.Do("POST", app+"/pharmacy/sales/"+s["id"].(string)+"/returns", body{"key": uuid.NewString(), "reason": "Wrong medicine", "method": "cash",
		"lines": []body{{"position": 0, "qty": 1}}}).Want(t, 201, "").Body
	if r["totalPaise"] != float64(300) {
		t.Fatal("full return should give back what was paid:", r)
	}
}

func TestSaleRefusals(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "B1", 1, 12)
	sell := func(b *apitest.Browser, extra body) apitest.Reply {
		x := body{"key": uuid.NewString(), "lines": []body{line(w.dolo, 2)}, "payments": cash(600)}
		for k, v := range extra {
			x[k] = v
		}
		return b.Do("POST", app+"/pharmacy/sales", x)
	}
	for name, extra := range map[string]body{
		"no lines":           {"lines": []body{}},
		"zero quantity":      {"lines": []body{line(w.dolo, 0)}},
		"bad item":           {"lines": []body{line("nope", 1)}},
		"bad method":         {"payments": []body{{"method": "cheque", "amountPaise": 600}}},
		"payments short":     {"payments": cash(500)},
		"discount over 100%": {"lines": []body{line(w.dolo, 2, "discountBp", 10001)}},
		"bad phone":          {"phone": "12"},
		"no key":             {"key": ""},
	} {
		if r := sell(w.shop, extra); r.Code != 422 {
			t.Errorf("%s: %d %s", name, r.Code, r.Raw)
		}
	}
	// No discount permission at the counter.
	sell(w.shop, body{"lines": []body{line(w.dolo, 2, "discountBp", 1000)}, "payments": cash(500)}).Want(t, 422, "invalid_input")
	// Not enough stock: nothing saved, nothing moved.
	sell(w.shop, body{"lines": []body{line(w.dolo, 2), line(w.dolo, 9)}, "payments": cash(3300)}).Want(t, 409, "not_enough_stock")
	if w.count("SELECT count(*) FROM pharmacy_sales WHERE tenant_id = $1", w.id) != 0 || w.onShelf(w.shop, "dolo")["B1"] != 10 {
		t.Fatal("a refused sale left something behind")
	}
	// Expired stock is never sold.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE stock_batches SET expiry = now() - interval '40 days' WHERE tenant_id = $1", w.id); err != nil {
		t.Fatal(err)
	}
	sell(w.shop, nil).Want(t, 409, "not_enough_stock")
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE stock_batches SET expiry = now() + interval '400 days' WHERE tenant_id = $1", w.id); err != nil {
		t.Fatal(err)
	}
	// Schedule H needs the prescriber.
	h := w.item("AZEE", "Azee 500", "h", "", 500)
	w.receive(h, "AZ1", 1, 12)
	sell(w.shop, body{"lines": []body{line(h, 1)}, "payments": cash(300)}).Want(t, 422, "invalid_input")
	sell(w.shop, body{"prescriber": "Dr. A", "lines": []body{line(h, 1)}, "payments": cash(300)}).Want(t, 201, "")

	// Paused: the counter login stops; the admin can still bill for testing.
	w.admin.Do("POST", app+"/pharmacies/"+w.pharmacy+"/pause", body{"reason": "Stock audit"}).Want(t, 200, "")
	sell(w.shop, nil).Want(t, 409, "paused")
	sell(w.admin, body{"pharmacyId": w.pharmacy}).Want(t, 201, "")
	w.admin.Do("POST", app+"/pharmacies/"+w.pharmacy+"/resume", body{}).Want(t, 200, "")
	sell(w.shop, nil).Want(t, 201, "")

	// Roles: a desk without pharmacy permissions; a seller can't return or administer.
	w.desk.Do("GET", app+"/pharmacy/shelf?pharmacy="+w.pharmacy, nil).Want(t, 403, "forbidden")
	w.desk.Do("GET", app+"/pharmacy/queue?pharmacy="+w.pharmacy, nil).Want(t, 403, "forbidden")
	seller := w.as(w.main, "pos:sell", "pharmacy:manage")
	s := sell(seller, body{"pharmacyId": w.pharmacy}).Want(t, 201, "").Body["id"].(string)
	seller.Do("POST", app+"/pharmacy/sales/"+s+"/returns", body{"key": uuid.NewString(), "reason": "x", "method": "cash",
		"lines": []body{{"position": 0, "qty": 1}}}).Want(t, 403, "forbidden")
	seller.Do("GET", app+"/pharmacies", nil).Want(t, 403, "forbidden")
	seller.Do("GET", app+"/pharmacy/h1?pharmacy="+w.pharmacy, nil).Want(t, 403, "forbidden")
	// The counter login can't name another pharmacy.
	other := w.addPlace("OPD pharmacy", "pharmacy")
	op := w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "OPD Pharmacy", "locationId": other}).Want(t, 201, "").Body["id"].(string)
	sell(w.shop, body{"pharmacyId": op}).Want(t, 404, "not_found")
	w.shop.Do("GET", app+"/pharmacy/sales/"+s, nil).Want(t, 200, "")

	// Admin refusals: place in use, login in use, duplicate name, stale version.
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "Third", "locationId": other}).Want(t, 409, "bad_place")
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "Third", "locationId": w.store}).Want(t, 409, "bad_place")
	third := w.addPlace("Third place", "pharmacy")
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "main pharmacy", "locationId": third}).Want(t, 409, "name_taken")
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "Third", "locationId": third, "counterUserId": w.shop.UserID}).Want(t, 409, "bad_login")
	w.admin.Do("PUT", app+"/pharmacies/"+op, body{"name": "OPD", "counterUserId": "", "version": 9}).Want(t, 409, "stale")
	w.admin.Do("PUT", app+"/pharmacies/"+op, body{"name": "OPD", "counterUserId": "", "version": 1}).Want(t, 200, "")
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "", "locationId": third}).Want(t, 422, "invalid_input")

	// Multi-counter off: no more pharmacies.
	w.As("owner").Do("PUT", console+"/tenants/"+w.id+"/modules/counters", body{"enabled": false, "billed": false, "reason": "Not needed"}).Want(t, 204, "")
	w.admin.Do("POST", app+"/pharmacies", body{"key": uuid.NewString(), "name": "Third", "locationId": third}).Want(t, 403, "needs_counters")
}

func TestSendRefusals(t *testing.T) {
	w := newWorld(t)
	rx := w.rx(w.patient("Test Rahul"), w.dolo)
	w.desk.Do("POST", app+"/pharmacy/rx/"+rx+"/send", body{"pharmacyId": ""}).Want(t, 422, "invalid_input")
	w.desk.Do("POST", app+"/pharmacy/rx/"+uuid.NewString()+"/send", body{"pharmacyId": w.pharmacy}).Want(t, 404, "not_found")
	w.admin.Do("POST", app+"/pharmacies/"+w.pharmacy+"/pause", body{"reason": "Closed"}).Want(t, 200, "")
	w.desk.Do("POST", app+"/pharmacy/rx/"+rx+"/send", body{"pharmacyId": w.pharmacy}).Want(t, 422, "invalid_input")
	w.desk.Do("GET", app+"/pharmacy/open?branch="+uuid.NewString(), nil).Want(t, 422, "invalid_input")
	nobody := w.as(w.main, "patient:read")
	nobody.Do("POST", app+"/pharmacy/rx/"+rx+"/send", body{"pharmacyId": w.pharmacy}).Want(t, 403, "forbidden")
}

// Another hospital's staff can't see or sell from this one's pharmacy, sales or prescriptions.
func TestIsolation(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "B1", 1, 12)
	sale := w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "lines": []body{line(w.dolo, 1)}, "payments": cash(300)}).Want(t, 201, "").Body["id"].(string)
	rx := w.rx(w.patient("Test Rahul"), w.dolo)
	v := newWorld(t)
	v.admin.Do("GET", app+"/pharmacy/sales/"+sale, nil).Want(t, 404, "not_found")
	v.admin.Do("GET", app+"/pharmacy/shelf?pharmacy="+w.pharmacy, nil).Want(t, 404, "not_found")
	v.admin.Do("GET", app+"/pharmacy/rx/"+rx+"?pharmacy="+v.pharmacy, nil).Want(t, 404, "not_found")
	v.admin.Do("POST", app+"/pharmacy/rx/"+rx+"/dispense", body{"pharmacyId": v.pharmacy, "key": uuid.NewString(), "settle": "counter",
		"lines": []body{line(v.dolo, 1)}, "payments": cash(300)}).Want(t, 404, "not_found")
	v.admin.Do("POST", app+"/pharmacy/sales/"+sale+"/returns", body{"key": uuid.NewString(), "reason": "x", "method": "cash",
		"lines": []body{{"position": 0, "qty": 1}}}).Want(t, 404, "not_found")
	v.admin.Do("PUT", app+"/pharmacies/"+w.pharmacy, body{"name": "Mine", "counterUserId": "", "version": 1}).Want(t, 404, "not_found")
}

// Two counters selling the last strip at once: one sale, never negative stock.
func TestLastStripOnce(t *testing.T) {
	w := newWorld(t)
	w.receive(w.dolo, "B1", 1, 12)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = w.admin.Do("POST", app+"/pharmacy/sales", body{"pharmacyId": w.pharmacy, "key": uuid.NewString(), "lines": []body{line(w.dolo, 10)},
				"payments": cash(3000)}).Code
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 201 {
			ok++
		} else if c != 409 {
			t.Fatal(codes)
		}
	}
	if ok != 1 || w.mismatches() != 0 {
		t.Fatal(codes)
	}
}

// Done when: a POS sale of 5 lines takes < 300 ms server time.
func TestFiveLineSaleSpeed(t *testing.T) {
	w := newWorld(t)
	var items []string
	for i := range 5 {
		it := w.item(fmt.Sprintf("SPD%d", i), fmt.Sprintf("Speed %d", i), "otc", "", 500)
		w.receive(it, fmt.Sprintf("S%d", i), 3, 12)
		items = append(items, it)
	}
	var ls []body
	for _, it := range items {
		ls = append(ls, line(it, 15))
	}
	w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "lines": ls, "payments": cash(22500)}).Want(t, 201, "") // warm up
	start := time.Now()
	w.shop.Do("POST", app+"/pharmacy/sales", body{"key": uuid.NewString(), "lines": ls, "payments": cash(22500)}).Want(t, 201, "")
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Fatalf("5-line sale took %v", d)
	}
}
