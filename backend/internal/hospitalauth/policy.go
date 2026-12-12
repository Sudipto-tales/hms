package hospitalauth

import (
	"context"
	"fmt"
	"net/http"

	"hms/internal/httpx"
	"hms/internal/tenant"
)

// Policy is a hospital's own security settings (step 12, Settings › Security). The settings
// module keeps them; sign-in reads them through Policies.
type Policy struct {
	IdleMinutes      int    // 5–30; never longer than IdleTimeout
	StaffSecondCheck bool   // everyone, not only admins, passes the second check on a new device
	SupportAccess    string // approval: per-person consent decides; never: no support sessions at all
}

var DefaultPolicy = Policy{IdleMinutes: int(IdleTimeout.Minutes()), SupportAccess: "approval"}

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
