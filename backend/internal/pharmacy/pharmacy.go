// Package pharmacy is the hospital pharmacy (step 20): counters with their own login, the
// prescription queue and dispensing, the POS, held bills, sale returns and the Schedule H1 register.
// All stock moves through Inventory's ledger in the sale's own transaction.
package pharmacy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/pharmacy/pharmacydb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var ist = time.FixedZone("IST", 5*3600+1800)

var (
	errNoPharmacy = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This pharmacy isn't in your list."}
	errPaused     = &httpx.Error{Status: http.StatusConflict, Code: "paused", Message: "This pharmacy is paused. Ask the administrator to resume it."}
	errPlace      = &httpx.Error{Status: http.StatusConflict, Code: "bad_place", Message: "Choose an active pharmacy stock place that no other pharmacy uses."}
	errLogin      = &httpx.Error{Status: http.StatusConflict, Code: "bad_login", Message: "This login already belongs to another pharmacy, or isn't active."}
	errName       = &httpx.Error{Status: http.StatusConflict, Code: "name_taken", Message: "Another pharmacy has this name."}
	errMulti      = &httpx.Error{Status: http.StatusForbidden, Code: "needs_counters", Message: "More than one pharmacy needs the Multi-counter pharmacies module."}
	errStale      = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone else changed this pharmacy meanwhile. Reload and try again."}
	errNoSale     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This sale isn't in your list."}
)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Now  func() time.Time
}

func Open(data *db.DB, gate access.Gate) *Service {
	return &Service{DB: data, Gate: gate, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	work, sell, back, admin := access.Can("pharmacy:manage"), access.Can("pos:sell"), access.Can("pos:return"), access.Can("pharmacy:admin")
	d := r.Module("dispense", s.Gate)
	d.Handle(http.MethodGet, "/pharmacy/counters", work, s.handleCounters)
	d.Handle(http.MethodGet, "/pharmacies", admin, s.handleList)
	d.Handle(http.MethodPost, "/pharmacies", admin, s.handleAdd)
	d.Handle(http.MethodPut, "/pharmacies/{id}", admin, s.handleEdit)
	d.Handle(http.MethodPost, "/pharmacies/{id}/pause", admin.Again(), s.handleStatus("paused"))
	d.Handle(http.MethodPost, "/pharmacies/{id}/resume", admin, s.handleStatus("active"))
	d.Handle(http.MethodGet, "/pharmacy/queue", work, s.handleQueue)
	d.Handle(http.MethodGet, "/pharmacy/open", access.Can("prescription:read"), s.handleOpen)
	d.Handle(http.MethodPost, "/pharmacy/rx/{id}/send", access.Can("prescription:read"), s.handleSend)
	d.Handle(http.MethodGet, "/pharmacy/rx/{id}", work, s.handleRx)
	d.Handle(http.MethodPost, "/pharmacy/rx/{id}/dispense", work, s.handleDispense)
	d.Handle(http.MethodGet, "/pharmacy/sales", work, s.handleSales)
	d.Handle(http.MethodGet, "/pharmacy/sales/{id}", work, s.handleSale)
	p := r.Module("pos", s.Gate)
	p.Handle(http.MethodGet, "/pharmacy/shelf", sell, s.handleShelf)
	p.Handle(http.MethodPost, "/pharmacy/sales", sell, s.handleSell)
	p.Handle(http.MethodGet, "/pharmacy/held", sell, s.handleHeld)
	p.Handle(http.MethodPost, "/pharmacy/held", sell, s.handleHold)
	p.Handle(http.MethodDelete, "/pharmacy/held/{id}", sell, s.handleDropHeld)
	p.Handle(http.MethodPost, "/pharmacy/sales/{id}/returns", back, s.handleReturn)
	h := r.Module("schedh", s.Gate)
	h.Handle(http.MethodGet, "/pharmacy/h1", access.Can("schedule_h:read"), s.handleH1)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *pharmacydb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, pharmacydb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, target string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action,
		TargetType: target, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// at is the pharmacy the person works at for perm. A counter login only ever works at its own
// pharmacy, and not while it is paused; anyone else names one at a branch where they hold perm.
func at(ctx context.Context, q *pharmacydb.Queries, id string, perm string) (pharmacydb.Pharmacy, error) {
	p := hospitalauth.From(ctx)
	own, err := q.PharmacyOfUser(ctx, &p.User.ID)
	switch {
	case err == nil:
		if id != "" && id != own.ID.String() {
			return own, errNoPharmacy
		}
		if own.Status != "active" {
			return own, errPaused
		}
		return own, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return own, fmt.Errorf("own pharmacy: %w", err)
	}
	pid, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return pharmacydb.Pharmacy{}, errNoPharmacy
	}
	ph, err := q.Pharmacy(ctx, pid)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt(perm, &ph.BranchID) {
		return ph, errNoPharmacy
	}
	if err != nil {
		return ph, fmt.Errorf("pharmacy: %w", err)
	}
	return ph, nil
}

func parseID(f validate.Fields, field, v, problem string, required bool) *uuid.UUID {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			f.Add(field, problem)
		}
		return nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		f.Add(field, problem)
		return nil
	}
	return &id
}

func pathID(r *http.Request, notFound error) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, notFound
	}
	return id, nil
}

func uniqueOn(err error, name string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == name
}

// dayOf is the IST day of t, from midnight to midnight.
func dayOf(t time.Time) (time.Time, time.Time) {
	y, m, d := t.In(ist).Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, ist)
	return from, from.AddDate(0, 0, 1)
}

type counterOut struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	BranchID   uuid.UUID `json:"branchId"`
	LocationID uuid.UUID `json:"locationId"`
	Status     string    `json:"status"`
	Own        bool      `json:"own"`
}

// handleCounters: the pharmacies the person can work at (a counter login: only its own).
func (s *Service) handleCounters(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := []counterOut{}
	err := s.in(ctx, func(_ pgx.Tx, q *pharmacydb.Queries) error {
		if own, err := q.PharmacyOfUser(ctx, &p.User.ID); err == nil {
			out = append(out, counterOut{own.ID, own.Name, own.BranchID, own.LocationID, own.Status, true})
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("own: %w", err)
		}
		all, err := q.Pharmacies(ctx)
		if err != nil {
			return fmt.Errorf("pharmacies: %w", err)
		}
		for _, x := range all {
			if p.CanAt("pharmacy:manage", &x.BranchID) {
				out = append(out, counterOut{x.ID, x.Name, x.BranchID, x.LocationID, x.Status, false})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"pharmacies": out})
	return nil
}

type pharmacyOut struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	BranchID     uuid.UUID  `json:"branchId"`
	LocationID   uuid.UUID  `json:"locationId"`
	Location     string     `json:"location"`
	CounterUser  *uuid.UUID `json:"counterUserId"`
	Counter      string     `json:"counter"`
	Status       string     `json:"status"`
	PauseReason  string     `json:"pauseReason"`
	Version      int32      `json:"version"`
	TodaySales   int64      `json:"todaySales"`
	TodayPaise   int64      `json:"todayPaise"`
	MonthSales   int64      `json:"monthSales"`
	MonthPaise   int64      `json:"monthPaise"`
	MonthCharged int64      `json:"monthChargedPaise"`
	MonthRefund  int64      `json:"monthRefundPaise"`
}

type placeOut struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	BranchID uuid.UUID `json:"branchId"`
	Used     bool      `json:"used"`
}

// handleList: every pharmacy with today's and this month's sales, and the choices for the form.
func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	now := s.Now()
	dayFrom, dayTo := dayOf(now)
	y, m, _ := now.In(ist).Date()
	monthFrom := time.Date(y, m, 1, 0, 0, 0, 0, ist)
	out, places, people := []pharmacyOut{}, []placeOut{}, []hospitalauth.Person{}
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		all, err := q.Pharmacies(ctx)
		if err != nil {
			return fmt.Errorf("pharmacies: %w", err)
		}
		today, err := q.Compare(ctx, pharmacydb.CompareParams{FromAt: dayFrom, ToAt: dayTo})
		if err != nil {
			return fmt.Errorf("today: %w", err)
		}
		month, err := q.Compare(ctx, pharmacydb.CompareParams{FromAt: monthFrom, ToAt: dayTo})
		if err != nil {
			return fmt.Errorf("month: %w", err)
		}
		refunds, err := q.Refunded(ctx, pharmacydb.RefundedParams{FromAt: monthFrom, ToAt: dayTo})
		if err != nil {
			return fmt.Errorf("refunds: %w", err)
		}
		if people, err = hospitalauth.People(ctx, tx); err != nil {
			return err
		}
		names := map[uuid.UUID]string{}
		for _, x := range people {
			names[x.ID] = x.Name
		}
		locs, err := inventory.Places(ctx, tx)
		if err != nil {
			return err
		}
		for _, l := range locs {
			if l.Kind == "pharmacy" && l.Active {
				places = append(places, placeOut{l.ID, l.Name, l.BranchID, slices.ContainsFunc(all, func(x pharmacydb.Pharmacy) bool { return x.LocationID == l.ID })})
			}
		}
		for _, x := range all {
			o := pharmacyOut{ID: x.ID, Name: x.Name, BranchID: x.BranchID, LocationID: x.LocationID, CounterUser: x.CounterUser, Status: x.Status,
				PauseReason: x.PauseReason, Version: x.Version}
			if i := slices.IndexFunc(locs, func(l inventory.StockPlace) bool { return l.ID == x.LocationID }); i >= 0 {
				o.Location = locs[i].Name
			}
			if x.CounterUser != nil {
				o.Counter = names[*x.CounterUser]
			}
			for _, c := range today {
				if c.PharmacyID == x.ID {
					o.TodaySales, o.TodayPaise = c.Sales, c.CounterPaise+c.ChargedPaise
				}
			}
			for _, c := range month {
				if c.PharmacyID == x.ID {
					o.MonthSales, o.MonthPaise, o.MonthCharged = c.Sales, c.CounterPaise, c.ChargedPaise
				}
			}
			for _, c := range refunds {
				if c.PharmacyID == x.ID {
					o.MonthRefund = c.RefundedPaise
				}
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"pharmacies": out, "places": places, "people": people})
	return nil
}

type pharmacyBody struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	LocationID  string `json:"locationId"`
	CounterUser string `json:"counterUserId"`
	Version     int32  `json:"version"`
	key         uuid.UUID
	location    *uuid.UUID
	counter     *uuid.UUID
}

func (b *pharmacyBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 60)
	b.counter = parseID(f, "counterUserId", b.CounterUser, "Choose the counter login from the list.", false)
}

func (s *Service) checkLogin(ctx context.Context, tx pgx.Tx, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	people, err := hospitalauth.People(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(people, func(x hospitalauth.Person) bool { return x.ID == *id }) {
		return errLogin
	}
	return nil
}

// handleAdd makes a pharmacy on an existing pharmacy stock place, with an optional counter login
// (an employee login made in Staff, usually with the "Pharmacy account" role).
func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b pharmacyBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	f := validate.Fields{}
	if k := parseID(f, "key", b.Key, "Reload the form and try again.", true); k != nil {
		b.key = *k
	}
	b.location = parseID(f, "locationId", b.LocationID, "Choose the pharmacy's stock place.", true)
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	var made pharmacydb.Pharmacy
	status := http.StatusCreated
	err := s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		if old, err := q.PharmacyByKey(ctx, &b.key); err == nil {
			made, status = old, http.StatusOK
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		pl, err := inventory.PlaceOf(ctx, tx, *b.location)
		if errors.Is(err, inventory.ErrNoPlace) || err == nil && (pl.Kind != "pharmacy" || !pl.Active) {
			return errPlace
		}
		if err != nil {
			return err
		}
		if !p.CanAt("pharmacy:admin", &pl.BranchID) {
			return errPlace
		}
		all, err := q.Pharmacies(ctx)
		if err != nil {
			return fmt.Errorf("pharmacies: %w", err)
		}
		if len(all) > 0 {
			leave, off := s.Gate(r, "counters")
			if off != nil {
				return errMulti
			}
			leave()
		}
		if err := s.checkLogin(ctx, tx, b.counter); err != nil {
			return err
		}
		made, err = q.AddPharmacy(ctx, pharmacydb.AddPharmacyParams{BranchID: pl.BranchID, LocationID: pl.ID, Name: b.Name, CounterUser: b.counter,
			ClientKey: &b.key, CreatedBy: p.User.ID})
		switch {
		case uniqueOn(err, "pharmacies_name"):
			return errName
		case uniqueOn(err, "pharmacies_tenant_id_location_id_key"):
			return errPlace
		case uniqueOn(err, "pharmacies_tenant_id_counter_user_key"):
			return errLogin
		case err != nil:
			return fmt.Errorf("add: %w", err)
		}
		return s.record(ctx, tx, r, "pharmacy.add", "pharmacy", made.ID, map[string]string{"name": made.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID})
	return nil
}

func (s *Service) handleEdit(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := pathID(r, errNoPharmacy)
	if err != nil {
		return err
	}
	var b pharmacyBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
		ph, err := q.LockPharmacy(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("pharmacy:admin", &ph.BranchID) {
			return errNoPharmacy
		}
		if err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		if ph.Version != b.Version {
			return errStale
		}
		if err := s.checkLogin(ctx, tx, b.counter); err != nil {
			return err
		}
		got, err := q.EditPharmacy(ctx, pharmacydb.EditPharmacyParams{ID: id, Name: b.Name, CounterUser: b.counter})
		switch {
		case uniqueOn(err, "pharmacies_name"):
			return errName
		case uniqueOn(err, "pharmacies_tenant_id_counter_user_key"):
			return errLogin
		case err != nil:
			return fmt.Errorf("edit: %w", err)
		}
		d := map[string]string{"name": got.Name}
		if !ptrEq(ph.CounterUser, got.CounterUser) {
			d["counter"] = "changed"
		}
		if err := s.record(ctx, tx, r, "pharmacy.edit", "pharmacy", id, d); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"version": got.Version})
		return nil
	})
}

func ptrEq(a, b *uuid.UUID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

type statusBody struct {
	Reason string `json:"reason"`
	pause  bool
}

func (b *statusBody) Validate(f validate.Fields) {
	if b.pause {
		f.Text("reason", &b.Reason, 200)
	} else {
		b.Reason = ""
	}
}

// handleStatus pauses or resumes a pharmacy. Paused, its counter login can't sell or dispense.
func (s *Service) handleStatus(to string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, p := r.Context(), hospitalauth.From(r.Context())
		id, err := pathID(r, errNoPharmacy)
		if err != nil {
			return err
		}
		b := statusBody{pause: to == "paused"}
		if err := httpx.Decode(w, r, &b); err != nil {
			return err
		}
		return s.in(ctx, func(tx pgx.Tx, q *pharmacydb.Queries) error {
			ph, err := q.LockPharmacy(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("pharmacy:admin", &ph.BranchID) {
				return errNoPharmacy
			}
			if err != nil {
				return fmt.Errorf("lock: %w", err)
			}
			if ph.Status == to {
				httpx.Write(w, http.StatusOK, map[string]any{"version": ph.Version})
				return nil
			}
			got, err := q.SetPharmacyStatus(ctx, pharmacydb.SetPharmacyStatusParams{ID: id, Status: to, PauseReason: b.Reason})
			if err != nil {
				return fmt.Errorf("status: %w", err)
			}
			action := "pharmacy.resume"
			if to == "paused" {
				action = "pharmacy.pause"
			}
			if err := s.record(ctx, tx, r, action, "pharmacy", id, map[string]string{"reason": b.Reason}); err != nil {
				return err
			}
			httpx.Write(w, http.StatusOK, map[string]any{"version": got.Version})
			return nil
		})
	}
}

// handleOpen: the active pharmacies at a branch, to send a prescription to.
func (s *Service) handleOpen(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !p.CanAt("prescription:read", &branch) {
		return httpx.Invalid(validate.Fields{"branch": "Choose a branch you work at."})
	}
	out := []counterOut{}
	err = s.in(ctx, func(_ pgx.Tx, q *pharmacydb.Queries) error {
		all, err := q.Pharmacies(ctx)
		if err != nil {
			return fmt.Errorf("pharmacies: %w", err)
		}
		for _, x := range all {
			if x.BranchID == branch && x.Status == "active" {
				out = append(out, counterOut{x.ID, x.Name, x.BranchID, x.LocationID, x.Status, false})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"pharmacies": out})
	return nil
}
