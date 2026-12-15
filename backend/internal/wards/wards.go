// Package wards holds each branch's wards and beds and the bed board (step 21a).
// Admissions (step 21) set a bed occupied and back; nothing here does.
package wards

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

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/live"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
	"hms/internal/wards/wardsdb"
)

var Kinds = []string{"general", "semi_private", "private", "icu", "hdu", "nicu", "picu", "maternity", "isolation", "daycare"}

const maxBatch = 100

var (
	prefixPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,5}$`)

	errNoWard    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This ward isn't in your list."}
	errNoBed     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This bed isn't in your list."}
	errNoBranch  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This branch isn't in your list."}
	errWardName  = &httpx.Error{Status: http.StatusConflict, Code: "ward_exists", Message: "This branch already has a ward with this name."}
	errOccupied  = &httpx.Error{Status: http.StatusConflict, Code: "occupied", Message: "A patient is in this bed. Discharge or transfer them first."}
	errWardInUse = &httpx.Error{Status: http.StatusConflict, Code: "ward_in_use", Message: "A patient is in this ward. Discharge or transfer them first."}
	errClosed    = &httpx.Error{Status: http.StatusConflict, Code: "ward_closed", Message: "This ward is closed. Open it again first."}
	errRemoved   = &httpx.Error{Status: http.StatusConflict, Code: "bed_removed", Message: "This bed is out of use. Put it back in use first."}
)

type Service struct {
	DB    *db.DB
	Gate  access.Gate
	Now   func() time.Time
	Redis *redis.Client // the bed board's live updates
}

// Open also adds the "wards" step to a hospital's setup checklist.
func Open(data *db.DB, gate access.Gate, set *settings.Service) *Service {
	s := &Service{DB: data, Gate: gate, Now: time.Now}
	set.Register(settings.Step{Key: "wards", Title: "Wards & beds", Sub: "Wards, bed numbers and the price per bed-day", Icon: "bed-double",
		Nav: "/beds/setup", Module: "ipd", Categories: []string{"hospital"}, Required: true, Order: 55,
		Done: func(ctx context.Context, tx pgx.Tx, _ tenant.Tenant) (bool, error) {
			n, err := wardsdb.New(tx).ActiveBedCount(ctx)
			return n > 0, err
		}})
	return s
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("ipd", s.Gate)
	board, setup := access.Can("bed:manage"), access.Can("ward:manage")
	in.Handle(http.MethodGet, "/beds", board, s.handleBoard("bed:manage"))
	in.Handle(http.MethodPut, "/beds/{id}/status", board, s.handleStatus)
	in.Handle(http.MethodGet, "/wards", setup, s.handleBoard("ward:manage"))
	in.Handle(http.MethodPost, "/wards", setup, s.handleAddWard)
	in.Handle(http.MethodPut, "/wards/{id}", setup, s.handleEditWard)
	in.Handle(http.MethodPut, "/wards/{id}/active", setup, s.handleWardActive)
	in.Handle(http.MethodPost, "/wards/{id}/beds", setup, s.handleAddBeds)
	in.Handle(http.MethodPut, "/beds/{id}/active", setup, s.handleBedActive)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *wardsdb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, wardsdb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "wards." + action,
		TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func unique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func idParam(r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	return id, err == nil
}

// branch picks ?branch=, else the browser's branch, else the main one; it must exist and allow perm.
func (s *Service) branch(ctx context.Context, tx pgx.Tx, r *http.Request, perm string) (tenant.Branch, error) {
	p := hospitalauth.From(ctx)
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return tenant.Branch{}, err
	}
	want := p.Branch
	if q := r.URL.Query().Get("branch"); q != "" {
		id, err := uuid.Parse(q)
		if err != nil {
			return tenant.Branch{}, errNoBranch
		}
		want = &id
	}
	i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return want != nil && b.ID == *want || want == nil && b.Main })
	if i < 0 || !p.CanAt(perm, &bs[i].ID) {
		return tenant.Branch{}, errNoBranch
	}
	return bs[i], nil
}

// ward loads a ward the person may manage with perm at its branch, or errNoWard.
func ward(ctx context.Context, q *wardsdb.Queries, id uuid.UUID, perm string) (wardsdb.Ward, error) {
	w, err := q.LockWard(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &w.BranchID) {
		return w, errNoWard
	}
	return w, err
}

// ---- the board ----

type bedOut struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Status      string    `json:"status"`
	BlockReason string    `json:"blockReason"`
	Active      bool      `json:"active"`
}

type wardOut struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Floor      string     `json:"floor"`
	TariffID   *uuid.UUID `json:"tariffId"`
	PricePaise *int64     `json:"pricePaise"` // per bed-day at this branch; nil: no price set
	Active     bool       `json:"active"`
	Beds       []bedOut   `json:"beds"`
}

func (s *Service) handleBoard(perm string) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, p := r.Context(), hospitalauth.From(r.Context())
		var body map[string]any
		err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
			b, err := s.branch(ctx, tx, r, perm)
			if err != nil {
				return err
			}
			prices, err := settings.PricesAt(ctx, tx, b.ID)
			if err != nil {
				return err
			}
			wards, err := q.Wards(ctx, b.ID)
			if err != nil {
				return fmt.Errorf("wards: %w", err)
			}
			beds, err := q.Beds(ctx, b.ID)
			if err != nil {
				return fmt.Errorf("beds: %w", err)
			}
			out := make([]wardOut, 0, len(wards))
			for _, x := range wards {
				if !x.Active && perm == "bed:manage" {
					continue
				}
				o := wardOut{ID: x.ID, Name: x.Name, Kind: x.Kind, Floor: x.Floor, TariffID: x.TariffID, Active: x.Active, Beds: []bedOut{}}
				if x.TariffID != nil {
					if i := slices.IndexFunc(prices, func(p settings.Price) bool { return p.ID == *x.TariffID }); i >= 0 {
						o.PricePaise = &prices[i].PricePaise
					}
				}
				for _, bd := range beds {
					if bd.WardID == x.ID && (bd.Active || perm == "ward:manage") {
						o.Beds = append(o.Beds, bedOut{bd.ID, bd.Code, bd.Status, bd.BlockReason, bd.Active})
					}
				}
				out = append(out, o)
			}
			body = map[string]any{"branch": b, "wards": out, "kinds": Kinds, "canSetUp": p.CanAt("ward:manage", &b.ID), "canBoard": p.CanAt("bed:manage", &b.ID)}
			if perm == "ward:manage" {
				active := slices.DeleteFunc(prices, func(p settings.Price) bool { return !p.Active })
				body["prices"] = active
			}
			return nil
		})
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, body)
		return nil
	}
}

// ---- wards ----

type wardBody struct {
	BranchID string `json:"branchId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Floor    string `json:"floor"`
	TariffID string `json:"tariffId"`

	editing bool
	branch  uuid.UUID
	tariff  *uuid.UUID
}

func (b *wardBody) Validate(f validate.Fields) {
	if !b.editing {
		if id, err := uuid.Parse(b.BranchID); err != nil {
			f.Add("branchId", "Choose a branch.")
		} else {
			b.branch = id
		}
	} else if b.BranchID != "" {
		f.Add("branchId", "A ward stays at its branch.")
	}
	f.Text("name", &b.Name, 60)
	f.OneOf("kind", &b.Kind, Kinds...)
	f.Optional("floor", &b.Floor, 30)
	if strings.TrimSpace(b.TariffID) != "" {
		if id, err := uuid.Parse(b.TariffID); err != nil {
			f.Add("tariffId", "Choose from the price list.")
		} else {
			b.tariff = &id
		}
	}
}

// checkTariff: the price must be an active row of this hospital's price list.
func checkTariff(ctx context.Context, tx pgx.Tx, branch uuid.UUID, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	prices, err := settings.PricesAt(ctx, tx, branch)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(prices, func(p settings.Price) bool { return p.ID == *id && p.Active }) {
		return httpx.Invalid(validate.Fields{"tariffId": "Choose from the price list."})
	}
	return nil
}

func tariffText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func (s *Service) handleAddWard(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b wardBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var id uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(bs, func(x tenant.Branch) bool { return x.ID == b.branch && x.Active }) || !p.CanAt("ward:manage", &b.branch) {
			return errNoBranch
		}
		if err := checkTariff(ctx, tx, b.branch, b.tariff); err != nil {
			return err
		}
		id, err = q.AddWard(ctx, wardsdb.AddWardParams{BranchID: b.branch, Name: b.Name, Kind: b.Kind, Floor: b.Floor, TariffID: b.tariff})
		if unique(err) {
			return errWardName
		}
		if err != nil {
			return fmt.Errorf("add ward: %w", err)
		}
		return s.record(ctx, tx, r, "ward_added", "ward", id, map[string]string{"name": b.Name, "kind": b.Kind, "tariff": tariffText(b.tariff)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

func (s *Service) handleEditWard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r)
	if !ok {
		return errNoWard
	}
	b := wardBody{editing: true}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		old, err := ward(ctx, q, id, "ward:manage")
		if err != nil {
			return err
		}
		if err := checkTariff(ctx, tx, old.BranchID, b.tariff); err != nil {
			return err
		}
		if old.Name == b.Name && old.Kind == b.Kind && old.Floor == b.Floor && tariffText(old.TariffID) == tariffText(b.tariff) {
			return nil
		}
		err = q.EditWard(ctx, wardsdb.EditWardParams{ID: id, Name: b.Name, Kind: b.Kind, Floor: b.Floor, TariffID: b.tariff})
		if unique(err) {
			return errWardName
		}
		if err != nil {
			return fmt.Errorf("edit ward: %w", err)
		}
		return s.record(ctx, tx, r, "ward_saved", "ward", id, map[string]string{"name": b.Name, "kind": b.Kind, "tariff": tariffText(b.tariff), "was": tariffText(old.TariffID)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

type activeBody struct {
	Active *bool `json:"active"`
}

func (b *activeBody) Validate(f validate.Fields) {
	if b.Active == nil {
		f.Add("active", "Say true or false.")
	}
}

func (s *Service) handleWardActive(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r)
	if !ok {
		return errNoWard
	}
	var b activeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		old, err := ward(ctx, q, id, "ward:manage")
		if err != nil || old.Active == *b.Active {
			return err
		}
		beds, err := q.BedsOfWard(ctx, id)
		if err != nil {
			return fmt.Errorf("beds: %w", err)
		}
		if !*b.Active && slices.ContainsFunc(beds, func(x wardsdb.Bed) bool { return x.Status == "occupied" }) {
			return errWardInUse
		}
		if err := q.SetWardActive(ctx, wardsdb.SetWardActiveParams{ID: id, Active: *b.Active}); err != nil {
			return fmt.Errorf("ward active: %w", err)
		}
		action := "ward_closed"
		if *b.Active {
			action = "ward_opened"
		}
		return s.record(ctx, tx, r, action, "ward", id, map[string]string{"name": old.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

// ---- beds ----

type bedsBody struct {
	Prefix string `json:"prefix"`
	From   int    `json:"from"`
	Count  int    `json:"count"`

	codes []string
}

func (b *bedsBody) Validate(f validate.Fields) {
	b.Prefix = strings.ToUpper(strings.TrimSpace(b.Prefix))
	if b.Prefix != "" && !prefixPattern.MatchString(b.Prefix) {
		f.Add("prefix", "Use up to 6 letters, digits or -, like B- or ICU.")
	}
	if b.From < 1 || b.From > 9999 {
		f.Add("from", "Start from 1 to 9999.")
	}
	if b.Count < 1 || b.Count > maxBatch {
		f.Add("count", fmt.Sprintf("Add 1 to %d beds at a time.", maxBatch))
	}
	if b.From+b.Count-1 > 9999 && f["from"] == "" && f["count"] == "" {
		f.Add("count", "Bed numbers stop at 9999.")
	}
	if len(f) == 0 {
		for n := b.From; n < b.From+b.Count; n++ {
			b.codes = append(b.codes, b.Prefix+strconv.Itoa(n))
		}
	}
}

func (s *Service) handleAddBeds(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r)
	if !ok {
		return errNoWard
	}
	var b bedsBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		wd, err := ward(ctx, q, id, "ward:manage")
		if err != nil {
			return err
		}
		if !wd.Active {
			return errClosed
		}
		taken, err := q.CodesTaken(ctx, wardsdb.CodesTakenParams{BranchID: wd.BranchID, Codes: b.codes})
		if err != nil {
			return fmt.Errorf("codes: %w", err)
		}
		if len(taken) > 0 {
			return bedsTaken(taken)
		}
		for _, c := range b.codes {
			if err := q.AddBed(ctx, wardsdb.AddBedParams{BranchID: wd.BranchID, WardID: id, Code: c}); unique(err) {
				return bedsTaken([]string{c})
			} else if err != nil {
				return fmt.Errorf("add bed: %w", err)
			}
		}
		return s.record(ctx, tx, r, "beds_added", "ward", id, map[string]string{"ward": wd.Name, "from": b.codes[0], "to": b.codes[len(b.codes)-1],
			"count": strconv.Itoa(len(b.codes))})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"codes": b.codes})
	return nil
}

func bedsTaken(codes []string) error {
	if len(codes) > 5 {
		codes = append(codes[:5], "…")
	}
	return &httpx.Error{Status: http.StatusConflict, Code: "bed_exists", Message: "These bed numbers are already used at this branch: " + strings.Join(codes, ", ") + "."}
}

// bed loads a bed the person may change with perm at its branch, or errNoBed.
func bed(ctx context.Context, q *wardsdb.Queries, id uuid.UUID, perm string) (wardsdb.Bed, error) {
	b, err := q.LockBed(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &b.BranchID) {
		return b, errNoBed
	}
	return b, err
}

type statusBody struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (b *statusBody) Validate(f validate.Fields) {
	// Occupied comes only from an admission (step 21).
	f.OneOf("status", &b.Status, "available", "cleaning", "blocked")
	if b.Status == "blocked" {
		f.Text("reason", &b.Reason, 120)
	} else if strings.TrimSpace(b.Reason) != "" {
		f.Add("reason", "Only a blocked bed has a reason.")
	}
}

func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r)
	if !ok {
		return errNoBed
	}
	var b statusBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var branch uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		old, err := bed(ctx, q, id, "bed:manage")
		if err != nil {
			return err
		}
		branch = old.BranchID
		switch {
		case old.Status == "occupied":
			return errOccupied
		case !old.Active:
			return errRemoved
		case old.Status == b.Status && old.BlockReason == b.Reason:
			return nil
		}
		if err := q.SetBed(ctx, wardsdb.SetBedParams{ID: id, Status: b.Status, BlockReason: b.Reason, Active: true}); err != nil {
			return fmt.Errorf("bed status: %w", err)
		}
		return s.record(ctx, tx, r, "bed_status", "bed", id, map[string]string{"code": old.Code, "from": old.Status, "to": b.Status, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	live.Publish(ctx, s.Redis, live.Topic("beds", tenant.From(ctx).ID, branch))
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

func (s *Service) handleBedActive(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r)
	if !ok {
		return errNoBed
	}
	var b activeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *wardsdb.Queries) error {
		old, err := bed(ctx, q, id, "ward:manage")
		if err != nil || old.Active == *b.Active {
			return err
		}
		if old.Status == "occupied" {
			return errOccupied
		}
		if *b.Active {
			wd, err := q.Ward(ctx, old.WardID)
			if err != nil {
				return fmt.Errorf("ward: %w", err)
			}
			if !wd.Active {
				return errClosed
			}
		}
		// Back in use, a bed starts available; out of use, it keeps nothing.
		if err := q.SetBed(ctx, wardsdb.SetBedParams{ID: id, Status: "available", BlockReason: "", Active: *b.Active}); err != nil {
			return fmt.Errorf("bed active: %w", err)
		}
		action := "bed_removed"
		if *b.Active {
			action = "bed_restored"
		}
		return s.record(ctx, tx, r, action, "bed", id, map[string]string{"code": old.Code})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}
