// Package movers lists every module's MovePatient, for merging an emergency record (step 21).
// A new module with a patient_id column adds its mover here.
package movers

import (
	"hms/internal/appointments"
	"hms/internal/billing"
	"hms/internal/deptuse"
	"hms/internal/encounters"
	"hms/internal/inventory"
	"hms/internal/ipd"
	"hms/internal/lab"
	"hms/internal/patients"
	"hms/internal/pharmacy"
	"hms/internal/prescriptions"
	"hms/internal/radiology"
)

func All() []patients.Mover {
	return []patients.Mover{
		{Name: "appointments", Move: appointments.MovePatient},
		{Name: "consultations", Move: encounters.MovePatient},
		{Name: "prescriptions", Move: prescriptions.MovePatient},
		{Name: "billing", Move: billing.MovePatient},
		{Name: "lab", Move: lab.MovePatient},
		{Name: "radiology", Move: radiology.MovePatient},
		{Name: "stock", Move: inventory.MovePatient},
		{Name: "pharmacy", Move: pharmacy.MovePatient},
		{Name: "department use", Move: deptuse.MovePatient},
		{Name: "inpatient", Move: ipd.MovePatient},
	}
}
