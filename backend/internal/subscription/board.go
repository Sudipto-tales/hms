package subscription

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/subscription/subdb"
)

// Board is what the console dashboard needs from billing: counts and names, no money details.
type Board struct {
	Subscriptions []BoardRow
	Payments      []BoardPayment // waiting to be verified
	Approvals     int            // waiting for a second person
}

type BoardRow struct {
	TenantID     uuid.UUID
	Name, Slug   string
	Status       string
	RenewsAt     time.Time
	DaysLeft     int
	MonthlyPaise int64 // the plan's price as a monthly amount, GST not included
}

type BoardPayment struct {
	TenantID    uuid.UUID
	TenantName  string
	TenantSlug  string
	AmountPaise int64
	Method, UTR string
}

func (s *Service) Board(ctx context.Context) (b Board, err error) {
	items, err := s.list(ctx)
	if err != nil {
		return b, err
	}
	names := map[uuid.UUID]listItem{}
	for _, it := range items {
		names[it.TenantID] = it
		row := BoardRow{it.TenantID, it.Name, it.Slug, it.Status, it.RenewsAt, it.DaysLeft, 0}
		if it.Plan != nil && it.Plan.PricePaise != nil {
			row.MonthlyPaise = *it.Plan.PricePaise
			if it.Plan.Cycle == "yearly" {
				row.MonthlyPaise /= 12
			}
		}
		b.Subscriptions = append(b.Subscriptions, row)
	}
	err = s.tx(ctx, func(_ pgx.Tx, q *subdb.Queries) error {
		ps, err := q.Submissions(ctx)
		if err != nil {
			return err
		}
		for _, p := range ps {
			if p.Status != "pending" {
				continue
			}
			t := names[p.TenantID]
			bp := BoardPayment{TenantID: p.TenantID, TenantName: t.Name, TenantSlug: t.Slug, AmountPaise: p.AmountPaise, Method: p.Method}
			if p.Utr != nil {
				bp.UTR = *p.Utr
			}
			b.Payments = append(b.Payments, bp)
		}
		aps, err := q.OpenApprovals(ctx)
		b.Approvals = len(aps)
		return err
	})
	return b, err
}
