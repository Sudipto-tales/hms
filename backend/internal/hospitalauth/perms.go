package hospitalauth

import "slices"

// Perm is one thing a role may allow. Module: the plan module it needs; empty: always there.
type Perm struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Module string `json:"module,omitempty"`
}

type PermGroup struct {
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Perms []Perm `json:"perms"`
}

func p(key, label string, module ...string) Perm {
	m := ""
	if len(module) > 0 {
		m = module[0]
	}
	return Perm{key, label, m}
}

// Catalogue is the permission picker: Doc 05 §4.2–4.3, from the demo plus the keys it lacks.
// Modules not built yet already list theirs, so roles made today keep working when they arrive.
var Catalogue = []PermGroup{
	{"Staff & access", "id-card", []Perm{
		p("staff:read", "View employees"), p("staff:create", "Add employees"), p("staff:update", "Edit employee details"),
		p("staff:deactivate", "Deactivate employees"), p("credential:issue", "Create logins & reset passwords"),
		p("role:assign", "Assign roles to employees"), p("role:manage", "Create & edit roles")}},
	{"HR & payroll", "briefcase", []Perm{
		p("attendance:read", "View attendance", "attendance"), p("attendance:record", "Record attendance", "attendance"),
		p("attendance:approve", "Approve corrections", "attendance"), p("leave:approve", "Approve leave", "attendance"),
		p("shift:manage", "Manage shifts & rosters", "shifts"), p("payroll:read", "View payroll", "payroll"),
		p("payroll:process", "Run payroll", "payroll"), p("payslip:publish", "Publish payslips", "payroll")}},
	{"Patients & appointments", "calendar-check", []Perm{
		p("patient:read", "View patients", "patients"), p("patient:create", "Register patients", "patients"),
		p("patient:update", "Edit patient details", "patients"),
		p("doctor:read", "View doctors & schedules", "doctors"), p("doctor:create", "Add doctors", "doctors"),
		p("doctor:update", "Edit doctors", "doctors"), p("schedule:manage", "Doctor schedules & leave", "doctors"),
		p("appointment:read", "View appointments", "appointments"), p("appointment:create", "Book & reschedule", "appointments"),
		p("appointment:cancel", "Cancel appointments", "appointments")}},
	{"Clinical", "stethoscope", []Perm{
		p("encounter:write", "Consultations & notes", "emr"), p("prescription:write", "Write prescriptions", "prescriptions"),
		p("prescription:upload", "Upload paper prescriptions", "prescriptions"), p("lab:order", "Order lab & imaging", "lab"),
		p("lab:result", "Enter lab results", "lab"), p("bed:manage", "Admit, transfer, discharge", "ipd"),
		p("emergency:manage", "Emergency triage", "emergency"), p("pharmacy:manage", "Pharmacy stock & dispensing", "dispense")}},
	{"Billing & finance", "receipt", []Perm{
		p("invoice:create", "Create invoices", "billing"), p("payment:collect", "Collect payments", "billing"),
		p("payment:refund", "Issue refunds", "billing"), p("report:finance", "Financial reports", "reports")}},
	{"Administration", "settings", []Perm{
		p("settings:manage", "Hospital settings & departments"), p("channels:manage", "Communication channels"),
		p("subscription:view", "HMS plan, invoices & payments"), p("audit:view", "View audit log")}},
}

var permByKey = func() map[string]Perm {
	out := map[string]Perm{}
	for _, g := range Catalogue {
		for _, x := range g.Perms {
			out[x.Key] = x
		}
	}
	return out
}()

// Known reports a permission in the catalogue; a route that names any other fails its test.
func Known(key string) bool { _, ok := permByKey[key]; return ok }

// AdminRole may do everything, everywhere, and can't be edited.
const AdminRole = "admin"

type systemRole struct {
	Key, Name, Description string
	Perms                  []string
}

// SystemRoles are seeded into every hospital (Doc 05 §4.3). The hospital may change their permissions.
var SystemRoles = []systemRole{
	{"branch_manager", "Branch Manager", "Everything at one branch except roles and admins", nil},
	{"hr_manager", "HR Manager", "Employees, attendance, leave and payroll", []string{"staff:read", "staff:create", "staff:update",
		"attendance:read", "attendance:record", "attendance:approve", "leave:approve", "shift:manage", "payroll:read", "payroll:process", "payslip:publish"}},
	{"receptionist", "Receptionist", "Front desk: patients, appointments, invoices", []string{"patient:read", "patient:create", "patient:update",
		"doctor:read", "appointment:read", "appointment:create", "appointment:cancel", "invoice:create", "prescription:upload"}},
	{"accountant", "Accountant", "Billing, collections, refunds and payroll view", []string{"invoice:create", "payment:collect", "payment:refund",
		"report:finance", "payroll:read"}},
	{"doctor", "Doctor", "Consultations, prescriptions, orders", []string{"patient:read", "doctor:read", "appointment:read", "encounter:write",
		"prescription:write", "prescription:upload", "lab:order", "bed:manage"}},
	{"nurse", "Nurse", "Ward care, vitals, emergency triage", []string{"patient:read", "appointment:read", "bed:manage", "emergency:manage", "prescription:upload"}},
	{"pharmacist", "Pharmacy account", "Prescriptions sent to the pharmacy, dispensing and its sales", []string{"pharmacy:manage"}},
	{"lab_tech", "Lab Technician", "Lab orders and results", []string{"patient:read", "lab:result"}},
	{"employee", "Employee (basic)", "Self-service only: own attendance, leave and payslips", []string{}},
}

// The Branch Manager has everything but handing out access and the hospital-wide admin pages.
var notForBranchManager = []string{"role:assign", "role:manage", "settings:manage", "channels:manage", "subscription:view", "audit:view"}

func init() {
	for _, g := range Catalogue {
		for _, x := range g.Perms {
			if !slices.Contains(notForBranchManager, x.Key) {
				SystemRoles[0].Perms = append(SystemRoles[0].Perms, x.Key)
			}
		}
	}
}

// JobTypes are what someone does; each suggests a role.
var JobTypes = map[string]string{
	"doctor": "doctor", "nurse": "nurse", "hr": "hr_manager", "receptionist": "receptionist", "accountant": "accountant",
	"pharmacist": "pharmacist", "lab_tech": "lab_tech", "administration": AdminRole, "support": "employee",
}
