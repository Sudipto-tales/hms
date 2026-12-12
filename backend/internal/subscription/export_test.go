package subscription

import (
	"context"

	"github.com/google/uuid"
)

// Daily runs one hospital's part of the daily run, so a test doesn't wait for every hospital in the database.
func (s *Service) Daily(ctx context.Context, id uuid.UUID) error { return s.daily(ctx, id) }
