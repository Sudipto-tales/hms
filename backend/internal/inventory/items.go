// Package inventory is the hospital's one stock system (Doc i20a). Step 15a: the item list.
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

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/db"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	Kinds     = []string{"medicine", "consumable", "reagent", "linen", "other"}
	Schedules = []string{"otc", "g", "h", "h1", "x"} // medicines only; everything else is "none"
	// GST 2.0 slabs (22 Sep 2025), in basis points.
	GSTRates = []int32{0, 500, 1800, 4000}

	codePattern    = regexp.MustCompile(`^[A-Z0-9-]{1,20}$`)
	hsnPattern     = regexp.MustCompile(`^([0-9]{4}|[0-9]{6}|[0-9]{8})$`)
	barcodePattern = regexp.MustCompile(`^[0-9A-Za-z-]{4,40}$`)

	errNoItem      = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This item isn't in your list."}
	errStale       = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "Someone changed this item meanwhile. Reload and try again."}
	errCodeTaken   = &httpx.Error{Status: http.StatusConflict, Code: "code_taken", Message: "Another item has this code."}
	errBarcode     = &httpx.Error{Status: http.StatusConflict, Code: "barcode_taken", Message: "Another item has this barcode."}
	errCategory    = &httpx.Error{Status: http.StatusConflict, Code: "category_exists", Message: "There is already a category with this name."}
	errNoCategory  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This category isn't in your list."}
	errAlreadySent = &httpx.Error{Status: http.StatusConflict, Code: "already_sent", Message: "This item was already saved. Reload the list."}
)

const maxUnits = 2 // the CSV has two pack columns; more would be lost on a round trip

type Service struct {
	DB   *db.DB
	Gate access.Gate
	Now  func() time.Time
}

// Open also adds the "items" step to the setup checklist of hospitals with Inventory on.
func Open(data *db.DB, gate access.Gate, set *settings.Service) *Service {
	s := &Service{DB: data, Gate: gate, Now: time.Now}
	set.Register(settings.Step{Key: "items", Title: "Item list", Sub: "Medicines and supplies, with HSN, GST and schedule", Icon: "pill",
		Nav: "/items", Module: "inventory", Order: 60,
		Done: func(ctx context.Context, tx pgx.Tx, _ tenant.Tenant) (bool, error) {
			n, err := inventorydb.New(tx).ActiveCount(ctx)
			return n > 0, err
		}})
	return s
}

func (s *Service) HospitalRoutes(r *access.Router) {
	in := r.Module("inventory", s.Gate)
	view, manage := access.Can("stock:view"), access.Can("item:manage")
	in.Handle(http.MethodGet, "/items", view, s.handleList)
	in.Handle(http.MethodGet, "/items/categories", view, s.handleCategories)
	in.Handle(http.MethodPost, "/items/categories", manage, s.handleAddCategory)
	in.Handle(http.MethodGet, "/items.csv", manage, s.handleExport)
	in.Handle(http.MethodPost, "/items.csv", manage, s.handleImport)
	in.Handle(http.MethodPost, "/items", manage, s.handleAdd)
	in.Handle(http.MethodGet, "/items/{id}", view, s.handleGet)
	in.Handle(http.MethodPut, "/items/{id}", manage, s.handleEdit)
	in.Handle(http.MethodPut, "/items/{id}/active", manage, s.handleActive)
	s.stockRoutes(in)
}

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *inventorydb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, inventorydb.New(tx)) })
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind, id string, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "items." + action,
		TargetType: kind, TargetID: id, Client: httpx.ClientOf(r), Details: details})
}

func uniqueOn(err error, constraint string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == constraint
}

// Unit is a pack bigger than the base unit.
type Unit struct {
	Name    string `json:"name"`
	PerBase int32  `json:"perBase"`
}

// Item is what screens and other modules see.
type Item struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`
	Generic      string     `json:"generic"`
	Manufacturer string     `json:"manufacturer"`
	Form         string     `json:"form"`
	Strength     string     `json:"strength"`
	HSN          string     `json:"hsn"`
	GSTBp        int32      `json:"gstBp"`
	Schedule     string     `json:"schedule"`
	Barcode      string     `json:"barcode"`
	BaseUnit     string     `json:"baseUnit"`
	BatchTracked bool       `json:"batchTracked"`
	Chargeable   bool       `json:"chargeable"`
	CategoryID   *uuid.UUID `json:"categoryId"`
	Active       bool       `json:"active"`
	Version      int32      `json:"version"`
	Units        []Unit     `json:"units"`
}

// Rx says the item needs a prescription.
func (i Item) Rx() bool { return slices.Contains([]string{"g", "h", "h1", "x"}, i.Schedule) }

func withUnits(ctx context.Context, q *inventorydb.Queries, rows []inventorydb.Item) ([]Item, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, x := range rows {
		ids = append(ids, x.ID)
	}
	units, err := q.Units(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("units: %w", err)
	}
	out := make([]Item, 0, len(rows))
	for _, x := range rows {
		it := Item{x.ID, x.Code, x.Name, x.Kind, x.Generic, x.Manufacturer, x.Form, x.Strength, x.Hsn, x.GstBp, x.Schedule, "", x.BaseUnit,
			x.BatchTracked, x.Chargeable, x.CategoryID, x.Active, x.Version, []Unit{}}
		if x.Barcode != nil {
			it.Barcode = *x.Barcode
		}
		for _, u := range units {
			if u.ItemID == x.ID {
				it.Units = append(it.Units, Unit{u.Name, u.PerBase})
			}
		}
		out = append(out, it)
	}
	return out, nil
}

// Search finds active items for other modules, such as medicines while prescribing (step 16).
// kind "" means any kind; tx is the caller's db.InTenant transaction.
func Search(ctx context.Context, tx pgx.Tx, q, kind string, limit int32) ([]Item, error) {
	db := inventorydb.New(tx)
	rows, err := db.List(ctx, inventorydb.ListParams{Q: needle(q), Kind: kind, Status: "active", Lim: limit})
	if err != nil {
		return nil, fmt.Errorf("items: %w", err)
	}
	return withUnits(ctx, db, rows)
}

// Get reads one item, active or not, for other modules.
func Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Item, error) {
	q := inventorydb.New(tx)
	x, err := q.Item(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, errNoItem
	}
	if err != nil {
		return Item{}, fmt.Errorf("item: %w", err)
	}
	out, err := withUnits(ctx, q, []inventorydb.Item{x})
	if err != nil {
		return Item{}, err
	}
	return out[0], nil
}

// ErrNoItem is Get's answer for an id that isn't this hospital's item.
var ErrNoItem = errNoItem

func needle(q string) string { return strings.ToLower(strings.Join(strings.Fields(q), " ")) }

func searchOf(f *fields) string {
	return strings.ToLower(strings.Join([]string{f.Name, f.Generic, f.Manufacturer, f.Code, f.Barcode, f.Strength}, " "))
}

// fields is an item as typed in the form or a CSV row; check fills the parsed values.
type fields struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Generic      string `json:"generic"`
	Manufacturer string `json:"manufacturer"`
	Form         string `json:"form"`
	Strength     string `json:"strength"`
	HSN          string `json:"hsn"`
	GSTBp        int32  `json:"gstBp"`
	Schedule     string `json:"schedule"`
	Barcode      string `json:"barcode"`
	BaseUnit     string `json:"baseUnit"`
	BatchTracked bool   `json:"batchTracked"`
	Chargeable   bool   `json:"chargeable"`
	CategoryID   string `json:"categoryId"`
	Units        []Unit `json:"units"`

	category *uuid.UUID
	barcode  *string
}

func (b *fields) check(f validate.Fields) {
	if b.Code = strings.ToUpper(strings.TrimSpace(b.Code)); !codePattern.MatchString(b.Code) {
		f.Add("code", "Use up to 20 capital letters, digits or -.")
	}
	f.Text("name", &b.Name, 120)
	f.OneOf("kind", &b.Kind, Kinds...)
	f.Optional("generic", &b.Generic, 120)
	f.Optional("manufacturer", &b.Manufacturer, 80)
	f.Optional("form", &b.Form, 40)
	f.Optional("strength", &b.Strength, 40)
	if b.HSN = strings.TrimSpace(b.HSN); b.HSN != "" && !hsnPattern.MatchString(b.HSN) {
		f.Add("hsn", "Use 4, 6 or 8 digits.")
	}
	if !slices.Contains(GSTRates, b.GSTBp) {
		f.Add("gstBp", "Choose 0%, 5%, 18% or 40%.")
	}
	if b.Schedule = strings.ToLower(strings.TrimSpace(b.Schedule)); b.Kind == "medicine" {
		if !slices.Contains(Schedules, b.Schedule) {
			f.Add("schedule", "Choose the drug schedule (OTC if no prescription is needed).")
		}
	} else {
		b.Schedule = "none"
	}
	b.barcode = nil
	if b.Barcode = strings.TrimSpace(b.Barcode); b.Barcode != "" {
		if barcodePattern.MatchString(b.Barcode) {
			b.barcode = &b.Barcode
		} else {
			f.Add("barcode", "Use 4 to 40 letters, digits or -.")
		}
	}
	if b.BaseUnit = strings.TrimSpace(b.BaseUnit); b.BaseUnit == "" {
		b.BaseUnit = "unit"
	}
	f.Text("baseUnit", &b.BaseUnit, 20)
	b.category = nil
	if b.CategoryID = strings.TrimSpace(b.CategoryID); b.CategoryID != "" {
		if id, err := uuid.Parse(b.CategoryID); err == nil {
			b.category = &id
		} else {
			f.Add("categoryId", "Choose from the list.")
		}
	}
	if len(b.Units) > maxUnits {
		f.Add("units", fmt.Sprintf("At most %d pack sizes.", maxUnits))
	}
	seen := map[string]bool{}
	for i := range b.Units {
		u := &b.Units[i]
		u.Name = strings.TrimSpace(u.Name)
		key := strings.ToLower(u.Name)
		switch {
		case u.Name == "" || len([]rune(u.Name)) > 20:
			f.Add("units", "Name each pack in up to 20 letters.")
		case u.PerBase < 2 || u.PerBase > 100000:
			f.Add("units", "A pack holds 2 to 1,00,000 base units.")
		case seen[key] || strings.EqualFold(u.Name, b.BaseUnit):
			f.Add("units", "Each pack needs its own name.")
		}
		seen[key] = true
	}
}

type itemBody struct {
	fields
	Key     string `json:"key"`
	Version int32  `json:"version"`

	editing bool
	key     *uuid.UUID
}

func (b *itemBody) Validate(f validate.Fields) {
	if b.editing {
		if b.Version < 1 {
			f.Add("version", "Reload the item and try again.")
		}
	} else if id, err := uuid.Parse(b.Key); err != nil {
		f.Add("key", "Reload the form and try again.")
	} else {
		b.key = &id
	}
	b.check(f)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	v := r.URL.Query()
	kind, rx, status := v.Get("kind"), v.Get("rx"), v.Get("status")
	if kind != "" && !slices.Contains(Kinds, kind) || rx != "" && rx != "rx" && rx != "otc" {
		return httpx.Invalid(validate.Fields{"filter": "Choose a filter from the list."})
	}
	if status == "" {
		status = "active"
	} else if status != "active" && status != "inactive" && status != "all" {
		return httpx.Invalid(validate.Fields{"status": "Choose active, inactive or all."})
	}
	var body map[string]any
	err := s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) error {
		const page = 300
		rows, err := q.List(ctx, inventorydb.ListParams{Q: needle(v.Get("q")), Kind: kind, Rx: rx, Status: status, Lim: page + 1})
		if err != nil {
			return fmt.Errorf("items: %w", err)
		}
		more := len(rows) > page
		if more {
			rows = rows[:page]
		}
		items, err := withUnits(ctx, q, rows)
		if err != nil {
			return err
		}
		c, err := q.Counts(ctx)
		if err != nil {
			return fmt.Errorf("counts: %w", err)
		}
		body = map[string]any{"items": items, "more": more, "canEdit": p.Can("item:manage"),
			"counts": map[string]int64{"active": c.Active, "medicines": c.Medicines, "rx": c.Rx, "inactive": c.Inactive}}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var it Item
	err := s.in(ctx, func(tx pgx.Tx, _ *inventorydb.Queries) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNoItem
		}
		it, err = Get(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, it)
	return nil
}

// save writes f as a new item (id nil) or over an existing one, with its packs.
func save(ctx context.Context, q *inventorydb.Queries, id *uuid.UUID, f *fields, key *uuid.UUID, by uuid.UUID) (inventorydb.Item, error) {
	if f.category != nil {
		cats, err := q.Categories(ctx)
		if err != nil {
			return inventorydb.Item{}, fmt.Errorf("categories: %w", err)
		}
		if !slices.ContainsFunc(cats, func(c inventorydb.ItemCategory) bool { return c.ID == *f.category }) {
			return inventorydb.Item{}, errNoCategory
		}
	}
	var x inventorydb.Item
	var err error
	if id == nil {
		x, err = q.AddItem(ctx, inventorydb.AddItemParams{Code: f.Code, Name: f.Name, Kind: f.Kind, Generic: f.Generic, Manufacturer: f.Manufacturer,
			Form: f.Form, Strength: f.Strength, Hsn: f.HSN, GstBp: f.GSTBp, Schedule: f.Schedule, Barcode: f.barcode, BaseUnit: f.BaseUnit,
			BatchTracked: f.BatchTracked, Chargeable: f.Chargeable, CategoryID: f.category, Search: searchOf(f), ClientKey: key, CreatedBy: by})
	} else {
		x, err = q.EditItem(ctx, inventorydb.EditItemParams{ID: *id, Code: f.Code, Name: f.Name, Kind: f.Kind, Generic: f.Generic, Manufacturer: f.Manufacturer,
			Form: f.Form, Strength: f.Strength, Hsn: f.HSN, GstBp: f.GSTBp, Schedule: f.Schedule, Barcode: f.barcode, BaseUnit: f.BaseUnit,
			BatchTracked: f.BatchTracked, Chargeable: f.Chargeable, CategoryID: f.category, Search: searchOf(f)})
	}
	switch {
	case uniqueOn(err, "items_tenant_id_code_key"):
		return x, errCodeTaken
	case uniqueOn(err, "items_barcode"):
		return x, errBarcode
	case uniqueOn(err, "items_tenant_id_client_key_key"):
		return x, errAlreadySent
	case err != nil:
		return x, fmt.Errorf("save item: %w", err)
	}
	if err := q.DropUnits(ctx, x.ID); err != nil {
		return x, fmt.Errorf("drop units: %w", err)
	}
	for _, u := range f.Units {
		if err := q.AddUnit(ctx, inventorydb.AddUnitParams{ItemID: x.ID, Name: u.Name, PerBase: u.PerBase}); err != nil {
			return x, fmt.Errorf("add unit: %w", err)
		}
	}
	return x, nil
}

type replayed struct{ x inventorydb.Item }

func (replayed) Error() string { return "replayed" }

func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b itemBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var made inventorydb.Item
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.ByClientKey(ctx, b.key); err == nil {
			return replayed{old}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		var err error
		if made, err = save(ctx, q, nil, &b.fields, b.key, p.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "added", "item", made.ID.String(), map[string]string{"code": made.Code, "name": made.Name})
	})
	var again replayed
	if errors.As(err, &again) {
		httpx.Write(w, http.StatusOK, map[string]any{"id": again.x.ID})
		return nil
	}
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": made.ID})
	return nil
}

func (s *Service) lock(ctx context.Context, q *inventorydb.Queries, r *http.Request) (inventorydb.Item, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return inventorydb.Item{}, errNoItem
	}
	x, err := q.LockItem(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, errNoItem
	}
	if err != nil {
		return x, fmt.Errorf("item: %w", err)
	}
	return x, nil
}

func (s *Service) handleEdit(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	b := itemBody{editing: true}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var version int32
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		x, err := s.lock(ctx, q, r)
		if err != nil {
			return err
		}
		if x.Version != b.Version {
			return errStale
		}
		changed := changes(x, &b.fields)
		y, err := save(ctx, q, &x.ID, &b.fields, nil, uuid.Nil)
		if err != nil {
			return err
		}
		version = y.Version
		return s.record(ctx, tx, r, "edited", "item", x.ID.String(), changed)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"version": version})
	return nil
}

// changes lists what an edit moves, for the audit log; tax and schedule matter most.
func changes(x inventorydb.Item, f *fields) map[string]string {
	out := map[string]string{"code": f.Code}
	if x.GstBp != f.GSTBp {
		out["gst"] = strconv.Itoa(int(x.GstBp)) + "→" + strconv.Itoa(int(f.GSTBp))
	}
	if x.Schedule != f.Schedule {
		out["schedule"] = x.Schedule + "→" + f.Schedule
	}
	if x.Hsn != f.HSN {
		out["hsn"] = x.Hsn + "→" + f.HSN
	}
	if x.Name != f.Name {
		out["name"] = f.Name
	}
	return out
}

type activeBody struct {
	Active *bool `json:"active"`
}

func (b *activeBody) Validate(f validate.Fields) {
	if b.Active == nil {
		f.Add("active", "Say on or off.")
	}
}

func (s *Service) handleActive(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b activeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		x, err := s.lock(ctx, q, r)
		if err != nil || x.Active == *b.Active {
			return err
		}
		if err := q.SetActive(ctx, inventorydb.SetActiveParams{ID: x.ID, Active: *b.Active}); err != nil {
			return fmt.Errorf("set active: %w", err)
		}
		action := "deactivated"
		if *b.Active {
			action = "activated"
		}
		return s.record(ctx, tx, r, action, "item", x.ID.String(), map[string]string{"code": x.Code})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type categoryOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Service) handleCategories(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []categoryOut{}
	err := s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.Categories(ctx)
		for _, c := range rows {
			out = append(out, categoryOut{c.ID, c.Name})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"categories": out})
	return nil
}

type categoryBody struct {
	Name string `json:"name"`
}

func (b *categoryBody) Validate(f validate.Fields) { f.Text("name", &b.Name, 60) }

func (s *Service) handleAddCategory(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b categoryBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var c inventorydb.ItemCategory
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		var err error
		c, err = q.AddCategory(ctx, b.Name)
		if uniqueOn(err, "item_categories_name") {
			return errCategory
		} else if err != nil {
			return fmt.Errorf("add category: %w", err)
		}
		return s.record(ctx, tx, r, "category_added", "item_category", c.ID.String(), map[string]string{"name": c.Name})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, categoryOut{c.ID, c.Name})
	return nil
}
