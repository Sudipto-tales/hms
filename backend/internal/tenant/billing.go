package tenant

import (
	"context"
	"errors"
	"fmt"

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

// SetBuyer changes the GSTIN and billing address the platform invoices to (Account Details, step 12c).
// tx is the hospital's own db.InTenant transaction. An empty GSTIN: not registered.
func SetBuyer(ctx context.Context, tx pgx.Tx, t Tenant, b Buyer) error {
	var gst *string
	if b.GSTIN != "" {
		gst = &b.GSTIN
	}
	n, err := tenantdb.New(tx).SetBuyer(ctx, tenantdb.SetBuyerParams{ID: t.ID, Gstin: gst, State: &b.State, City: &b.City, Address: &b.Address})
	if err != nil {
		return fmt.Errorf("set buyer: %w", err)
	}
	if n == 0 {
		return errNoTenant
	}
	return nil
}
