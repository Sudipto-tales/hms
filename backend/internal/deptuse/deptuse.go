// Package deptuse is how wards and labs get and use items (step 21b): they ask a store, the store
// issues a stock transfer, and using an item takes it out of the department's stock. A patient is
// charged when an item is used on them, never when it is issued.
package deptuse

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
	"hms/internal/deptuse/deptusedb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const (
	maxLines = 50
	maxQty   = 1000000
	// Closed requests stay on the list this long.
	closedFor = 14 * 24 * time.Hour
	reportMax = 366
)

var ist = time.FixedZone("IST", 5*3600+1800)

var (
	errNoPlace   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This stock place isn't in your list."}
	errClosed    = &httpx.Error{Status: http.StatusConflict, Code: "place_closed", Message: "This stock place is closed. Choose another."}
	errNoRequest = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This request isn't in your list."}
	errDone      = &httpx.Error{Status: http.StatusConflict, Code: "request_closed", Message: "This request was already closed. Reload the list."}
	errPartly    = &httpx.Error{Status: http.StatusConflict, Code: "partly_issued", Message: "Part of this request was already issued. Ask the store to close the rest."}
	errNoIssue   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This issue isn't in your list."}
	errNoUsage   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This entry isn't in your list."}
	errReversed  = &httpx.Error{Status: http.StatusConflict, Code: "already_reversed", Message: "This entry was already reversed. Reload the list."}
	errBilled    = &httpx.Error{Status: http.StatusConflict, Code: "already_billed", Message: "This is already on an issued bill. Billing must give a credit note instead."}
	errSaving    = &httpx.Error{Status: http.StatusConflict, Code: "already_saved", Message: "This was just saved. Reload the list."}
)

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Bell personal.Bell
	Now  func() time.Time
}

func Open(data *db.DB, gate access.Gate) *Service {
	return &Service{DB: data, Gate: gate, Now: time.Now}
}

func (s *Service) HospitalRoutes(r *access.Router) {
	ask, issue, use := access.Can("item:request"), access.Can("item:issue"), access.Can("item:use")
	in := r.Module("department_use", s.Gate)
	in.Handle(http.MethodGet, "/department/places", access.SignedIn(), s.handlePlaces)
	in.Handle(http.MethodGet, "/department/shelf", access.SignedIn(), s.handleShelf)
	in.Handle(http.MethodGet, "/department/requests", access.SignedIn(), s.handleRequests)
	in.Handle(http.MethodPost, "/department/requests", ask, s.handleAsk)
	in.Handle(http.MethodPost, "/department/requests/{id}/cancel", ask, s.handleCancel)
	in.Handle(http.MethodPost, "/department/requests/{id}/issue", issue, s.handleIssue)
	in.Handle(http.MethodPost, "/department/requests/{id}/decline", issue, s.handleDecline)
	in.Handle(http.MethodPost, "/department/issues/{id}/receive", ask, s.handleReceive)
	in.Handle(http.MethodGet, "/department/usages", use, s.handleUsages)
	in.Handle(http.MethodPost, "/department/usages", use, s.handleUse)
	in.Handle(http.MethodPost, "/department/usages/{id}/reverse", use, s.handleReverse)
	in.Handle(http.MethodGet, "/department/report", access.Can("stock:view"), s.handleReport)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *deptusedb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, deptusedb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "department." + action,
		TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func uniqueOn(err error, column string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && strings.Contains(pe.ConstraintName, column)
}

func idParam(r *http.Request, missing error) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return id, missing
	}
	return id, nil
}

func next(ctx context.Context, q *deptusedb.Queries, kind string) (string, error) {
	n, err := q.NextNo(ctx, kind)
	if err != nil {
		return "", fmt.Errorf("next %s: %w", kind, err)
	}
	return fmt.Sprintf("%s-%06d", kind, n), nil
}

func isDept(kind string) bool { return kind == "ward" || kind == "lab" }

// place reads a department (ward, lab) or a supplier of one (store, pharmacy) where the person holds perm.
func place(ctx context.Context, tx pgx.Tx, id uuid.UUID, dept bool, perm string, open bool) (inventory.StockPlace, error) {
	l, err := inventory.PlaceOf(ctx, tx, id)
	if errors.Is(err, inventory.ErrNoPlace) {
		return l, errNoPlace
	}
	if err != nil {
		return l, err
	}
	if isDept(l.Kind) != dept || !hospitalauth.From(ctx).CanAt(perm, &l.BranchID) {
		return l, errNoPlace
	}
	if open && !l.Active {
		return l, errClosed
	}
	return l, nil
}

// placesWith lists the ids of places where the person holds one of the permissions for that side.
func placesWith(ctx context.Context, tx pgx.Tx, dept, supply []string) ([]uuid.UUID, error) {
	all, err := inventory.Places(ctx, tx)
	if err != nil {
		return nil, err
	}
	p := hospitalauth.From(ctx)
	out := []uuid.UUID{}
	for _, l := range all {
		perms := supply
		if isDept(l.Kind) {
			perms = dept
		}
		if slices.ContainsFunc(perms, func(x string) bool { return p.CanAt(x, &l.BranchID) }) {
			out = append(out, l.ID)
		}
	}
	return out, nil
}

type placeOut struct {
	ID       uuid.UUID `json:"id"`
	BranchID uuid.UUID `json:"branchId"`
	Branch   string    `json:"branch"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Active   bool      `json:"active"`
	Can      []string  `json:"can"` // of item:request, item:issue, item:use, stock:view here
}

// handlePlaces: every stock place's name (requests mention both sides), and what the person may do there.
func (s *Service) handlePlaces(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := []placeOut{}
	err := s.in(ctx, func(tx pgx.Tx, _ *deptusedb.Queries) error {
		all, err := inventory.Places(ctx, tx)
		if err != nil {
			return err
		}
		branches, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
		if err != nil {
			return err
		}
		for _, l := range all {
			x := placeOut{ID: l.ID, BranchID: l.BranchID, Name: l.Name, Kind: l.Kind, Active: l.Active, Can: []string{}}
			if i := slices.IndexFunc(branches, func(b tenant.Branch) bool { return b.ID == l.BranchID }); i >= 0 {
				x.Branch = branches[i].Name
			}
			perms := []string{"item:issue"}
			if isDept(l.Kind) {
				perms = []string{"item:request", "item:use", "stock:view"}
			}
			for _, perm := range perms {
				if p.CanAt(perm, &l.BranchID) {
					x.Can = append(x.Can, perm)
				}
			}
			out = append(out, x)
		}
		if !slices.ContainsFunc(out, func(x placeOut) bool { return len(x.Can) > 0 }) {
			out = []placeOut{}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"places": out})
	return nil
}

type shelfOut struct {
	ID         uuid.UUID        `json:"id"`
	Code       string           `json:"code"`
	Name       string           `json:"name"`
	Strength   string           `json:"strength"`
	BaseUnit   string           `json:"baseUnit"`
	Units      []inventory.Unit `json:"units"`
	Chargeable bool             `json:"chargeable"`
	Qty        int64            `json:"qty"` // usable here
}

// handleShelf finds items by name, salt, code or barcode, with what the place can use or issue of each.
func (s *Service) handleShelf(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	v := r.URL.Query()
	id, err := uuid.Parse(v.Get("place"))
	if err != nil {
		return errNoPlace
	}
	q := strings.TrimSpace(v.Get("q"))
	if len([]rune(q)) > 60 {
		return httpx.Invalid(validate.Fields{"q": "Search with at most 60 letters."})
	}
	var ids []uuid.UUID
	if list := v.Get("ids"); list != "" {
		for _, x := range strings.Split(list, ",") {
			item, err := uuid.Parse(x)
			if err != nil || len(ids) >= maxLines {
				return httpx.Invalid(validate.Fields{"ids": "Reload the request."})
			}
			ids = append(ids, item)
		}
	}
	out := []shelfOut{}
	err = s.in(ctx, func(tx pgx.Tx, _ *deptusedb.Queries) error {
		l, err := inventory.PlaceOf(ctx, tx, id)
		if errors.Is(err, inventory.ErrNoPlace) {
			return errNoPlace
		} else if err != nil {
			return err
		}
		perms := []string{"item:issue"}
		if isDept(l.Kind) {
			perms = []string{"item:request", "item:use"}
		}
		if !slices.ContainsFunc(perms, func(x string) bool { return p.CanAt(x, &l.BranchID) }) {
			return errNoPlace
		}
		var items []inventory.ShelfItem
		if ids != nil {
			items, err = inventory.ShelfOf(ctx, tx, l.ID, ids, s.Now())
		} else {
			items, err = inventory.Shelf(ctx, tx, l.ID, q, 20, s.Now())
		}
		if err != nil {
			return err
		}
		for _, x := range items {
			out = append(out, shelfOut{x.ID, x.Code, x.Name, x.Strength, x.BaseUnit, x.Units, x.Chargeable, x.Qty})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"items": out})
	return nil
}

// itemLine is so many base units of one item.
type itemLine struct {
	ItemID uuid.UUID `json:"itemId"`
	Qty    int64     `json:"qty"`
}

func checkLines(f validate.Fields, lines []itemLine) {
	if len(lines) == 0 || len(lines) > maxLines {
		f.Add("lines", fmt.Sprintf("Add 1 to %d items.", maxLines))
		return
	}
	for i, l := range lines {
		if l.ItemID == uuid.Nil {
			f.Add(fmt.Sprintf("lines.%d.itemId", i), "Choose the item from the list.")
		}
		if l.Qty < 1 || l.Qty > maxQty {
			f.Add(fmt.Sprintf("lines.%d.qty", i), "Enter a quantity from 1 to 1,000,000.")
		}
		if slices.ContainsFunc(lines[:i], func(x itemLine) bool { return x.ItemID == l.ItemID }) {
			f.Add(fmt.Sprintf("lines.%d.itemId", i), "This item is listed twice.")
		}
	}
}

func checkKey(f validate.Fields, s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		f.Add("key", "Reload the form and try again.")
	}
	return id
}

func checkReason(f validate.Fields, s *string) {
	f.Text("reason", s, 200)
	if _, bad := f["reason"]; !bad && len([]rune(*s)) < 3 {
		f.Add("reason", "Say why, in a few words.")
	}
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (b *reasonBody) Validate(f validate.Fields) { checkReason(f, &b.Reason) }
