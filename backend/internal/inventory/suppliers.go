package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/validate"
)

var (
	PayModes = []string{"bank", "upi", "cheque", "cash"}

	errSupplierName = &httpx.Error{Status: http.StatusConflict, Code: "supplier_exists", Message: "There is already a supplier with this name."}
	errStaleSup     = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone changed this supplier meanwhile. Reload and try again."}
	errOverDue      = &httpx.Error{Status: http.StatusConflict, Code: "over_due", Message: "This is more than the hospital owes the supplier."}
	errPOStale      = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone changed this order meanwhile. Reload and try again."}
	errPOState      = &httpx.Error{Status: http.StatusConflict, Code: "po_state", Message: "This order can't do that now. Reload it."}
	errOwnPO        = &httpx.Error{Status: http.StatusForbidden, Code: "own_request", Message: "Someone else must approve an order you made."}
)

func (s *Service) supplierRoutes(in *access.Router) {
	view, buy := access.Can("stock:view"), access.Can("purchase:create")
	in.Handle(http.MethodGet, "/suppliers", view, s.handleSuppliers)
	in.Handle(http.MethodPost, "/suppliers", buy, s.handleAddSupplier)
	in.Handle(http.MethodGet, "/suppliers/{id}", view, s.handleSupplier)
	in.Handle(http.MethodPut, "/suppliers/{id}", buy, s.handleEditSupplier)
	in.Handle(http.MethodPost, "/suppliers/{id}/payments", access.Can("supplier:pay"), s.handlePay)
	in.Handle(http.MethodGet, "/purchase-orders", view, s.handlePOs)
	in.Handle(http.MethodPost, "/purchase-orders", buy, s.handleAddPO)
	in.Handle(http.MethodGet, "/purchase-orders/{id}", view, s.handlePO)
	in.Handle(http.MethodPut, "/purchase-orders/{id}", buy, s.handleEditPO)
	in.Handle(http.MethodPost, "/purchase-orders/{id}/submit", buy, s.handleSubmitPO)
	in.Handle(http.MethodPost, "/purchase-orders/{id}/approve", access.Can("purchase:approve"), s.handleApprovePO)
	in.Handle(http.MethodPost, "/purchase-orders/{id}/cancel", buy, s.handleCancelPO)
}

type Supplier struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	GSTIN       string    `json:"gstin"`
	DrugLicence string    `json:"drugLicence"`
	Phone       string    `json:"phone"`
	Email       string    `json:"email"`
	Address     string    `json:"address"`
	Active      bool      `json:"active"`
	Version     int32     `json:"version"`
	// What the hospital owes: received invoices less debit notes and payments.
	BilledPaise   int64 `json:"billedPaise"`
	ReturnedPaise int64 `json:"returnedPaise"`
	PaidPaise     int64 `json:"paidPaise"`
	DuePaise      int64 `json:"duePaise"`
}

func supplierOf(x inventorydb.Supplier, d *inventorydb.DuesRow) Supplier {
	out := Supplier{ID: x.ID, Name: x.Name, GSTIN: x.Gstin, DrugLicence: x.DrugLicence, Phone: x.Phone, Email: x.Email, Address: x.Address, Active: x.Active, Version: x.Version}
	if d != nil {
		out.BilledPaise, out.ReturnedPaise, out.PaidPaise = d.Billed, d.Returned, d.Paid
		out.DuePaise = d.Billed - d.Returned - d.Paid
	}
	return out
}

func (s *Service) handleSuppliers(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := []Supplier{}
	err := s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.Suppliers(ctx)
		if err != nil {
			return fmt.Errorf("suppliers: %w", err)
		}
		dues, err := q.Dues(ctx, uuid.Nil)
		if err != nil {
			return fmt.Errorf("dues: %w", err)
		}
		for _, x := range rows {
			var d *inventorydb.DuesRow
			if i := slices.IndexFunc(dues, func(y inventorydb.DuesRow) bool { return y.ID == x.ID }); i >= 0 {
				d = &dues[i]
			}
			out = append(out, supplierOf(x, d))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"suppliers": out, "canEdit": p.Can("purchase:create"), "canPay": p.Can("supplier:pay")})
	return nil
}

type supplierBody struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	GSTIN       string `json:"gstin"`
	DrugLicence string `json:"drugLicence"`
	Phone       string `json:"phone"`
	Email       string `json:"email"`
	Address     string `json:"address"`
	Active      bool   `json:"active"`
	Version     int32  `json:"version"`

	editing bool
	key     *uuid.UUID
}

func (b *supplierBody) Validate(f validate.Fields) {
	if b.editing {
		if b.Version < 1 {
			f.Add("version", "Reload the supplier and try again.")
		}
	} else {
		b.key = clientKey(f, b.Key)
		b.Active = true
	}
	f.Text("name", &b.Name, 100)
	f.GSTIN("gstin", &b.GSTIN)
	b.DrugLicence = strings.ToUpper(b.DrugLicence)
	f.Optional("drugLicence", &b.DrugLicence, 60)
	if b.Phone = strings.TrimSpace(b.Phone); b.Phone != "" {
		f.Phone("phone", &b.Phone)
	}
	if b.Email = strings.TrimSpace(b.Email); b.Email != "" {
		f.Email("email", &b.Email)
	}
	f.Note("address", &b.Address, 300)
}

func (s *Service) handleAddSupplier(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b supplierBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	status, id := http.StatusCreated, uuid.Nil
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.SupplierByKey(ctx, b.key); err == nil {
			status, id = http.StatusOK, old.ID
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		x, err := q.AddSupplier(ctx, inventorydb.AddSupplierParams{Name: b.Name, Gstin: b.GSTIN, DrugLicence: b.DrugLicence, Phone: b.Phone, Email: b.Email,
			Address: b.Address, ClientKey: b.key, CreatedBy: p.User.ID})
		if uniqueOn(err, "suppliers_name") {
			return errSupplierName
		} else if err != nil {
			return fmt.Errorf("add supplier: %w", err)
		}
		id = x.ID
		return s.audit(ctx, tx, r, "supplier_added", "supplier", x.ID, map[string]string{"name": x.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": id})
	return nil
}

func (s *Service) handleEditSupplier(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	b := supplierBody{editing: true}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, "id", errNoSupplier)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if _, err := q.LockSupplier(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoSupplier
		} else if err != nil {
			return fmt.Errorf("supplier: %w", err)
		}
		x, err := q.EditSupplier(ctx, inventorydb.EditSupplierParams{ID: id, Version: b.Version, Name: b.Name, Gstin: b.GSTIN, DrugLicence: b.DrugLicence,
			Phone: b.Phone, Email: b.Email, Address: b.Address, Active: b.Active})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return errStaleSup
		case uniqueOn(err, "suppliers_name"):
			return errSupplierName
		case err != nil:
			return fmt.Errorf("edit supplier: %w", err)
		}
		return s.audit(ctx, tx, r, "supplier_changed", "supplier", x.ID, map[string]string{"name": x.Name, "active": strconv.FormatBool(x.Active)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type Payment struct {
	ID          uuid.UUID `json:"id"`
	Number      string    `json:"number"`
	AmountPaise int64     `json:"amountPaise"`
	Mode        string    `json:"mode"`
	Reference   string    `json:"reference"`
	PaidOn      string    `json:"paidOn"`
	Note        string    `json:"note"`
	By          string    `json:"by"`
}

type Return struct {
	ID         uuid.UUID `json:"id"`
	Number     string    `json:"number"`
	Item       string    `json:"item"`
	BatchNo    string    `json:"batchNo"`
	Qty        int64     `json:"qty"`
	ValuePaise int64     `json:"valuePaise"`
	At         time.Time `json:"at"`
}

func (s *Service) handleSupplier(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := idParam(r, "id", errNoSupplier)
	if err != nil {
		return err
	}
	var sup Supplier
	pays, rets, grns := []Payment{}, []Return{}, []GRN{}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		x, err := s.supplier(ctx, q, id, false)
		if err != nil {
			return err
		}
		dues, err := q.Dues(ctx, x.ID)
		if err != nil || len(dues) != 1 {
			return fmt.Errorf("dues: %w", err)
		}
		sup = supplierOf(x, &dues[0])
		ps, err := q.Payments(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("payments: %w", err)
		}
		rs, err := q.Returns(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("returns: %w", err)
		}
		gs, err := q.GRNs(ctx, inventorydb.GRNsParams{SupplierID: x.ID, Lim: 200})
		if err != nil {
			return fmt.Errorf("grns: %w", err)
		}
		people := []uuid.UUID{}
		for _, p := range ps {
			people = append(people, p.CreatedBy)
		}
		for _, g := range gs {
			people = append(people, g.ReceivedBy)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		for _, p := range ps {
			pays = append(pays, Payment{p.ID, p.Number, p.AmountPaise, p.Mode, p.Reference, p.PaidOn.Format(time.DateOnly), p.Note, names[p.CreatedBy]})
		}
		for _, r := range rs {
			rets = append(rets, Return{r.ID, r.Number, r.ItemName, r.BatchNo, r.Qty, r.ValuePaise, r.CreatedAt})
		}
		for _, g := range gs {
			grns = append(grns, grnOf(g, names))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"supplier": sup, "payments": pays, "returns": rets, "grns": grns})
	return nil
}

type payBody struct {
	Key         string `json:"key"`
	AmountPaise int64  `json:"amountPaise"`
	Mode        string `json:"mode"`
	Reference   string `json:"reference"`
	PaidOn      string `json:"paidOn"`
	Note        string `json:"note"`

	key  *uuid.UUID
	date time.Time
	now  time.Time
}

func (b *payBody) Validate(f validate.Fields) {
	b.key = clientKey(f, b.Key)
	f.Paise("amountPaise", b.AmountPaise, 100000000000)
	f.OneOf("mode", &b.Mode, PayModes...)
	if b.Mode == "cash" {
		f.Optional("reference", &b.Reference, 60)
	} else {
		f.Text("reference", &b.Reference, 60)
	}
	t := b.now.In(india)
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	b.date = f.Date("paidOn", b.PaidOn, time.UTC, today.AddDate(-1, 0, 0), today)
	f.Note("note", &b.Note, 300)
}

func (s *Service) handlePay(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	b := payBody{now: now}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, "id", errNoSupplier)
	if err != nil {
		return err
	}
	status := http.StatusCreated
	var made inventorydb.SupplierPayment
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.PaymentByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		// The lock makes two payments to one supplier wait for each other, so neither overpays.
		if _, err := q.LockSupplier(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoSupplier
		} else if err != nil {
			return fmt.Errorf("supplier: %w", err)
		}
		dues, err := q.Dues(ctx, id)
		if err != nil || len(dues) != 1 {
			return fmt.Errorf("dues: %w", err)
		}
		if due := dues[0].Billed - dues[0].Returned - dues[0].Paid; b.AmountPaise > due {
			return errOverDue
		}
		no, err := s.nextNo(ctx, q, "SP")
		if err != nil {
			return err
		}
		made, err = q.AddPayment(ctx, inventorydb.AddPaymentParams{Number: no, SupplierID: id, AmountPaise: b.AmountPaise, Mode: b.Mode, Reference: b.Reference,
			PaidOn: b.date, Note: b.Note, CreatedBy: p.User.ID, CreatedAt: now, ClientKey: b.key})
		if uniqueOn(err, "supplier_payments_tenant_id_client_key_key") {
			return errAlreadySent
		} else if err != nil {
			return fmt.Errorf("add payment: %w", err)
		}
		return s.audit(ctx, tx, r, "supplier_paid", "supplier_payment", made.ID, map[string]string{"number": no, "amount": strconv.FormatInt(b.AmountPaise, 10), "mode": b.Mode})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

type poLine struct {
	ItemID    uuid.UUID `json:"itemId"`
	Unit      string    `json:"unit"`
	Count     int64     `json:"count"`
	RatePaise int64     `json:"ratePaise"`
	GSTBp     int32     `json:"gstBp"`
}

type poBody struct {
	Key        string    `json:"key"`
	Version    int32     `json:"version"`
	SupplierID uuid.UUID `json:"supplierId"`
	PlaceID    uuid.UUID `json:"placeId"`
	Note       string    `json:"note"`
	Lines      []poLine  `json:"lines"`

	editing bool
	key     *uuid.UUID
}

func (b *poBody) Validate(f validate.Fields) {
	if b.editing {
		if b.Version < 1 {
			f.Add("version", "Reload the order and try again.")
		}
	} else {
		b.key = clientKey(f, b.Key)
	}
	if b.SupplierID == uuid.Nil {
		f.Add("supplierId", "Choose the supplier.")
	}
	if b.PlaceID == uuid.Nil {
		f.Add("placeId", "Choose where it is delivered.")
	}
	f.Note("note", &b.Note, 300)
	if len(b.Lines) == 0 || len(b.Lines) > maxLines {
		f.Add("lines", fmt.Sprintf("Add 1 to %d lines.", maxLines))
	}
	for i, l := range b.Lines {
		at := "lines." + strconv.Itoa(i) + "."
		if l.Count < 1 || l.Count > 1000000 {
			f.Add(at+"count", "Enter 1 to 10,00,000.")
		}
		if l.RatePaise < 0 || l.RatePaise > 10000000000 {
			f.Add(at+"ratePaise", "Enter the expected cost per pack.")
		}
		if !slices.Contains(GSTRates, l.GSTBp) {
			f.Add(at+"gstBp", "Choose a GST rate from the list.")
		}
		for j := range i {
			if b.Lines[j].ItemID == l.ItemID {
				f.Add(at+"itemId", "This item is on the order twice.")
			}
		}
	}
}

// writePOLines replaces an order's lines and returns its estimated total with GST.
func writePOLines(ctx context.Context, tx pgx.Tx, q *inventorydb.Queries, po uuid.UUID, lines []poLine) (int64, error) {
	if err := q.ClearPOLines(ctx, po); err != nil {
		return 0, fmt.Errorf("clear lines: %w", err)
	}
	var total int64
	for i, l := range lines {
		it, err := Get(ctx, tx, l.ItemID)
		if err != nil {
			return 0, err
		}
		if !it.Active {
			return 0, errItemOff
		}
		per, ok := packOf(it, strings.TrimSpace(l.Unit))
		if !ok {
			return 0, errNoUnit
		}
		qty := l.Count * int64(per)
		if qty > 100000000 {
			return 0, httpx.Invalid(validate.Fields{"lines." + strconv.Itoa(i) + ".count": "Too many units on one line."})
		}
		taxable := l.Count * l.RatePaise
		total += taxable + taxOf(taxable, l.GSTBp)
		if err := q.AddPOLine(ctx, inventorydb.AddPOLineParams{PoID: po, ItemID: l.ItemID, Qty: qty, Unit: strings.TrimSpace(l.Unit), PerBase: per,
			RatePaise: l.RatePaise, GstBp: l.GSTBp, Position: int32(i)}); err != nil { //nolint:gosec // at most maxLines
			return 0, fmt.Errorf("add line: %w", err)
		}
	}
	return total, nil
}

func (s *Service) handleAddPO(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b poBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	status := http.StatusCreated
	var made inventorydb.PurchaseOrder
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.POByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		l, err := s.place(ctx, q, b.PlaceID, "purchase:create", true)
		if err != nil {
			return err
		}
		if _, err := s.supplier(ctx, q, b.SupplierID, true); err != nil {
			return err
		}
		no, err := s.nextNo(ctx, q, "PO")
		if err != nil {
			return err
		}
		made, err = q.AddPO(ctx, inventorydb.AddPOParams{Number: no, SupplierID: b.SupplierID, LocationID: l.ID, Status: "draft", Note: b.Note,
			CreatedBy: p.User.ID, CreatedAt: s.Now(), ClientKey: b.key})
		if uniqueOn(err, "purchase_orders_tenant_id_client_key_key") {
			return errAlreadySent
		} else if err != nil {
			return fmt.Errorf("add po: %w", err)
		}
		total, err := writePOLines(ctx, tx, q, made.ID, b.Lines)
		if err != nil {
			return err
		}
		if made, err = q.EditPO(ctx, inventorydb.EditPOParams{ID: made.ID, Version: made.Version, SupplierID: made.SupplierID, LocationID: made.LocationID,
			Note: made.Note, TotalPaise: total, Status: "draft"}); err != nil {
			return fmt.Errorf("po total: %w", err)
		}
		return s.audit(ctx, tx, r, "po_drafted", "purchase_order", made.ID, map[string]string{"number": no, "total": strconv.FormatInt(total, 10)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

// lockPO reads an order for a change by someone allowed perm at its place.
func (s *Service) lockPO(ctx context.Context, q *inventorydb.Queries, r *http.Request, perm string) (inventorydb.PurchaseOrder, error) {
	id, err := idParam(r, "id", errNoPO)
	if err != nil {
		return inventorydb.PurchaseOrder{}, err
	}
	po, err := q.LockPO(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return po, errNoPO
	} else if err != nil {
		return po, fmt.Errorf("po: %w", err)
	}
	_, err = s.place(ctx, q, po.LocationID, perm, false)
	return po, err
}

func (s *Service) handleEditPO(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	b := poBody{editing: true}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		po, err := s.lockPO(ctx, q, r, "purchase:create")
		if err != nil {
			return err
		}
		if po.Version != b.Version {
			return errPOStale
		}
		if po.Status != "draft" {
			return errPOState
		}
		if _, err := s.place(ctx, q, b.PlaceID, "purchase:create", true); err != nil {
			return err
		}
		if _, err := s.supplier(ctx, q, b.SupplierID, true); err != nil {
			return err
		}
		total, err := writePOLines(ctx, tx, q, po.ID, b.Lines)
		if err != nil {
			return err
		}
		if _, err := q.EditPO(ctx, inventorydb.EditPOParams{ID: po.ID, Version: po.Version, SupplierID: b.SupplierID, LocationID: b.PlaceID,
			Note: b.Note, TotalPaise: total, Status: "draft"}); err != nil {
			return fmt.Errorf("edit po: %w", err)
		}
		return s.audit(ctx, tx, r, "po_changed", "purchase_order", po.ID, map[string]string{"number": po.Number, "total": strconv.FormatInt(total, 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleSubmitPO: within the limit the order is approved at once; above it, it waits for someone else.
func (s *Service) handleSubmitPO(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b noBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var status string
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		po, err := s.lockPO(ctx, q, r, "purchase:create")
		if err != nil {
			return err
		}
		if po.Status != "draft" {
			return errPOState
		}
		limits, err := limitsOf(ctx, q)
		if err != nil {
			return err
		}
		status = "pending"
		var at *time.Time
		if po.TotalPaise <= limits.POLimitPaise {
			now := s.Now()
			status, at = "approved", &now
		}
		if _, err := q.SetPOStatus(ctx, inventorydb.SetPOStatusParams{ID: po.ID, Status: status, ApprovedAt: at}); err != nil {
			return fmt.Errorf("submit: %w", err)
		}
		return s.audit(ctx, tx, r, "po_submitted", "purchase_order", po.ID, map[string]string{"number": po.Number, "status": status})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"status": status})
	return nil
}

func (s *Service) handleApprovePO(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b noBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		po, err := s.lockPO(ctx, q, r, "purchase:approve")
		if err != nil {
			return err
		}
		if po.Status != "pending" {
			return errPOState
		}
		if po.CreatedBy == p.User.ID {
			return errOwnPO
		}
		now := s.Now()
		if _, err := q.SetPOStatus(ctx, inventorydb.SetPOStatusParams{ID: po.ID, Status: "approved", ApprovedBy: &p.User.ID, ApprovedAt: &now}); err != nil {
			return fmt.Errorf("approve: %w", err)
		}
		return s.audit(ctx, tx, r, "po_approved", "purchase_order", po.ID, map[string]string{"number": po.Number, "total": strconv.FormatInt(po.TotalPaise, 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleCancelPO(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b rejectBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		po, err := s.lockPO(ctx, q, r, "purchase:create")
		if err != nil {
			return err
		}
		if po.Status == "received" || po.Status == "cancelled" {
			return errPOState
		}
		if _, err := q.SetPOStatus(ctx, inventorydb.SetPOStatusParams{ID: po.ID, Status: "cancelled", ApprovedBy: po.ApprovedBy, ApprovedAt: po.ApprovedAt,
			CancelReason: b.Reason}); err != nil {
			return fmt.Errorf("cancel: %w", err)
		}
		return s.audit(ctx, tx, r, "po_cancelled", "purchase_order", po.ID, map[string]string{"number": po.Number})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type POLine struct {
	ID        uuid.UUID `json:"id"`
	ItemID    uuid.UUID `json:"itemId"`
	Item      string    `json:"item"`
	Code      string    `json:"code"`
	Qty       int64     `json:"qty"`
	Unit      string    `json:"unit"`
	PerBase   int32     `json:"perBase"`
	RatePaise int64     `json:"ratePaise"`
	GSTBp     int32     `json:"gstBp"`
	Received  int64     `json:"received"`
}

type PO struct {
	ID           uuid.UUID  `json:"id"`
	Number       string     `json:"number"`
	SupplierID   uuid.UUID  `json:"supplierId"`
	PlaceID      uuid.UUID  `json:"placeId"`
	Status       string     `json:"status"`
	Note         string     `json:"note"`
	TotalPaise   int64      `json:"totalPaise"`
	CreatedBy    string     `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	ApprovedBy   string     `json:"approvedBy"`
	ApprovedAt   *time.Time `json:"approvedAt"`
	CancelReason string     `json:"cancelReason"`
	Version      int32      `json:"version"`
	Mine         bool       `json:"mine"`
	Lines        []POLine   `json:"lines,omitempty"`
}

func poOf(x inventorydb.PurchaseOrder, names map[uuid.UUID]string, me uuid.UUID) PO {
	out := PO{ID: x.ID, Number: x.Number, SupplierID: x.SupplierID, PlaceID: x.LocationID, Status: x.Status, Note: x.Note, TotalPaise: x.TotalPaise,
		CreatedBy: names[x.CreatedBy], CreatedAt: x.CreatedAt, ApprovedAt: x.ApprovedAt, CancelReason: x.CancelReason, Version: x.Version, Mine: x.CreatedBy == me}
	if x.ApprovedBy != nil {
		out.ApprovedBy = names[*x.ApprovedBy]
	}
	return out
}

func (s *Service) handlePOs(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	st := r.URL.Query().Get("status")
	if st != "" && !slices.Contains([]string{"draft", "pending", "approved", "partial", "received", "cancelled"}, st) {
		return httpx.Invalid(validate.Fields{"status": "Choose a status from the list."})
	}
	out := []PO{}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.POs(ctx, inventorydb.POsParams{Status: st, Lim: 300})
		if err != nil {
			return fmt.Errorf("pos: %w", err)
		}
		people := []uuid.UUID{}
		for _, x := range rows {
			people = append(people, x.CreatedBy)
			if x.ApprovedBy != nil {
				people = append(people, *x.ApprovedBy)
			}
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		ps, err := q.Locations(ctx)
		if err != nil {
			return fmt.Errorf("places: %w", err)
		}
		for _, x := range rows {
			i := slices.IndexFunc(ps, func(l inventorydb.StockLocation) bool { return l.ID == x.LocationID })
			if i < 0 || !p.CanAt("stock:view", &ps[i].BranchID) {
				continue
			}
			out = append(out, poOf(x, names, p.User.ID))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"orders": out, "canCreate": p.Can("purchase:create"), "canApprove": p.Can("purchase:approve")})
	return nil
}

func (s *Service) handlePO(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := idParam(r, "id", errNoPO)
	if err != nil {
		return err
	}
	var out PO
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		x, err := q.PO(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPO
		} else if err != nil {
			return fmt.Errorf("po: %w", err)
		}
		if _, err := s.place(ctx, q, x.LocationID, "stock:view", false); err != nil {
			return err
		}
		people := []uuid.UUID{x.CreatedBy}
		if x.ApprovedBy != nil {
			people = append(people, *x.ApprovedBy)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		out = poOf(x, names, p.User.ID)
		lines, err := q.POLines(ctx, x.ID)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		out.Lines = []POLine{}
		for _, l := range lines {
			out.Lines = append(out.Lines, POLine{l.ID, l.ItemID, l.ItemName, l.ItemCode, l.Qty, l.Unit, l.PerBase, l.RatePaise, l.GstBp, l.Received})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}
