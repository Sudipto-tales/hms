package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/inventory/inventorydb"
)

// Kinds the pharmacy (step 20) writes.
const (
	MoveSale       = "sale"
	MoveSaleReturn = "sale_return"
)

var ErrNoPlace = errors.New("no such stock place")

// StockPlace is a stock place as other modules see it.
type StockPlace struct {
	ID       uuid.UUID
	BranchID uuid.UUID
	Name     string
	Kind     string
	Active   bool
}

func PlaceOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) (StockPlace, error) {
	l, err := inventorydb.New(tx).Location(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return StockPlace{}, ErrNoPlace
	}
	if err != nil {
		return StockPlace{}, fmt.Errorf("place: %w", err)
	}
	return StockPlace{l.ID, l.BranchID, l.Name, l.Kind, l.Active}, nil
}

// BatchInfo is one batch: number, expiry and price per base unit (1/100 paise).
type BatchInfo struct {
	ID, ItemID uuid.UUID
	No         string
	Expiry     *time.Time
	MrpE4      int64
	CostE4     int64
}

func BatchOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BatchInfo, error) {
	b, err := inventorydb.New(tx).Batch(ctx, id)
	if err != nil {
		return BatchInfo{}, fmt.Errorf("batch: %w", err)
	}
	return BatchInfo{b.ID, b.ItemID, b.BatchNo, b.Expiry, b.MrpE4, b.CostE4}, nil
}

// ShelfBatch is a usable batch at a place.
type ShelfBatch struct {
	ID     uuid.UUID  `json:"id"`
	No     string     `json:"no"`
	Expiry *time.Time `json:"expiry"`
	Qty    int64      `json:"qty"`
	MrpE4  int64      `json:"mrpE4"`
}

// ShelfItem is an item with its usable (not expired) batches at one place, earliest expiry first.
type ShelfItem struct {
	Item
	Qty     int64        `json:"qty"`
	Batches []ShelfBatch `json:"batches"`
}

// Shelf finds active items by name, salt, code or barcode, with what a place can sell of each.
func Shelf(ctx context.Context, tx pgx.Tx, place uuid.UUID, q string, limit int32, now time.Time) ([]ShelfItem, error) {
	db := inventorydb.New(tx)
	var rows []inventorydb.Item
	if q != "" {
		if x, err := db.ItemByBarcode(ctx, &q); err == nil {
			rows = []inventorydb.Item{x}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("barcode: %w", err)
		}
	}
	if rows == nil {
		var err error
		if rows, err = db.List(ctx, inventorydb.ListParams{Q: needle(q), Status: "active", Lim: limit}); err != nil {
			return nil, fmt.Errorf("items: %w", err)
		}
	}
	items, err := withUnits(ctx, db, rows)
	if err != nil {
		return nil, err
	}
	return onShelf(ctx, db, place, items, now)
}

// ShelfOf is Shelf for known items (a prescription's lines).
func ShelfOf(ctx context.Context, tx pgx.Tx, place uuid.UUID, ids []uuid.UUID, now time.Time) ([]ShelfItem, error) {
	db := inventorydb.New(tx)
	var items []Item
	for _, id := range ids {
		it, err := Get(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return onShelf(ctx, db, place, items, now)
}

func onShelf(ctx context.Context, db *inventorydb.Queries, place uuid.UUID, items []Item, now time.Time) ([]ShelfItem, error) {
	ids := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	bs, err := db.BalancesOfItems(ctx, inventorydb.BalancesOfItemsParams{LocationID: place, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("balances: %w", err)
	}
	out := make([]ShelfItem, 0, len(items))
	for _, it := range items {
		s := ShelfItem{Item: it, Batches: []ShelfBatch{}}
		for _, b := range bs {
			if b.ItemID == it.ID && !Expired(b.Expiry, now) {
				s.Batches = append(s.Batches, ShelfBatch{b.BatchID, b.BatchNo, b.Expiry, b.Qty, b.MrpE4})
				s.Qty += b.Qty
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// Places lists every stock place, active or not.
func Places(ctx context.Context, tx pgx.Tx) ([]StockPlace, error) {
	rows, err := inventorydb.New(tx).Locations(ctx)
	if err != nil {
		return nil, fmt.Errorf("places: %w", err)
	}
	out := make([]StockPlace, 0, len(rows))
	for _, l := range rows {
		out = append(out, StockPlace{l.ID, l.BranchID, l.Name, l.Kind, l.Active})
	}
	return out, nil
}

// WorthAt is what the stock at a branch cost, before GST, and how many items it is.
func WorthAt(ctx context.Context, tx pgx.Tx, branch uuid.UUID) (paise, items int64, err error) {
	r, err := inventorydb.New(tx).WorthAt(ctx, branch)
	if err != nil {
		return 0, 0, fmt.Errorf("stock worth: %w", err)
	}
	return r.Paise, r.Items, nil
}
