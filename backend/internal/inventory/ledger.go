package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
)

var india = time.FixedZone("IST", 5*3600+1800)

var (
	ErrShort   = &httpx.Error{Status: http.StatusConflict, Code: "not_enough_stock", Message: "There isn't enough of this batch in stock. Reload and try again."}
	ErrExpired = &httpx.Error{Status: http.StatusConflict, Code: "expired", Message: "This batch has expired. It can only be returned to the supplier or written off."}
	errMove    = errors.New("inventory: bad movement")
)

// Kinds of ledger row. Only write_off, supplier_return and count may take stock out of an expired batch.
const (
	MoveReceive        = "receive"
	MoveOpening        = "opening"
	MoveTransferOut    = "transfer_out"
	MoveTransferIn     = "transfer_in"
	MoveAdjust         = "adjust"
	MoveCount          = "count"
	MoveWriteOff       = "write_off"
	MoveSupplierReturn = "supplier_return"
)

var expiredMayLeave = []string{MoveWriteOff, MoveSupplierReturn, MoveCount}

// Move is one ledger row: Qty base units into (positive) or out of (negative) one batch at one place.
type Move struct {
	Location, Batch, Item uuid.UUID
	Qty                   int64
	Kind                  string
	RefType               string
	RefID                 uuid.UUID
	RefNo, Note           string
	Patient               *uuid.UUID
	By                    uuid.UUID
	At                    time.Time
}

// Expired: the batch's last good day was before today in India.
func Expired(expiry *time.Time, now time.Time) bool {
	if expiry == nil {
		return false
	}
	y, m, d := now.In(india).Date()
	return expiry.Before(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
}

// Apply writes m to the ledger and the cached balance in the caller's transaction. Taking more than
// the batch holds fails with ErrShort; the balance row lock makes concurrent takes wait their turn.
func Apply(ctx context.Context, tx pgx.Tx, m Move) (int64, error) {
	if m.Qty == 0 || m.At.IsZero() || m.By == uuid.Nil {
		return 0, errMove
	}
	q := inventorydb.New(tx)
	if m.Qty < 0 && !slices.Contains(expiredMayLeave, m.Kind) {
		b, err := q.Batch(ctx, m.Batch)
		if err != nil {
			return 0, fmt.Errorf("batch: %w", err)
		}
		if Expired(b.Expiry, m.At) {
			return 0, ErrExpired
		}
	}
	// A savepoint: a refused take must leave the caller's transaction usable.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("savepoint: %w", err)
	}
	var bal int64
	if m.Qty > 0 {
		bal, err = inventorydb.New(sp).AddToBalance(ctx, inventorydb.AddToBalanceParams{LocationID: m.Location, BatchID: m.Batch, ItemID: m.Item, Qty: m.Qty})
	} else {
		var got []int64
		got, err = inventorydb.New(sp).TakeFromBalance(ctx, inventorydb.TakeFromBalanceParams{Qty: m.Qty, LocationID: m.Location, BatchID: m.Batch})
		if err == nil && len(got) == 0 {
			_ = sp.Rollback(ctx)
			return 0, ErrShort
		}
		if err == nil {
			bal = got[0]
		}
	}
	if err != nil {
		_ = sp.Rollback(ctx)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23514" {
			return 0, ErrShort
		}
		return 0, fmt.Errorf("balance: %w", err)
	}
	if err := sp.Commit(ctx); err != nil {
		return 0, fmt.Errorf("release savepoint: %w", err)
	}
	if err := q.AddMovement(ctx, inventorydb.AddMovementParams{At: m.At, LocationID: m.Location, BatchID: m.Batch, ItemID: m.Item, Qty: m.Qty,
		BalanceAfter: bal, Kind: m.Kind, RefType: m.RefType, RefID: m.RefID, RefNo: m.RefNo, Note: m.Note, PatientID: m.Patient, ByUser: m.By}); err != nil {
		return 0, fmt.Errorf("ledger: %w", err)
	}
	return bal, nil
}

// Portion is part of a take from one batch.
type Portion struct {
	Batch  uuid.UUID
	Qty    int64
	Expiry *time.Time
}

// FEFO plans taking qty of an item from a place: earliest expiry first, never an expired batch.
// Short when the usable stock is less than qty.
func FEFO(ctx context.Context, tx pgx.Tx, location, item uuid.UUID, qty int64, now time.Time) ([]Portion, error) {
	rows, err := inventorydb.New(tx).Balances(ctx, inventorydb.BalancesParams{LocationID: location, ItemID: item})
	if err != nil {
		return nil, fmt.Errorf("balances: %w", err)
	}
	var out []Portion
	for _, r := range rows {
		if qty == 0 {
			break
		}
		if Expired(r.Expiry, now) {
			continue
		}
		n := min(qty, r.Qty)
		out = append(out, Portion{r.BatchID, n, r.Expiry})
		qty -= n
	}
	if qty > 0 {
		return nil, ErrShort
	}
	return out, nil
}

// e4 money is 1/100 paise; reports round to the nearest paisa.
func paiseOf(e4 int64) int64 {
	if e4 < 0 {
		return -paiseOf(-e4)
	}
	return (e4 + 50) / 100
}

func (s *Service) nextNo(ctx context.Context, q *inventorydb.Queries, kind string) (string, error) {
	n, err := q.NextNo(ctx, kind)
	if err != nil {
		return "", fmt.Errorf("next %s: %w", kind, err)
	}
	return fmt.Sprintf("%s-%06d", kind, n), nil
}
