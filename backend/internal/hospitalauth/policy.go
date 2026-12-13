package hospitalauth

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"hms/internal/hospitalauth/hospitaldb"

	"hms/internal/httpx"
	"hms/internal/tenant"
)

// Policy is a hospital's own security settings (step 12, Settings › Security). The settings
// module keeps them; sign-in reads them through Policies.
type Policy struct {
	IdleMinutes      int    // 5–30; never longer than IdleTimeout
	StaffSecondCheck bool   // everyone, not only admins, passes the second check on a new device
	SupportAccess    string // approval: per-person consent decides; never: no support sessions at all
	PasswordDays     int    // a password lasts this long; 0: forever
}

var DefaultPolicy = Policy{IdleMinutes: int(IdleTimeout.Minutes()), SupportAccess: "approval", PasswordDays: 90}

type Policies interface {
	Policy(ctx context.Context, t tenant.Tenant) (Policy, error)
}

func (s *Service) policy(ctx context.Context, t tenant.Tenant) (Policy, error) {
	if s.Policies == nil {
		return DefaultPolicy, nil
	}
	p, err := s.Policies.Policy(ctx, t)
	if err != nil {
		return p, fmt.Errorf("security policy: %w", err)
	}
	if p.IdleMinutes < 5 || p.IdleMinutes > DefaultPolicy.IdleMinutes {
		p.IdleMinutes = DefaultPolicy.IdleMinutes
	}
	return p, nil
}

func idleError(minutes int) *httpx.Error {
	return &httpx.Error{Status: http.StatusUnauthorized, Code: "idle_timeout", Message: fmt.Sprintf("Signed out after %d minutes without activity.", minutes)}
}

var errSupportOff = &httpx.Error{Status: http.StatusForbidden, Code: "support_off", Message: "This hospital doesn't allow platform support sessions. Its admin can change that in Settings › Security."}

// expire asks for a new password at this sign-in once the old one is older than the hospital allows.
// It runs after the second check, so an old password alone never gets this far.
func (s *Service) expire(ctx context.Context, t tenant.Tenant, q *hospitaldb.Queries, user uuid.UUID) error {
	pol, err := s.policy(ctx, t)
	if err != nil || pol.PasswordDays == 0 {
		return err
	}
	u, err := q.UserByID(ctx, hospitaldb.UserByIDParams{TenantID: t.ID, ID: user})
	if err != nil || u.PasswordChangedAt == nil || s.Now().Sub(*u.PasswordChangedAt) < time.Duration(pol.PasswordDays)*24*time.Hour {
		return err
	}
	return q.ExpirePassword(ctx, hospitaldb.ExpirePasswordParams{TenantID: t.ID, ID: user})
}
