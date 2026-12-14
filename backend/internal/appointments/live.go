package appointments

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments/appointmentsdb"
	"hms/internal/doctors"
	"hms/internal/httpx"
	"hms/internal/tenant"
)

// Screens learn of a change through Redis, so every API server's open streams hear it. The message
// carries no patient data: each screen reads the list again with its own permissions.
func topic(t, branch uuid.UUID) string { return "appointments:" + t.String() + ":" + branch.String() }

func (s *Service) changed(ctx context.Context, t, branch uuid.UUID) {
	if s.Redis == nil {
		return
	}
	if err := s.Redis.Publish(context.WithoutCancel(ctx), topic(t, branch), "changed").Err(); err != nil {
		slog.WarnContext(ctx, "queue change not published", "err", err)
	}
}

// stream sends "changed" each time the branch's queue changes, until the request ends.
func (s *Service) stream(w http.ResponseWriter, r *http.Request, t, branch uuid.UUID) error {
	ctx := r.Context()
	sub := s.Redis.Subscribe(ctx, topic(t, branch))
	defer func() { _ = sub.Close() }()
	if _, err := sub.Receive(ctx); err != nil { // the subscription is live before "ready" is sent
		return fmt.Errorf("subscribe: %w", err)
	}
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	send := func(s string) bool {
		if _, err := fmt.Fprint(w, s); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send("retry: 1000\nevent: ready\ndata: {}\n\n") {
		return nil
	}
	end := time.NewTimer(s.StreamFor)
	defer end.Stop()
	ping := time.NewTicker(10 * time.Second)
	defer ping.Stop()
	msgs := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-end.C:
			return nil
		case <-ping.C:
			if !send(": ping\n\n") {
				return nil
			}
		case _, ok := <-msgs:
			if !ok || !send("event: changed\ndata: {}\n\n") {
				return nil
			}
		}
	}
}

func (s *Service) handleStream(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	want, err := branchParam(r)
	if err != nil {
		return err
	}
	var b tenant.Branch
	err = s.in(ctx, func(tx pgx.Tx, _ *appointmentsdb.Queries) error {
		b, err = branch(ctx, tx, want, "appointment:read")
		return err
	})
	if err != nil {
		return err
	}
	return s.stream(w, r, tenant.From(ctx).ID, b.ID)
}

// The waiting-room display has no sign-in: its link carries the branch id sealed for this hospital,
// so a made-up link shows nothing. It shows token numbers and doctors, never patients.
func displayOwner(t uuid.UUID) string { return "display/" + t.String() }

func (s *Service) displayToken(t, branch uuid.UUID) (string, error) {
	sealed, keyID, err := s.Box.Seal(branch[:], displayOwner(t))
	if err != nil {
		return "", fmt.Errorf("seal display: %w", err)
	}
	return keyID + "." + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Service) displayBranch(ctx context.Context, tx pgx.Tx, r *http.Request) (tenant.Branch, error) {
	t := tenant.From(ctx)
	token := chi.URLParam(r, "token")
	keyID, enc, ok := strings.Cut(token, ".")
	if !ok || len(token) > 200 {
		return tenant.Branch{}, errNoDisplay
	}
	sealed, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return tenant.Branch{}, errNoDisplay
	}
	plain, err := s.Box.Open(sealed, keyID, displayOwner(t.ID))
	if err != nil {
		return tenant.Branch{}, errNoDisplay
	}
	id, err := uuid.FromBytes(plain)
	if err != nil {
		return tenant.Branch{}, errNoDisplay
	}
	bs, err := tenant.BranchesOf(ctx, tx, t)
	if err != nil {
		return tenant.Branch{}, err
	}
	i := slices.IndexFunc(bs, func(b tenant.Branch) bool { return b.ID == id && b.Active })
	if i < 0 {
		return tenant.Branch{}, errNoDisplay
	}
	return bs[i], nil
}

func (s *Service) handleDisplayLink(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	want, err := branchParam(r)
	if err != nil {
		return err
	}
	var token string
	err = s.in(ctx, func(tx pgx.Tx, _ *appointmentsdb.Queries) error {
		b, err := branch(ctx, tx, want, "queue:run")
		if err != nil {
			return err
		}
		if token, err = s.displayToken(tenant.From(ctx).ID, b.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "display_opened", b.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"token": token})
	return nil
}

type servingOut struct {
	Token     int32  `json:"token"`
	Doctor    string `json:"doctor"`
	Specialty string `json:"specialty"`
	Room      string `json:"room"`
}

type waitingOut struct {
	Token  int32  `json:"token"`
	Doctor string `json:"doctor"`
}

func (s *Service) handleDisplay(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *appointmentsdb.Queries) error {
		b, err := s.displayBranch(ctx, tx, r)
		if err != nil {
			return err
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := q.OfDay(ctx, appointmentsdb.OfDayParams{BranchID: b.ID, Day: dayOf(s.Now())})
		if err != nil {
			return fmt.Errorf("today: %w", err)
		}
		serving, waiting := []servingOut{}, []waitingOut{}
		for _, a := range rows {
			if a.Token == nil {
				continue
			}
			var d doctors.Info
			if i := slices.IndexFunc(roster, func(x doctors.Info) bool { return x.ID == a.DoctorID }); i >= 0 {
				d = roster[i]
			}
			switch a.Status {
			case WithDoctor:
				serving = append(serving, servingOut{*a.Token, d.Name, d.Specialty, d.Room})
			case CheckedIn:
				waiting = append(waiting, waitingOut{*a.Token, d.Name})
			}
		}
		slices.SortStableFunc(waiting, func(a, b waitingOut) int { return int(a.Token - b.Token) })
		body = map[string]any{"hospital": t.Name, "branch": b.Name, "serving": serving, "waiting": waiting}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

func (s *Service) handleDisplayStream(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b tenant.Branch
	err := s.in(ctx, func(tx pgx.Tx, _ *appointmentsdb.Queries) error {
		var err error
		b, err = s.displayBranch(ctx, tx, r)
		return err
	})
	if err != nil {
		return err
	}
	return s.stream(w, r, tenant.From(ctx).ID, b.ID)
}
