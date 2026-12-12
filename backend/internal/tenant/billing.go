package tenant

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/tenant/tenantdb"
)

// Buyer is the hospital as its HMS invoices name it.
type Buyer struct {
	Name     string `json:"name"`
	GSTIN    string `json:"gstin"`
	State    string `json:"state"`
	City     string `json:"city"`
	Address  string `json:"address"`
	Branches int64  `json:"-"`
}

func (s *Service) BuyerOf(ctx context.Context, id uuid.UUID) (b Buyer, err error) {
	err = s.tx(ctx, func(_ pgx.Tx, q *tenantdb.Queries) error {
		t, err := q.Get(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoTenant
		}
		if err != nil {
			return err
		}
		b = Buyer{Name: t.Name, GSTIN: text(t.Gstin), State: text(t.State), City: text(t.City), Address: text(t.Address)}
		b.Branches, err = q.CountBranches(ctx, id)
		return err
	})
	return b, err
}
