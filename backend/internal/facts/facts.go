// Package facts is what a module hands to the reports module: one day's figure at one branch,
// never a patient. Past days don't change: a credit note or a return counts on its own day.
package facts

import (
	"time"

	"github.com/google/uuid"
)

const (
	Billed     = "billed"     // bills issued
	Credited   = "credited"   // bills cancelled by a credit note
	Sold       = "sold"       // pharmacy counter sales
	Returned   = "returned"   // counter sales brought back
	Taken      = "taken"      // money in less money out; key: the method
	Department = "department" // key: a department's name, or one of the groups below
	Service    = "service"    // key: what the bill line says
	DoctorPaid = "doctor_paid"
	DoctorSeen = "doctor_seen"
	Visits     = "visits" // OPD patients who came
)

// Groups for money that belongs to no department; "@" keeps them apart from names people type.
const (
	GroupPharmacy = "@pharmacy"
	GroupCounter  = "@counter"
)

type Fact struct {
	Branch uuid.UUID
	Day    time.Time
	Kind   string
	Key    string
	Paise  int64
	Count  int64
}
