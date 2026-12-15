package pharmacy

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/pharmacy/pharmacydb"
	"hms/internal/settings"
	"hms/internal/validate"
)

var errBilled = &httpx.Error{Status: http.StatusConflict, Code: "already_billed", Message: "These medicines are already on a bill. Cancel them from Billing with a credit note."}

type lineOut struct {
	Position     int16      `json:"position"`
	ItemID       uuid.UUID  `json:"itemId"`
	Name         string     `json:"name"`
	HSN          string     `json:"hsn"`
	Schedule     string     `json:"schedule"`
	BatchNo      string     `json:"batchNo"`
	Expiry       *time.Time `json:"expiry"`
	Qty          int64      `json:"qty"`
	MrpE4        int64      `json:"mrpE4"`
	DiscountBP   int32      `json:"discountBp"`
	GSTBp        int32      `json:"gstBp"`
	AmountPaise  int64      `json:"amountPaise"`
	TaxablePaise int64      `json:"taxablePaise"`
	TaxPaise     int64      `json:"taxPaise"`
	Returned     int64      `json:"returned"`
}

type moneyOut struct {
	Kind        string    `json:"kind"`
	Method      string    `json:"method"`
	AmountPaise int64     `json:"amountPaise"`
	Reference   string    `json:"reference"`
	At          time.Time `json:"at"`
}

type returnOut struct {
	ID         uuid.UUID `json:"id"`
	Number     string    `json:"number"`
	Reason     string    `json:"reason"`
	TotalPaise int64     `json:"totalPaise"`
	By         string    `json:"by"`
	At         time.Time `json:"at"`
}

type saleOut struct {
	ID             uuid.UUID   `json:"id"`
	Number         string      `json:"number"`
	PharmacyID     uuid.UUID   `json:"pharmacyId"`
	Kind           string      `json:"kind"`
	Settle         string      `json:"settle"`
	PrescriptionID *uuid.UUID  `json:"prescriptionId"`
	PatientID      *uuid.UUID  `json:"patientId"`
	Customer       string      `json:"customer"`
	Prescriber     string      `json:"prescriber"`
	PrescriberReg  string      `json:"prescriberReg"`
	GrossPaise     int64       `json:"grossPaise"`
	DiscountPaise  int64       `json:"discountPaise"`
	TaxablePaise   int64       `json:"taxablePaise"`
	TaxPaise       int64       `json:"taxPaise"`
	RoundPaise     int64       `json:"roundPaise"`
	TotalPaise     int64       `json:"totalPaise"`
	PaidPaise      int64       `json:"paidPaise"`
	RefundedPaise  int64       `json:"refundedPaise"`
	ReturnedPaise  int64       `json:"returnedPaise"`
	SoldBy         string      `json:"soldBy"`
	SoldAt         time.Time   `json:"soldAt"`
	Lines          []lineOut   `json:"lines,omitempty"`
	Money          []moneyOut  `json:"money,omitempty"`
	Returns        []returnOut `json:"returns,omitempty"`
}

// views builds sales with their money in bulk; full adds lines and returns.
func views(r *http.Request, tx pgx.Tx, q *pharmacydb.Queries, rows []pharmacydb.PharmacySale, full bool) ([]saleOut, error) {
	ctx := r.Context()
	out := make([]saleOut, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids, users := make([]uuid.UUID, 0, len(rows)), []uuid.UUID{}
	for _, x := range rows {
		ids, users = append(ids, x.ID), append(users, x.SoldBy)
	}
	pays, err := q.PaymentsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("payments: %w", err)
	}
	rets, err := q.ReturnsOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("returns: %w", err)
	}
	for _, x := range rets {
		users = append(users, x.ByUser)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	var lines []pharmacydb.PharmacySaleLine
	if full {
		if lines, err = q.SaleLines(ctx, ids); err != nil {
			return nil, fmt.Errorf("lines: %w", err)
		}
	}
	for _, x := range rows {
		o := saleOut{ID: x.ID, Number: x.Number, PharmacyID: x.PharmacyID, Kind: x.Kind, Settle: x.Settle, PrescriptionID: x.PrescriptionID,
			PatientID: x.PatientID, Customer: x.Customer, Prescriber: x.Prescriber, PrescriberReg: x.PrescriberReg, GrossPaise: x.GrossPaise,
			DiscountPaise: x.DiscountPaise, TaxablePaise: x.TaxablePaise, TaxPaise: x.TaxPaise, RoundPaise: x.RoundPaise, TotalPaise: x.TotalPaise,
			SoldBy: names[x.SoldBy], SoldAt: x.SoldAt}
		for _, p := range pays {
			if p.SaleID != x.ID {
				continue
			}
			if p.Kind == "payment" {
				o.PaidPaise += p.AmountPaise
			} else {
				o.RefundedPaise += p.AmountPaise
			}
			if full {
				o.Money = append(o.Money, moneyOut{p.Kind, p.Method, p.AmountPaise, p.Reference, p.At})
			}
		}
		for _, rt := range rets {
			if rt.SaleID != x.ID {
				continue
			}
			o.ReturnedPaise += rt.TotalPaise
			if full {
				o.Returns = append(o.Returns, returnOut{rt.ID, rt.Number, rt.Reason, rt.TotalPaise, names[rt.ByUser], rt.At})
			}
		}
		if full {
			back, err := q.ReturnedOf(ctx, x.ID)
			if err != nil {
				return nil, fmt.Errorf("returned: %w", err)
			}
			for _, l := range lines {
				if l.SaleID != x.ID {
					continue
				}
				b, err := inventory.BatchOf(ctx, tx, l.BatchID)
				if err != nil {
					return nil, err
				}
				lo := lineOut{l.Position, l.ItemID, l.Name, l.Hsn, l.Schedule, b.No, b.Expiry, l.Qty, l.MrpE4, l.DiscountBp, l.GstBp, l.AmountPaise,
					l.TaxablePaise, l.TaxPaise, 0}
				for _, rb := range back {
					if rb.Position == l.Position {
						lo.Returned = rb.Qty
					}
				}
				o.Lines = append(o.Lines, lo)
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// handleSales: a pharmacy's sales on one day, with the day's counter money by method.
func (s *Service) handleSales(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	v := r.URL.Query()
	now := s.Now()
	from, to := dayOf(now)
	if d := strings.TrimSpace(v.Get("day")); d != "" {
		f := validate.Fields{}
		day := f.Date("day", d, ist, now.AddDate(-3, 0, 0), now.AddDate(0, 0, 1))
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		from, to = dayOf(day)
	}
	q0 := strings.TrimSpace(v.Get("q"))
	if len([]rune(q0)) > 40 {
		return httpx.Invalid(validate.Fields{"q": "Search with at most 40 letters."})
	}
	var out []saleOut
	money := map[string]map[string]int64{"payment": {}, "refund": {}}
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, v.Get("pharmacy"), "pharmacy:manage")
		if err != nil {
			return err
		}
		rows, err := q.Sales(ctx, pharmacydb.SalesParams{PharmacyID: ph.ID, FromAt: from, ToAt: to, Q: q0})
		if err != nil {
			return fmt.Errorf("sales: %w", err)
		}
		if out, err = views(r, tx, q, rows, false); err != nil {
			return err
		}
		day, err := q.DayMoney(ctx, pharmacydb.DayMoneyParams{PharmacyID: ph.ID, FromAt: from, ToAt: to})
		if err != nil {
			return fmt.Errorf("day: %w", err)
		}
		for _, d := range day {
			money[d.Kind][d.Method] = d.AmountPaise
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"sales": out, "money": money, "day": from.Format(time.DateOnly)})
	return nil
}

// handleSale: one sale with lines, money and returns, and the letterhead for the slip.
func (s *Service) handleSale(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := pathID(r, errNoSale)
	if err != nil {
		return err
	}
	var out map[string]any
	err = s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		x, err := q.Sale(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoSale
		}
		if err != nil {
			return fmt.Errorf("sale: %w", err)
		}
		ph, err := at(ctx, q, x.PharmacyID.String(), "pharmacy:manage")
		if err != nil {
			return errNoSale
		}
		v, err := views(r, tx, q, []pharmacydb.PharmacySale{x}, true)
		if err != nil {
			return err
		}
		lh, err := settings.LetterheadOf(ctx, tx)
		if err != nil {
			return err
		}
		out = map[string]any{"sale": v[0], "pharmacy": ph.Name, "letterhead": map[string]string{"name": lh.LegalName, "regNo": lh.RegNo,
			"phone": lh.Phone, "address": lh.Address}}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type returnLine struct {
	Position int16 `json:"position"`
	Qty      int64 `json:"qty"`
}

type returnBody struct {
	Key       string       `json:"key"`
	Reason    string       `json:"reason"`
	Method    string       `json:"method"`
	Reference string       `json:"reference"`
	Lines     []returnLine `json:"lines"`
	key       uuid.UUID
}

func (b *returnBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the page and try again.", true); k != nil {
		b.key = *k
	}
	f.Text("reason", &b.Reason, 200)
	if b.Method != "" {
		f.OneOf("method", &b.Method, Methods...)
	}
	f.Optional("reference", &b.Reference, 60)
	if len(b.Lines) == 0 || len(b.Lines) > 200 {
		f.Add("lines", "Choose what comes back.")
	}
	seen := map[int16]bool{}
	for i, l := range b.Lines {
		if l.Qty < 1 || l.Qty > 100000 || l.Position < 0 || seen[l.Position] {
			f.Add(fmt.Sprintf("lines.%d.qty", i), "Enter a quantity to return.")
		}
		seen[l.Position] = true
	}
}

// handleReturn takes medicines back into the batch they left (a credit note). A counter sale is
// refunded, never more than was paid; a sale on the patient's bill withdraws whole, unbilled lines.
func (s *Service) handleReturn(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := pathID(r, errNoSale)
	if err != nil {
		return err
	}
	var b returnBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var made pharmacydb.SaleReturn
	status := http.StatusCreated
	err = s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		if old, err := q.ReturnByKey(ctx, b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		sale, err := q.LockSale(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoSale
		}
		if err != nil {
			return fmt.Errorf("sale: %w", err)
		}
		ph, err := at(ctx, q, sale.PharmacyID.String(), "pos:return")
		if err != nil {
			return errNoSale
		}
		if sale.Settle == "counter" && b.Method == "" {
			return httpx.Invalid(validate.Fields{"method": "Choose how the money goes back."})
		}
		lines, err := q.SaleLines(ctx, []uuid.UUID{id})
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		back, err := q.ReturnedOf(ctx, id)
		if err != nil {
			return fmt.Errorf("returned: %w", err)
		}
		gone := map[int16]pharmacydb.ReturnedOfRow{}
		for _, x := range back {
			gone[x.Position] = x
		}
		type taking struct {
			line   pharmacydb.PharmacySaleLine
			qty    int64
			amount int64
		}
		var takes []taking
		var sum int64
		f := validate.Fields{}
		for i, l := range b.Lines {
			k := -1
			for j := range lines {
				if lines[j].Position == l.Position {
					k = j
				}
			}
			if k < 0 {
				f.Add(fmt.Sprintf("lines.%d.qty", i), "This line isn't on the sale.")
				continue
			}
			sl, g := lines[k], gone[l.Position]
			if l.Qty > sl.Qty-g.Qty {
				f.Add(fmt.Sprintf("lines.%d.qty", i), fmt.Sprintf("Only %d of %s can still come back.", sl.Qty-g.Qty, sl.Name))
				continue
			}
			if sale.Settle == "charges" && l.Qty != sl.Qty {
				f.Add(fmt.Sprintf("lines.%d.qty", i), "Medicines on the patient's bill come back as whole lines.")
				continue
			}
			a := ReturnAmount(sl.Qty, sl.AmountPaise, g.Qty, g.AmountPaise, l.Qty)
			takes = append(takes, taking{sl, l.Qty, a})
			sum += a
		}
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		refund := int64(0)
		if sale.Settle == "counter" {
			// The refund never passes what the customer paid less what went back already (round-off).
			done := true
			for _, sl := range lines {
				left := sl.Qty - gone[sl.Position].Qty
				for _, t := range takes {
					if t.line.Position == sl.Position {
						left -= t.qty
					}
				}
				if left > 0 {
					done = false
				}
			}
			var before int64
			for _, x := range back {
				before += x.AmountPaise
			}
			refund = min(sum, sale.TotalPaise-before)
			if done {
				refund = sale.TotalPaise - before
			}
			refund = max(refund, 0)
		}
		n, err := q.NextNo(ctx, "PCN")
		if err != nil {
			return fmt.Errorf("number: %w", err)
		}
		total := sum
		if sale.Settle == "counter" {
			total = refund
		}
		if total <= 0 {
			return httpx.Invalid(validate.Fields{"lines": "Nothing is left to refund on this sale."})
		}
		made, err = q.AddReturn(ctx, pharmacydb.AddReturnParams{Number: fmt.Sprintf("PCN-%06d", n), SaleID: id, Reason: b.Reason, TotalPaise: total,
			ClientKey: b.key, ByUser: p.User.ID, At: now})
		if err != nil {
			return fmt.Errorf("return: %w", err)
		}
		left := total
		for i, t := range takes {
			amt := t.amount
			if sale.Settle == "counter" {
				// The refund is spread over the lines; the last takes what is left.
				amt = min(amt, left)
				if i == len(takes)-1 {
					amt = left
				}
				left -= amt
			}
			if err := q.AddReturnLine(ctx, pharmacydb.AddReturnLineParams{ReturnID: made.ID, SaleID: id, Position: t.line.Position, Qty: t.qty, AmountPaise: amt}); err != nil {
				return fmt.Errorf("return line: %w", err)
			}
			if _, err := inventory.Apply(ctx, tx, inventory.Move{Location: ph.LocationID, Batch: t.line.BatchID, Item: t.line.ItemID, Qty: t.qty,
				Kind: inventory.MoveSaleReturn, RefType: "sale_return", RefID: made.ID, RefNo: made.Number, Patient: sale.PatientID, By: p.User.ID, At: now}); err != nil {
				return err
			}
			if sale.Settle == "charges" {
				err := billing.Withdraw(ctx, tx, "pharmacy", lineRef(id, t.line.Position), "Returned to the pharmacy: "+made.Number, p.User.ID)
				if errors.Is(err, billing.ErrBilled) {
					return errBilled
				}
				if err != nil {
					return err
				}
			}
		}
		if sale.Settle == "counter" {
			if err := q.AddPayment(ctx, pharmacydb.AddPaymentParams{SaleID: id, ReturnID: &made.ID, Kind: "refund", Method: b.Method, AmountPaise: total,
				Reference: b.Reference, ByUser: p.User.ID, At: now}); err != nil {
				return fmt.Errorf("refund: %w", err)
			}
		}
		return s.record(ctx, tx, r, "pharmacy.return", "pharmacy_sale", id, map[string]string{"number": made.Number, "total": fmt.Sprint(total)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number, "totalPaise": made.TotalPaise})
	return nil
}

type h1Out struct {
	At            time.Time `json:"at"`
	SaleID        uuid.UUID `json:"saleId"`
	SaleNo        string    `json:"saleNo"`
	Patient       string    `json:"patient"`
	Phone         string    `json:"phone"`
	Prescriber    string    `json:"prescriber"`
	PrescriberReg string    `json:"prescriberReg"`
	Item          string    `json:"item"`
	Schedule      string    `json:"schedule"`
	BatchNo       string    `json:"batchNo"`
	Qty           int64     `json:"qty"`
}

// handleH1: the Schedule H1/X register between two days; ?format=csv downloads it for the inspector.
func (s *Service) handleH1(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	v := r.URL.Query()
	now := s.Now()
	f := validate.Fields{}
	from, _ := dayOf(now.AddDate(0, 0, -30))
	_, to := dayOf(now)
	if d := strings.TrimSpace(v.Get("from")); d != "" {
		from, _ = dayOf(f.Date("from", d, ist, now.AddDate(-3, 0, 0), now.AddDate(0, 0, 1)))
	}
	if d := strings.TrimSpace(v.Get("to")); d != "" {
		_, to = dayOf(f.Date("to", d, ist, now.AddDate(-3, 0, 0), now.AddDate(0, 0, 1)))
	}
	if len(f) == 0 && !from.Before(to) {
		f.Add("to", "The end day must be on or after the start day.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	csvOut := v.Get("format") == "csv"
	out := []h1Out{}
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, v.Get("pharmacy"), "schedule_h:read")
		if err != nil {
			return err
		}
		rows, err := q.H1(ctx, pharmacydb.H1Params{PharmacyID: ph.ID, FromAt: from, ToAt: to})
		if err != nil {
			return fmt.Errorf("h1: %w", err)
		}
		for _, x := range rows {
			out = append(out, h1Out{x.At, x.SaleID, x.SaleNo, x.Patient, x.Phone, x.Prescriber, x.PrescriberReg, x.Item, x.Schedule, x.BatchNo, x.Qty})
		}
		if csvOut {
			return s.record(ctx, tx, r, "pharmacy.h1_export", "pharmacy", ph.ID, map[string]string{"from": from.Format(time.DateOnly),
				"rows": fmt.Sprint(len(out))})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !csvOut {
		httpx.Write(w, http.StatusOK, map[string]any{"rows": out, "from": from.Format(time.DateOnly), "to": to.AddDate(0, 0, -1).Format(time.DateOnly)})
		return nil
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="h1-register-%s.csv"`, from.Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Date", "Bill", "Patient", "Phone", "Doctor", "Reg no", "Medicine", "Schedule", "Batch", "Qty"})
	for _, x := range out {
		_ = cw.Write([]string{x.At.In(ist).Format("2006-01-02 15:04"), x.SaleNo, safeCell(x.Patient), x.Phone, safeCell(x.Prescriber),
			safeCell(x.PrescriberReg), safeCell(x.Item), strings.ToUpper(x.Schedule), safeCell(x.BatchNo), fmt.Sprint(x.Qty)})
	}
	cw.Flush()
	return cw.Error()
}

// safeCell stops a spreadsheet from running a cell as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
