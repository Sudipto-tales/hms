package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/validate"
)

var (
	batchNoPattern = regexp.MustCompile(`^[A-Z0-9/-]{1,30}$`)
	monthPattern   = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

	errInvoiceTaken = &httpx.Error{Status: http.StatusConflict, Code: "invoice_taken", Message: "This supplier invoice was already received."}
	errNoSupplier   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This supplier isn't in your list."}
	errSupplierOff  = &httpx.Error{Status: http.StatusConflict, Code: "supplier_inactive", Message: "This supplier is marked inactive."}
	errItemOff      = &httpx.Error{Status: http.StatusConflict, Code: "item_inactive", Message: "One of the items is marked inactive. Open it in the item list first."}
	errNoUnit       = &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "no_unit", Message: "Choose a pack from the item's list."}
	errNoPO         = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This purchase order isn't in your list."}
	errPONotOpen    = &httpx.Error{Status: http.StatusConflict, Code: "po_not_open", Message: "This purchase order can't be received now. Reload it."}
	errPOMismatch   = &httpx.Error{Status: http.StatusConflict, Code: "po_mismatch", Message: "The supplier, place or items don't match the purchase order."}
	errOverPO       = &httpx.Error{Status: http.StatusConflict, Code: "over_po", Message: "More than the purchase order still expects. Receive the extra on a separate note."}
	errNoGRN        = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This goods received note isn't in your list."}
)

const maxLines = 100

type grnLine struct {
	ItemID    uuid.UUID  `json:"itemId"`
	POLineID  *uuid.UUID `json:"poLineId"`
	BatchNo   string     `json:"batchNo"`
	Expiry    string     `json:"expiry"` // YYYY-MM; the batch is good until the month's last day
	Unit      string     `json:"unit"`
	Count     int64      `json:"count"`
	RatePaise int64      `json:"ratePaise"` // per unit, before GST
	MrpPaise  int64      `json:"mrpPaise"`  // per unit
	GSTBp     int32      `json:"gstBp"`

	expiry *time.Time
}

type grnBody struct {
	Key         string     `json:"key"`
	PlaceID     uuid.UUID  `json:"placeId"`
	Kind        string     `json:"kind"`
	SupplierID  *uuid.UUID `json:"supplierId"`
	POID        *uuid.UUID `json:"poId"`
	InvoiceNo   string     `json:"invoiceNo"`
	InvoiceDate string     `json:"invoiceDate"`
	Lines       []grnLine  `json:"lines"`

	key  *uuid.UUID
	date *time.Time
	now  time.Time
}

// Validate checks what can be checked without the database. Line problems are keyed lines.N.field.
func (b *grnBody) Validate(f validate.Fields) {
	b.key = clientKey(f, b.Key)
	if b.PlaceID == uuid.Nil {
		f.Add("placeId", "Choose where the stock goes.")
	}
	switch b.Kind {
	case "purchase":
		if b.SupplierID == nil {
			f.Add("supplierId", "Choose the supplier.")
		}
		b.InvoiceNo = strings.ToUpper(b.InvoiceNo)
		f.Text("invoiceNo", &b.InvoiceNo, 40)
		today := b.now.In(india)
		d := f.Date("invoiceDate", b.InvoiceDate, time.UTC, time.Date(today.Year()-1, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC),
			time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC))
		b.date = &d
	case "opening":
		if b.SupplierID != nil || b.POID != nil || strings.TrimSpace(b.InvoiceNo) != "" {
			f.Add("kind", "Opening stock has no supplier, order or invoice.")
		}
		b.InvoiceNo = ""
	default:
		f.Add("kind", "Choose a purchase or opening stock.")
	}
	if len(b.Lines) == 0 || len(b.Lines) > maxLines {
		f.Add("lines", fmt.Sprintf("Add 1 to %d lines.", maxLines))
	}
	y, m, _ := b.now.In(india).Date()
	thisMonth := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	for i := range b.Lines {
		l := &b.Lines[i]
		at := "lines." + strconv.Itoa(i) + "."
		l.BatchNo = strings.ToUpper(strings.TrimSpace(l.BatchNo))
		l.Unit = strings.TrimSpace(l.Unit)
		if l.BatchNo != "" && !batchNoPattern.MatchString(l.BatchNo) {
			f.Add(at+"batchNo", "Use letters, digits, / and - only, up to 30.")
		}
		if l.Expiry != "" {
			if !monthPattern.MatchString(l.Expiry) {
				f.Add(at+"expiry", "Choose the expiry month.")
			} else {
				first, _ := time.Parse("2006-01", l.Expiry)
				last := first.AddDate(0, 1, -1)
				switch {
				case first.Before(thisMonth.AddDate(0, 1, 0)):
					f.Add(at+"expiry", "This batch expires this month or has expired.")
				case first.After(thisMonth.AddDate(15, 0, 0)):
					f.Add(at+"expiry", "Check the expiry: more than 15 years ahead.")
				}
				l.expiry = &last
			}
		}
		if l.Count < 1 || l.Count > 1000000 {
			f.Add(at+"count", "Enter 1 to 10,00,000.")
		}
		if l.RatePaise <= 0 || l.RatePaise > 10000000000 {
			f.Add(at+"ratePaise", "Enter the cost per pack, above zero.")
		}
		if l.MrpPaise < 0 || l.MrpPaise > 10000000000 {
			f.Add(at+"mrpPaise", "Enter the MRP per pack.")
		} else if l.MrpPaise > 0 && l.RatePaise > l.MrpPaise {
			f.Add(at+"ratePaise", "Cost is above MRP: check the invoice.")
		}
		if !slices.Contains(GSTRates, l.GSTBp) {
			f.Add(at+"gstBp", "Choose a GST rate from the list.")
		}
		if b.Kind == "opening" && (l.POLineID != nil || l.GSTBp != 0) {
			f.Add(at+"gstBp", "Opening stock has no GST and no order.")
		}
		for j := range i {
			if b.Lines[j].ItemID == l.ItemID && b.Lines[j].BatchNo == l.BatchNo && b.Lines[j].Expiry == l.Expiry {
				f.Add(at+"batchNo", "This batch is on the note twice.")
			}
		}
	}
}

// gstOf rounds half up to the paisa.
func taxOf(taxable int64, bp int32) int64 { return (taxable*int64(bp) + 5000) / 10000 }

// perBaseE4 is a per-pack price as 1/100 paise per base unit.
func perBaseE4(paise int64, perBase int32) int64 {
	return (paise*100 + int64(perBase)/2) / int64(perBase)
}

// packOf finds the pack a line is counted in: the base unit or one of the item's packs.
func packOf(it Item, unit string) (int32, bool) {
	if strings.EqualFold(unit, it.BaseUnit) {
		return 1, true
	}
	for _, u := range it.Units {
		if strings.EqualFold(u.Name, unit) {
			return u.PerBase, true
		}
	}
	return 0, false
}

func (s *Service) supplier(ctx context.Context, q *inventorydb.Queries, id uuid.UUID, active bool) (inventorydb.Supplier, error) {
	x, err := q.Supplier(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, errNoSupplier
	}
	if err != nil {
		return x, fmt.Errorf("supplier: %w", err)
	}
	if active && !x.Active {
		return x, errSupplierOff
	}
	return x, nil
}

func (s *Service) handleReceive(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	b := grnBody{now: now}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	status := http.StatusCreated
	var made inventorydb.Grn
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.GRNByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		l, err := s.place(ctx, q, b.PlaceID, "stock:receive", true)
		if err != nil {
			return err
		}
		if b.Kind == "opening" && !p.CanAt("stock:adjust", &l.BranchID) {
			return errNotHere
		}
		if b.SupplierID != nil {
			if _, err := s.supplier(ctx, q, *b.SupplierID, true); err != nil {
				return err
			}
		}
		var poLines []inventorydb.POLinesRow
		if b.POID != nil {
			po, err := q.LockPO(ctx, *b.POID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errNoPO
			}
			if err != nil {
				return fmt.Errorf("po: %w", err)
			}
			if po.Status != "approved" && po.Status != "partial" {
				return errPONotOpen
			}
			if po.SupplierID != *b.SupplierID || po.LocationID != l.ID {
				return errPOMismatch
			}
			if poLines, err = q.POLines(ctx, po.ID); err != nil {
				return fmt.Errorf("po lines: %w", err)
			}
		}
		no, err := s.nextNo(ctx, q, "GRN")
		if err != nil {
			return err
		}
		type planned struct {
			line    grnLine
			perBase int32
			taxable int64
		}
		plan := make([]planned, 0, len(b.Lines))
		var taxable, gst int64
		for i, x := range b.Lines {
			it, err := Get(ctx, tx, x.ItemID)
			if err != nil {
				return err
			}
			if !it.Active {
				return errItemOff
			}
			at := "lines." + strconv.Itoa(i) + "."
			if it.BatchTracked && (x.BatchNo == "" || x.expiry == nil) {
				return httpx.Invalid(validate.Fields{at + "batchNo": "Enter the batch number and expiry for " + it.Name + "."})
			}
			if !it.BatchTracked && (x.BatchNo != "" || x.expiry != nil) {
				return httpx.Invalid(validate.Fields{at + "batchNo": it.Name + " isn't tracked by batch: leave batch and expiry empty."})
			}
			per, ok := packOf(it, x.Unit)
			if !ok {
				return errNoUnit
			}
			if x.Count*int64(per) > 100000000 {
				return httpx.Invalid(validate.Fields{at + "count": "Too many units on one line."})
			}
			if x.POLineID != nil {
				i := slices.IndexFunc(poLines, func(pl inventorydb.POLinesRow) bool { return pl.ID == *x.POLineID })
				if i < 0 || poLines[i].ItemID != x.ItemID {
					return errPOMismatch
				}
			} else if b.POID != nil {
				return errPOMismatch
			}
			t := x.Count * x.RatePaise
			taxable += t
			gst += taxOf(t, x.GSTBp)
			plan = append(plan, planned{x, per, t})
		}
		var date *time.Time
		var supplier *uuid.UUID
		if b.Kind == "purchase" {
			date, supplier = b.date, b.SupplierID
		}
		made, err = q.AddGRN(ctx, inventorydb.AddGRNParams{Number: no, Kind: b.Kind, LocationID: l.ID, SupplierID: supplier, PoID: b.POID,
			InvoiceNo: b.InvoiceNo, InvoiceDate: date, TaxablePaise: taxable, GstPaise: gst, TotalPaise: taxable + gst,
			ReceivedBy: p.User.ID, ReceivedAt: now, ClientKey: b.key})
		switch {
		case uniqueOn(err, "grns_invoice"):
			return errInvoiceTaken
		case uniqueOn(err, "grns_tenant_id_client_key_key"):
			return errAlreadySent
		case err != nil:
			return fmt.Errorf("add grn: %w", err)
		}
		kind := MoveReceive
		if b.Kind == "opening" {
			kind = MoveOpening
		}
		for i, x := range plan {
			qty := x.line.Count * int64(x.perBase)
			batch, err := q.AddBatch(ctx, inventorydb.AddBatchParams{ItemID: x.line.ItemID, GrnID: made.ID, PoLineID: x.line.POLineID, SupplierID: supplier,
				BatchNo: x.line.BatchNo, Expiry: x.line.expiry, Qty: qty, Unit: x.line.Unit, PerBase: x.perBase, RatePaise: x.line.RatePaise,
				MrpPaise: x.line.MrpPaise, GstBp: x.line.GSTBp, TaxablePaise: x.taxable, GstPaise: taxOf(x.taxable, x.line.GSTBp),
				CostE4: (x.taxable*100 + qty/2) / qty, MrpE4: perBaseE4(x.line.MrpPaise, x.perBase), Position: int32(i), CreatedAt: now}) //nolint:gosec // at most maxLines
			if err != nil {
				return fmt.Errorf("add batch: %w", err)
			}
			note := "Opening stock"
			if b.Kind == "purchase" {
				note = "Invoice " + b.InvoiceNo
			}
			if _, err := Apply(ctx, tx, Move{Location: l.ID, Batch: batch.ID, Item: batch.ItemID, Qty: qty, Kind: kind, RefType: "grn",
				RefID: made.ID, RefNo: no, Note: note, By: p.User.ID, At: now}); err != nil {
				return err
			}
			if x.line.POLineID != nil {
				pl, err := q.ReceivePOLine(ctx, inventorydb.ReceivePOLineParams{ID: *x.line.POLineID, Received: qty})
				if err != nil {
					return fmt.Errorf("po line: %w", err)
				}
				if pl.Received > pl.Qty {
					return errOverPO
				}
			}
		}
		if b.POID != nil {
			if err := s.settlePO(ctx, q, *b.POID); err != nil {
				return err
			}
		}
		return s.audit(ctx, tx, r, "received", "grn", made.ID, map[string]string{"number": no, "kind": b.Kind,
			"lines": strconv.Itoa(len(plan)), "total": strconv.FormatInt(made.TotalPaise, 10)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number, "totalPaise": made.TotalPaise})
	return nil
}

// settlePO marks an order received once every line has arrived, partial before.
func (s *Service) settlePO(ctx context.Context, q *inventorydb.Queries, id uuid.UUID) error {
	lines, err := q.POLines(ctx, id)
	if err != nil {
		return fmt.Errorf("po lines: %w", err)
	}
	status := "received"
	if slices.ContainsFunc(lines, func(l inventorydb.POLinesRow) bool { return l.Received < l.Qty }) {
		status = "partial"
	}
	po, err := q.PO(ctx, id)
	if err != nil {
		return fmt.Errorf("po: %w", err)
	}
	if _, err := q.SetPOStatus(ctx, inventorydb.SetPOStatusParams{ID: id, Status: status, ApprovedBy: po.ApprovedBy, ApprovedAt: po.ApprovedAt}); err != nil {
		return fmt.Errorf("po status: %w", err)
	}
	return nil
}

type GRN struct {
	ID           uuid.UUID  `json:"id"`
	Number       string     `json:"number"`
	Kind         string     `json:"kind"`
	PlaceID      uuid.UUID  `json:"placeId"`
	SupplierID   *uuid.UUID `json:"supplierId"`
	POID         *uuid.UUID `json:"poId"`
	InvoiceNo    string     `json:"invoiceNo"`
	InvoiceDate  *time.Time `json:"invoiceDate"`
	TaxablePaise int64      `json:"taxablePaise"`
	GSTPaise     int64      `json:"gstPaise"`
	TotalPaise   int64      `json:"totalPaise"`
	ReceivedBy   string     `json:"receivedBy"`
	ReceivedAt   time.Time  `json:"receivedAt"`
}

type GRNLine struct {
	Item         string     `json:"item"`
	BatchNo      string     `json:"batchNo"`
	Expiry       *time.Time `json:"expiry"`
	Qty          int64      `json:"qty"`
	Unit         string     `json:"unit"`
	PerBase      int32      `json:"perBase"`
	RatePaise    int64      `json:"ratePaise"`
	MrpPaise     int64      `json:"mrpPaise"`
	GSTBp        int32      `json:"gstBp"`
	TaxablePaise int64      `json:"taxablePaise"`
	GSTPaise     int64      `json:"gstPaise"`
}

func grnOf(g inventorydb.Grn, names map[uuid.UUID]string) GRN {
	return GRN{g.ID, g.Number, g.Kind, g.LocationID, g.SupplierID, g.PoID, g.InvoiceNo, g.InvoiceDate, g.TaxablePaise, g.GstPaise, g.TotalPaise,
		names[g.ReceivedBy], g.ReceivedAt}
}

func (s *Service) handleGRNs(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var sup uuid.UUID
	if v := r.URL.Query().Get("supplier"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return errNoSupplier
		}
		sup = id
	}
	out := []GRN{}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.GRNs(ctx, inventorydb.GRNsParams{SupplierID: sup, Lim: 200})
		if err != nil {
			return fmt.Errorf("grns: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, g := range rows {
			ids = append(ids, g.ReceivedBy)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		for _, g := range rows {
			out = append(out, grnOf(g, names))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"grns": out})
	return nil
}

func (s *Service) handleGRN(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := idParam(r, "id", errNoGRN)
	if err != nil {
		return err
	}
	var g GRN
	lines := []GRNLine{}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		x, err := q.GRN(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoGRN
		}
		if err != nil {
			return fmt.Errorf("grn: %w", err)
		}
		if _, err := s.place(ctx, q, x.LocationID, "stock:view", false); err != nil {
			return err
		}
		names, err := hospitalauth.NamesOf(ctx, tx, []uuid.UUID{x.ReceivedBy})
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		g = grnOf(x, names)
		rows, err := q.BatchesOfGRN(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		for _, b := range rows {
			lines = append(lines, GRNLine{b.ItemName, b.BatchNo, b.Expiry, b.Qty, b.Unit, b.PerBase, b.RatePaise, b.MrpPaise, b.GstBp, b.TaxablePaise, b.GstPaise})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"grn": g, "lines": lines})
	return nil
}
