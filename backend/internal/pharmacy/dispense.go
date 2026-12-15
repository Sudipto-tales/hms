package pharmacy

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/pharmacy/pharmacydb"
	"hms/internal/prescriptions"
	"hms/internal/validate"
)

// queueDays: prescriptions older than this leave the queue (the patient went elsewhere).
const queueDays = 7

var (
	errNoRx      = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This prescription isn't in your list."}
	errDispensed = &httpx.Error{Status: http.StatusConflict, Code: "dispensed", Message: "This prescription is already dispensed. Reload the queue."}
	errElsewhere = &httpx.Error{Status: http.StatusConflict, Code: "sent_elsewhere", Message: "This prescription was sent to another pharmacy."}
)

type queueOut struct {
	prescriptions.Rx
	SentHere bool       `json:"sentHere"`
	SentAt   *time.Time `json:"sentAt"`
}

// handleQueue: the branch's prescriptions not yet dispensed, except those sent to another pharmacy.
func (s *Service) handleQueue(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	now := s.Now()
	out := []queueOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, r.URL.Query().Get("pharmacy"), "pharmacy:manage")
		if err != nil {
			return err
		}
		rxs, err := prescriptions.Waiting(ctx, tx, ph.BranchID, now.AddDate(0, 0, -queueDays), now)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(rxs))
		for _, x := range rxs {
			ids = append(ids, x.ID)
		}
		sends, err := q.SendsOf(ctx, ids)
		if err != nil {
			return fmt.Errorf("sends: %w", err)
		}
		for _, x := range rxs {
			o := queueOut{Rx: x}
			if i := slices.IndexFunc(sends, func(sd pharmacydb.RxSend) bool { return sd.PrescriptionID == x.ID }); i >= 0 {
				if sends[i].PharmacyID != ph.ID {
					continue
				}
				o.SentHere, o.SentAt = true, &sends[i].SentAt
			}
			out = append(out, o)
		}
		// Sent here first, oldest first: the patient is waiting at the counter.
		slices.SortStableFunc(out, func(a, b queueOut) int {
			if a.SentHere != b.SentHere {
				if a.SentHere {
					return -1
				}
				return 1
			}
			return a.CreatedAt.Compare(b.CreatedAt)
		})
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"queue": out})
	return nil
}

type sendBody struct {
	PharmacyID string `json:"pharmacyId"`
	pharmacy   uuid.UUID
}

func (b *sendBody) Validate(f validate.Fields) {
	if id := parseID(f, "pharmacyId", b.PharmacyID, "Choose the pharmacy.", true); id != nil {
		b.pharmacy = *id
	}
}

// handleSend puts a prescription in one pharmacy's queue at its branch (doctor or front desk).
func (s *Service) handleSend(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := pathID(r, errNoRx)
	if err != nil {
		return err
	}
	var b sendBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	return s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		rx, err := prescriptions.Get(ctx, tx, id, true, now)
		if errors.Is(err, prescriptions.ErrNoRx) || err == nil && !p.CanAt("prescription:read", &rx.BranchID) {
			return errNoRx
		}
		if err != nil {
			return err
		}
		ph, err := q.Pharmacy(ctx, b.pharmacy)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (ph.BranchID != rx.BranchID || ph.Status != "active") {
			return httpx.Invalid(validate.Fields{"pharmacyId": "Choose an open pharmacy at this prescription's branch."})
		}
		if err != nil {
			return fmt.Errorf("pharmacy: %w", err)
		}
		if rx.Status == "dispensed" {
			return errDispensed
		}
		sent, err := q.SendRx(ctx, pharmacydb.SendRxParams{PrescriptionID: id, PharmacyID: ph.ID, SentBy: p.User.ID, SentAt: now})
		if errors.Is(err, pgx.ErrNoRows) {
			old, err := q.SendsOf(ctx, []uuid.UUID{id})
			if err != nil {
				return fmt.Errorf("sends: %w", err)
			}
			if len(old) == 1 && old[0].PharmacyID != ph.ID {
				return errElsewhere
			}
			httpx.Write(w, http.StatusOK, map[string]any{"status": "sent"})
			return nil
		}
		if err != nil {
			return fmt.Errorf("send: %w", err)
		}
		if err := prescriptions.MarkSent(ctx, tx, id); err != nil {
			return fmt.Errorf("mark sent: %w", err)
		}
		if err := s.record(ctx, tx, r, "prescription.send", "prescription", id, map[string]string{"pharmacy": ph.Name, "at": sent.SentAt.Format(time.RFC3339)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"status": "sent"})
		return nil
	})
}

// handleRx: one prescription for dispensing, with this pharmacy's usable stock of its medicines.
func (s *Service) handleRx(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := pathID(r, errNoRx)
	if err != nil {
		return err
	}
	now := s.Now()
	var out map[string]any
	err = s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, r.URL.Query().Get("pharmacy"), "pharmacy:manage")
		if err != nil {
			return err
		}
		rx, err := prescriptions.Get(ctx, tx, id, false, now)
		if errors.Is(err, prescriptions.ErrNoRx) || err == nil && rx.BranchID != ph.BranchID {
			return errNoRx
		}
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, l := range rx.Lines {
			if x, err := uuid.Parse(l.ItemID); err == nil && !slices.Contains(ids, x) {
				ids = append(ids, x)
			}
		}
		shelf, err := inventory.ShelfOf(ctx, tx, ph.LocationID, ids, now)
		if err != nil {
			return err
		}
		var sale *uuid.UUID
		if x, err := q.SaleOfRx(ctx, &id); err == nil {
			sale = &x.ID
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("sale: %w", err)
		}
		out = map[string]any{"prescription": rx, "shelf": shelf, "saleId": sale}
		return s.record(ctx, tx, r, "prescription.view", "prescription", id, map[string]string{"by": "pharmacy"})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type dispenseBody struct {
	PharmacyID string     `json:"pharmacyId"`
	Key        string     `json:"key"`
	Settle     string     `json:"settle"` // counter: paid now; charges: on the patient's bill
	Lines      []lineBody `json:"lines"`
	Payments   []payBody  `json:"payments"`
	key        uuid.UUID
}

func (b *dispenseBody) Validate(f validate.Fields) {
	if k := parseID(f, "key", b.Key, "Reload the page and try again.", true); k != nil {
		b.key = *k
	}
	f.OneOf("settle", &b.Settle, "counter", "charges")
	checkLines(f, b.Lines)
	checkPays(f, b.Payments)
}

// handleDispense hands over a prescription's medicines (earliest expiry first) and marks it dispensed,
// all in one transaction. The pharmacist may change lines: a scan has none, and stock may be short.
func (s *Service) handleDispense(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := pathID(r, errNoRx)
	if err != nil {
		return err
	}
	var b dispenseBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var sale pharmacydb.PharmacySale
	made := false
	err = s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := at(ctx, q, b.PharmacyID, "pharmacy:manage")
		if err != nil {
			return err
		}
		if old, err := q.SaleByKey(ctx, b.key); err == nil {
			sale = old
			return nil
		}
		rx, err := prescriptions.Get(ctx, tx, id, true, now)
		if errors.Is(err, prescriptions.ErrNoRx) || err == nil && rx.BranchID != ph.BranchID {
			return errNoRx
		}
		if err != nil {
			return err
		}
		if rx.Status == "dispensed" {
			return errDispensed
		}
		sends, err := q.SendsOf(ctx, []uuid.UUID{id})
		if err != nil {
			return fmt.Errorf("sends: %w", err)
		}
		if len(sends) == 1 && sends[0].PharmacyID != ph.ID {
			return errElsewhere
		}
		pt := rx.Patient.ID
		sale, made, err = s.sell(ctx, tx, q, r, order{ph: ph, kind: "rx", settle: b.Settle, rx: &rx, patient: &pt, prescriber: rx.Doctor,
			prescriberReg: rx.DoctorRegNo, lines: b.Lines, pays: b.Payments, key: b.key})
		if err != nil {
			return err
		}
		return prescriptions.MarkDispensed(ctx, tx, id)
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
