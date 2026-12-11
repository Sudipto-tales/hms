package platformauth

import "slices"

const (
	RoleOwner     = "owner"
	RoleFinance   = "finance"
	RoleSupport   = "support"
	RoleViewer    = "viewer"
	RoleDeveloper = "developer"
)

var Roles = []string{RoleOwner, RoleFinance, RoleSupport, RoleViewer, RoleDeveloper}

const (
	PermView         = "console:view"
	PermTenant       = "tenant:manage"
	PermPlan         = "plan:manage"
	PermPayment      = "payment:verify"
	PermSubscription = "subscription:manage"
	PermAccountView  = "account:view"
	PermAccount      = "account:manage"
	PermReset        = "reset:approve"
	PermPersona      = "persona:start"
	PermTeam         = "team:manage"
	PermSystem       = "system:view"
	PermDeploy       = "deployment:view"
)

// Doc 08 §3.1, plus Developer (gap G5).
var rolePerms = map[string][]string{
	RoleOwner: {PermView, PermTenant, PermPlan, PermPayment, PermSubscription, PermAccountView, PermAccount,
		PermReset, PermPersona, PermTeam, PermSystem, PermDeploy},
	RoleFinance:   {PermView, PermPayment, PermSubscription, PermAccountView},
	RoleSupport:   {PermView, PermReset, PermPersona},
	RoleViewer:    {PermView},
	RoleDeveloper: {PermSystem, PermDeploy},
}

func Can(role, perm string) bool { return slices.Contains(rolePerms[role], perm) }
