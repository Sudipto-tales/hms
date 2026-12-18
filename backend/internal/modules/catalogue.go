// Package modules decides what each hospital may use: plans, per-hospital changes, and the kill switch.
package modules

import (
	"maps"
	"slices"
)

type Offer string

const (
	Included Offer = "included"
	AddOn    Offer = "addon"
	No       Offer = "no"
)

// Module is one switchable part of HMS (Doc 08 §2).
type Module struct {
	Key    string           `json:"key"`
	Name   string           `json:"name"`
	Group  string           `json:"group"`
	Core   bool             `json:"core"`  // in every plan
	Built  bool             `json:"built"` // the step that builds it sets this
	Needs  []string         `json:"needs"` // can't work without these (Doc 14 §3)
	Offers map[string]Offer `json:"offers"`
}

// Root holds sign-in, settings and the subscription: switching it off would lock a hospital out.
const Root = "core"

// offers: clinic, shop, hospital; i = included, a = add-on, - = not offered.
func module(key, group, name, offers string, needs ...string) Module {
	o := map[byte]Offer{'i': Included, 'a': AddOn, '-': No}
	return Module{Key: key, Group: group, Name: name, Core: group == "Core", Needs: append([]string{}, needs...),
		Offers: map[string]Offer{"clinic": o[offers[0]], "shop": o[offers[1]], "hospital": o[offers[2]]}}
}

var Catalogue = []Module{
	module(Root, "Core", "Dashboard, settings, subscription, audit log", "iii"),
	module("staff", "Core", "Staff, roles & logins", "iii"),
	module("billing", "Core", "Billing & payments", "iii", "patients"),
	module("channels", "Core", "Email, SMS & WhatsApp", "iii"),
	module("assistant", "Core", "AI assistant", "iii"),
	module("patients", "Clinical", "Patient registry & health card", "i-i"),
	module("doctors", "Clinical", "Doctors & schedules", "i-i", "staff"),
	module("appointments", "Clinical", "Appointments / OPD queue", "i-i", "patients", "doctors"),
	module("emr", "Clinical", "Consultations (EMR)", "i-i", "patients", "doctors"),
	module("prescriptions", "Clinical", "Prescriptions & paper Rx scan", "iai", "patients", "doctors"),
	module("portal", "Clinical", "Patient portal", "a-i", "patients"),
	module("lab", "Clinical", "Laboratory (LIS)", "a-i", "patients"),
	module("radiology", "Clinical", "Radiology (RIS)", "--i", "patients"),
	module("tele", "Clinical", "Teleconsultation", "a-a", "patients", "doctors"),
	module("ipd", "In-patient", "Bed management / IPD", "--i", "patients", "doctors"),
	module("emergency", "In-patient", "Emergency", "--i", "patients"),
	module("nursing", "In-patient", "Nursing & MAR", "--i", "ipd"),
	module("ot", "In-patient", "OT / procedures", "--i", "patients", "doctors"),
	module("insurance", "In-patient", "Insurance & TPA claims", "--a", "billing"),
	module("bloodbank", "In-patient", "Blood bank", "--a", "patients"),
	module("ambulance", "In-patient", "Ambulance & diet", "--a", "patients"),
	module("inventory", "Pharmacy & stock", "Items, stock & expiry", "-ii"),
	module("purchase", "Pharmacy & stock", "Purchase & suppliers", "-ia", "inventory"),
	module("department_use", "Pharmacy & stock", "Department requests & use", "--a", "inventory"),
	module("dispense", "Pharmacy & stock", "Pharmacy queue & dispensing", "aii", "inventory"),
	module("counters", "Pharmacy & stock", "Multi-counter pharmacies", "-ii", "dispense"),
	module("pos", "Pharmacy & stock", "POS counter billing & returns", "-ia", "inventory"),
	module("khata", "Pharmacy & stock", "Customer credit (khata)", "-a-", "pos"),
	module("schedh", "Pharmacy & stock", "Schedule H/H1 register", "-ii", "inventory"),
	module("attendance", "HR & admin", "Attendance & leave", "aai", "staff"),
	module("payroll", "HR & admin", "Payroll & payslips", "aai", "staff"),
	module("shifts", "HR & admin", "Shifts / roster", "-ai", "staff"),
	module("branches", "HR & admin", "Multi-branch", "aai"),
	module("reports", "HR & admin", "Reports & analytics", "aii"),
}

// built lists modules whose step has shipped.
var built = []string{"appointments", "assistant", "attendance", "billing", "counters", "department_use", "dispense", "doctors", "emergency", "emr", "inventory", "ipd", "lab", "patients", "payroll", "portal", "pos", "prescriptions", "radiology", "reports", "schedh", "shifts"}

var byKey = func() map[string]Module {
	out := map[string]Module{}
	for i, m := range Catalogue {
		if slices.Contains(built, m.Key) {
			Catalogue[i].Built, m.Built = true, true
		}
		out[m.Key] = m
	}
	return out
}()

type set = map[string]bool

// chosen is what a hospital gets on paper: core, its plan, then its own changes.
func chosen(plan []string, overrides map[string]bool) set {
	out := set{}
	for _, m := range Catalogue {
		out[m.Key] = m.Core || slices.Contains(plan, m.Key)
	}
	for key, on := range overrides {
		if m, known := byKey[key]; known && !m.Core {
			out[key] = on
		}
	}
	maps.DeleteFunc(out, func(_ string, on bool) bool { return !on })
	return out
}

// broken finds a module that is on while something it needs is off. A category that isn't offered the
// needed module works without it: a medical shop bills without patients.
func broken(on set, category string) (m, need Module, found bool) {
	for _, m := range Catalogue {
		for _, n := range m.Needs {
			if on[m.Key] && !on[n] && byKey[n].Offers[category] != No {
				return m, byKey[n], true
			}
		}
	}
	return m, need, false
}

// settle switches off whatever can't work.
func settle(on set, category string) {
	for {
		m, _, found := broken(on, category)
		if !found {
			return
		}
		delete(on, m.Key)
	}
}

type Status string

const (
	On     Status = "on"
	Paused Status = "paused"
)

// statuses gives every module the hospital has; one that isn't there is off.
func statuses(plan []string, overrides map[string]bool, pauses []string, category string) map[string]Status {
	has := chosen(plan, overrides)
	settle(has, category)
	running := maps.Clone(has)
	for _, key := range pauses {
		delete(running, key)
	}
	running[Root] = true
	settle(running, category)
	out := map[string]Status{}
	for key := range has {
		out[key] = Paused
		if running[key] {
			out[key] = On
		}
	}
	return out
}
