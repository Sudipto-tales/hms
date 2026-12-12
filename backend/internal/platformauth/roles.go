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
	PermExtend       = "subscription:extend" // on again without a payment; needs a second approval while maker–checker works
	PermSettings     = "settings:manage"
	PermAccountView  = "account:view"
	PermAccount      = "account:manage"
	PermReset        = "reset:approve"
	PermPersona      = "persona:start"
	PermTeam         = "team:manage"
	PermSystem       = "system:view" // every check, history, Run
	PermHealth       = "health:view" // the System Check summary: one status per group
	PermDeploy       = "deployment:view"
	PermModuleView   = "module:view"
	PermModulePause  = "module:pause"
	PermAuditExport  = "audit:export"
	PermKYC          = "kyc:verify" // a hospital's KYC papers and bank account (G30: by hand)
)

// Doc 08 §3.1, plus Developer (gap G5).
var rolePerms = map[string][]string{
	RoleOwner: {PermView, PermNote, PermTenant, PermChannels, PermPlan, PermPayment, PermSubscription, PermExtend, PermSettings, PermAccountView, PermAccount,
		PermReset, PermPersona, PermTeam, PermSystem, PermHealth, PermDeploy, PermModuleView, PermModulePause, PermAuditExport, PermKYC},
	RoleFinance:   {PermView, PermNote, PermPayment, PermSubscription, PermExtend, PermAccountView, PermModuleView, PermKYC},
	RoleSupport:   {PermView, PermNote, PermChannels, PermReset, PermPersona, PermModuleView, PermHealth},
	RoleViewer:    {PermView, PermModuleView, PermHealth},
	RoleDeveloper: {PermView, PermSystem, PermHealth, PermDeploy, PermModuleView, PermModulePause},
}

func Can(role, perm string) bool { return slices.Contains(rolePerms[role], perm) }
