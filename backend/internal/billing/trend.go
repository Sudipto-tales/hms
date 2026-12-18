package billing

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing/billingdb"
	"hms/internal/httpx"
)

const (
	trendDays = 14
	owedShown = 8
)

type trendDay struct {
	Day    string `json:"day"`
	Billed int64  `json:"billedPaise"`
	Taken  int64  `json:"collectedPaise"` // payments less refunds
}

type owed struct {
	ID        uuid.UUID `json:"id"`
	Number    string    `json:"number"`
	Patient   string    `json:"patient"`
	PatientID uuid.UUID `json:"patientId"`
	At        time.Time `json:"at"`
	Due       int64     `json:"duePaise"`
	Part      bool      `json:"part"`
}

type trend struct {
	Days  []trendDay       `json:"days"`
	Modes map[string]int64 `json:"modes"` // payments less refunds, over the same days
	Due   int64            `json:"duePaise"`
	Bills int64            `json:"dueBills"`
	Owed  []owed           `json:"owed"`
}

// handleTrend is the finance home: the last two weeks at this branch, and everything still owed.
func (s *Service) handleTrend(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	branch, err := here(ctx, "report:finance")
	if err != nil {
		return err
	}
	since := dayOf(s.Now()).AddDate(0, 0, 1-trendDays)
	var out trend
	err = s.in(ctx, func(_ pgx.Tx, q *billingdb.Queries) error {
		out, err = trendOf(ctx, q, branch, since)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

func trendOf(ctx context.Context, q *billingdb.Queries, branch uuid.UUID, since time.Time) (trend, error) {
	out := trend{Days: make([]trendDay, trendDays), Modes: map[string]int64{}, Owed: []owed{}}
	for _, m := range methods {
		out.Modes[m] = 0
	}
	at := map[string]*trendDay{}
	for i := range out.Days {
		out.Days[i].Day = since.AddDate(0, 0, i).Format(time.DateOnly)
		at[out.Days[i].Day] = &out.Days[i]
	}
	start := time.Date(since.Year(), since.Month(), since.Day(), 0, 0, 0, 0, ist)
	billed, err := q.BilledByDay(ctx, billingdb.BilledByDayParams{BranchID: branch, Since: start})
	if err != nil {
		return out, fmt.Errorf("billed: %w", err)
	}
	for _, b := range billed {
		if d := at[b.Day.Format(time.DateOnly)]; d != nil {
			d.Billed = b.Paise
		}
	}
	taken, err := q.TakenByDay(ctx, billingdb.TakenByDayParams{BranchID: branch, Since: since})
	if err != nil {
		return out, fmt.Errorf("taken: %w", err)
	}
	for _, p := range taken {
		n := p.Paise
		if p.Kind == "refund" {
			n = -n
		}
		if d := at[p.Day.Format(time.DateOnly)]; d != nil {
			d.Taken += n
			out.Modes[p.Method] += n
		}
	}
	rows, err := q.Owed(ctx, billingdb.OwedParams{BranchID: branch, Lim: owedShown})
	if err != nil {
		return out, fmt.Errorf("owed: %w", err)
	}
	for _, o := range rows {
		out.Due, out.Bills = o.AllPaise, o.Bills
		out.Owed = append(out.Owed, owed{o.ID, o.Number, o.Patient, o.PatientID, o.CreatedAt, o.DuePaise, o.Part})
	}
	return out, nil
}
