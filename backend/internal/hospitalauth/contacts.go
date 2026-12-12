package hospitalauth

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/tenant"
)

// Contact is a hospital admin, as staff and HMS's own reminders reach them.
type Contact struct {
	Name  string `json:"name"`
	Email string `json:"-"`
	Phone string `json:"phone"`
}

// Subscriptions is step 08's view of a hospital, kept behind an interface: that module needs this one.
type Subscriptions interface {
	// Ended: only the routes marked WhenEnded still work.
	Ended(ctx context.Context, t tenant.Tenant) (bool, error)
	// Summary is what auth/me shows; nil when the hospital has no subscription.
	Summary(ctx context.Context, t tenant.Tenant) (any, error)
}

// Admins gives a hospital's active admins, oldest first.
func (s *Service) Admins(ctx context.Context, id uuid.UUID) (out []Contact, err error) {
	err = s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.Admins(ctx, id)
		for _, u := range rows {
			if u.Status == "active" {
				out = append(out, Contact{u.Name, u.Email, text(u.Phone)})
			}
		}
		return err
	})
	return out, err
}

// Logins counts the hospital's accounts that can sign in, as its plan limits them.
func (s *Service) Logins(ctx context.Context, id uuid.UUID) (n int64, err error) {
	err = s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		n, err = q.CountUsers(ctx, id)
		return err
	})
	return n, err
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
