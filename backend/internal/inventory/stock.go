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

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/patients"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	LocationKinds = []string{"store", "pharmacy", "ward", "lab"}

	errNoPlace     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This stock place isn't in your list."}
	errPlaceClosed = &httpx.Error{Status: http.StatusConflict, Code: "place_closed", Message: "This stock place is closed. Open it again in Stock places first."}
	errNotHere     = &httpx.Error{Status: http.StatusForbidden, Code: "branch_forbidden", Message: "You can't do this at that branch."}
	errPlaceName   = &httpx.Error{Status: http.StatusConflict, Code: "place_exists", Message: "This branch already has a stock place with this name."}
	errPlaceStock  = &httpx.Error{Status: http.StatusConflict, Code: "has_stock", Message: "This place still holds stock. Move or write it off before closing it."}
	errNoBranch    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such branch."}
	errNoBatch     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This batch isn't in stock here."}
)

func (s *Service) stockRoutes(in *access.Router) {
	view, manage := access.Can("stock:view"), access.Can("item:manage")
	in.Handle(http.MethodGet, "/stock/places", view, s.handlePlaces)
	in.Handle(http.MethodPost, "/stock/places", manage, s.handleAddPlace)
	in.Handle(http.MethodPut, "/stock/places/{id}", manage, s.handleEditPlace)
	in.Handle(http.MethodPut, "/stock/places/{id}/reorder", manage, s.handleReorder)
	in.Handle(http.MethodGet, "/stock/limits", view, s.handleLimits)
	in.Handle(http.MethodPut, "/stock/limits", access.Can("settings:manage"), s.handleSaveLimits)
	in.Handle(http.MethodGet, "/stock", view, s.handleStock)
	in.Handle(http.MethodGet, "/stock/ledger", view, s.handleLedger)
	in.Handle(http.MethodGet, "/stock/values", view, s.handleValues)
	in.Handle(http.MethodGet, "/stock/recall", view, s.handleRecall)
	s.moveRoutes(in)
	s.supplierRoutes(in)
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind string, id uuid.UUID, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "stock." + action,
		TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

func idParam(r *http.Request, name string, missing error) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, missing
	}
	return id, nil
}

func clientKey(f validate.Fields, s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		f.Add("key", "Reload the form and try again.")
		return nil
	}
	return &id
}

// place reads a stock place the person may act on with perm; open: it must not be closed.
func (s *Service) place(ctx context.Context, q *inventorydb.Queries, id uuid.UUID, perm string, open bool) (inventorydb.StockLocation, error) {
	l, err := q.Location(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, errNoPlace
	}
	if err != nil {
		return l, fmt.Errorf("place: %w", err)
	}
	if !hospitalauth.From(ctx).CanAt(perm, &l.BranchID) {
		return l, errNotHere
	}
	if open && !l.Active {
		return l, errPlaceClosed
	}
	return l, nil
}

type Place struct {
	ID       uuid.UUID `json:"id"`
	BranchID uuid.UUID `json:"branchId"`
	Branch   string    `json:"branch"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Active   bool      `json:"active"`
	// What the person may do here.
	Can []string `json:"can"`
}

var placePerms = []string{"stock:view", "stock:receive", "stock:transfer", "stock:adjust", "stock:approve", "item:manage", "purchase:create"}

func (s *Service) places(ctx context.Context, tx pgx.Tx, q *inventorydb.Queries) ([]Place, error) {
	rows, err := q.Locations(ctx)
	if err != nil {
		return nil, fmt.Errorf("places: %w", err)
	}
	branches, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	p := hospitalauth.From(ctx)
	out := make([]Place, 0, len(rows))
	for _, l := range rows {
		x := Place{ID: l.ID, BranchID: l.BranchID, Name: l.Name, Kind: l.Kind, Active: l.Active, Can: []string{}}
		if i := slices.IndexFunc(branches, func(b tenant.Branch) bool { return b.ID == l.BranchID }); i >= 0 {
			x.Branch = branches[i].Name
		}
		for _, perm := range placePerms {
			if p.CanAt(perm, &l.BranchID) {
				x.Can = append(x.Can, perm)
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *Service) handlePlaces(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var out []Place
	var branches []tenant.Branch
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) (err error) {
		if out, err = s.places(ctx, tx, q); err != nil {
			return err
		}
		branches, err = tenant.BranchesOf(ctx, tx, tenant.From(ctx))
		return err
	})
	if err != nil {
		return err
	}
	open := []tenant.Branch{}
	for _, b := range branches {
		if b.Active {
			open = append(open, b)
		}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"places": out, "branches": open})
	return nil
}

type placeBody struct {
	Key      string    `json:"key"`
	BranchID uuid.UUID `json:"branchId"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Active   bool      `json:"active"`

	editing bool
	key     *uuid.UUID
}

func (b *placeBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 60)
	if !b.editing {
		f.OneOf("kind", &b.Kind, LocationKinds...)
		if b.BranchID == uuid.Nil {
			f.Add("branchId", "Choose the branch.")
		}
		b.key = clientKey(f, b.Key)
	}
}

func (s *Service) handleAddPlace(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b placeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.CanAt("item:manage", &b.BranchID) {
		return errNotHere
	}
	status, id := http.StatusCreated, uuid.Nil
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.LocationByKey(ctx, b.key); err == nil {
			status, id = http.StatusOK, old.ID
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		branches, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(branches, func(x tenant.Branch) bool { return x.ID == b.BranchID && x.Active }) {
			return errNoBranch
		}
		l, err := q.AddLocation(ctx, inventorydb.AddLocationParams{BranchID: b.BranchID, Name: b.Name, Kind: b.Kind, ClientKey: b.key, CreatedBy: p.User.ID})
		if uniqueOn(err, "stock_locations_name") {
			return errPlaceName
		}
		if err != nil {
			return fmt.Errorf("add place: %w", err)
		}
		id = l.ID
		return s.audit(ctx, tx, r, "place_added", "stock_place", l.ID, map[string]string{"name": l.Name, "kind": l.Kind})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": id})
	return nil
}

func (s *Service) handleEditPlace(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	b := placeBody{editing: true}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, "id", errNoPlace)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		l, err := s.place(ctx, q, id, "item:manage", false)
		if err != nil {
			return err
		}
		if l.Active && !b.Active {
			n, err := q.StockOfLocation(ctx, l.ID)
			if err != nil {
				return fmt.Errorf("stock: %w", err)
			}
			if n > 0 {
				return errPlaceStock
			}
		}
		x, err := q.EditLocation(ctx, inventorydb.EditLocationParams{ID: l.ID, Name: b.Name, Active: b.Active})
		if uniqueOn(err, "stock_locations_name") {
			return errPlaceName
		}
		if err != nil {
			return fmt.Errorf("edit place: %w", err)
		}
		return s.audit(ctx, tx, r, "place_changed", "stock_place", x.ID, map[string]string{"name": x.Name, "active": strconv.FormatBool(x.Active)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type reorderBody struct {
	Levels []struct {
		ItemID uuid.UUID `json:"itemId"`
		Level  int64     `json:"level"`
	} `json:"levels"`
}

func (b *reorderBody) Validate(f validate.Fields) {
	if len(b.Levels) == 0 || len(b.Levels) > 500 {
		f.Add("levels", "Send 1 to 500 items.")
	}
	for _, l := range b.Levels {
		if l.Level < 0 || l.Level > 100000000 {
			f.Add("levels", "A reorder level is 0 to 10,00,00,000 base units.")
		}
	}
}

func (s *Service) handleReorder(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b reorderBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, "id", errNoPlace)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		l, err := s.place(ctx, q, id, "item:manage", true)
		if err != nil {
			return err
		}
		for _, x := range b.Levels {
			if _, err := Get(ctx, tx, x.ItemID); err != nil {
				return err
			}
			if x.Level == 0 {
				err = q.ClearReorder(ctx, inventorydb.ClearReorderParams{LocationID: l.ID, ItemID: x.ItemID})
			} else {
				err = q.SetReorder(ctx, inventorydb.SetReorderParams{LocationID: l.ID, ItemID: x.ItemID, ReorderLevel: x.Level})
			}
			if err != nil {
				return fmt.Errorf("reorder: %w", err)
			}
		}
		return s.audit(ctx, tx, r, "reorder_set", "stock_place", l.ID, map[string]string{"items": strconv.Itoa(len(b.Levels))})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type Limits struct {
	POLimitPaise     int64 `json:"poLimitPaise"`
	AdjustLimitPaise int64 `json:"adjustLimitPaise"`
}

func (b *Limits) Validate(f validate.Fields) {
	const most = 100000000000 // ₹100 crore
	if b.POLimitPaise < 0 || b.POLimitPaise > most {
		f.Add("poLimitPaise", "Enter ₹0 to ₹100 crore.")
	}
	if b.AdjustLimitPaise < 0 || b.AdjustLimitPaise > most {
		f.Add("adjustLimitPaise", "Enter ₹0 to ₹100 crore.")
	}
}

func limitsOf(ctx context.Context, q *inventorydb.Queries) (Limits, error) {
	l, err := q.Limits(ctx)
	if err != nil {
		return Limits{}, fmt.Errorf("limits: %w", err)
	}
	return Limits{l.PoLimitPaise, l.AdjustLimitPaise}, nil
}

func (s *Service) handleLimits(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var out Limits
	err := s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) (err error) {
		out, err = limitsOf(ctx, q)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"limits": out, "canEdit": hospitalauth.From(ctx).Can("settings:manage")})
	return nil
}

func (s *Service) handleSaveLimits(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b Limits
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if err := q.SaveLimits(ctx, inventorydb.SaveLimitsParams{PoLimitPaise: b.POLimitPaise, AdjustLimitPaise: b.AdjustLimitPaise, UpdatedAt: s.Now()}); err != nil {
			return fmt.Errorf("save limits: %w", err)
		}
		return s.audit(ctx, tx, r, "limits_changed", "inventory_settings", tenant.From(ctx).ID, map[string]string{
			"po": strconv.FormatInt(b.POLimitPaise, 10), "adjust": strconv.FormatInt(b.AdjustLimitPaise, 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// BatchStock is one batch on the shelf at a place.
type BatchStock struct {
	ID       uuid.UUID  `json:"id"`
	ItemID   uuid.UUID  `json:"itemId"`
	No       string     `json:"no"`
	Expiry   *time.Time `json:"expiry"`
	Expired  bool       `json:"expired"`
	Qty      int64      `json:"qty"`
	CostE4   int64      `json:"costE4"`
	MrpE4    int64      `json:"mrpE4"`
	Supplier string     `json:"supplier"`
}

type ItemStock struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`
	Generic      string     `json:"generic"`
	Manufacturer string     `json:"manufacturer"`
	Form         string     `json:"form"`
	Strength     string     `json:"strength"`
	Schedule     string     `json:"schedule"`
	BaseUnit     string     `json:"baseUnit"`
	BatchTracked bool       `json:"batchTracked"`
	GSTBp        int32      `json:"gstBp"`
	Units        []Unit     `json:"units"`
	Reorder      int64      `json:"reorder"`
	Qty          int64      `json:"qty"` // usable: not expired
	Expired      int64      `json:"expired"`
	LastSupplier *uuid.UUID `json:"lastSupplier"`
}

func (s *Service) handleStock(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := uuid.Parse(r.URL.Query().Get("place"))
	if err != nil {
		return errNoPlace
	}
	now := s.Now()
	var items []ItemStock
	var batches []BatchStock
	err = s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) error {
		l, err := s.place(ctx, q, id, "stock:view", false)
		if err != nil {
			return err
		}
		rows, err := q.StockItems(ctx, l.ID)
		if err != nil {
			return fmt.Errorf("items: %w", err)
		}
		bal, err := q.Balances(ctx, inventorydb.BalancesParams{LocationID: l.ID})
		if err != nil {
			return fmt.Errorf("balances: %w", err)
		}
		last, err := q.LastSuppliers(ctx)
		if err != nil {
			return fmt.Errorf("last suppliers: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, x := range rows {
			ids = append(ids, x.ID)
		}
		units, err := q.Units(ctx, ids)
		if err != nil {
			return fmt.Errorf("units: %w", err)
		}
		byItem := map[uuid.UUID]*ItemStock{}
		items = make([]ItemStock, 0, len(rows))
		for _, x := range rows {
			items = append(items, ItemStock{ID: x.ID, Code: x.Code, Name: x.Name, Kind: x.Kind, Generic: x.Generic, Manufacturer: x.Manufacturer,
				Form: x.Form, Strength: x.Strength, Schedule: x.Schedule, BaseUnit: x.BaseUnit, BatchTracked: x.BatchTracked, GSTBp: x.GstBp,
				Units: []Unit{}, Reorder: x.ReorderLevel})
		}
		for i := range items {
			byItem[items[i].ID] = &items[i]
		}
		for _, u := range units {
			if it := byItem[u.ItemID]; it != nil {
				it.Units = append(it.Units, Unit{u.Name, u.PerBase})
			}
		}
		for _, x := range last {
			if it := byItem[x.ItemID]; it != nil {
				it.LastSupplier = x.SupplierID
			}
		}
		batches = make([]BatchStock, 0, len(bal))
		for _, b := range bal {
			dead := Expired(b.Expiry, now)
			batches = append(batches, BatchStock{b.BatchID, b.ItemID, b.BatchNo, b.Expiry, dead, b.Qty, b.CostE4, b.MrpE4, b.Supplier})
			if it := byItem[b.ItemID]; it != nil {
				if dead {
					it.Expired += b.Qty
				} else {
					it.Qty += b.Qty
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"items": items, "batches": batches, "today": now.In(india).Format(time.DateOnly)})
	return nil
}

type LedgerRow struct {
	ID      uuid.UUID `json:"id"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	ItemID  uuid.UUID `json:"itemId"`
	Item    string    `json:"item"`
	Batch   string    `json:"batch"`
	Qty     int64     `json:"qty"`
	Balance int64     `json:"balance"`
	RefType string    `json:"refType"`
	RefID   uuid.UUID `json:"refId"`
	RefNo   string    `json:"refNo"`
	Note    string    `json:"note"`
	By      string    `json:"by"`
}

var moveKinds = []string{MoveReceive, MoveOpening, MoveTransferOut, MoveTransferIn, MoveAdjust, MoveCount, MoveWriteOff, MoveSupplierReturn,
	MoveSale, MoveSaleReturn, MoveUse, MoveUseReturn}

func (s *Service) handleLedger(w http.ResponseWriter, r *http.Request) error {
	ctx, v := r.Context(), r.URL.Query()
	id, err := uuid.Parse(v.Get("place"))
	if err != nil {
		return errNoPlace
	}
	kind := v.Get("kind")
	if kind != "" && !slices.Contains(moveKinds, kind) {
		return httpx.Invalid(validate.Fields{"kind": "Choose a movement from the list."})
	}
	var out []LedgerRow
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		l, err := s.place(ctx, q, id, "stock:view", false)
		if err != nil {
			return err
		}
		rows, err := q.Ledger(ctx, inventorydb.LedgerParams{LocationID: l.ID, Kind: kind, Q: needle(v.Get("q")), Lim: 300})
		if err != nil {
			return fmt.Errorf("ledger: %w", err)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, m := range rows {
			ids = append(ids, m.ByUser)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, ids)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		out = make([]LedgerRow, 0, len(rows))
		for _, m := range rows {
			out = append(out, LedgerRow{m.ID, m.At, m.Kind, m.ItemID, m.ItemName, m.BatchNo, m.Qty, m.BalanceAfter, m.RefType, m.RefID, m.RefNo, m.Note, names[m.ByUser]})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"moves": out})
	return nil
}

type PlaceValue struct {
	Place        Place `json:"place"`
	CostPaise    int64 `json:"costPaise"`
	MrpPaise     int64 `json:"mrpPaise"`
	ExpiredPaise int64 `json:"expiredPaise"`
	Items        int32 `json:"items"`
}

// handleValues: stock value per place the person may view, at cost and MRP.
func (s *Service) handleValues(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []PlaceValue{}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		ps, err := s.places(ctx, tx, q)
		if err != nil {
			return err
		}
		y, m, d := s.Now().In(india).Date()
		rows, err := q.Values(ctx, time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
		if err != nil {
			return fmt.Errorf("values: %w", err)
		}
		for _, p := range ps {
			if !slices.Contains(p.Can, "stock:view") {
				continue
			}
			v := PlaceValue{Place: p}
			if i := slices.IndexFunc(rows, func(x inventorydb.ValuesRow) bool { return x.LocationID == p.ID }); i >= 0 {
				v.CostPaise, v.MrpPaise, v.ExpiredPaise, v.Items = paiseOf(rows[i].CostE4), paiseOf(rows[i].MrpE4), paiseOf(rows[i].ExpiredE4), rows[i].Items
			}
			if p.Active || v.CostPaise+v.ExpiredPaise > 0 {
				out = append(out, v)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"values": out})
	return nil
}

type recallBatch struct {
	ID       uuid.UUID  `json:"id"`
	Item     string     `json:"item"`
	No       string     `json:"no"`
	Expiry   *time.Time `json:"expiry"`
	Supplier string     `json:"supplier"`
	Received int64      `json:"received"`
}

type recallPlace struct {
	BatchID uuid.UUID `json:"batchId"`
	Place   string    `json:"place"`
	Qty     int64     `json:"qty"`
}

type recallPatient struct {
	BatchID uuid.UUID `json:"batchId"`
	Patient uuid.UUID `json:"patientId"`
	Name    string    `json:"name"`
	MRN     string    `json:"mrn"`
	Qty     int64     `json:"qty"`
	At      time.Time `json:"at"`
	RefNo   string    `json:"refNo"`
}

var batchPattern = strings.NewReplacer(" ", "")

// handleRecall: where a batch is now, in transit included, and which patients received it.
// Patients' names are shown only to someone who may read patients.
func (s *Service) handleRecall(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	no := strings.ToUpper(batchPattern.Replace(strings.TrimSpace(r.URL.Query().Get("batch"))))
	if !batchNoPattern.MatchString(no) || no == "" {
		return httpx.Invalid(validate.Fields{"batch": "Enter the batch number as printed on the pack."})
	}
	batches, places, people := []recallBatch{}, []recallPlace{}, []recallPatient{}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.BatchesByNo(ctx, no)
		if err != nil {
			return fmt.Errorf("batches: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, b := range rows {
			ids = append(ids, b.ID)
			batches = append(batches, recallBatch{b.ID, b.ItemName, b.BatchNo, b.Expiry, b.Supplier, b.Qty})
		}
		ps, err := s.places(ctx, tx, q)
		if err != nil {
			return err
		}
		name := func(id uuid.UUID) string {
			if i := slices.IndexFunc(ps, func(x Place) bool { return x.ID == id }); i >= 0 {
				return ps[i].Name
			}
			return ""
		}
		where, err := q.WhereBatches(ctx, ids)
		if err != nil {
			return fmt.Errorf("where: %w", err)
		}
		for _, x := range where {
			places = append(places, recallPlace{x.BatchID, name(x.LocationID), x.Qty})
		}
		moving, err := q.InTransit(ctx, ids)
		if err != nil {
			return fmt.Errorf("in transit: %w", err)
		}
		for _, x := range moving {
			places = append(places, recallPlace{x.BatchID, "→ " + name(x.ToID) + " (" + x.Number + ")", x.Sent})
		}
		got, err := q.PatientsOfBatches(ctx, ids)
		if err != nil {
			return fmt.Errorf("patients: %w", err)
		}
		see := p.Can("patient:read")
		for _, x := range got {
			out := recallPatient{BatchID: x.BatchID, Patient: *x.PatientID, Qty: x.Qty, At: x.At, RefNo: x.RefNo}
			if see {
				pt, err := patients.Get(ctx, tx, *x.PatientID, s.Now())
				if err != nil {
					return err
				}
				out.Name, out.MRN = pt.Name, pt.MRN
			}
			people = append(people, out)
		}
		return s.audit(ctx, tx, r, "recall_searched", "stock_batch", rows[0].ID, map[string]string{"batch": no, "patients": strconv.Itoa(len(people))})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"batches": batches, "places": places, "patients": people})
	return nil
}
