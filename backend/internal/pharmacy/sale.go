package pharmacy

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/patients"
	"hms/internal/pharmacy/pharmacydb"
	"hms/internal/prescriptions"
	"hms/internal/settings"
	"hms/internal/validate"
)

const (
	maxLines = 60
	maxHeld  = 20
)

var (
	Methods     = []string{"cash", "upi", "card"}
	errBilling  = &httpx.Error{Status: http.StatusConflict, Code: "billing_off", Message: "Billing is off, so medicines can't go on the patient's bill. Collect at the counter."}
	errNoItem   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This item isn't in the item list, or is switched off."}
	errPatient  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This patient isn't registered here."}
	errPlaceOff = &httpx.Error{Status: http.StatusConflict, Code: "place_off", Message: "This pharmacy's stock place is switched off. Ask the administrator."}
)

func short(name string) error {
	return &httpx.Error{Status: http.StatusConflict, Code: "not_enough_stock", Message: fmt.Sprintf("Not enough %s on the shelf (expired stock can't be sold). Reload and try again.", name)}
}

type lineBody struct {
	ItemID     string `json:"itemId"`
	Qty        int64  `json:"qty"`
	DiscountBP int64  `json:"discountBp"`
	item       uuid.UUID
}

type payBody struct {
	Method      string `json:"method"`
	AmountPaise int64  `json:"amountPaise"`
	Reference   string `json:"reference"`
}

func checkLines(f validate.Fields, ls []lineBody) {
	if len(ls) == 0 || len(ls) > maxLines {
		f.Add("lines", fmt.Sprintf("Add 1 to %d medicines.", maxLines))
		return
	}
	for i := range ls {
		l := &ls[i]
		if id := parseID(f, fmt.Sprintf("lines.%d.itemId", i), l.ItemID, "Choose the item from the list.", true); id != nil {
			l.item = *id
		}
		if l.Qty < 1 || l.Qty > 100000 {
			f.Add(fmt.Sprintf("lines.%d.qty", i), "Enter a quantity from 1 to 100,000.")
		}
		if l.DiscountBP < 0 || l.DiscountBP > 10000 {
			f.Add(fmt.Sprintf("lines.%d.discountBp", i), "A discount is from 0 to 100%.")
		}
	}
}

func checkPays(f validate.Fields, ps []payBody) {
	if len(ps) > 3 {
		f.Add("payments", "Use at most 3 payment methods.")
	}
	for i := range ps {
		p := &ps[i]
		f.OneOf(fmt.Sprintf("payments.%d.method", i), &p.Method, Methods...)
		f.Paise(fmt.Sprintf("payments.%d.amountPaise", i), p.AmountPaise, 100000000)
		if p.AmountPaise <= 0 {
			f.Add(fmt.Sprintf("payments.%d.amountPaise", i), "Enter the amount paid.")
		}
		f.Optional(fmt.Sprintf("payments.%d.reference", i), &p.Reference, 60)
	}
}

// order is a sale to make: a POS bill or a dispensed prescription.
type order struct {
	ph                        pharmacydb.Pharmacy
	kind, settle              string
	rx                        *prescriptions.Rx
	patient                   *uuid.UUID
	customer, phone           string
	prescriber, prescriberReg string
	lines                     []lineBody
	pays                      []payBody
	key                       uuid.UUID
	held                      *uuid.UUID
}

// sell saves a sale, its stock moves, its H1 rows and its money in the caller's transaction:
// together or not at all. The same key again returns the first sale.
func (s *Service) sell(ctx context.Context, tx pgx.Tx, q *pharmacydb.Queries, r *http.Request, o order) (pharmacydb.PharmacySale, bool, error) {
	p, now := hospitalauth.From(ctx), s.Now()
	if old, err := q.SaleByKey(ctx, o.key); err == nil {
		return old, false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return old, false, fmt.Errorf("by key: %w", err)
	}
	none := pharmacydb.PharmacySale{}
	place, err := inventory.PlaceOf(ctx, tx, o.ph.LocationID)
	if err != nil {
		return none, false, err
	}
	if !place.Active {
		return none, false, errPlaceOff
	}
	if o.patient != nil {
		pt, err := patients.Get(ctx, tx, *o.patient, now)
		if errors.Is(err, patients.ErrNoPatient) {
			return none, false, errPatient
		}
		if err != nil {
			return none, false, err
		}
		o.customer, o.phone = pt.Name, pt.Phone
	}
	if o.settle == "charges" {
		if o.patient == nil {
			return none, false, httpx.Invalid(validate.Fields{"patientId": "Choose the patient whose bill this goes on."})
		}
		leave, off := s.Gate(r, "billing")
		if off != nil {
			return none, false, errBilling
		}
		defer leave()
	}
	if slices.ContainsFunc(o.lines, func(l lineBody) bool { return l.DiscountBP > 0 }) && !p.CanAt("invoice:discount", &o.ph.BranchID) {
		return none, false, httpx.Invalid(validate.Fields{"lines": "You can't give discounts. Ask someone who can."})
	}
	bill, err := settings.BillingOf(ctx, tx)
	if err != nil {
		return none, false, err
	}

	type planLine struct {
		item  inventory.Item
		batch inventory.BatchInfo
		qty   int64
		disc  int64
	}
	var plan []planLine
	planned := map[uuid.UUID]int64{}
	var ins []LineIn
	f := validate.Fields{}
	for _, l := range o.lines {
		it, err := inventory.Get(ctx, tx, l.item)
		if err != nil || !it.Active {
			return none, false, errNoItem
		}
		if it.Rx() && o.prescriber == "" {
			f.Add("prescriber", fmt.Sprintf("%s needs a prescription: enter the doctor's name.", it.Name))
		}
		if (it.Schedule == "h1" || it.Schedule == "x") && strings.TrimSpace(o.customer) == "" {
			f.Add("customer", fmt.Sprintf("%s is Schedule %s: enter the patient's name for the register.", it.Name, strings.ToUpper(it.Schedule)))
		}
		if len(f) > 0 {
			continue
		}
		// Earlier lines of the same item already took the first batches: plan past them.
		before := planned[it.ID]
		ports, err := inventory.FEFO(ctx, tx, o.ph.LocationID, it.ID, before+l.Qty, now)
		if errors.Is(err, inventory.ErrShort) {
			return none, false, short(it.Name)
		}
		if err != nil {
			return none, false, err
		}
		planned[it.ID] = before + l.Qty
		for _, x := range skip(ports, before) {
			b, err := inventory.BatchOf(ctx, tx, x.Batch)
			if err != nil {
				return none, false, err
			}
			plan = append(plan, planLine{it, b, x.Qty, l.DiscountBP})
			ins = append(ins, LineIn{x.Qty, b.MrpE4, l.DiscountBP, int64(it.GSTBp)})
		}
	}
	if len(f) > 0 {
		return none, false, httpx.Invalid(f)
	}
	if len(plan) > 199 {
		return none, false, httpx.Invalid(validate.Fields{"lines": "This bill has too many batches. Split it in two."})
	}
	t := Compute(ins, bill.Rounding == "rupee")
	var paid int64
	for _, x := range o.pays {
		paid += x.AmountPaise
	}
	switch {
	case o.settle == "charges" && len(o.pays) > 0:
		return none, false, httpx.Invalid(validate.Fields{"payments": "Medicines on the patient's bill are paid at Billing, not here."})
	case o.settle == "counter" && paid != t.Total:
		return none, false, httpx.Invalid(validate.Fields{"payments": fmt.Sprintf("Payments must add up to the total, ₹%d.%02d.", t.Total/100, t.Total%100)})
	}

	n, err := q.NextNo(ctx, "PHB")
	if err != nil {
		return none, false, fmt.Errorf("number: %w", err)
	}
	var rxID *uuid.UUID
	if o.rx != nil {
		rxID = &o.rx.ID
	}
	sale, err := q.AddSale(ctx, pharmacydb.AddSaleParams{Number: fmt.Sprintf("PHB-%06d", n), PharmacyID: o.ph.ID, BranchID: o.ph.BranchID, Kind: o.kind,
		Settle: o.settle, PrescriptionID: rxID, PatientID: o.patient, Customer: o.customer, Phone: o.phone, Prescriber: o.prescriber,
		PrescriberReg: o.prescriberReg, GrossPaise: t.Gross, DiscountPaise: t.Discount, TaxablePaise: t.Taxable, TaxPaise: t.Tax,
		RoundPaise: t.Round, TotalPaise: t.Total, ClientKey: o.key, SoldBy: p.User.ID, SoldAt: now})
	if uniqueOn(err, "pharmacy_sales_rx") {
		return none, false, errDispensed
	}
	if err != nil {
		return none, false, fmt.Errorf("sale: %w", err)
	}
	for i, x := range plan {
		lo := t.Lines[i]
		name := x.item.Name
		if x.item.Strength != "" && !strings.Contains(name, x.item.Strength) {
			name += " " + x.item.Strength
		}
		pos := int16(i) //nolint:gosec // at most 199 lines
		if err := q.AddSaleLine(ctx, pharmacydb.AddSaleLineParams{SaleID: sale.ID, Position: pos, ItemID: x.item.ID, BatchID: x.batch.ID, Name: name,
			Hsn: x.item.HSN, Schedule: x.item.Schedule, Qty: x.qty, MrpE4: x.batch.MrpE4, DiscountBp: int32(x.disc), GstBp: x.item.GSTBp, //nolint:gosec // ≤ 10000
			AmountPaise: lo.Amount, TaxablePaise: lo.Taxable, TaxPaise: lo.Tax}); err != nil {
			return none, false, fmt.Errorf("line: %w", err)
		}
		if _, err := inventory.Apply(ctx, tx, inventory.Move{Location: o.ph.LocationID, Batch: x.batch.ID, Item: x.item.ID, Qty: -x.qty, Kind: inventory.MoveSale,
			RefType: "pharmacy_sale", RefID: sale.ID, RefNo: sale.Number, Patient: o.patient, By: p.User.ID, At: now}); err != nil {
			if errors.Is(err, inventory.ErrShort) || errors.Is(err, inventory.ErrExpired) {
				return none, false, short(x.item.Name)
			}
			return none, false, err
		}
		if x.item.Schedule == "h1" || x.item.Schedule == "x" {
			if err := q.AddH1(ctx, pharmacydb.AddH1Params{PharmacyID: o.ph.ID, SaleID: sale.ID, Position: pos, At: now, Patient: o.customer, Phone: o.phone,
				Prescriber: o.prescriber, PrescriberReg: o.prescriberReg, Item: name, Schedule: x.item.Schedule, BatchNo: x.batch.No, Qty: x.qty}); err != nil {
				return none, false, fmt.Errorf("h1: %w", err)
			}
		}
		if o.settle == "charges" && lo.Amount > 0 {
			if err := billing.PostPriced(ctx, tx, billing.Priced{Source: "pharmacy", Ref: lineRef(sale.ID, pos), BranchID: o.ph.BranchID, PatientID: *o.patient,
				Description: fmt.Sprintf("%s × %d (batch %s)", name, x.qty, x.batch.No), Code: x.item.HSN, Qty: 1, RatePaise: lo.Taxable, TaxBP: x.item.GSTBp,
				At: now, AddedBy: &p.User.ID}); err != nil {
				return none, false, err
			}
		}
	}
	for _, x := range o.pays {
		if err := q.AddPayment(ctx, pharmacydb.AddPaymentParams{SaleID: sale.ID, Kind: "payment", Method: x.Method, AmountPaise: x.AmountPaise,
			Reference: x.Reference, ByUser: p.User.ID, At: now}); err != nil {
			return none, false, fmt.Errorf("payment: %w", err)
		}
	}
	if o.held != nil {
		if _, err := q.DropHeld(ctx, pharmacydb.DropHeldParams{PharmacyID: o.ph.ID, ID: *o.held}); err != nil {
			return none, false, fmt.Errorf("drop held: %w", err)
		}
	}
	if err := s.record(ctx, tx, r, "pharmacy.sale", "pharmacy_sale", sale.ID, map[string]string{"number": sale.Number, "kind": o.kind,
		"settle": o.settle, "total": fmt.Sprint(t.Total)}); err != nil {
		return none, false, err
	}
	return sale, true, nil
}

// lineRef is the charge a sale line posted: one per line, the same every time.
func lineRef(sale uuid.UUID, pos int16) uuid.UUID {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], uint16(pos)) //nolint:gosec // position ≥ 0
	return uuid.NewSHA1(sale, b[:])
}

type sellBody struct {
	PharmacyID    string     `json:"pharmacyId"`
	Key           string     `json:"key"`
	PatientID     string     `json:"patientId"`
	Customer      string     `json:"customer"`
	Phone         string     `json:"phone"`
	Prescriber    string     `json:"prescriber"`
	PrescriberReg string     `json:"prescriberReg"`
	HeldID        string     `json:"heldId"`
	Lines         []lineBody `json:"lines"`
	Payments      []payBody  `json:"payments"`
	key           uuid.UUID
	patient, held *uuid.UUID
}

func (b *sellBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the page and try again.", true); k != nil {
		b.key = *k
	}
	b.patient = parseID(f, "patientId", b.PatientID, "Choose the patient from the list.", false)
	b.held = parseID(f, "heldId", b.HeldID, "Reload the held bills.", false)
	f.Optional("customer", &b.Customer, 80)
	if b.Phone = strings.TrimSpace(b.Phone); b.Phone != "" {
		f.Phone("phone", &b.Phone)
	}
	f.Optional("prescriber", &b.Prescriber, 80)
	f.Optional("prescriberReg", &b.PrescriberReg, 40)
	checkLines(f, b.Lines)
	checkPays(f, b.Payments)
}

// handleSell is a POS bill, paid at the counter.
func (s *Service) handleSell(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b sellBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var sale pharmacydb.PharmacySale
	made := false
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, b.PharmacyID, "pos:sell")
		if err != nil {
			return err
		}
		sale, made, err = s.sell(ctx, tx, q, r, order{ph: ph, kind: "pos", settle: "counter", patient: b.patient, customer: b.Customer, phone: b.Phone,
			prescriber: b.Prescriber, prescriberReg: b.PrescriberReg, lines: b.Lines, pays: b.Payments, key: b.key, held: b.held})
		return err
	})
	if err != nil {
		return err
	}
	status := http.StatusOK
	if made {
		status = http.StatusCreated
	}
	httpx.Write(w, status, map[string]any{"id": sale.ID, "number": sale.Number, "totalPaise": sale.TotalPaise})
	return nil
}

// handleShelf: items by name, salt, code or barcode with what this pharmacy can sell of each.
func (s *Service) handleShelf(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	v := r.URL.Query()
	q := strings.TrimSpace(v.Get("q"))
	if len([]rune(q)) > 60 {
		return httpx.Invalid(validate.Fields{"q": "Search with at most 60 letters."})
	}
	var out []inventory.ShelfItem
	err := s.in(ctx, func(tx pgx.Tx, pq *pharmacydb.Queries) error {
		ph, err := at(ctx, pq, v.Get("pharmacy"), "pos:sell")
		if err != nil {
			return err
		}
		if ids := v.Get("ids"); ids != "" {
			var list []uuid.UUID
			for _, x := range strings.Split(ids, ",") {
				id, err := uuid.Parse(x)
				if err != nil || len(list) >= maxLines {
					return httpx.Invalid(validate.Fields{"ids": "Reload the held bill."})
				}
				list = append(list, id)
			}
			out, err = inventory.ShelfOf(ctx, tx, ph.LocationID, list, s.Now())
			return err
		}
		out, err = inventory.Shelf(ctx, tx, ph.LocationID, q, 20, s.Now())
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

type heldOut struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
	Lines any       `json:"lines"`
	By    string    `json:"by"`
	At    time.Time `json:"at"`
}

func (s *Service) handleHeld(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []heldOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, r.URL.Query().Get("pharmacy"), "pos:sell")
		if err != nil {
			return err
		}
		rows, err := q.Held(ctx, ph.ID)
		if err != nil {
			return fmt.Errorf("held: %w", err)
		}
		var ids []uuid.UUID
		for _, x := range rows {
			ids = append(ids, x.ByUser)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, x := range rows {
			var lines []lineBody
			if err := json.Unmarshal(x.Lines, &lines); err != nil {
				return fmt.Errorf("held lines: %w", err)
			}
			out = append(out, heldOut{x.ID, x.Label, lines, names[x.ByUser], x.At})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"held": out})
	return nil
}

type holdBody struct {
	PharmacyID string     `json:"pharmacyId"`
	Key        string     `json:"key"`
	Label      string     `json:"label"`
	Lines      []lineBody `json:"lines"`
	key        uuid.UUID
}

func (b *holdBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the page and try again.", true); k != nil {
		b.key = *k
	}
	f.Text("label", &b.Label, 80)
	checkLines(f, b.Lines)
}

// handleHold parks a bill (F8) so the counter can serve someone else; stock is checked on charge.
func (s *Service) handleHold(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b holdBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	type line struct {
		ItemID     string `json:"itemId"`
		Qty        int64  `json:"qty"`
		DiscountBP int64  `json:"discountBp"`
	}
	ls := make([]line, 0, len(b.Lines))
	for _, l := range b.Lines {
		ls = append(ls, line{l.item.String(), l.Qty, l.DiscountBP})
	}
	raw, err := json.Marshal(ls)
	if err != nil {
		return fmt.Errorf("lines: %w", err)
	}
	var id uuid.UUID
	status := http.StatusCreated
	err = s.in(ctx, func(_ pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, b.PharmacyID, "pos:sell")
		if err != nil {
			return err
		}
		if old, err := q.HeldByKey(ctx, b.key); err == nil {
			id, status = old.ID, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		n, err := q.CountHeld(ctx, ph.ID)
		if err != nil {
			return fmt.Errorf("count: %w", err)
		}
		if n >= maxHeld {
			return &httpx.Error{Status: http.StatusConflict, Code: "too_many_held", Message: fmt.Sprintf("This counter already holds %d bills. Charge or drop one first.", maxHeld)}
		}
		h, err := q.AddHeld(ctx, pharmacydb.AddHeldParams{PharmacyID: ph.ID, Label: b.Label, Lines: raw, ClientKey: b.key, ByUser: p.User.ID, At: s.Now()})
		if err != nil {
			return fmt.Errorf("hold: %w", err)
		}
		id = h.ID
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": id})
	return nil
}

func (s *Service) handleDropHeld(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	notFound := &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This held bill is gone. Reload the list."}
	id, err := pathID(r, notFound)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(_ pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, r.URL.Query().Get("pharmacy"), "pos:sell")
		if err != nil {
			return err
		}
		n, err := q.DropHeld(ctx, pharmacydb.DropHeldParams{PharmacyID: ph.ID, ID: id})
		if err != nil {
			return fmt.Errorf("drop: %w", err)
		}
		if n == 0 {
			return notFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// skip drops the first n units of a FEFO plan.
func skip(ports []inventory.Portion, n int64) []inventory.Portion {
	var out []inventory.Portion
	for _, x := range ports {
		if n >= x.Qty {
			n -= x.Qty
			continue
		}
		x.Qty -= n
		n = 0
		out = append(out, x)
	}
	return out
}
