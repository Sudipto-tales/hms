package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/apitest"
	"hms/internal/inventory"
	"hms/internal/tenant"
)

// stockWorld adds two branches, a central store and a pharmacy at the main one, a ward at the other,
// a supplier and Dolo 650 (strip of 15).
type stockWorld struct {
	*world
	main, east             string
	store, pharmacy, ward  string
	supplier, dolo, gloves string
}

func newStock(t *testing.T) *stockWorld {
	t.Helper()
	w := &stockWorld{world: newWorld(t)}
	for _, b := range []struct {
		name string
		main bool
		to   *string
	}{{"Main", true, &w.main}, {"East", false, &w.east}} {
		if err := w.Deps.DB.QueryRow(ctx, "INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, $3) RETURNING id::text", w.id, b.name, b.main).Scan(b.to); err != nil {
			t.Fatal(err)
		}
	}
	w.store = w.addPlace(w.admin, w.main, "Central store", "store")
	w.pharmacy = w.addPlace(w.admin, w.main, "Main pharmacy", "pharmacy")
	w.ward = w.addPlace(w.admin, w.east, "Ward B", "ward")
	w.supplier = w.admin.Do("POST", app+"/suppliers", body{"key": uuid.NewString(), "name": "MedPlus Distributors", "gstin": "",
		"phone": "98300 12345", "address": "Kolkata"}).Want(t, 201, "").Body["id"].(string)
	w.dolo = w.admin.Do("POST", app+"/items", dolo()).Want(t, 201, "").Body["id"].(string)
	w.gloves = w.admin.Do("POST", app+"/items", body{"key": uuid.NewString(), "code": "GLV-M", "name": "Gloves, medium", "kind": "consumable", "gstBp": 1800,
		"schedule": "none", "baseUnit": "pair", "batchTracked": false, "chargeable": true, "units": []body{{"name": "box", "perBase": 50}}}).Want(t, 201, "").Body["id"].(string)
	return w
}

func (w *stockWorld) addPlace(b *apitest.Browser, branch, name, kind string) string {
	w.t.Helper()
	return b.Do("POST", app+"/stock/places", body{"key": uuid.NewString(), "branchId": branch, "name": name, "kind": kind}).Want(w.t, 201, "").Body["id"].(string)
}

// at gives a person a role with perms at one branch ("" = everywhere).
func (w *stockWorld) at(branch string, perms ...string) *apitest.Browser {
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
	var br any
	if branch != "" {
		br = branch
	}
	if _, err := w.Deps.DB.Exec(ctx, "INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)", w.id, b.UserID, role, br); err != nil {
		w.t.Fatal(err)
	}
	b.Branch = branch
	return b
}

func expiry(months int) string { return time.Now().AddDate(0, months, 0).Format("2006-01") }

// receive posts a purchase GRN of strips of Dolo; returns the GRN reply.
func (w *stockWorld) receive(b *apitest.Browser, place, invoice string, lines ...body) apitest.Reply {
	w.t.Helper()
	return b.Do("POST", app+"/stock/grns", body{"key": uuid.NewString(), "placeId": place, "kind": "purchase", "supplierId": w.supplier,
		"invoiceNo": invoice, "invoiceDate": time.Now().Format(time.DateOnly), "lines": lines})
}

func (w *stockWorld) doloLine(batch string, strips int, kv ...any) body {
	l := body{"itemId": w.dolo, "batchNo": batch, "expiry": expiry(18), "unit": "strip", "count": strips, "ratePaise": 2160, "mrpPaise": 3000, "gstBp": 500}
	for i := 0; i+1 < len(kv); i += 2 {
		l[kv[i].(string)] = kv[i+1]
	}
	return l
}

type stockView struct {
	items   map[string]map[string]any
	batches []map[string]any
}

func (w *stockWorld) stock(b *apitest.Browser, place string) stockView {
	w.t.Helper()
	r := b.Do("GET", app+"/stock?place="+place, nil).Want(w.t, 200, "")
	v := stockView{items: map[string]map[string]any{}}
	for _, x := range r.Body["items"].([]any) {
		it := x.(map[string]any)
		v.items[it["id"].(string)] = it
	}
	for _, x := range r.Body["batches"].([]any) {
		v.batches = append(v.batches, x.(map[string]any))
	}
	return v
}

func (v stockView) batch(no string) map[string]any {
	for _, b := range v.batches {
		if b["no"] == no {
			return b
		}
	}
	return nil
}

func (w *stockWorld) mismatches() int32 {
	w.t.Helper()
	n, err := inventory.CheckLedger(ctx, w.Deps.Data, w.tenant(), time.Now())
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *stockWorld) tenant() tenant.Tenant {
	return tenant.Tenant{ID: uuid.MustParse(w.id), Slug: w.slug}
}

// Client demo: low stock suggests an order; approve it, receive it, send half to the pharmacy,
// and the ledger shows every step.
func TestStockJourney(t *testing.T) {
	w := newStock(t)
	keeper := w.at("", "stock:view", "stock:receive", "stock:transfer", "stock:adjust", "purchase:create", "item:manage")
	boss := w.at("", "stock:view", "purchase:approve", "stock:approve")
	chemist := w.at(w.main, "stock:view", "stock:receive")
	chemist.Branch = w.main

	keeper.Do("PUT", app+"/stock/places/"+w.store+"/reorder", body{"levels": []body{{"itemId": w.dolo, "level": 300}}}).Want(t, 204, "")
	// The nightly job tells the keeper once, however many nights it stays unread.
	jobs := &inventory.Jobs{DB: w.Deps.Data, Now: w.People.Now, Bell: w.Mine.Ring, Switched: func(context.Context, tenant.Tenant) (bool, error) { return true, nil },
		Tenants: func(context.Context) ([]tenant.Tenant, error) {
			return []tenant.Tenant{{ID: uuid.MustParse(w.id), Slug: "t"}}, nil
		}}
	for range 2 {
		if err := jobs.Reconcile(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := keeper.Bells(); len(got) != 1 || got[0] != "low_stock /stock" || len(chemist.Bells()) != 0 {
		t.Fatal(got)
	}
	if it := w.stock(keeper, w.store).items[w.dolo]; it["reorder"] != 300.0 || it["qty"] != 0.0 {
		t.Fatal(it)
	}
	// ₹50,000 is the default limit; this order is above it.
	w.admin.Do("PUT", app+"/stock/limits", body{"poLimitPaise": 100000, "adjustLimitPaise": 200000}).Want(t, 204, "")
	po := keeper.Do("POST", app+"/purchase-orders", body{"key": uuid.NewString(), "supplierId": w.supplier, "placeId": w.store, "note": "",
		"lines": []body{{"itemId": w.dolo, "unit": "strip", "count": 60, "ratePaise": 2160, "gstBp": 500}}}).Want(t, 201, "").Body["id"].(string)
	one := keeper.Do("GET", app+"/purchase-orders/"+po, nil).Want(t, 200, "").Body
	if one["status"] != "draft" || one["totalPaise"] != 136080.0 { // 60 × 21.60 = 1296 + 5% = 1360.80
		t.Fatal(one)
	}
	w.receive(keeper, w.store, "EARLY/1", w.doloLine("B1", 1, "poLineId", one["lines"].([]any)[0].(map[string]any)["id"])).Want(t, 409, "po_mismatch")
	if keeper.Do("POST", app+"/purchase-orders/"+po+"/submit", body{}).Want(t, 200, "").Body["status"] != "pending" {
		t.Fatal("not pending")
	}
	keeper.Do("POST", app+"/purchase-orders/"+po+"/approve", body{}).Want(t, 403, "forbidden")
	boss.Do("POST", app+"/purchase-orders/"+po+"/approve", body{}).Want(t, 204, "")
	boss.Do("POST", app+"/purchase-orders/"+po+"/approve", body{}).Want(t, 409, "po_state")
	line := keeper.Do("GET", app+"/purchase-orders/"+po, nil).Want(t, 200, "").Body["lines"].([]any)[0].(map[string]any)["id"]

	// Receive against the order: 40 strips now, 20 later.
	grn := body{"key": uuid.NewString(), "placeId": w.store, "kind": "purchase", "supplierId": w.supplier, "poId": po, "invoiceNo": "mpd/4512",
		"invoiceDate": time.Now().Format(time.DateOnly), "lines": []body{w.doloLine("b2511", 40, "poLineId", line)}}
	g := keeper.Do("POST", app+"/stock/grns", grn).Want(t, 201, "").Body
	if again := keeper.Do("POST", app+"/stock/grns", grn).Want(t, 200, ""); again.Body["id"] != g["id"] {
		t.Fatal("replay made another")
	}
	if g["totalPaise"] != 90720.0 { // 40 × 21.60 = 864 + 43.20
		t.Fatal(g)
	}
	grn["key"] = uuid.NewString()
	keeper.Do("POST", app+"/stock/grns", grn).Want(t, 409, "invoice_taken")
	if st := keeper.Do("GET", app+"/purchase-orders/"+po, nil).Body["status"]; st != "partial" {
		t.Fatal(st)
	}
	over := body{"key": uuid.NewString(), "placeId": w.store, "kind": "purchase", "supplierId": w.supplier, "poId": po, "invoiceNo": "MPD/4513",
		"invoiceDate": time.Now().Format(time.DateOnly), "lines": []body{w.doloLine("B2512", 21, "poLineId", line)}}
	keeper.Do("POST", app+"/stock/grns", over).Want(t, 409, "over_po")
	over["lines"] = []body{w.doloLine("B2512", 20, "poLineId", line)}
	keeper.Do("POST", app+"/stock/grns", over).Want(t, 201, "")
	if st := keeper.Do("GET", app+"/purchase-orders/"+po, nil).Body["status"]; st != "received" {
		t.Fatal(st)
	}
	v := w.stock(keeper, w.store)
	b1 := v.batch("B2511")
	if v.items[w.dolo]["qty"] != 900.0 || b1["qty"] != 600.0 || b1["costE4"] != 14400.0 || b1["mrpE4"] != 20000.0 || b1["supplier"] != "MedPlus Distributors" {
		t.Fatal(v.items[w.dolo], b1)
	}

	// Send half of B2511 to the pharmacy; it is in transit until the pharmacy receives it.
	trf := body{"key": uuid.NewString(), "fromId": w.store, "toId": w.pharmacy, "note": "", "lines": []body{{"batchId": b1["id"], "qty": 300}}}
	tr := keeper.Do("POST", app+"/stock/transfers", trf).Want(t, 201, "").Body
	keeper.Do("POST", app+"/stock/transfers", trf).Want(t, 200, "")
	if w.stock(keeper, w.store).batch("B2511")["qty"] != 300.0 || w.stock(keeper, w.pharmacy).batch("B2511") != nil {
		t.Fatal("transfer out")
	}
	recall := keeper.Do("GET", app+"/stock/recall?batch=b2511", nil).Want(t, 200, "").Body
	if len(recall["places"].([]any)) != 2 {
		t.Fatal(recall)
	}
	// 290 arrive: a shortage needs a note.
	take := body{"lines": []body{{"batchId": b1["id"], "received": 290}}, "note": ""}
	chemist.Do("POST", app+"/stock/transfers/"+tr["id"].(string)+"/receive", take).Want(t, 422, "invalid_input")
	take["note"] = "One box crushed in transit"
	chemist.Do("POST", app+"/stock/transfers/"+tr["id"].(string)+"/receive", take).Want(t, 204, "")
	chemist.Do("POST", app+"/stock/transfers/"+tr["id"].(string)+"/receive", take).Want(t, 409, "already_received")
	trs := chemist.Do("GET", app+"/stock/transfers?place="+w.pharmacy, nil).Want(t, 200, "").Body["transfers"].([]any)
	if l := trs[0].(map[string]any)["lines"].([]any)[0].(map[string]any); l["sent"] != 300.0 || l["received"] != 290.0 {
		t.Fatal(l)
	}
	if w.stock(chemist, w.pharmacy).batch("B2511")["qty"] != 290.0 {
		t.Fatal("transfer in")
	}

	// The ledger shows every step, newest first, with its running balance.
	moves := keeper.Do("GET", app+"/stock/ledger?place="+w.store, nil).Want(t, 200, "").Body["moves"].([]any)
	var kinds []string
	for _, m := range moves {
		kinds = append(kinds, m.(map[string]any)["kind"].(string))
	}
	if fmt.Sprint(kinds) != "[transfer_out receive receive]" || moves[0].(map[string]any)["balance"] != 300.0 {
		t.Fatal(kinds, moves[0])
	}
	if n := len(keeper.Do("GET", app+"/stock/ledger?place="+w.store+"&kind=receive", nil).Body["moves"].([]any)); n != 2 {
		t.Fatal(n)
	}

	// Values: 600 + 300 tablets at ₹1.44 in the store and pharmacy together.
	vals := keeper.Do("GET", app+"/stock/values", nil).Want(t, 200, "").Body["values"].([]any)
	var cost float64
	for _, x := range vals {
		cost += x.(map[string]any)["costPaise"].(float64)
	}
	if cost != (600+290)*144 {
		t.Fatal(cost)
	}

	// Supplier: owes both invoices; a debit note and a payment reduce it; never pay more than due.
	b2 := w.stock(keeper, w.store).batch("B2512")
	keeper.Do("POST", app+"/stock/returns", body{"key": uuid.NewString(), "placeId": w.store, "batchId": b2["id"], "supplierId": w.supplier, "qty": 15, "note": "Wrong strength"}).Want(t, 201, "")
	acc := w.at("", "stock:view", "supplier:pay")
	sup := acc.Do("GET", app+"/suppliers/"+w.supplier, nil).Want(t, 200, "").Body["supplier"].(map[string]any)
	due := 90720.0*1.5 - 2268 // 15 × 1.44 = 21.60 + 5% = 22.68
	if sup["billedPaise"] != 136080.0 || sup["returnedPaise"] != 2268.0 || sup["duePaise"] != due {
		t.Fatal(sup)
	}
	pay := body{"key": uuid.NewString(), "amountPaise": due + 1, "mode": "bank", "reference": "UTR123", "paidOn": time.Now().Format(time.DateOnly), "note": ""}
	acc.Do("POST", app+"/suppliers/"+w.supplier+"/payments", pay).Want(t, 409, "over_due")
	pay["amountPaise"] = 100000
	acc.Do("POST", app+"/suppliers/"+w.supplier+"/payments", pay).Want(t, 201, "")
	acc.Do("POST", app+"/suppliers/"+w.supplier+"/payments", pay).Want(t, 200, "")
	if d := acc.Do("GET", app+"/suppliers/"+w.supplier, nil).Body["supplier"].(map[string]any)["duePaise"]; d != due-100000 {
		t.Fatal(d)
	}

	if w.mismatches() != 0 {
		t.Fatal("ledger and balances differ")
	}
	for _, a := range []string{"stock.received", "stock.transfer_sent", "stock.transfer_received", "stock.po_approved", "stock.supplier_paid", "stock.returned"} {
		if w.audited(a) == 0 {
			t.Error("not audited:", a)
		}
	}
}

// Two counters take the last strip at the same moment: exactly one succeeds.
func TestLastUnitOnce(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-1", w.doloLine("LAST1", 1)).Want(t, 201, "")
	b := w.stock(w.admin, w.store).batch("LAST1")
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			r := w.admin.Do("POST", app+"/stock/transfers", body{"key": uuid.NewString(), "fromId": w.store, "toId": w.pharmacy, "note": "",
				"lines": []body{{"batchId": b["id"], "qty": 15}}})
			codes[i] = r.Code
		})
	}
	wg.Wait()
	if (codes[0] != 201 || codes[1] != 409) && (codes[0] != 409 || codes[1] != 201) {
		t.Fatal(codes)
	}
	if w.stock(w.admin, w.store).batch("LAST1") != nil || w.mismatches() != 0 {
		t.Fatal("stock left or ledger off")
	}
}

// Any sequence of movements keeps balance = ledger total, never below zero.
func TestLedgerProperty(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-P", w.doloLine("P1", 10), w.doloLine("P2", 10)).Want(t, 201, "")
	v := w.stock(w.admin, w.store)
	batches := []string{v.batch("P1")["id"].(string), v.batch("P2")["id"].(string)}
	places := []string{w.store, w.pharmacy}
	by := w.admin.UserID
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed makes the property test repeatable
	want := map[string]int64{}
	for _, b := range batches {
		want[w.store+b] = 150
	}
	for range 300 {
		place, batch := places[rng.IntN(2)], batches[rng.IntN(2)]
		qty := rng.Int64N(60) - 40
		if qty == 0 {
			continue
		}
		err := w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
			_, err := inventory.Apply(ctx, tx, inventory.Move{Location: uuid.MustParse(place), Batch: uuid.MustParse(batch), Item: uuid.MustParse(w.dolo),
				Qty: qty, Kind: inventory.MoveAdjust, RefType: "adjustment", RefID: uuid.New(), RefNo: "TEST", By: by, At: time.Now()})
			return err
		})
		switch {
		case err == nil:
			want[place+batch] += qty
		case errors.Is(err, inventory.ErrShort):
			if want[place+batch]+qty >= 0 {
				t.Fatal("refused a take that fits", want[place+batch], qty)
			}
		default:
			t.Fatal(err)
		}
		if want[place+batch] < 0 {
			t.Fatal("below zero")
		}
	}
	for _, p := range places {
		for _, b := range batches {
			got := int64(0)
			if x := w.stock(w.admin, p).batch(map[string]string{batches[0]: "P1", batches[1]: "P2"}[b]); x != nil {
				got = int64(x["qty"].(float64))
			}
			if got != want[p+b] {
				t.Fatal(p, b, got, want[p+b])
			}
		}
	}
	if w.mismatches() != 0 {
		t.Fatal("ledger and balances differ")
	}
	// A tampered balance is caught by the nightly check and shown in System Check.
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE stock_balances SET qty = qty + 1 WHERE tenant_id = $1 AND batch_id = $2 AND location_id = $3", w.id, batches[0], w.store); err != nil {
		t.Fatal(err)
	}
	if w.mismatches() != 1 {
		t.Fatal("tampering not found")
	}
	if n, err := inventory.Mismatched(w.Deps.Data)(ctx, w.tenant()); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Expired stock can't leave except as a return or write-off.
func TestExpired(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-E", w.doloLine("OLD1", 4), w.doloLine("NEW1", 4, "expiry", expiry(30))).Want(t, 201, "")
	w.receive(w.admin, w.store, "INV-F", w.doloLine("PAST", 1, "expiry", time.Now().AddDate(0, -1, 0).Format("2006-01"))).Want(t, 422, "invalid_input")
	old := w.stock(w.admin, w.store).batch("OLD1")
	if _, err := w.Deps.DB.Exec(ctx, "UPDATE stock_batches SET expiry = current_date - 1 WHERE id = $1", old["id"]); err != nil {
		t.Fatal(err)
	}
	v := w.stock(w.admin, w.store)
	if v.batch("OLD1")["expired"] != true || v.items[w.dolo]["qty"] != 60.0 || v.items[w.dolo]["expired"] != 60.0 {
		t.Fatal(v.items[w.dolo])
	}
	send := body{"key": uuid.NewString(), "fromId": w.store, "toId": w.pharmacy, "note": "", "lines": []body{{"batchId": old["id"], "qty": 1}}}
	w.admin.Do("POST", app+"/stock/transfers", send).Want(t, 409, "expired")
	w.admin.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "adjust", "reason": "Damaged / broken", "note": "x",
		"lines": []body{{"batchId": old["id"], "qty": -1}}}).Want(t, 409, "expired")
	fresh := v.batch("NEW1")
	w.admin.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "write_off", "reason": "Expired", "note": "",
		"lines": []body{{"batchId": fresh["id"], "qty": 1}}}).Want(t, 409, "not_expired")
	w.admin.Do("POST", app+"/stock/returns", body{"key": uuid.NewString(), "placeId": w.store, "batchId": old["id"], "supplierId": w.supplier, "qty": 30, "note": ""}).Want(t, 201, "")
	w.admin.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "write_off", "reason": "Expired", "note": "Vendor took it",
		"lines": []body{{"batchId": old["id"], "qty": 30}}}).Want(t, 201, "")
	if w.stock(w.admin, w.store).batch("OLD1") != nil || w.mismatches() != 0 {
		t.Fatal("expired stock left")
	}
	// FEFO for pharmacy (step 20) never offers the expired batch and takes the earliest first.
	err := w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
		plan, err := inventory.FEFO(ctx, tx, uuid.MustParse(w.store), uuid.MustParse(w.dolo), 61, time.Now())
		if !errors.Is(err, inventory.ErrShort) || plan != nil {
			t.Error("over-promised", plan, err)
		}
		plan, err = inventory.FEFO(ctx, tx, uuid.MustParse(w.store), uuid.MustParse(w.dolo), 10, time.Now())
		if err != nil || len(plan) != 1 || plan[0].Batch.String() != fresh["id"] {
			t.Error(plan, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Write-offs and count differences above the limit wait for someone else.
func TestApprovals(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-A", w.doloLine("A1", 100)).Want(t, 201, "") // 1500 tablets at ₹1.44
	b := w.stock(w.admin, w.store).batch("A1")["id"]
	clerk := w.at("", "stock:view", "stock:adjust", "stock:approve")
	other := w.at("", "stock:view", "stock:approve")

	// Small: posted at once (10 × 1.44 = ₹14.40, under ₹2,000).
	small := clerk.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "adjust", "reason": "Damaged / broken",
		"note": "Dropped", "lines": []body{{"batchId": b, "qty": -10}}}).Want(t, 201, "").Body
	if small["status"] != "posted" {
		t.Fatal(small)
	}
	// Big: 1,400 × 1.44 = ₹2,016.
	big := clerk.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "write_off", "reason": "Damaged / broken",
		"note": "", "lines": []body{{"batchId": b, "qty": 1400}}}).Want(t, 201, "").Body
	if big["status"] != "pending" || w.stock(w.admin, w.store).batch("A1")["qty"] != 1490.0 {
		t.Fatal(big)
	}
	clerk.Do("POST", app+"/stock/adjustments/"+big["id"].(string)+"/approve", body{}).Want(t, 403, "own_request")
	other.Do("POST", app+"/stock/adjustments/"+big["id"].(string)+"/reject", body{"reason": ""}).Want(t, 422, "invalid_input")
	other.Do("POST", app+"/stock/adjustments/"+big["id"].(string)+"/approve", body{}).Want(t, 204, "")
	other.Do("POST", app+"/stock/adjustments/"+big["id"].(string)+"/approve", body{}).Want(t, 409, "already_decided")
	if w.stock(w.admin, w.store).batch("A1")["qty"] != 90.0 {
		t.Fatal("not posted")
	}

	// A count: shelf has 80, system 90. Under the limit: posted with one count row.
	c := clerk.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "count", "reason": "", "note": "",
		"lines": []body{{"batchId": b, "counted": 80}}}).Want(t, 201, "").Body
	if c["status"] != "posted" || w.stock(w.admin, w.store).batch("A1")["qty"] != 80.0 {
		t.Fatal(c)
	}
	list := other.Do("GET", app+"/stock/adjustments?place="+w.store, nil).Want(t, 200, "").Body["adjustments"].([]any)
	if len(list) != 3 {
		t.Fatal(list)
	}
	// Rejected: nothing moves.
	w.admin.Do("PUT", app+"/stock/limits", body{"poLimitPaise": 0, "adjustLimitPaise": 0}).Want(t, 204, "")
	r := clerk.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "adjust", "reason": "Found during cleanup",
		"note": "Behind the shelf", "lines": []body{{"batchId": b, "qty": 5}}}).Want(t, 201, "").Body
	other.Do("POST", app+"/stock/adjustments/"+r["id"].(string)+"/reject", body{"reason": "Recount first"}).Want(t, 204, "")
	if w.stock(w.admin, w.store).batch("A1")["qty"] != 80.0 || w.mismatches() != 0 {
		t.Fatal("rejected moved stock")
	}
	// Approval can't take stock that has gone meanwhile.
	r = clerk.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "write_off", "reason": "Other",
		"note": "", "lines": []body{{"batchId": b, "qty": 80}}}).Want(t, 201, "").Body
	clerk.Do("POST", app+"/stock/returns", body{"key": uuid.NewString(), "placeId": w.store, "batchId": b, "supplierId": w.supplier, "qty": 1, "note": ""}).Want(t, 201, "")
	other.Do("POST", app+"/stock/adjustments/"+r["id"].(string)+"/approve", body{}).Want(t, 409, "not_enough_stock")
	if w.audited("stock.adjustment_approved") != 1 || w.audited("stock.adjustment_rejected") != 1 {
		t.Fatal("audit")
	}
}

func TestStockRefusals(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-R", w.doloLine("R1", 2)).Want(t, 201, "")
	b := w.stock(w.admin, w.store).batch("R1")["id"]

	// Wrong role.
	viewer := w.at("", "stock:view")
	viewer.Do("POST", app+"/stock/grns", body{}).Want(t, 403, "forbidden")
	viewer.Do("POST", app+"/stock/transfers", body{}).Want(t, 403, "forbidden")
	viewer.Do("POST", app+"/stock/adjustments", body{}).Want(t, 403, "forbidden")
	viewer.Do("POST", app+"/suppliers", body{}).Want(t, 403, "forbidden")
	viewer.Do("POST", app+"/suppliers/"+w.supplier+"/payments", body{}).Want(t, 403, "forbidden")
	viewer.Do("PUT", app+"/stock/limits", body{"poLimitPaise": 0, "adjustLimitPaise": 0}).Want(t, 403, "forbidden")
	w.at("", "patient:read").Do("GET", app+"/stock?place="+w.store, nil).Want(t, 403, "forbidden")

	// Wrong branch: an East-only keeper can't touch the main branch's store.
	east := w.at(w.east, "stock:view", "stock:receive", "stock:transfer", "stock:adjust", "item:manage")
	east.Do("GET", app+"/stock?place="+w.store, nil).Want(t, 403, "branch_forbidden")
	w.receive(east, w.store, "INV-X", w.doloLine("X1", 1)).Want(t, 403, "branch_forbidden")
	east.Do("POST", app+"/stock/transfers", body{"key": uuid.NewString(), "fromId": w.store, "toId": w.ward, "note": "",
		"lines": []body{{"batchId": b, "qty": 1}}}).Want(t, 403, "branch_forbidden")
	east.Do("POST", app+"/stock/places", body{"key": uuid.NewString(), "branchId": w.main, "name": "X", "kind": "ward"}).Want(t, 403, "branch_forbidden")
	w.stock(east, w.ward)

	// Wrong hospital.
	other := newStock(t)
	other.admin.Do("GET", app+"/stock?place="+w.store, nil).Want(t, 404, "not_found")
	other.admin.Do("GET", app+"/suppliers/"+w.supplier, nil).Want(t, 404, "not_found")
	other.admin.Do("POST", app+"/stock/transfers", body{"key": uuid.NewString(), "fromId": other.store, "toId": other.pharmacy, "note": "",
		"lines": []body{{"batchId": b, "qty": 1}}}).Want(t, 404, "not_found")
	other.receive(other.admin, other.store, "INV-R", body{"itemId": w.dolo, "batchNo": "Z", "expiry": expiry(12), "unit": "strip", "count": 1,
		"ratePaise": 100, "mrpPaise": 200, "gstBp": 500}).Want(t, 404, "not_found")
	if r := other.admin.Do("GET", app+"/stock/recall?batch=R1", nil).Want(t, 200, ""); len(r.Body["batches"].([]any)) != 0 {
		t.Fatal("recall crosses hospitals")
	}

	// Bad input.
	for _, c := range []struct {
		line  body
		field string
	}{
		{w.doloLine("R2", 0), "lines.0.count"},
		{w.doloLine("R2", 1, "ratePaise", 0), "lines.0.ratePaise"},
		{w.doloLine("R2", 1, "ratePaise", 4000), "lines.0.ratePaise"}, // above MRP
		{w.doloLine("R2", 1, "gstBp", 1200), "lines.0.gstBp"},
		{w.doloLine("R 2!", 1), "lines.0.batchNo"},
		{w.doloLine("R2", 1, "expiry", "2030-13"), "lines.0.expiry"},
		{w.doloLine("", 1, "expiry", ""), "lines.0.batchNo"}, // batch-tracked needs both
	} {
		if r := w.receive(w.admin, w.store, "INV-B", c.line).Want(t, 422, "invalid_input"); r.Field(c.field) == "" {
			t.Error(c.field, r.Raw)
		}
	}
	w.receive(w.admin, w.store, "INV-B", w.doloLine("R2", 1, "unit", "box")).Want(t, 422, "no_unit")
	w.receive(w.admin, w.store, "", w.doloLine("R2", 1)).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/stock/grns", body{"key": uuid.NewString(), "placeId": w.store, "kind": "purchase", "supplierId": w.supplier, "invoiceNo": "Q",
		"invoiceDate": time.Now().AddDate(0, 0, 1).Format(time.DateOnly), "lines": []body{w.doloLine("R2", 1)}}).Want(t, 422, "invalid_input")
	// Gloves aren't batch-tracked: no batch, no expiry; counted in boxes of 50.
	w.receive(w.admin, w.store, "INV-G", body{"itemId": w.gloves, "batchNo": "G1", "expiry": expiry(12), "unit": "box", "count": 2, "ratePaise": 30000,
		"mrpPaise": 0, "gstBp": 1800}).Want(t, 422, "invalid_input")
	w.receive(w.admin, w.store, "INV-G", body{"itemId": w.gloves, "batchNo": "", "expiry": "", "unit": "box", "count": 2, "ratePaise": 30000,
		"mrpPaise": 0, "gstBp": 1800}).Want(t, 201, "")
	if w.stock(w.admin, w.store).items[w.gloves]["qty"] != 100.0 {
		t.Fatal("gloves")
	}
	w.admin.Do("POST", app+"/stock/transfers", body{"key": uuid.NewString(), "fromId": w.store, "toId": w.store, "note": "",
		"lines": []body{{"batchId": b, "qty": 1}}}).Want(t, 422, "same_place")
	w.admin.Do("POST", app+"/stock/transfers", body{"key": uuid.NewString(), "fromId": w.store, "toId": w.pharmacy, "note": "",
		"lines": []body{{"batchId": b, "qty": 31}}}).Want(t, 409, "not_enough_stock")
	w.admin.Do("POST", app+"/stock/adjustments", body{"key": uuid.NewString(), "placeId": w.store, "kind": "adjust", "reason": "Other", "note": "",
		"lines": []body{{"batchId": b, "qty": 1}}}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/suppliers", body{"key": uuid.NewString(), "name": "medplus distributors"}).Want(t, 409, "supplier_exists")
	w.admin.Do("POST", app+"/suppliers", body{"key": uuid.NewString(), "name": "Bad", "gstin": "123"}).Want(t, 422, "invalid_input")
	w.admin.Do("POST", app+"/stock/places", body{"key": uuid.NewString(), "branchId": w.main, "name": "central STORE", "kind": "store"}).Want(t, 409, "place_exists")
	w.admin.Do("PUT", app+"/stock/places/"+w.store, body{"name": "Central store", "active": false}).Want(t, 409, "has_stock")
	w.admin.Do("GET", app+"/stock/recall?batch=", nil).Want(t, 422, "invalid_input")

	// Module paused: 503.
	w.As("owner").Do("POST", console+"/modules/inventory/pause", body{"scope": "hospital", "tenantId": w.id, "reason": "test"}).Want(t, 204, "")
	w.admin.Do("GET", app+"/stock?place="+w.store, nil).Want(t, 503, "module_paused")
	w.As("owner").Do("POST", console+"/modules/inventory/resume", body{"scope": "hospital", "tenantId": w.id, "reason": "test over"}).Want(t, 204, "")
}

// Batch recall lists every patient who received the batch.
func TestRecall(t *testing.T) {
	w := newStock(t)
	w.receive(w.admin, w.store, "INV-C", w.doloLine("RC1", 2)).Want(t, 201, "")
	b := w.stock(w.admin, w.store).batch("RC1")["id"].(string)
	var pids []uuid.UUID
	for _, name := range []string{"Rahul Sen", "Asha Roy"} {
		pids = append(pids, uuid.MustParse(w.admin.Do("POST", app+"/patients", body{"key": uuid.NewString(), "name": name,
			"phone": fmt.Sprintf("97%08d", uuid.New().ID()%100000000), "sex": "M", "consent": body{"care": true}}).Want(t, 201, "").Body["id"].(string)))
	}
	// Steps 20 and 21b record the patient on the movement; here through the same Go call.
	for _, p := range pids {
		err := w.Deps.Data.InTenant(ctx, uuid.MustParse(w.id), func(tx pgx.Tx) error {
			_, err := inventory.Apply(ctx, tx, inventory.Move{Location: uuid.MustParse(w.store), Batch: uuid.MustParse(b), Item: uuid.MustParse(w.dolo), Qty: -2,
				Kind: inventory.MoveAdjust, RefType: "adjustment", RefID: uuid.New(), RefNo: "USE", Patient: &p, By: w.admin.UserID, At: time.Now()})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	r := w.admin.Do("GET", app+"/stock/recall?batch=rc1", nil).Want(t, 200, "").Body
	people := r["patients"].([]any)
	if len(people) != 2 || people[0].(map[string]any)["name"] == "" {
		t.Fatal(r)
	}
	// Without patient:read the list shows that patients exist, not who.
	r = w.at("", "stock:view").Do("GET", app+"/stock/recall?batch=RC1", nil).Want(t, 200, "").Body
	if p := r["patients"].([]any); len(p) != 2 || p[0].(map[string]any)["name"] != "" {
		t.Fatal(p)
	}
}
