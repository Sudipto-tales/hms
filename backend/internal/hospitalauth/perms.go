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
		p("payroll:process", "Run payroll", "payroll"), p("payroll:approve", "Approve a pay run", "payroll"), p("payslip:publish", "Publish payslips", "payroll")}},
	{"Patients & appointments", "calendar-check", []Perm{
		p("patient:read", "View patients", "patients"), p("patient:create", "Register patients", "patients"),
		p("patient:update", "Edit patient details", "patients"), p("patient:merge", "Merge emergency records into a patient", "emergency"), p("portal:approve", "Approve family members on the patient portal", "portal"),
		p("doctor:read", "View doctors & schedules", "doctors"), p("doctor:create", "Add doctors", "doctors"),
		p("doctor:update", "Edit doctors", "doctors"), p("schedule:manage", "Doctor schedules & leave", "doctors"),
		p("appointment:read", "View appointments", "appointments"), p("appointment:create", "Book & reschedule", "appointments"),
		p("appointment:cancel", "Cancel appointments", "appointments"), p("queue:run", "Run the OPD queue: call in, complete", "appointments")}},
	{"Clinical", "stethoscope", []Perm{
		p("encounter:read", "View consultation records", "emr"), p("encounter:write", "Write & sign consultations", "emr"), p("prescription:read", "View prescriptions", "prescriptions"), p("prescription:write", "Write & sign prescriptions", "prescriptions"),
		p("prescription:upload", "Upload paper prescriptions", "prescriptions"), p("lab:order", "Order lab & imaging", "lab"),
		p("lab:read", "View lab orders & reports", "lab"), p("lab:result", "Collect samples & enter lab results", "lab"),
		p("lab:verify", "Verify & release lab reports", "lab"), p("lab:setup", "Lab tests & reference ranges", "lab"),
		p("rad:order", "Order imaging", "radiology"), p("rad:read", "View imaging orders & reports", "radiology"), p("rad:work", "Run scans & upload images", "radiology"),
		p("rad:report", "Write & sign imaging reports", "radiology"), p("bed:manage", "Bed board: admit, transfer, discharge", "ipd"),
		p("ward:manage", "Set up wards & beds", "ipd"), p("discharge:sign", "Write & sign discharge summaries", "ipd"),
		p("emergency:manage", "Emergency triage", "emergency"), p("pharmacy:manage", "Pharmacy queue, dispensing & sales", "dispense")}},
	{"Pharmacy", "pill", []Perm{
		p("pos:sell", "Sell at the pharmacy counter (POS)", "pos"), p("pos:return", "Sale returns & refunds", "pos"),
		p("schedule_h:read", "Schedule H1 register", "schedh"), p("pharmacy:admin", "Add, edit & pause pharmacies", "dispense")}},
	{"Items & stock", "boxes", []Perm{
		p("stock:view", "View items & stock", "inventory"), p("item:manage", "Item list, stock places & reorder levels", "inventory"),
		p("stock:receive", "Receive stock (GRN) & incoming transfers", "inventory"), p("stock:transfer", "Send stock to another place", "inventory"),
		p("stock:adjust", "Adjust, count & write off stock; return to supplier", "inventory"),
		p("stock:approve", "Approve write-offs & count differences above the limit", "inventory"),
		p("purchase:create", "Suppliers & purchase orders", "inventory"), p("purchase:approve", "Approve purchase orders above the limit", "inventory"),
		p("supplier:pay", "Record supplier payments", "inventory"), p("item:request", "Ask the store for items & receive them", "department_use"),
		p("item:issue", "Issue items to wards & labs", "department_use"), p("item:use", "Use items on patients or in the department", "department_use")}},
	{"Billing & finance", "receipt", []Perm{
		p("invoice:create", "Build & issue bills", "billing"), p("charge:add", "Add charges from the price list", "billing"),
		p("charge:cancel", "Cancel unbilled charges", "billing"), p("invoice:discount", "Give discounts on bills", "billing"),
		p("invoice:show_diagnosis", "Print the diagnosis on bills", "billing"), p("payment:collect", "Collect payments", "billing"),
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
	{"receptionist", "Receptionist", "Front desk: patients, appointments, invoices", []string{"patient:read", "patient:create", "patient:update", "portal:approve",
		"doctor:read", "appointment:read", "appointment:create", "appointment:cancel", "queue:run", "invoice:create", "charge:add", "payment:collect", "prescription:read", "prescription:upload", "lab:order", "lab:read", "rad:order", "rad:read"}},
	{"accountant", "Accountant", "Billing, collections, refunds and payroll view", []string{"invoice:create", "charge:add", "charge:cancel", "invoice:discount", "invoice:show_diagnosis", "payment:collect", "payment:refund",
		"report:finance", "payroll:read", "stock:view", "supplier:pay", "purchase:approve"}},
	{"doctor", "Doctor", "Consultations, prescriptions, orders", []string{"patient:read", "doctor:read", "appointment:read", "queue:run", "encounter:read", "encounter:write",
		"prescription:read", "prescription:write", "prescription:upload", "lab:order", "lab:read", "rad:order", "rad:read", "bed:manage", "discharge:sign", "emergency:manage"}},
	{"nurse", "Nurse", "Ward care, vitals, emergency triage", []string{"patient:read", "appointment:read", "encounter:read", "bed:manage", "emergency:manage", "prescription:read", "prescription:upload", "item:request", "item:use"}},
	{"pharmacist", "Pharmacy account", "Prescriptions sent to the pharmacy, dispensing and its sales", []string{"pharmacy:manage", "pos:sell", "pos:return", "schedule_h:read", "stock:view", "item:manage", "prescription:read",
		"stock:receive", "stock:transfer", "stock:adjust", "purchase:create", "item:issue"}},
	{"store_keeper", "Store Keeper", "Central store: receiving, transfers, counts, suppliers and purchase orders", []string{"stock:view", "item:manage",
		"stock:receive", "stock:transfer", "stock:adjust", "purchase:create", "item:issue"}},
	{"lab_tech", "Lab Technician", "Lab orders and results", []string{"patient:read", "lab:read", "lab:result", "item:request", "item:use"}},
	{"pathologist", "Pathologist", "Verifies and releases lab reports; keeps the lab's test list", []string{"patient:read", "lab:read", "lab:result", "lab:verify", "lab:setup"}},
	{"radiographer", "Radiographer", "Runs scans and uploads the images", []string{"patient:read", "rad:read", "rad:work"}},
	{"radiologist", "Radiologist", "Writes and signs imaging reports", []string{"patient:read", "rad:read", "rad:work", "rad:report"}},
	{"employee", "Employee (basic)", "Self-service only: own attendance, leave and payslips", []string{}},
}

// The Branch Manager has everything but handing out access and the hospital-wide admin pages.
var notForBranchManager = []string{"role:assign", "role:manage", "settings:manage", "channels:manage", "subscription:view", "audit:view", "payroll:approve"}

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
