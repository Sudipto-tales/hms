package deptuse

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

	"hms/internal/deptuse/deptusedb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/personal"
	"hms/internal/tenant"
	"hms/internal/validate"
)

type askBody struct {
	Key     string     `json:"key"`
	PlaceID uuid.UUID  `json:"placeId"`
	FromID  uuid.UUID  `json:"fromId"`
	Urgent  bool       `json:"urgent"`
	Note    string     `json:"note"`
	Lines   []itemLine `json:"lines"`

	key uuid.UUID
}

func (b *askBody) Validate(f validate.Fields) {
	b.key = checkKey(f, b.Key)
	if b.PlaceID == uuid.Nil {
		f.Add("placeId", "Choose the department.")
	}
	if b.FromID == uuid.Nil {
		f.Add("fromId", "Choose who to ask.")
	}
	f.Note("note", &b.Note, 300)
	checkLines(f, b.Lines)
}

// handleAsk: a department asks a store or pharmacy, at any branch, for items. No stock moves yet.
func (s *Service) handleAsk(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b askBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	status := http.StatusCreated
	var made deptusedb.ItemRequest
	var issuers []uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		to, err := place(ctx, tx, b.PlaceID, true, "item:request", true)
		if err != nil {
			return err
		}
		if old, err := q.RequestByKey(ctx, b.key); err == nil {
			status, made = http.StatusOK, old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		from, err := inventory.PlaceOf(ctx, tx, b.FromID)
		if errors.Is(err, inventory.ErrNoPlace) || err == nil && isDept(from.Kind) {
			return httpx.Invalid(validate.Fields{"fromId": "Choose a store or pharmacy from the list."})
		} else if err != nil {
			return err
		}
		if !from.Active {
			return errClosed
		}
		if err := activeItems(ctx, tx, b.Lines); err != nil {
			return err
		}
		no, err := next(ctx, q, "REQ")
		if err != nil {
			return err
		}
		made, err = q.AddRequest(ctx, deptusedb.AddRequestParams{Number: no, PlaceID: to.ID, FromID: from.ID, Urgent: b.Urgent, Note: b.Note,
			CreatedBy: p.User.ID, CreatedAt: s.Now(), ClientKey: b.key})
		if uniqueOn(err, "client_key") {
			return errSaving
		} else if err != nil {
			return fmt.Errorf("add request: %w", err)
		}
		for i, l := range b.Lines {
			if err := q.AddRequestLine(ctx, deptusedb.AddRequestLineParams{RequestID: made.ID, Position: int16(i), ItemID: l.ItemID, Qty: l.Qty}); err != nil { //nolint:gosec // ≤ maxLines
				return fmt.Errorf("request line: %w", err)
			}
		}
		if issuers, err = hospitalauth.Holders(ctx, tx, "item:issue", from.BranchID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "requested", "item_request", made.ID, map[string]string{"number": no, "lines": strconv.Itoa(len(b.Lines))})
	})
	if err != nil {
		return err
	}
	kind := "item_request"
	if b.Urgent {
		kind = "item_request_urgent"
	}
	s.Bell.Ring(ctx, tenant.From(ctx).ID, issuers, personal.Notice{Kind: kind, Params: map[string]string{"number": made.Number}, Link: "/department"})
	httpx.Write(w, status, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

func activeItems(ctx context.Context, tx pgx.Tx, lines []itemLine) error {
	for i, l := range lines {
		it, err := inventory.Get(ctx, tx, l.ItemID)
		if errors.Is(err, inventory.ErrNoItem) || err == nil && !it.Active {
			return httpx.Invalid(validate.Fields{fmt.Sprintf("lines.%d.itemId", i): "This item isn't in use. Choose another."})
		} else if err != nil {
			return err
		}
	}
	return nil
}

// lockRequest reads a request from the asking side (ask) or the issuing side, open ones only.
func lockRequest(ctx context.Context, tx pgx.Tx, q *deptusedb.Queries, id uuid.UUID, ask bool) (deptusedb.ItemRequest, error) {
	x, err := q.LockRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, errNoRequest
	} else if err != nil {
		return x, fmt.Errorf("request: %w", err)
	}
	where, perm := x.FromID, "item:issue"
	if ask {
		where, perm = x.PlaceID, "item:request"
	}
	if _, err := place(ctx, tx, where, ask, perm, false); errors.Is(err, errNoPlace) {
		return x, errNoRequest
	} else if err != nil {
		return x, err
	}
	return x, nil
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	return s.closeRequest(w, r, true, "cancelled")
}

// handleDecline closes a request, or the part of it the store can't issue.
func (s *Service) handleDecline(w http.ResponseWriter, r *http.Request) error {
	return s.closeRequest(w, r, false, "declined")
}

func (s *Service) closeRequest(w http.ResponseWriter, r *http.Request, ask bool, status string) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, errNoRequest)
	if err != nil {
		return err
	}
	now := s.Now()
	err = s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		x, err := lockRequest(ctx, tx, q, id, ask)
		if err != nil {
			return err
		}
		if x.ClosedAt != nil {
			return errDone
		}
		if x.Status == "partial" {
			if ask {
				return errPartly
			}
			status = "issued" // the reason says why the rest never came
		}
		if err := q.SetRequest(ctx, deptusedb.SetRequestParams{ID: x.ID, Status: status, CloseReason: b.Reason, ClosedBy: &p.User.ID, ClosedAt: &now}); err != nil {
			return fmt.Errorf("close: %w", err)
		}
		return s.record(ctx, tx, r, "request_closed", "item_request", x.ID, map[string]string{"number": x.Number, "status": status, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type issueBody struct {
	Key   string     `json:"key"`
	Lines []itemLine `json:"lines"` // only what is issued now

	key uuid.UUID
}

func (b *issueBody) Validate(f validate.Fields) {
	b.key = checkKey(f, b.Key)
	checkLines(f, b.Lines)
}

// handleIssue sends what the store has, earliest expiry first, as a stock transfer the department
// receives. Issuing less than asked leaves the request open for the rest.
func (s *Service) handleIssue(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b issueBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, errNoRequest)
	if err != nil {
		return err
	}
	now := s.Now()
	status, state, transfer := http.StatusCreated, "", uuid.Nil
	err = s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		x, err := lockRequest(ctx, tx, q, id, false)
		if err != nil {
			return err
		}
		if old, err := q.IssueByKey(ctx, b.key); err == nil {
			if old.RequestID != x.ID {
				return errSaving
			}
			status, state, transfer = http.StatusOK, x.Status, old.TransferID
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if x.ClosedAt != nil {
			return errDone
		}
		asked, err := q.RequestLines(ctx, []uuid.UUID{x.ID})
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		f := validate.Fields{}
		var send []inventory.BatchQty
		for i, l := range b.Lines {
			at := fmt.Sprintf("lines.%d.qty", i)
			j := slices.IndexFunc(asked, func(a deptusedb.ItemRequestLine) bool { return a.ItemID == l.ItemID })
			if j < 0 {
				f.Add(fmt.Sprintf("lines.%d.itemId", i), "This item isn't on the request.")
				continue
			}
			if left := asked[j].Qty - asked[j].Issued; l.Qty > left {
				f.Add(at, fmt.Sprintf("Only %d still asked for.", left))
				continue
			}
			ports, err := inventory.FEFO(ctx, tx, x.FromID, l.ItemID, l.Qty, now)
			if errors.Is(err, inventory.ErrShort) {
				f.Add(at, "There isn't that much usable stock. Issue less, the rest stays open.")
				continue
			} else if err != nil {
				return err
			}
			for _, b := range ports {
				send = append(send, inventory.BatchQty{BatchID: b.Batch, Qty: b.Qty})
			}
			asked[j].Issued += l.Qty
			if err := q.AddIssued(ctx, deptusedb.AddIssuedParams{Qty: l.Qty, RequestID: x.ID, ItemID: l.ItemID}); err != nil {
				return fmt.Errorf("issued: %w", err)
			}
		}
		if len(f) > 0 {
			return httpx.Invalid(f)
		}
		sent, err := inventory.Send(ctx, tx, inventory.Shipment{From: x.FromID, To: x.PlaceID, Note: "For " + x.Number, Lines: send, By: p.User.ID, At: now, Key: &b.key})
		if err != nil {
			return err
		}
		transfer = sent.ID
		if err := q.AddIssue(ctx, deptusedb.AddIssueParams{TransferID: sent.ID, RequestID: x.ID, ClientKey: b.key}); err != nil {
			return fmt.Errorf("add issue: %w", err)
		}
		set := deptusedb.SetRequestParams{ID: x.ID, Status: "partial"}
		if !slices.ContainsFunc(asked, func(a deptusedb.ItemRequestLine) bool { return a.Issued < a.Qty }) {
			set.Status, set.ClosedBy, set.ClosedAt = "issued", &p.User.ID, &now
		}
		state = set.Status
		if err := q.SetRequest(ctx, set); err != nil {
			return fmt.Errorf("status: %w", err)
		}
		return s.record(ctx, tx, r, "issued", "item_request", x.ID, map[string]string{"number": x.Number, "transfer": sent.No, "status": state})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, status, map[string]any{"transferId": transfer, "status": state})
	return nil
}

type receiveBody struct {
	Lines []inventory.TakeLine `json:"lines"`
	Note  string               `json:"note"`
}

func (b *receiveBody) Validate(f validate.Fields) {
	if len(b.Lines) == 0 {
		f.Add("lines", "Enter what arrived for every line.")
	}
	for i, l := range b.Lines {
		if l.Received < 0 {
			f.Add(fmt.Sprintf("lines.%d.received", i), "Enter 0 or more.")
		}
	}
	f.Note("note", &b.Note, 300)
}

// handleReceive: the department confirms what arrived of an issue; {id} is its stock transfer.
func (s *Service) handleReceive(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b receiveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	id, err := idParam(r, errNoIssue)
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		i, err := q.Issue(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoIssue
		} else if err != nil {
			return fmt.Errorf("issue: %w", err)
		}
		x, err := q.Request(ctx, i.RequestID)
		if err != nil {
			return fmt.Errorf("request: %w", err)
		}
		if _, err := place(ctx, tx, x.PlaceID, true, "item:request", false); errors.Is(err, errNoPlace) {
			return errNoIssue
		} else if err != nil {
			return err
		}
		short, err := inventory.Take(ctx, tx, id, b.Lines, b.Note, p.User.ID, s.Now())
		if err != nil {
			return err
		}
		return s.record(ctx, tx, r, "received", "item_request", x.ID, map[string]string{"number": x.Number, "short": strconv.FormatInt(short, 10)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type requestLine struct {
	ItemID uuid.UUID        `json:"itemId"`
	Item   string           `json:"item"`
	Unit   string           `json:"unit"`
	Units  []inventory.Unit `json:"units"`
	Qty    int64            `json:"qty"`
	Issued int64            `json:"issued"`
}

type issueLine struct {
	BatchID  uuid.UUID  `json:"batchId"`
	Item     string     `json:"item"`
	BatchNo  string     `json:"batchNo"`
	Expiry   *time.Time `json:"expiry"`
	Sent     int64      `json:"sent"`
	Received *int64     `json:"received"`
}

type issueOut struct {
	ID       uuid.UUID   `json:"id"`
	Number   string      `json:"number"`
	SentAt   time.Time   `json:"sentAt"`
	Received bool        `json:"received"`
	Lines    []issueLine `json:"lines"`
}

type requestOut struct {
	ID          uuid.UUID     `json:"id"`
	Number      string        `json:"number"`
	PlaceID     uuid.UUID     `json:"placeId"`
	FromID      uuid.UUID     `json:"fromId"`
	Urgent      bool          `json:"urgent"`
	Note        string        `json:"note"`
	Status      string        `json:"status"`
	CloseReason string        `json:"closeReason"`
	By          string        `json:"by"`
	At          time.Time     `json:"at"`
	Lines       []requestLine `json:"lines"`
	Issues      []issueOut    `json:"issues"`
}

// handleRequests: open requests and recent closed ones, from either side the person works on.
func (s *Service) handleRequests(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []requestOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *deptusedb.Queries) error {
		mine, err := placesWith(ctx, tx, []string{"item:request"}, []string{"item:issue"})
		if err != nil || len(mine) == 0 {
			return err
		}
		since := s.Now().Add(-closedFor)
		rows, err := q.Requests(ctx, deptusedb.RequestsParams{Places: mine, Since: &since})
		if err != nil {
			return fmt.Errorf("requests: %w", err)
		}
		ids, people := []uuid.UUID{}, []uuid.UUID{}
		for _, x := range rows {
			ids, people = append(ids, x.ID), append(people, x.CreatedBy)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, people)
		if err != nil {
			return err
		}
		lines, err := q.RequestLines(ctx, ids)
		if err != nil {
			return fmt.Errorf("lines: %w", err)
		}
		items := map[uuid.UUID]inventory.Item{}
		for _, l := range lines {
			if _, ok := items[l.ItemID]; ok {
				continue
			}
			if items[l.ItemID], err = inventory.Get(ctx, tx, l.ItemID); err != nil {
				return err
			}
		}
		issues, err := q.IssuesOf(ctx, ids)
		if err != nil {
			return fmt.Errorf("issues: %w", err)
		}
		of, sent := map[uuid.UUID]uuid.UUID{}, []uuid.UUID{}
		for _, i := range issues {
			of[i.TransferID] = i.RequestID
			sent = append(sent, i.TransferID)
		}
		moves, err := inventory.TransfersOf(ctx, tx, sent)
		if err != nil {
			return err
		}
		for _, x := range rows {
			o := requestOut{ID: x.ID, Number: x.Number, PlaceID: x.PlaceID, FromID: x.FromID, Urgent: x.Urgent, Note: x.Note, Status: x.Status,
				CloseReason: x.CloseReason, By: names[x.CreatedBy], At: x.CreatedAt, Lines: []requestLine{}, Issues: []issueOut{}}
			for _, l := range lines {
				if it := items[l.ItemID]; l.RequestID == x.ID {
					o.Lines = append(o.Lines, requestLine{l.ItemID, it.Name, it.BaseUnit, it.Units, l.Qty, l.Issued})
				}
			}
			for _, m := range moves {
				if of[m.ID] != x.ID {
					continue
				}
				i := issueOut{ID: m.ID, Number: m.Number, SentAt: m.SentAt, Received: m.Status != "sent", Lines: []issueLine{}}
				for _, l := range m.Lines {
					i.Lines = append(i.Lines, issueLine{l.BatchID, l.Item, l.BatchNo, l.Expiry, l.Sent, l.Received})
				}
				o.Issues = append(o.Issues, i)
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"requests": out})
	return nil
}
