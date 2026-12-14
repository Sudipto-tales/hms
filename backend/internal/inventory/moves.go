package inventory

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/validate"
)

var (
	AdjustReasons   = []string{"Damaged / broken", "Leaked / spoiled", "Found during cleanup", "Wrong count earlier", "Sample given to doctor", "Other"}
	WriteOffReasons = []string{"Expired", "Damaged / broken", "Leaked / spoiled", "Recalled by maker", "Other"}

	errSamePlace   = &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "same_place", Message: "Pick two different places."}
	errNoTransfer  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This transfer isn't in your list."}
	errTransferIn  = &httpx.Error{Status: http.StatusConflict, Code: "already_received", Message: "This transfer was already received. Reload the list."}
	errNoAdjust    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This adjustment isn't in your list."}
	errDecided     = &httpx.Error{Status: http.StatusConflict, Code: "already_decided", Message: "Someone already decided this. Reload the list."}
	errOwnApproval = &httpx.Error{Status: http.StatusForbidden, Code: "own_request", Message: "Someone else must approve what you entered."}
	errNotExpired  = &httpx.Error{Status: http.StatusConflict, Code: "not_expired", Message: "Only an expired batch can be written off as expired."}
)

func (s *Service) moveRoutes(in *access.Router) {
	view := access.Can("stock:view")
	in.Handle(http.MethodPost, "/stock/grns", access.Can("stock:receive"), s.handleReceive)
	in.Handle(http.MethodGet, "/stock/grns", view, s.handleGRNs)
	in.Handle(http.MethodGet, "/stock/grns/{id}", view, s.handleGRN)
	in.Handle(http.MethodPost, "/stock/transfers", access.Can("stock:transfer"), s.handleSend)
	in.Handle(http.MethodGet, "/stock/transfers", view, s.handleTransfers)
	in.Handle(http.MethodPost, "/stock/transfers/{id}/receive", access.Can("stock:receive"), s.handleTake)
	in.Handle(http.MethodPost, "/stock/adjustments", access.Can("stock:adjust"), s.handleAdjust)
	in.Handle(http.MethodGet, "/stock/adjustments", view, s.handleAdjustments)
	in.Handle(http.MethodPost, "/stock/adjustments/{id}/approve", access.Can("stock:approve"), s.handleApprove)
	in.Handle(http.MethodPost, "/stock/adjustments/{id}/reject", access.Can("stock:approve"), s.handleReject)
	in.Handle(http.MethodPost, "/stock/returns", access.Can("stock:adjust"), s.handleReturn)
}

type batchQty struct {
	BatchID uuid.UUID `json:"batchId"`
	Qty     int64     `json:"qty"`
}

// balanceOf reads one batch's stock at a place; errNoBatch when it was never there.
func balanceOf(ctx context.Context, q *inventorydb.Queries, place, batch uuid.UUID) (inventorydb.BalancesRow, error) {
	rows, err := q.Balance(ctx, inventorydb.BalanceParams{LocationID: place, BatchID: batch})
	if err != nil {
		return inventorydb.BalancesRow{}, fmt.Errorf("balance: %w", err)
	}
	if len(rows) == 0 {
		return inventorydb.BalancesRow{}, errNoBatch
	}
	r := rows[0]
	return inventorydb.BalancesRow{LocationID: r.LocationID, BatchID: r.BatchID, ItemID: r.ItemID, Qty: r.Qty, BatchNo: r.BatchNo, Expiry: r.Expiry,
		CostE4: r.CostE4, MrpE4: r.MrpE4, SupplierID: r.SupplierID, CreatedAt: r.CreatedAt}, nil
}

func checkLines(f validate.Fields, lines []batchQty, signed bool) {
	if len(lines) == 0 || len(lines) > maxLines {
		f.Add("lines", fmt.Sprintf("Add 1 to %d lines.", maxLines))
	}
	for i, l := range lines {
		at := "lines." + strconv.Itoa(i) + ".qty"
		switch {
		case l.BatchID == uuid.Nil:
			f.Add("lines."+strconv.Itoa(i)+".batchId", "Choose the batch.")
		case l.Qty == 0 || !signed && l.Qty < 0 || l.Qty > 100000000 || l.Qty < -100000000:
			f.Add(at, "Enter a quantity above zero.")
		}
		for j := range i {
			if lines[j].BatchID == l.BatchID {
				f.Add("lines."+strconv.Itoa(i)+".batchId", "This batch is listed twice.")
			}
		}
	}
}

type sendBody struct {
	Key    string     `json:"key"`
	FromID uuid.UUID  `json:"fromId"`
	ToID   uuid.UUID  `json:"toId"`
	Note   string     `json:"note"`
	Lines  []batchQty `json:"lines"`

	key *uuid.UUID
}

func (b *sendBody) Validate(f validate.Fields) {
	b.key = clientKey(f, b.Key)
	if b.FromID == uuid.Nil || b.ToID == uuid.Nil {
		f.Add("toId", "Choose both places.")
	}
	f.Note("note", &b.Note, 300)
	checkLines(f, b.Lines, false)
}

func (s *Service) handleSend(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b sendBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if b.FromID == b.ToID {
		return errSamePlace
	}
	now := s.Now()
	status := http.StatusCreated
	var made inventorydb.StockTransfer
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.TransferByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		from, err := s.place(ctx, q, b.FromID, "stock:transfer", true)
		if err != nil {
			return err
		}
		to, err := q.Location(ctx, b.ToID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPlace
		} else if err != nil {
			return fmt.Errorf("place: %w", err)
		}
		if !to.Active {
			return errPlaceClosed
		}
		no, err := s.nextNo(ctx, q, "TRF")
		if err != nil {
			return err
		}
		made, err = q.AddTransfer(ctx, inventorydb.AddTransferParams{Number: no, FromID: from.ID, ToID: to.ID, Note: b.Note, SentBy: p.User.ID, SentAt: now, ClientKey: b.key})
		if uniqueOn(err, "stock_transfers_tenant_id_client_key_key") {
			return errAlreadySent
		} else if err != nil {
			return fmt.Errorf("add transfer: %w", err)
		}
		for _, l := range b.Lines {
			bal, err := balanceOf(ctx, q, from.ID, l.BatchID)
			if err != nil {
				return err
			}
			if _, err := Apply(ctx, tx, Move{Location: from.ID, Batch: l.BatchID, Item: bal.ItemID, Qty: -l.Qty, Kind: MoveTransferOut, RefType: "transfer",
				RefID: made.ID, RefNo: no, Note: "To " + to.Name, By: p.User.ID, At: now}); err != nil {
				return err
			}
			if err := q.AddTransferLine(ctx, inventorydb.AddTransferLineParams{TransferID: made.ID, BatchID: l.BatchID, ItemID: bal.ItemID, Sent: l.Qty}); err != nil {
				return fmt.Errorf("transfer line: %w", err)
			}
		}
		return s.audit(ctx, tx, r, "transfer_sent", "stock_transfer", made.ID, map[string]string{"number": no, "lines": strconv.Itoa(len(b.Lines))})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

type takeLine struct {
	BatchID  uuid.UUID `json:"batchId"`
	Received int64     `json:"received"`
}

type takeBody struct {
	Lines []takeLine `json:"lines"`
	Note  string     `json:"note"`
}

func (b *takeBody) Validate(f validate.Fields) {
	if len(b.Lines) == 0 || len(b.Lines) > maxLines {
		f.Add("lines", "Enter what arrived for every line.")
	}
	for i, l := range b.Lines {
		if l.Received < 0 {
			f.Add("lines."+strconv.Itoa(i)+".received", "Enter 0 or more.")
		}
	}
	f.Note("note", &b.Note, 300)
}

// handleTake receives a transfer at its destination. What didn't arrive is recorded on the line as a shortage.
func (s *Service) handleTake(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b takeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, "id", errNoTransfer)
	if err != nil {
		return err
	}
	now := s.Now()
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		t, err := q.LockTransfer(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoTransfer
		} else if err != nil {
			return fmt.Errorf("transfer: %w", err)
		}
		to, err := s.place(ctx, q, t.ToID, "stock:receive", false)
		if err != nil {
			return err
		}
		if t.Status != "sent" {
			return errTransferIn
		}
		lines, err := q.TransferLines(ctx, []uuid.UUID{t.ID})
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		if len(lines) != len(b.Lines) {
			return httpx.Invalid(validate.Fields{"lines": "Enter what arrived for every line."})
		}
		short := int64(0)
		for _, l := range lines {
			i := slices.IndexFunc(b.Lines, func(x takeLine) bool { return x.BatchID == l.BatchID })
			if i < 0 {
				return httpx.Invalid(validate.Fields{"lines": "Enter what arrived for every line."})
			}
			got := b.Lines[i].Received
			if got > l.Sent {
				return httpx.Invalid(validate.Fields{"lines." + strconv.Itoa(i) + ".received": "More than was sent. Record the extra as an adjustment."})
			}
			short += l.Sent - got
			if err := q.ReceiveTransferLine(ctx, inventorydb.ReceiveTransferLineParams{TransferID: t.ID, BatchID: l.BatchID, Received: &got}); err != nil {
				return fmt.Errorf("receive line: %w", err)
			}
			if got > 0 {
				if _, err := Apply(ctx, tx, Move{Location: to.ID, Batch: l.BatchID, Item: l.ItemID, Qty: got, Kind: MoveTransferIn, RefType: "transfer",
					RefID: t.ID, RefNo: t.Number, Note: b.Note, By: p.User.ID, At: now}); err != nil {
					return err
				}
			}
		}
		if short > 0 && b.Note == "" {
			return httpx.Invalid(validate.Fields{"note": "Some of it didn't arrive: say what happened."})
		}
		if _, err := q.MarkReceived(ctx, inventorydb.MarkReceivedParams{ID: t.ID, ReceivedBy: &p.User.ID, ReceivedAt: &now}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errTransferIn
			}
			return fmt.Errorf("mark received: %w", err)
		}
		return s.audit(ctx, tx, r, "transfer_received", "stock_transfer", t.ID, map[string]string{"number": t.Number, "short": strconv.FormatInt(short, 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type TransferLine struct {
	BatchID  uuid.UUID  `json:"batchId"`
	ItemID   uuid.UUID  `json:"itemId"`
	Item     string     `json:"item"`
	BatchNo  string     `json:"batchNo"`
	Expiry   *time.Time `json:"expiry"`
	Sent     int64      `json:"sent"`
	Received *int64     `json:"received"`
	CostE4   int64      `json:"costE4"`
}

type Transfer struct {
	ID         uuid.UUID      `json:"id"`
	Number     string         `json:"number"`
	FromID     uuid.UUID      `json:"fromId"`
	ToID       uuid.UUID      `json:"toId"`
	Status     string         `json:"status"`
	Note       string         `json:"note"`
	SentBy     string         `json:"sentBy"`
	SentAt     time.Time      `json:"sentAt"`
	ReceivedBy string         `json:"receivedBy"`
	ReceivedAt *time.Time     `json:"receivedAt"`
	Lines      []TransferLine `json:"lines"`
}

func (s *Service) handleTransfers(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := uuid.Parse(r.URL.Query().Get("place"))
	if err != nil {
		return errNoPlace
	}
	out := []Transfer{}
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		l, err := s.place(ctx, q, id, "stock:view", false)
		if err != nil {
			return err
		}
		rows, err := q.Transfers(ctx, inventorydb.TransfersParams{LocationID: l.ID, Lim: 100})
		if err != nil {
			return fmt.Errorf("transfers: %w", err)
		}
		ids, people := make([]uuid.UUID, 0, len(rows)), []uuid.UUID{}
		for _, t := range rows {
			ids, people = append(ids, t.ID), append(people, t.SentBy)
			if t.ReceivedBy != nil {
				people = append(people, *t.ReceivedBy)
			}
		}
		lines, err := q.TransferLines(ctx, ids)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		for _, t := range rows {
			x := Transfer{ID: t.ID, Number: t.Number, FromID: t.FromID, ToID: t.ToID, Status: t.Status, Note: t.Note, SentBy: names[t.SentBy], SentAt: t.SentAt,
				ReceivedAt: t.ReceivedAt, Lines: []TransferLine{}}
			if t.ReceivedBy != nil {
				x.ReceivedBy = names[*t.ReceivedBy]
			}
			for _, l := range lines {
				if l.TransferID == t.ID {
					x.Lines = append(x.Lines, TransferLine{l.BatchID, l.ItemID, l.ItemName, l.BatchNo, l.Expiry, l.Sent, l.Received, l.CostE4})
				}
			}
			out = append(out, x)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"transfers": out})
	return nil
}

type adjustLine struct {
	BatchID uuid.UUID `json:"batchId"`
	Qty     int64     `json:"qty"`     // adjust: the change, + or -; write-off: how many leave
	Counted *int64    `json:"counted"` // count: what is on the shelf
}

type adjustBody struct {
	Key     string       `json:"key"`
	PlaceID uuid.UUID    `json:"placeId"`
	Kind    string       `json:"kind"`
	Reason  string       `json:"reason"`
	Note    string       `json:"note"`
	Lines   []adjustLine `json:"lines"`

	key *uuid.UUID
}

func (b *adjustBody) Validate(f validate.Fields) {
	b.key = clientKey(f, b.Key)
	if b.PlaceID == uuid.Nil {
		f.Add("placeId", "Choose the place.")
	}
	f.Note("note", &b.Note, 300)
	switch b.Kind {
	case "adjust":
		f.OneOf("reason", &b.Reason, AdjustReasons...)
		if b.Note == "" {
			f.Add("note", "Say what happened.")
		}
	case "write_off":
		f.OneOf("reason", &b.Reason, WriteOffReasons...)
	case "count":
		b.Reason = "Stock count"
	default:
		f.Add("kind", "Choose adjustment, write-off or count.")
	}
	if len(b.Lines) == 0 || len(b.Lines) > 1000 {
		f.Add("lines", "Add 1 to 1,000 lines.")
	}
	for i, l := range b.Lines {
		at := "lines." + strconv.Itoa(i) + "."
		switch {
		case l.BatchID == uuid.Nil:
			f.Add(at+"batchId", "Choose the batch.")
		case b.Kind == "count" && (l.Counted == nil || *l.Counted < 0 || *l.Counted > 100000000):
			f.Add(at+"counted", "Enter what you counted, 0 or more.")
		case b.Kind == "adjust" && (l.Qty == 0 || l.Qty > 100000000 || l.Qty < -100000000):
			f.Add(at+"qty", "Enter the change, not zero.")
		case b.Kind == "write_off" && (l.Qty <= 0 || l.Qty > 100000000):
			f.Add(at+"qty", "Enter a quantity above zero.")
		}
		for j := range i {
			if b.Lines[j].BatchID == l.BatchID {
				f.Add(at+"batchId", "This batch is listed twice.")
			}
		}
	}
}

var adjustMove = map[string]string{"adjust": MoveAdjust, "write_off": MoveWriteOff, "count": MoveCount}

// post writes an adjustment's lines to the ledger.
func (s *Service) post(ctx context.Context, tx pgx.Tx, a inventorydb.StockAdjustment, lines []inventorydb.AdjustmentLinesRow, by uuid.UUID, now time.Time) error {
	for _, l := range lines {
		if l.Qty == 0 {
			continue
		}
		note := a.Reason
		if a.Note != "" {
			note += " — " + a.Note
		}
		if a.Kind == "count" {
			note = fmt.Sprintf("Counted %d, system %d", l.SystemQty+l.Qty, l.SystemQty)
		}
		if _, err := Apply(ctx, tx, Move{Location: a.LocationID, Batch: l.BatchID, Item: l.ItemID, Qty: l.Qty, Kind: adjustMove[a.Kind], RefType: "adjustment",
			RefID: a.ID, RefNo: a.Number, Note: truncate(note, 300), By: by, At: now}); err != nil {
			return err
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *Service) handleAdjust(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b adjustBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	status := http.StatusCreated
	var made inventorydb.StockAdjustment
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.AdjustmentByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		l, err := s.place(ctx, q, b.PlaceID, "stock:adjust", true)
		if err != nil {
			return err
		}
		limits, err := limitsOf(ctx, q)
		if err != nil {
			return err
		}
		type row struct {
			bal   inventorydb.BalancesRow
			delta int64
		}
		rows := make([]row, 0, len(b.Lines))
		var net, gross int64
		for i, x := range b.Lines {
			bal, err := balanceOf(ctx, q, l.ID, x.BatchID)
			if err != nil {
				return err
			}
			delta := x.Qty
			switch b.Kind {
			case "write_off":
				delta = -x.Qty
				if b.Reason == "Expired" && !Expired(bal.Expiry, now) {
					return errNotExpired
				}
			case "count":
				delta = *x.Counted - bal.Qty
			}
			if bal.Qty+delta < 0 {
				return httpx.Invalid(validate.Fields{"lines." + strconv.Itoa(i) + ".qty": fmt.Sprintf("Batch %s has only %d here.", bal.BatchNo, bal.Qty)})
			}
			if delta < 0 && b.Kind == "adjust" && Expired(bal.Expiry, now) {
				return ErrExpired
			}
			rows = append(rows, row{bal, delta})
			net += delta * bal.CostE4
			gross += max(delta, -delta) * bal.CostE4
		}
		no, err := s.nextNo(ctx, q, "ADJ")
		if err != nil {
			return err
		}
		made, err = q.AddAdjustment(ctx, inventorydb.AddAdjustmentParams{Number: no, LocationID: l.ID, Kind: b.Kind, Reason: b.Reason, Note: b.Note,
			ValueE4: net, CreatedBy: p.User.ID, CreatedAt: now, ClientKey: b.key})
		if uniqueOn(err, "stock_adjustments_tenant_id_client_key_key") {
			return errAlreadySent
		} else if err != nil {
			return fmt.Errorf("add adjustment: %w", err)
		}
		for _, x := range rows {
			if err := q.AddAdjustmentLine(ctx, inventorydb.AddAdjustmentLineParams{AdjustmentID: made.ID, BatchID: x.bal.BatchID, ItemID: x.bal.ItemID,
				Qty: x.delta, SystemQty: x.bal.Qty}); err != nil {
				return fmt.Errorf("adjustment line: %w", err)
			}
		}
		action := "adjustment_pending"
		if paiseOf(gross) <= limits.AdjustLimitPaise {
			lines, err := q.AdjustmentLines(ctx, []uuid.UUID{made.ID})
			if err != nil {
				return fmt.Errorf("lines: %w", err)
			}
			if err := s.post(ctx, tx, made, lines, p.User.ID, now); err != nil {
				return err
			}
			if made, err = q.DecideAdjustment(ctx, inventorydb.DecideAdjustmentParams{ID: made.ID, Status: "posted", DecidedAt: &now}); err != nil {
				return fmt.Errorf("post: %w", err)
			}
			action = "adjustment_posted"
		}
		return s.audit(ctx, tx, r, action, "stock_adjustment", made.ID, map[string]string{"number": no, "kind": b.Kind, "reason": b.Reason,
			"lines": strconv.Itoa(len(rows)), "value": strconv.FormatInt(paiseOf(net), 10)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number, "status": made.Status})
	return nil
}

type AdjustmentLine struct {
	BatchID   uuid.UUID  `json:"batchId"`
	Item      string     `json:"item"`
	BatchNo   string     `json:"batchNo"`
	Expiry    *time.Time `json:"expiry"`
	Qty       int64      `json:"qty"`
	SystemQty int64      `json:"systemQty"`
	CostE4    int64      `json:"costE4"`
}

type Adjustment struct {
	ID           uuid.UUID        `json:"id"`
	Number       string           `json:"number"`
	PlaceID      uuid.UUID        `json:"placeId"`
	Kind         string           `json:"kind"`
	Status       string           `json:"status"`
	Reason       string           `json:"reason"`
	Note         string           `json:"note"`
	ValuePaise   int64            `json:"valuePaise"`
	CreatedBy    string           `json:"createdBy"`
	CreatedAt    time.Time        `json:"createdAt"`
	DecidedBy    string           `json:"decidedBy"`
	DecidedAt    *time.Time       `json:"decidedAt"`
	RejectReason string           `json:"rejectReason"`
	Mine         bool             `json:"mine"`
	CanDecide    bool             `json:"canDecide"`
	Lines        []AdjustmentLine `json:"lines"`
}

func (s *Service) handleAdjustments(w http.ResponseWriter, r *http.Request) error {
	ctx, p, v := r.Context(), hospitalauth.From(r.Context()), r.URL.Query()
	var place uuid.UUID
	if x := v.Get("place"); x != "" {
		id, err := uuid.Parse(x)
		if err != nil {
			return errNoPlace
		}
		place = id
	}
	st := v.Get("status")
	if st != "" && !slices.Contains([]string{"pending", "posted", "rejected"}, st) {
		return httpx.Invalid(validate.Fields{"status": "Choose pending, posted or rejected."})
	}
	out := []Adjustment{}
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if place != uuid.Nil {
			if _, err := s.place(ctx, q, place, "stock:view", false); err != nil {
				return err
			}
		}
		ps, err := q.Locations(ctx)
		if err != nil {
			return fmt.Errorf("places: %w", err)
		}
		branch := map[uuid.UUID]uuid.UUID{}
		for _, l := range ps {
			branch[l.ID] = l.BranchID
		}
		rows, err := q.Adjustments(ctx, inventorydb.AdjustmentsParams{LocationID: place, Status: st, Lim: 200})
		if err != nil {
			return fmt.Errorf("adjustments: %w", err)
		}
		ids, people := []uuid.UUID{}, []uuid.UUID{}
		kept := rows[:0]
		for _, a := range rows {
			b := branch[a.LocationID]
			if !p.CanAt("stock:view", &b) {
				continue
			}
			kept = append(kept, a)
			ids, people = append(ids, a.ID), append(people, a.CreatedBy)
			if a.DecidedBy != nil {
				people = append(people, *a.DecidedBy)
			}
		}
		lines, err := q.AdjustmentLines(ctx, ids)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return fmt.Errorf("names: %w", err)
		}
		for _, a := range kept {
			b := branch[a.LocationID]
			x := Adjustment{ID: a.ID, Number: a.Number, PlaceID: a.LocationID, Kind: a.Kind, Status: a.Status, Reason: a.Reason, Note: a.Note,
				ValuePaise: paiseOf(a.ValueE4), CreatedBy: names[a.CreatedBy], CreatedAt: a.CreatedAt, DecidedAt: a.DecidedAt, RejectReason: a.RejectReason,
				Mine: a.CreatedBy == p.User.ID, Lines: []AdjustmentLine{}}
			x.CanDecide = a.Status == "pending" && !x.Mine && p.CanAt("stock:approve", &b)
			if a.DecidedBy != nil {
				x.DecidedBy = names[*a.DecidedBy]
			}
			for _, l := range lines {
				if l.AdjustmentID == a.ID {
					x.Lines = append(x.Lines, AdjustmentLine{l.BatchID, l.ItemName, l.BatchNo, l.Expiry, l.Qty, l.SystemQty, l.CostE4})
				}
			}
			out = append(out, x)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"adjustments": out})
	return nil
}

// decide locks a pending adjustment that the person may decide.
func (s *Service) decide(ctx context.Context, q *inventorydb.Queries, r *http.Request) (inventorydb.StockAdjustment, error) {
	id, err := idParam(r, "id", errNoAdjust)
	if err != nil {
		return inventorydb.StockAdjustment{}, err
	}
	a, err := q.LockAdjustment(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, errNoAdjust
	} else if err != nil {
		return a, fmt.Errorf("adjustment: %w", err)
	}
	if _, err := s.place(ctx, q, a.LocationID, "stock:approve", false); err != nil {
		return a, err
	}
	switch {
	case a.Status != "pending":
		return a, errDecided
	case a.CreatedBy == hospitalauth.From(ctx).User.ID:
		return a, errOwnApproval
	}
	return a, nil
}

type noBody struct{}

func (*noBody) Validate(validate.Fields) {}

func (s *Service) handleApprove(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b noBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		a, err := s.decide(ctx, q, r)
		if err != nil {
			return err
		}
		lines, err := q.AdjustmentLines(ctx, []uuid.UUID{a.ID})
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		if err := s.post(ctx, tx, a, lines, p.User.ID, now); err != nil {
			return err
		}
		if _, err := q.DecideAdjustment(ctx, inventorydb.DecideAdjustmentParams{ID: a.ID, Status: "posted", DecidedBy: &p.User.ID, DecidedAt: &now}); err != nil {
			return fmt.Errorf("approve: %w", err)
		}
		return s.audit(ctx, tx, r, "adjustment_approved", "stock_adjustment", a.ID, map[string]string{"number": a.Number, "value": strconv.FormatInt(paiseOf(a.ValueE4), 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type rejectBody struct {
	Reason string `json:"reason"`
}

func (b *rejectBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

func (s *Service) handleReject(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b rejectBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		a, err := s.decide(ctx, q, r)
		if err != nil {
			return err
		}
		if _, err := q.DecideAdjustment(ctx, inventorydb.DecideAdjustmentParams{ID: a.ID, Status: "rejected", DecidedBy: &p.User.ID, DecidedAt: &now,
			RejectReason: b.Reason}); err != nil {
			return fmt.Errorf("reject: %w", err)
		}
		return s.audit(ctx, tx, r, "adjustment_rejected", "stock_adjustment", a.ID, map[string]string{"number": a.Number})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type returnBody struct {
	Key        string    `json:"key"`
	PlaceID    uuid.UUID `json:"placeId"`
	BatchID    uuid.UUID `json:"batchId"`
	SupplierID uuid.UUID `json:"supplierId"`
	Qty        int64     `json:"qty"`
	Note       string    `json:"note"`

	key *uuid.UUID
}

func (b *returnBody) Validate(f validate.Fields) {
	b.key = clientKey(f, b.Key)
	if b.PlaceID == uuid.Nil || b.BatchID == uuid.Nil {
		f.Add("batchId", "Choose the batch.")
	}
	if b.SupplierID == uuid.Nil {
		f.Add("supplierId", "Choose the supplier.")
	}
	if b.Qty <= 0 || b.Qty > 100000000 {
		f.Add("qty", "Enter a quantity above zero.")
	}
	f.Note("note", &b.Note, 300)
}

// handleReturn sends stock back to a supplier: a debit note at cost with the batch's GST, off what is owed.
func (s *Service) handleReturn(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b returnBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	status := http.StatusCreated
	var made inventorydb.SupplierReturn
	err := s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		if old, err := q.ReturnByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		l, err := s.place(ctx, q, b.PlaceID, "stock:adjust", false)
		if err != nil {
			return err
		}
		sup, err := s.supplier(ctx, q, b.SupplierID, false)
		if err != nil {
			return err
		}
		bal, err := balanceOf(ctx, q, l.ID, b.BatchID)
		if err != nil {
			return err
		}
		batch, err := q.Batch(ctx, b.BatchID)
		if err != nil {
			return fmt.Errorf("batch: %w", err)
		}
		cost := paiseOf(b.Qty * bal.CostE4)
		value := cost + taxOf(cost, batch.GstBp)
		no, err := s.nextNo(ctx, q, "DN")
		if err != nil {
			return err
		}
		made, err = q.AddReturn(ctx, inventorydb.AddReturnParams{Number: no, SupplierID: sup.ID, LocationID: l.ID, BatchID: b.BatchID, Qty: b.Qty,
			ValuePaise: value, Note: b.Note, CreatedBy: p.User.ID, CreatedAt: now, ClientKey: b.key})
		if uniqueOn(err, "supplier_returns_tenant_id_client_key_key") {
			return errAlreadySent
		} else if err != nil {
			return fmt.Errorf("add return: %w", err)
		}
		if _, err := Apply(ctx, tx, Move{Location: l.ID, Batch: b.BatchID, Item: bal.ItemID, Qty: -b.Qty, Kind: MoveSupplierReturn, RefType: "supplier_return",
			RefID: made.ID, RefNo: no, Note: truncate(sup.Name, 300), By: p.User.ID, At: now}); err != nil {
			return err
		}
		return s.audit(ctx, tx, r, "returned", "supplier_return", made.ID, map[string]string{"number": no, "value": strconv.FormatInt(value, 10)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number, "valuePaise": made.ValuePaise})
	return nil
}
