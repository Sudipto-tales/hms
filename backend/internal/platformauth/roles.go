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
	PermNote         = "note:write"
	PermTenant       = "tenant:manage"
	PermChannels     = "channels:manage"
	PermPlan         = "plan:manage"
	PermPayment      = "payment:verify"
	PermSubscription = "subscription:manage"
	PermExtend       = "subscription:extend" // on again without a payment; maker–checker in 08b
	PermSettings     = "settings:manage"
	PermAccountView  = "account:view"
	PermAccount      = "account:manage"
	PermReset        = "reset:approve"
	PermPersona      = "persona:start"
	PermTeam         = "team:manage"
	PermSystem       = "system:view"
	PermDeploy       = "deployment:view"
	PermModuleView   = "module:view"
	PermModulePause  = "module:pause"
)

// Doc 08 §3.1, plus Developer (gap G5).
var rolePerms = map[string][]string{
	RoleOwner: {PermView, PermNote, PermTenant, PermChannels, PermPlan, PermPayment, PermSubscription, PermExtend, PermSettings, PermAccountView, PermAccount,
		PermReset, PermPersona, PermTeam, PermSystem, PermDeploy, PermModuleView, PermModulePause},
	RoleFinance:   {PermView, PermNote, PermPayment, PermSubscription, PermAccountView, PermModuleView},
	RoleSupport:   {PermView, PermNote, PermChannels, PermReset, PermPersona, PermModuleView},
	RoleViewer:    {PermView, PermModuleView},
	RoleDeveloper: {PermSystem, PermDeploy, PermModuleView, PermModulePause},
}

func Can(role, perm string) bool { return slices.Contains(rolePerms[role], perm) }
