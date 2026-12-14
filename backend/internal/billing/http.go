package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/billing/billingdb"
	"hms/internal/encounters"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Choices is what a bill may hide. Everything the law or the patient needs (hospital, GSTIN,
// number, date, patient name, lines, tax, total) isn't here, so it can't be hidden.
type Choices struct {
	AgeSex     bool   `json:"ageSex"`
	Phone      bool   `json:"phone"`
	Address    bool   `json:"address"`
	MRN        bool   `json:"mrn"`
	Doctor     bool   `json:"doctor"`
	Department bool   `json:"department"`
	VisitDate  bool   `json:"visitDate"`
	Group      string `json:"group"` // detail, department or day
	Logo       bool   `json:"logo"`
	Signature  bool   `json:"signature"`
	Words      bool   `json:"words"`
	Footer     bool   `json:"footer"`
	Diagnosis  bool   `json:"diagnosis"` // off unless ticked by someone with invoice:show_diagnosis
}

// DefaultChoices is used until the hospital saves a default preset.
var DefaultChoices = Choices{AgeSex: true, Phone: false, Address: false, MRN: true, Doctor: true, Department: true, VisitDate: true, Group: "detail",
	Logo: true, Signature: true, Words: true, Footer: true}

var templates = []string{"classic", "minimal", "modern"}

func (c *Choices) check(f validate.Fields, field string) {
	f.OneOf(field+".group", &c.Group, "detail", "department", "day")
}

type Header struct {
	Hospital struct {
		Name      string `json:"name"`
		LegalName string `json:"legalName"`
		Address   string `json:"address"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
		GSTIN     string `json:"gstin"`
		RegNo     string `json:"regNo"`
	} `json:"hospital"`
	Branch  string `json:"branch"`
	Patient struct {
		Name    string `json:"name"`
		MRN     string `json:"mrn"`
		Age     *int   `json:"age"`
		Sex     string `json:"sex"`
		Phone   string `json:"phone"`
		Address string `json:"address"`
	} `json:"patient"`
}

type lineOut struct {
	ChargeID   uuid.UUID `json:"chargeId"`
	Text       string    `json:"description"`
	Code       string    `json:"code"`
	Qty        int32     `json:"qty"`
	Rate       int64     `json:"ratePaise"`
	Discount   int64     `json:"discountPaise"`
	Exempt     bool      `json:"exempt"`
	TaxBP      int32     `json:"taxBp"`
	Tax        int64     `json:"taxPaise"`
	Amount     int64     `json:"amountPaise"`
	Day        string    `json:"day"`
	Department string    `json:"department"`
	Doctor     string    `json:"doctor"`
}

type billOut struct {
	ID           uuid.UUID `json:"id"`
	Number       string    `json:"number"`
	Title        string    `json:"title"`
	BranchID     uuid.UUID `json:"branchId"`
	PatientID    uuid.UUID `json:"patientId"`
	Subtotal     int64     `json:"subtotalPaise"`
	Discount     int64     `json:"discountPaise"`
	Tax          int64     `json:"taxPaise"`
	CGST         int64     `json:"cgstPaise"`
	SGST         int64     `json:"sgstPaise"`
	IGST         int64     `json:"igstPaise"`
	Round        int32     `json:"roundPaise"`
	Total        int64     `json:"totalPaise"`
	DiscountNote string    `json:"discountNote"`
	Header       Header    `json:"header"`
	Choices      Choices   `json:"choices"`
	Template     string    `json:"template"`
	Diagnosis    string    `json:"diagnosis"`
	IssuedBy     string    `json:"issuedBy"`
	CreatedAt    time.Time `json:"createdAt"`
	Lines        []lineOut `json:"lines"`
	Money
}

func billView(ctx context.Context, tx pgx.Tx, q *billingdb.Queries, bills []billingdb.Bill, withLines bool) ([]billOut, error) {
	out := make([]billOut, 0, len(bills))
	ids, by := []uuid.UUID{}, []uuid.UUID{}
	for _, b := range bills {
		ids, by = append(ids, b.ID), append(by, b.IssuedBy)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, by)
	if err != nil {
		return nil, err
	}
	var lines []billingdb.BillLine
	if len(ids) > 0 {
		if lines, err = q.Lines(ctx, ids); err != nil {
			return nil, fmt.Errorf("lines: %w", err)
		}
	}
	money, err := ledger(ctx, tx, q, bills)
	if err != nil {
		return nil, err
	}
	for _, b := range bills {
		o := billOut{Money: money[b.ID], ID: b.ID, Number: b.Number, Title: b.Title, BranchID: b.BranchID, PatientID: b.PatientID, Subtotal: b.SubtotalPaise, Discount: b.DiscountPaise,
			Tax: b.TaxPaise, Round: b.RoundPaise, Total: b.TotalPaise, DiscountNote: b.DiscountNote, Template: b.Template, Diagnosis: b.Diagnosis,
			IssuedBy: names[b.IssuedBy], CreatedAt: b.CreatedAt, Lines: []lineOut{}}
		if b.Igst {
			o.IGST = b.TaxPaise
		} else {
			o.CGST, o.SGST = Split(b.TaxPaise)
		}
		if err := json.Unmarshal(b.Header, &o.Header); err != nil {
			return nil, fmt.Errorf("header: %w", err)
		}
		if err := json.Unmarshal(b.Choices, &o.Choices); err != nil {
			return nil, fmt.Errorf("choices: %w", err)
		}
		for _, l := range lines {
			if l.BillID == b.ID {
				o.Lines = append(o.Lines, lineOut{l.ChargeID, l.Description, l.Code, l.Qty, l.RatePaise, l.DiscountPaise, l.Exempt, l.TaxBp, l.TaxPaise, l.AmountPaise,
					l.Day.Format(time.DateOnly), l.Department, l.Doctor})
			}
		}
		if !withLines {
			o.Header = Header{Branch: o.Header.Branch, Patient: o.Header.Patient}
		}
		out = append(out, o)
	}
	return out, nil
}

// handleList: this branch's bills of the last 30 days, with today's tiles.
func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "invoice:create")
	if err != nil {
		return err
	}
	now := s.Now()
	var out []billOut
	var waiting billingdb.UnbilledAtRow
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		rows, err := q.BillsAt(ctx, billingdb.BillsAtParams{BranchID: branch, Since: now.AddDate(0, 0, -listDays)})
		if err != nil {
			return fmt.Errorf("bills: %w", err)
		}
		if out, err = billView(ctx, tx, q, rows, false); err != nil {
			return err
		}
		waiting, err = q.UnbilledAt(ctx, branch)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"bills": out, "unbilled": map[string]int64{"patients": waiting.Patients, "paise": waiting.Paise}})
	return nil
}

func (s *Service) handleBill(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var out billOut
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		b, err := s.oneBill(ctx, q, r, p)
		if err != nil {
			return err
		}
		v, err := billView(ctx, tx, q, []billingdb.Bill{b}, true)
		if err != nil {
			return err
		}
		out = v[0]
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func (s *Service) oneBill(ctx context.Context, q *billingdb.Queries, r *http.Request, p hospitalauth.Principal) (billingdb.Bill, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return billingdb.Bill{}, errNoBill
	}
	b, err := q.Bill(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("invoice:create", &b.BranchID) {
		return b, errNoBill
	}
	if err != nil {
		return b, fmt.Errorf("bill: %w", err)
	}
	return b, nil
}

type reprintBody struct {
	Choices  Choices `json:"choices"`
	Template string  `json:"template"`
}

func (b *reprintBody) Validate(f validate.Fields) {
	b.Choices.check(f, "choices")
	f.OneOf("template", &b.Template, templates...)
}

// handleReprint prints an issued bill again with other choices: amounts never change, the
// diagnosis only if it was on the bill. Audited.
func (s *Service) handleReprint(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var body reprintBody
	if err := httpx.Decode(w, r, &body); err != nil {
		return err
	}
	if body.Choices.Diagnosis && !p.Can("invoice:show_diagnosis") {
		return errDiagnosis
	}
	var out billOut
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		b, err := s.oneBill(ctx, q, r, p)
		if err != nil {
			return err
		}
		v, err := billView(ctx, tx, q, []billingdb.Bill{b}, true)
		if err != nil {
			return err
		}
		out = v[0]
		out.Choices, out.Template = body.Choices, body.Template
		if !body.Choices.Diagnosis {
			out.Diagnosis = ""
		}
		return s.record(ctx, tx, r, "bill.reprinted", b.ID, map[string]string{"number": b.Number, "template": body.Template})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type chargeOut struct {
	ID          uuid.UUID  `json:"id"`
	VisitID     *uuid.UUID `json:"visitId"`
	Source      string     `json:"source"`
	Text        string     `json:"description"`
	Code        string     `json:"code"`
	Qty         int32      `json:"qty"`
	Rate        int64      `json:"ratePaise"`
	Exempt      bool       `json:"exempt"`
	TaxBP       int32      `json:"taxBp"`
	Status      string     `json:"status"`
	BranchID    uuid.UUID  `json:"branchId"`
	Department  string     `json:"department"`
	Doctor      string     `json:"doctor"`
	VisitAt     time.Time  `json:"visitAt"`
	Reason      string     `json:"cancelReason"`
	CancelledBy string     `json:"cancelledBy"`
	CancelledAt *time.Time `json:"cancelledAt"`
	BillID      *uuid.UUID `json:"billId"`
	BillNumber  string     `json:"billNumber"`
}

type presetOut struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Choices  Choices   `json:"choices"`
	Template string    `json:"template"`
	Default  bool      `json:"isDefault"`
}

func presetsOf(ctx context.Context, q *billingdb.Queries) ([]presetOut, error) {
	rows, err := q.Presets(ctx)
	if err != nil {
		return nil, fmt.Errorf("presets: %w", err)
	}
	out := make([]presetOut, 0, len(rows))
	for _, x := range rows {
		o := presetOut{ID: x.ID, Name: x.Name, Template: x.Template, Default: x.IsDefault}
		if err := json.Unmarshal(x.Choices, &o.Choices); err != nil {
			return nil, fmt.Errorf("preset: %w", err)
		}
		out = append(out, o)
	}
	return out, nil
}

// names gives department and person names for charges.
func names(ctx context.Context, tx pgx.Tx, cs []billingdb.Charge) (map[uuid.UUID]string, map[uuid.UUID]string, error) {
	people, err := hospitalauth.NamesOf(ctx, tx, append(uuidsOf(cs, func(c billingdb.Charge) *uuid.UUID { return c.DoctorID }),
		uuidsOf(cs, func(c billingdb.Charge) *uuid.UUID { return c.CancelledBy })...))
	if err != nil {
		return nil, nil, err
	}
	deps, err := tenant.DepartmentsOf(ctx, tx, tenant.From(ctx), nil)
	if err != nil {
		return nil, nil, err
	}
	dn := map[uuid.UUID]string{}
	for _, d := range deps {
		dn[d.ID] = d.Name
	}
	return dn, people, nil
}

func nameOf(m map[uuid.UUID]string, id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return m[*id]
}

// handlePatient is the bill builder's data: every charge of the patient (all branches the biller
// may bill at), their bills, and the print presets.
func (s *Service) handlePatient(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoPatient
	}
	out := map[string]any{}
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		pt, err := patients.Get(ctx, tx, id, s.Now())
		if errors.Is(err, patients.ErrNoPatient) {
			return errNoPatient
		}
		if err != nil {
			return err
		}
		all, err := q.ChargesOf(ctx, id)
		if err != nil {
			return fmt.Errorf("charges: %w", err)
		}
		cs := slices.DeleteFunc(all, func(c billingdb.Charge) bool { return !p.CanAt("invoice:create", &c.BranchID) })
		deps, people, err := names(ctx, tx, cs)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(cs))
		for _, c := range cs {
			ids = append(ids, c.ID)
		}
		on, err := q.BillOfCharges(ctx, ids)
		if err != nil {
			return fmt.Errorf("bill of charges: %w", err)
		}
		charges := make([]chargeOut, 0, len(cs))
		for _, c := range cs {
			o := chargeOut{ID: c.ID, VisitID: c.VisitID, Source: c.Source, Text: c.Description, Code: c.Code, Qty: c.Qty, Rate: c.RatePaise, Exempt: c.Exempt, TaxBP: c.TaxBp,
				Status: c.Status, BranchID: c.BranchID, Department: nameOf(deps, c.DepartmentID), Doctor: nameOf(people, c.DoctorID), VisitAt: c.VisitAt,
				Reason: c.CancelReason, CancelledBy: nameOf(people, c.CancelledBy), CancelledAt: c.CancelledAt}
			if i := slices.IndexFunc(on, func(x billingdb.BillOfChargesRow) bool { return x.ChargeID == c.ID }); i >= 0 {
				o.BillID, o.BillNumber = &on[i].ID, on[i].Number
			}
			charges = append(charges, o)
		}
		bills, err := q.BillsOf(ctx, id)
		if err != nil {
			return fmt.Errorf("bills: %w", err)
		}
		bills = slices.DeleteFunc(bills, func(b billingdb.Bill) bool { return !p.CanAt("invoice:create", &b.BranchID) })
		bv, err := billView(ctx, tx, q, bills, false)
		if err != nil {
			return err
		}
		presets, err := presetsOf(ctx, q)
		if err != nil {
			return err
		}
		def := presetOut{Name: "", Choices: DefaultChoices, Template: "classic"}
		if len(presets) > 0 && presets[0].Default {
			def = presets[0]
		}
		dx := map[uuid.UUID]string{}
		if p.Can("invoice:show_diagnosis") {
			if dx, err = encounters.DiagnosisOf(ctx, tx, uuidsOf(cs, func(c billingdb.Charge) *uuid.UUID { return c.VisitID })); err != nil {
				return err
			}
		}
		rules, err := settings.BillingOf(ctx, tx)
		if err != nil {
			return err
		}
		out = map[string]any{"rounding": rules.Rounding, "patient": pt, "charges": charges, "bills": bv, "presets": presets, "defaults": def, "diagnoses": dx,
			"can": map[string]bool{"add": p.Can("charge:add"), "cancel": p.Can("charge:cancel"), "discount": p.Can("invoice:discount"),
				"diagnosis": p.Can("invoice:show_diagnosis"), "presets": p.Can("settings:manage")}}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// handleServices: the price list at this branch, for a manual line.
func (s *Service) handleServices(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "charge:add")
	if err != nil {
		return err
	}
	var out []settings.Price
	err = s.in(ctx, func(tx pgx.Tx, _ *billingdb.Queries) error {
		all, err := settings.PricesAt(ctx, tx, branch)
		out = slices.DeleteFunc(all, func(p settings.Price) bool { return !p.Active })
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"services": out})
	return nil
}

type addBody struct {
	Key       string `json:"key"`
	PatientID string `json:"patientId"`
	TariffID  string `json:"tariffId"`
	Qty       int32  `json:"qty"`

	key, patient, tariff uuid.UUID
}

func (b *addBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	b.patient = uuidOf(f, "patientId", b.PatientID, "Choose a patient.")
	b.tariff = uuidOf(f, "tariffId", b.TariffID, "Choose a service from the price list.")
	if b.Qty < 1 || b.Qty > 999 {
		f.Add("qty", "Between 1 and 999.")
	}
}

func uuidOf(f validate.Fields, field, v, problem string) uuid.UUID {
	id, err := uuid.Parse(v)
	if err != nil {
		f.Add(field, problem)
	}
	return id
}

// handleAdd adds a manual line from the price list, at its price at this branch.
func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b addBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "charge:add")
	if err != nil {
		return err
	}
	var made billingdb.Charge
	status := http.StatusCreated
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if old, err := q.ChargeBySource(ctx, billingdb.ChargeBySourceParams{Source: "tariff", SourceRef: b.key}); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if _, err := patients.Get(ctx, tx, b.patient, s.Now()); errors.Is(err, patients.ErrNoPatient) {
			return errNoPatient
		} else if err != nil {
			return err
		}
		t, err := settings.TariffAt(ctx, tx, b.tariff, branch)
		if errors.Is(err, settings.ErrNoTariff) || err == nil && !t.Active {
			return errNoTariff
		}
		if err != nil {
			return err
		}
		if made, err = q.AddCharge(ctx, billingdb.AddChargeParams{BranchID: branch, PatientID: b.patient, Source: "tariff", SourceRef: b.key, DepartmentID: t.DepartmentID,
			TariffID: &t.ID, Description: t.Name, Code: t.Code, Qty: b.Qty, RatePaise: t.PricePaise, Exempt: t.Exempt, TaxBp: int32(t.RateBP), //nolint:gosec // ≤ 4000
			VisitAt: s.Now(), AddedBy: &p.User.ID}); err != nil {
			return fmt.Errorf("add charge: %w", err)
		}
		return s.recordCharge(ctx, tx, r, "charge.added", made, map[string]string{"code": t.TariffCode, "qty": fmt.Sprint(b.Qty), "paise": fmt.Sprint(t.PricePaise)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID})
	return nil
}

func (s *Service) recordCharge(ctx context.Context, tx pgx.Tx, r *http.Request, action string, c billingdb.Charge, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action, TargetType: "charge", TargetID: c.ID.String(), Client: httpx.ClientOf(r), Details: details})
}

type cancelBody struct {
	Reason string `json:"reason"`
}

func (b *cancelBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

// handleCancel removes an unbilled charge for good, with a reason. Audited.
func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b cancelBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNoCharge
		}
		c, err := q.LockCharge(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("charge:cancel", &c.BranchID) {
			return errNoCharge
		}
		if err != nil {
			return fmt.Errorf("charge: %w", err)
		}
		if c.Status != "unbilled" {
			return errTaken
		}
		if err := q.CancelCharge(ctx, billingdb.CancelChargeParams{ID: c.ID, CancelReason: b.Reason, CancelledBy: &p.User.ID}); err != nil {
			return fmt.Errorf("cancel: %w", err)
		}
		return s.recordCharge(ctx, tx, r, "charge.cancelled", c, map[string]string{"paise": fmt.Sprint(int64(c.Qty) * c.RatePaise)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type pick struct {
	ID       string `json:"id"`
	Discount int64  `json:"discountPaise"`

	id uuid.UUID
}

type issueBody struct {
	Key          string  `json:"key"`
	PatientID    string  `json:"patientId"`
	Charges      []pick  `json:"charges"`
	DiscountNote string  `json:"discountNote"`
	Choices      Choices `json:"choices"`
	Template     string  `json:"template"`

	key, patient uuid.UUID
	discount     bool
}

const maxLines = 200

func (b *issueBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	b.patient = uuidOf(f, "patientId", b.PatientID, "Choose a patient.")
	switch {
	case len(b.Charges) == 0:
		f.Add("charges", "Tick at least one charge.")
	case len(b.Charges) > maxLines:
		f.Add("charges", fmt.Sprintf("At most %d charges on one bill.", maxLines))
	}
	seen := map[uuid.UUID]bool{}
	for i := range b.Charges {
		c := &b.Charges[i]
		c.id = uuidOf(f, fmt.Sprintf("charges.%d.id", i), c.ID, "Reload and try again.")
		if seen[c.id] {
			f.Add(fmt.Sprintf("charges.%d.id", i), "Listed twice.")
		}
		seen[c.id] = true
		if c.Discount < 0 {
			f.Add(fmt.Sprintf("charges.%d.discountPaise", i), "A discount can't be negative.")
		}
		b.discount = b.discount || c.Discount > 0
	}
	f.Optional("discountNote", &b.DiscountNote, 200)
	if b.discount && b.DiscountNote == "" {
		f.Add("discountNote", "Say why the discount is given.")
	}
	b.Choices.check(f, "choices")
	f.OneOf("template", &b.Template, templates...)
}

// handleIssue bills the ticked charges at once. Two billers ticking the same charge: the second
// finds it billed and nothing is issued for them.
func (s *Service) handleIssue(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	var b issueBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "invoice:create")
	if err != nil {
		return err
	}
	if b.discount && !p.Can("invoice:discount") {
		return errDiscount
	}
	if b.Choices.Diagnosis && !p.Can("invoice:show_diagnosis") {
		return errDiagnosis
	}
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return err
	}
	now := s.Now()
	var made billingdb.Bill
	status := http.StatusCreated
	err = s.in(ctx, func(tx pgx.Tx, q *billingdb.Queries) error {
		if old, err := q.BillByKey(ctx, b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if err := open(ctx, q, branch, dayOf(now)); err != nil {
			return err
		}
		pt, err := patients.Get(ctx, tx, b.patient, now)
		if errors.Is(err, patients.ErrNoPatient) {
			return errNoPatient
		}
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(b.Charges))
		for i, c := range b.Charges {
			ids[i] = c.id
		}
		locked, err := q.LockCharges(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		if len(locked) != len(ids) {
			return errNoCharge
		}
		rules, err := settings.BillingOf(ctx, tx)
		if err != nil {
			return err
		}
		if !rules.TaxSaved {
			return errNotTaxed
		}
		deps, people, err := names(ctx, tx, locked)
		if err != nil {
			return err
		}
		// In the order the biller ticked them.
		cs := make([]billingdb.Charge, len(ids))
		in := make([]LineIn, len(ids))
		for i, c := range b.Charges {
			x := locked[slices.IndexFunc(locked, func(l billingdb.Charge) bool { return l.ID == c.id })]
			if x.PatientID != b.patient || x.BranchID != branch {
				return errOther
			}
			if x.Status != "unbilled" {
				return errTaken
			}
			if c.Discount > int64(x.Qty)*x.RatePaise {
				return httpx.Invalid(validate.Fields{fmt.Sprintf("charges.%d.discountPaise", i): "More than the charge."})
			}
			cs[i], in[i] = x, LineIn{Qty: int64(x.Qty), Rate: x.RatePaise, Discount: c.Discount, Exempt: x.Exempt, TaxBP: int64(x.TaxBp)}
		}
		tot := Compute(in, rules.Rounding == "rupee")
		var dx string
		if b.Choices.Diagnosis {
			all, err := encounters.DiagnosisOf(ctx, tx, uuidsOf(cs, func(c billingdb.Charge) *uuid.UUID { return c.VisitID }))
			if err != nil {
				return err
			}
			var parts []string
			for _, c := range cs {
				if c.VisitID != nil && all[*c.VisitID] != "" && !slices.Contains(parts, all[*c.VisitID]) {
					parts = append(parts, all[*c.VisitID])
				}
			}
			dx = truncate(strings.Join(parts, "; "), 300)
		}
		var h Header
		lh, err := settings.LetterheadOf(ctx, tx)
		if err != nil {
			return err
		}
		h.Hospital.Name, h.Hospital.LegalName, h.Hospital.Address, h.Hospital.Phone, h.Hospital.Email, h.Hospital.RegNo, h.Hospital.GSTIN =
			t.Name, lh.LegalName, lh.Address, lh.Phone, lh.Email, lh.RegNo, buyer.GSTIN
		if h.Hospital.Address == "" {
			h.Hospital.Address = buyer.Address
		}
		brs, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		ord := slices.IndexFunc(brs, func(x tenant.Branch) bool { return x.ID == branch })
		if ord >= 0 {
			h.Branch = brs[ord].Name
		}
		h.Patient.Name, h.Patient.MRN, h.Patient.Age, h.Patient.Sex, h.Patient.Phone, h.Patient.Address = pt.Name, pt.MRN, pt.Age, pt.Sex, pt.Phone, pt.Address
		header, err := json.Marshal(h)
		if err != nil {
			return fmt.Errorf("header: %w", err)
		}
		choices, err := json.Marshal(b.Choices)
		if err != nil {
			return fmt.Errorf("choices: %w", err)
		}
		fy := FY(now.In(ist), rules.FYStart)
		seq, err := q.NextSeq(ctx, billingdb.NextSeqParams{BranchID: branch, Fy: int16(fy)}) //nolint:gosec // a year
		if err != nil {
			return fmt.Errorf("next number: %w", err)
		}
		number := fmt.Sprintf("%s%s/%05d", rules.Prefix, FYLabel(fy, rules.FYStart), seq)
		if ord > 0 {
			number = fmt.Sprintf("%s%s-%d/%05d", rules.Prefix, FYLabel(fy, rules.FYStart), ord+1, seq)
		}
		if made, err = q.AddBill(ctx, billingdb.AddBillParams{BranchID: branch, PatientID: b.patient, Number: number, Fy: int16(fy), Seq: seq, Title: tot.Title, //nolint:gosec // a year
			SubtotalPaise: tot.Subtotal, DiscountPaise: tot.Discount, TaxPaise: tot.Tax, Igst: false, RoundPaise: int32(tot.Round), TotalPaise: tot.Total, //nolint:gosec // ±50
			DiscountNote: b.DiscountNote, Header: header, Choices: choices, Template: b.Template, Diagnosis: dx, ClientKey: b.key, IssuedBy: p.User.ID, CreatedAt: now}); err != nil {
			return fmt.Errorf("add bill: %w", err)
		}
		for i, c := range cs {
			l := tot.Lines[i]
			if err := q.AddLine(ctx, billingdb.AddLineParams{BillID: made.ID, Position: int16(i), ChargeID: c.ID, Description: c.Description, Code: c.Code, Qty: c.Qty, //nolint:gosec // ≤ maxLines
				RatePaise: c.RatePaise, DiscountPaise: in[i].Discount, Exempt: c.Exempt, TaxBp: c.TaxBp, TaxPaise: l.Tax, AmountPaise: l.Amount,
				Day: c.VisitAt.In(ist), Department: nameOf(deps, c.DepartmentID), Doctor: nameOf(people, c.DoctorID)}); err != nil {
				return fmt.Errorf("add line: %w", err)
			}
		}
		if err := q.MarkBilled(ctx, ids); err != nil {
			return fmt.Errorf("mark billed: %w", err)
		}
		return s.record(ctx, tx, r, "bill.issued", made.ID, map[string]string{"number": number, "lines": fmt.Sprint(len(cs)), "paise": fmt.Sprint(tot.Total),
			"discountPaise": fmt.Sprint(tot.Discount), "diagnosis": fmt.Sprint(b.Choices.Diagnosis)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

var ist = time.FixedZone("IST", 5*3600+1800)

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

type presetBody struct {
	Name     string  `json:"name"`
	Choices  Choices `json:"choices"`
	Template string  `json:"template"`
}

func (b *presetBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 40)
	b.Choices.check(f, "choices")
	f.OneOf("template", &b.Template, templates...)
	if b.Choices.Diagnosis {
		f.Add("choices.diagnosis", "A saved setting never prints the diagnosis; tick it on the bill itself.")
	}
}

func (s *Service) handleSavePreset(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b presetBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var made billingdb.PrintPreset
	err := s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		choices, err := json.Marshal(b.Choices)
		if err != nil {
			return fmt.Errorf("choices: %w", err)
		}
		made, err = q.AddPreset(ctx, billingdb.AddPresetParams{Name: b.Name, Choices: choices, Template: b.Template, CreatedBy: p.User.ID})
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"id": made.ID})
	return nil
}

func presetID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, errNoPreset
	}
	return id, nil
}

func (s *Service) handleDropPreset(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := presetID(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		n, err := q.DropPreset(ctx, id)
		if err == nil && n == 0 {
			return errNoPreset
		}
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleDefault(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := presetID(r)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		if err := q.ClearDefault(ctx); err != nil {
			return err
		}
		n, err := q.SetDefault(ctx, id)
		if err == nil && n == 0 {
			return errNoPreset
		}
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
