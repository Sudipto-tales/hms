package notify

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/notify/notifydb"
)

// ChannelHealth is one hospital's own channels, for the System Check.
type ChannelHealth struct{ Verified, Failing, Total int }

// Health: every hospital's channels, and how many messages were sent or failed since.
func (s *Service) Health(ctx context.Context, since time.Time) (map[uuid.UUID]ChannelHealth, int, int, error) {
	out := map[uuid.UUID]ChannelHealth{}
	var sent, failed int
	err := s.DB.AsPlatform(ctx, func(tx pgx.Tx) error {
		q := notifydb.New(tx)
		rows, err := q.ChannelHealth(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[r.TenantID] = ChannelHealth{int(r.Verified), int(r.Failing), int(r.Total)}
		}
		d, err := q.Deliveries(ctx, since)
		sent, failed = int(d.Sent), int(d.Failed)
		return err
	})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("channel health: %w", err)
	}
	return out, sent, failed, nil
}
