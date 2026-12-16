package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/validate"
)

// Kinds department use (step 21b) writes.
const (
	MoveUse       = "use"
	MoveUseReturn = "use_return"
)

// Shipment is stock to send from one place to another. The caller has checked who may send it.
type Shipment struct {
	From, To uuid.UUID
	Note     string
	Lines    []BatchQty
	By       uuid.UUID
	At       time.Time
	Key      *uuid.UUID
}

type Sent struct {
	ID uuid.UUID
	No string
}

// Send takes the lines out of From and opens a transfer that To receives with Take.
func Send(ctx context.Context, tx pgx.Tx, x Shipment) (Sent, error) {
	q := inventorydb.New(tx)
	var to inventorydb.StockLocation
	for _, id := range []uuid.UUID{x.From, x.To} {
		l, err := q.Location(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return Sent{}, errNoPlace
		} else if err != nil {
			return Sent{}, fmt.Errorf("place: %w", err)
		}
		if !l.Active {
			return Sent{}, errPlaceClosed
		}
		to = l
	}
	no, err := nextNo(ctx, q, "TRF")
	if err != nil {
		return Sent{}, err
	}
	made, err := q.AddTransfer(ctx, inventorydb.AddTransferParams{Number: no, FromID: x.From, ToID: x.To, Note: x.Note, SentBy: x.By, SentAt: x.At, ClientKey: x.Key})
	if uniqueOn(err, "stock_transfers_tenant_id_client_key_key") {
		return Sent{}, errAlreadySent
	} else if err != nil {
		return Sent{}, fmt.Errorf("add transfer: %w", err)
	}
	for _, l := range x.Lines {
		bal, err := balanceOf(ctx, q, x.From, l.BatchID)
		if err != nil {
			return Sent{}, err
		}
		if _, err := Apply(ctx, tx, Move{Location: x.From, Batch: l.BatchID, Item: bal.ItemID, Qty: -l.Qty, Kind: MoveTransferOut, RefType: "transfer",
			RefID: made.ID, RefNo: no, Note: "To " + to.Name, By: x.By, At: x.At}); err != nil {
			return Sent{}, err
		}
		if err := q.AddTransferLine(ctx, inventorydb.AddTransferLineParams{TransferID: made.ID, BatchID: l.BatchID, ItemID: bal.ItemID, Sent: l.Qty}); err != nil {
			return Sent{}, fmt.Errorf("transfer line: %w", err)
		}
	}
	return Sent{made.ID, no}, nil
}

// Take receives a transfer at its destination; what didn't arrive is recorded on the line as a
// shortage and returned. The caller has checked who may receive it.
func Take(ctx context.Context, tx pgx.Tx, id uuid.UUID, got []TakeLine, note string, by uuid.UUID, at time.Time) (int64, error) {
	q := inventorydb.New(tx)
	t, err := q.LockTransfer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errNoTransfer
	} else if err != nil {
		return 0, fmt.Errorf("transfer: %w", err)
	}
	if t.Status != "sent" {
		return 0, errTransferIn
	}
	lines, err := q.TransferLines(ctx, []uuid.UUID{t.ID})
	if err != nil {
		return 0, fmt.Errorf("lines: %w", err)
	}
	if len(lines) != len(got) {
		return 0, httpx.Invalid(validate.Fields{"lines": "Enter what arrived for every line."})
	}
	short := int64(0)
	for _, l := range lines {
		i := slices.IndexFunc(got, func(x TakeLine) bool { return x.BatchID == l.BatchID })
		if i < 0 {
			return 0, httpx.Invalid(validate.Fields{"lines": "Enter what arrived for every line."})
		}
		n := got[i].Received
		if n > l.Sent {
			return 0, httpx.Invalid(validate.Fields{"lines." + strconv.Itoa(i) + ".received": "More than was sent. Record the extra as an adjustment."})
		}
		short += l.Sent - n
		if err := q.ReceiveTransferLine(ctx, inventorydb.ReceiveTransferLineParams{TransferID: t.ID, BatchID: l.BatchID, Received: &n}); err != nil {
			return 0, fmt.Errorf("receive line: %w", err)
		}
		if n > 0 {
			if _, err := Apply(ctx, tx, Move{Location: t.ToID, Batch: l.BatchID, Item: l.ItemID, Qty: n, Kind: MoveTransferIn, RefType: "transfer",
				RefID: t.ID, RefNo: t.Number, Note: note, By: by, At: at}); err != nil {
				return 0, err
			}
		}
	}
	if short > 0 && note == "" {
		return 0, httpx.Invalid(validate.Fields{"note": "Some of it didn't arrive: say what happened."})
	}
	if _, err := q.MarkReceived(ctx, inventorydb.MarkReceivedParams{ID: t.ID, ReceivedBy: &by, ReceivedAt: &at}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, errTransferIn
		}
		return 0, fmt.Errorf("mark received: %w", err)
	}
	return short, nil
}

// TransfersOf reads transfers with their lines, for a module that sent them. People stay empty.
func TransfersOf(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]Transfer, error) {
	q := inventorydb.New(tx)
	rows, err := q.TransfersByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("transfers: %w", err)
	}
	lines, err := q.TransferLines(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("lines: %w", err)
	}
	out := make([]Transfer, 0, len(rows))
	for _, t := range rows {
		x := Transfer{ID: t.ID, Number: t.Number, FromID: t.FromID, ToID: t.ToID, Status: t.Status, Note: t.Note, SentAt: t.SentAt, ReceivedAt: t.ReceivedAt, Lines: []TransferLine{}}
		for _, l := range lines {
			if l.TransferID == t.ID {
				x.Lines = append(x.Lines, TransferLine{l.BatchID, l.ItemID, l.ItemName, l.BatchNo, l.Expiry, l.Sent, l.Received, l.CostE4})
			}
		}
		out = append(out, x)
	}
	return out, nil
}
