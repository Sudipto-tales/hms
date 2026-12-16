package deptuse

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing"
	"hms/internal/deptuse/deptusedb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/patients"
	"hms/internal/pharmacy"
	"hms/internal/validate"
)

const chargeSource = "item_use"

type useBody struct {
	Key       string     `json:"key"`
	PlaceID   uuid.UUID  `json:"placeId"`
	PatientID *uuid.UUID `json:"patientId"` // none: used by the department itself
	Note      string     `json:"note"`
	Lines     []itemLine `json:"lines"`

	key uuid.UUID
}

func (b *useBody) Validate(f validate.Fields) {
	b.key = checkKey(f, b.Key)
	if b.PlaceID == uuid.Nil {
		f.Add("placeId", "Choose the department.")
	}
	f.Note("note", &b.Note, 200)
	checkLines(f, b.Lines)
}

// lineRef is the charge a usage line posts: one per line, the same every time.
func lineRef(usage uuid.UUID, pos int16) uuid.UUID {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], uint16(pos)) //nolint:gosec // position ≥ 0
	return uuid.NewSHA1(usage, b[:])
}

// handleUse takes items out of the department's stock, earliest expiry first, and charges the
// patient at the batch's MRP for the chargeable ones: together or not at all. The same key again
// returns the first entry.
func (s *Service) handleUse(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b useBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	// Without Billing the use is still recorded; nothing is charged.
	bill := false
	if b.PatientID != nil {
		if leave, off := s.Gate(r, "billing"); off == nil {
			defer leave()
			bill = true
		}
	}
	now := s.Now()
	status := http.StatusCreated
	var made deptusedb.ItemUsage
	var charged int64
	unpriced := []string{}
	err := s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		l, err := place(ctx, tx, b.PlaceID, true, "item:use", true)
		if err != nil {
			return err
		}
		if old, err := q.UsageByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			lines, err := q.UsageLines(ctx, []uuid.UUID{old.ID})
			if err != nil {
				return fmt.Errorf("lines: %w", err)
			}
			for _, x := range lines {
				charged += x.ChargePaise
			}
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if b.PatientID != nil {
			pt, err := patients.Get(ctx, tx, *b.PatientID, now)
			if errors.Is(err, patients.ErrNoPatient) {
				return httpx.Invalid(validate.Fields{"patientId": "This patient isn't in your list."})
			} else if err != nil {
				return err
			}
			if pt.Merged {
				return httpx.Invalid(validate.Fields{"patientId": "This record was merged into another patient. Choose that patient."})
			}
		}
		no, err := next(ctx, q, "USE")
		if err != nil {
			return err
		}
		made, err = q.AddUsage(ctx, deptusedb.AddUsageParams{Number: no, PlaceID: l.ID, PatientID: b.PatientID, Note: b.Note, UsedBy: p.User.ID, UsedAt: now, ClientKey: b.key})
		if uniqueOn(err, "client_key") {
			return errSaving
		} else if err != nil {
			return fmt.Errorf("add usage: %w", err)
		}
		f := validate.Fields{}
		pos := int16(0)
		for i, x := range b.Lines {
			it, err := inventory.Get(ctx, tx, x.ItemID)
			if errors.Is(err, inventory.ErrNoItem) {
				f.Add(fmt.Sprintf("lines.%d.itemId", i), "Choose the item from the list.")
				continue
			} else if err != nil {
				return err
			}
			ports, err := inventory.FEFO(ctx, tx, l.ID, it.ID, x.Qty, now)
			if errors.Is(err, inventory.ErrShort) {
				f.Add(fmt.Sprintf("lines.%d.qty", i), "There isn't that much usable stock here.")
				continue
			} else if err != nil {
				return err
			}
			name := it.Name
			if it.Strength != "" && !strings.Contains(name, it.Strength) {
				name += " " + it.Strength
			}
			for _, part := range ports {
				batch, err := inventory.BatchOf(ctx, tx, part.Batch)
				if err != nil {
					return err
				}
				if _, err := inventory.Apply(ctx, tx, inventory.Move{Location: l.ID, Batch: batch.ID, Item: it.ID, Qty: -part.Qty, Kind: inventory.MoveUse,
					RefType: "item_usage", RefID: made.ID, RefNo: no, Note: b.Note, Patient: b.PatientID, By: p.User.ID, At: now}); err != nil {
					return err
				}
				var amount int64
				if bill && it.Chargeable {
					price := pharmacy.Line(pharmacy.LineIn{Qty: part.Qty, MrpE4: batch.MrpE4, GSTBp: int64(it.GSTBp)})
					if amount = price.Amount; amount == 0 {
						if !slices.Contains(unpriced, name) {
							unpriced = append(unpriced, name)
						}
					} else if err := billing.PostPriced(ctx, tx, billing.Priced{Source: chargeSource, Ref: lineRef(made.ID, pos), BranchID: l.BranchID, PatientID: *b.PatientID,
						Description: fmt.Sprintf("%s × %d (batch %s)", name, part.Qty, batch.No), Code: it.HSN, Qty: 1, RatePaise: price.Taxable, TaxBP: it.GSTBp,
						At: now, AddedBy: &p.User.ID}); err != nil {
						return err
					}
				}
				charged += amount
				if err := q.AddUsageLine(ctx, deptusedb.AddUsageLineParams{UsageID: made.ID, Position: pos, ItemID: it.ID, BatchID: batch.ID, Name: name,
					Unit: it.BaseUnit, Qty: part.Qty, CostE4: batch.CostE4, ChargePaise: amount}); err != nil {
					return fmt.Errorf("usage line: %w", err)
				}
				pos++
			}
		}
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		return s.record(ctx, tx, r, "used", "item_usage", made.ID, map[string]string{"number": no, "lines": strconv.Itoa(len(b.Lines)),
			"on_patient": strconv.FormatBool(b.PatientID != nil), "charged": strconv.FormatInt(charged, 10)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number, "chargedPaise": charged, "unpriced": unpriced})
	return nil
}

// handleReverse undoes a wrong entry: the items go back on the department's shelf and the charges
// are cancelled. Once a charge is on a bill, only Billing can give the money back.
func (s *Service) handleReverse(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, errNoUsage)
	if err != nil {
		return err
	}
	now := s.Now()
	err = s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		u, err := q.LockUsage(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoUsage
		} else if err != nil {
			return fmt.Errorf("usage: %w", err)
		}
		if _, err := place(ctx, tx, u.PlaceID, true, "item:use", true); errors.Is(err, errNoPlace) {
			return errNoUsage
		} else if err != nil {
			return err
		}
		if u.ReversedAt != nil {
			return errReversed
		}
		lines, err := q.UsageLines(ctx, []uuid.UUID{u.ID})
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		for _, l := range lines {
			if l.ChargePaise > 0 {
				if err := billing.Withdraw(ctx, tx, chargeSource, lineRef(u.ID, l.Position), b.Reason, p.User.ID); errors.Is(err, billing.ErrBilled) {
					return errBilled
				} else if err != nil {
					return err
				}
			}
			if _, err := inventory.Apply(ctx, tx, inventory.Move{Location: u.PlaceID, Batch: l.BatchID, Item: l.ItemID, Qty: l.Qty, Kind: inventory.MoveUseReturn,
				RefType: "item_usage", RefID: u.ID, RefNo: u.Number, Note: b.Reason, Patient: u.PatientID, By: p.User.ID, At: now}); err != nil {
				return err
			}
		}
		if err := q.ReverseUsage(ctx, deptusedb.ReverseUsageParams{ID: u.ID, ReversedBy: &p.User.ID, ReversedAt: &now, ReverseReason: b.Reason}); err != nil {
			return fmt.Errorf("reverse: %w", err)
		}
		return s.record(ctx, tx, r, "use_reversed", "item_usage", u.ID, map[string]string{"number": u.Number, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type usageLine struct {
	Item        string `json:"item"`
	Unit        string `json:"unit"`
	Qty         int64  `json:"qty"`
	ChargePaise int64  `json:"chargePaise"`
}

type usageOut struct {
	ID            uuid.UUID   `json:"id"`
	Number        string      `json:"number"`
	PlaceID       uuid.UUID   `json:"placeId"`
	PatientID     *uuid.UUID  `json:"patientId"`
	Patient       string      `json:"patient"` // empty without patient:read
	MRN           string      `json:"mrn"`
	Note          string      `json:"note"`
	By            string      `json:"by"`
	At            time.Time   `json:"at"`
	Reversed      bool        `json:"reversed"`
	ReverseReason string      `json:"reverseReason"`
	Lines         []usageLine `json:"lines"` // one per item
}

// handleUsages: the latest entries of the person's departments, or of one place or patient.
func (s *Service) handleUsages(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	f := validate.Fields{}
	only := func(name string) *uuid.UUID {
		v := r.URL.Query().Get(name)
		if v == "" {
			return nil
		}
		id, err := uuid.Parse(v)
		if err != nil {
			f.Add(name, "Choose from the list.")
		}
		return &id
	}
	at, patient := only("place"), only("patient")
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	if patient != nil && !p.Can("patient:read") {
		return httpx.Invalid(validate.Fields{"patient": "You can't look up patients."})
	}
	out := []usageOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		mine, err := placesWith(ctx, tx, []string{"item:use"}, nil)
		if err != nil {
			return err
		}
		if at != nil {
			if !slices.Contains(mine, *at) {
				return errNoPlace
			}
			mine = []uuid.UUID{*at}
		}
		rows, err := q.Usages(ctx, deptusedb.UsagesParams{Places: mine, Patient: patient})
		if err != nil {
			return fmt.Errorf("usages: %w", err)
		}
		ids, people, sick := []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}
		for _, u := range rows {
			ids, people = append(ids, u.ID), append(people, u.UsedBy)
			if u.PatientID != nil {
				sick = append(sick, *u.PatientID)
			}
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return err
		}
		who := map[uuid.UUID]patients.Summary{}
		if p.Can("patient:read") {
			if who, err = patients.Many(ctx, tx, sick, s.Now()); err != nil {
				return err
			}
		}
		lines, err := q.UsageLines(ctx, ids)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		for _, u := range rows {
			o := usageOut{ID: u.ID, Number: u.Number, PlaceID: u.PlaceID, PatientID: u.PatientID, Note: u.Note, By: names[u.UsedBy], At: u.UsedAt,
				Reversed: u.ReversedAt != nil, ReverseReason: u.ReverseReason, Lines: []usageLine{}}
			if u.PatientID != nil {
				o.Patient, o.MRN = who[*u.PatientID].Name, who[*u.PatientID].MRN
			}
			var last uuid.UUID
			for _, l := range lines {
				if l.UsageID != u.ID {
					continue
				}
				if n := len(o.Lines); n > 0 && last == l.ItemID {
					o.Lines[n-1].Qty += l.Qty
					o.Lines[n-1].ChargePaise += l.ChargePaise
					continue
				}
				last = l.ItemID
				o.Lines = append(o.Lines, usageLine{l.Name, l.Unit, l.Qty, l.ChargePaise})
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"usages": out})
	return nil
}

type reportRow struct {
	PlaceID      uuid.UUID `json:"placeId"`
	ItemID       uuid.UUID `json:"itemId"`
	Item         string    `json:"item"`
	Unit         string    `json:"unit"`
	Qty          int64     `json:"qty"`
	OnPatients   int64     `json:"onPatients"`
	CostPaise    int64     `json:"costPaise"`
	ChargedPaise int64     `json:"chargedPaise"`
}

// handleReport: what each department used between two days, at cost, and what patients were charged.
func (s *Service) handleReport(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	y, m, d := now.In(ist).Date()
	from, to := time.Date(y, m, 1, 0, 0, 0, 0, ist), time.Date(y, m, d, 0, 0, 0, 0, ist)
	f := validate.Fields{}
	day := func(name string, t *time.Time) {
		if v := r.URL.Query().Get(name); v != "" {
			if x := f.Date(name, v, ist, now.AddDate(-5, 0, 0), now.AddDate(0, 0, 1)); len(f) == 0 {
				*t = time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, ist)
			}
		}
	}
	day("from", &from)
	day("to", &to)
	if len(f) == 0 && to.Before(from) {
		f.Add("to", "The end day must be on or after the start day.")
	} else if len(f) == 0 && to.Sub(from) > reportMax*24*time.Hour {
		f.Add("to", "Choose at most one year.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	out := []reportRow{}
	err := s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		mine, err := placesWith(ctx, tx, []string{"stock:view"}, nil)
		if err != nil {
			return err
		}
		rows, err := q.Report(ctx, deptusedb.ReportParams{Places: mine, FromAt: from, ToAt: to.AddDate(0, 0, 1)})
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}
		for _, x := range rows {
			out = append(out, reportRow{x.PlaceID, x.ItemID, x.Name, x.Unit, x.Qty, x.OnPatients, (x.CostE4 + 50) / 100, x.ChargedPaise})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"rows": out, "from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly)})
	return nil
}
