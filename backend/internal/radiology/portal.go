package radiology

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/radiology/radiologydb"
)

// PatientStudy is one study as its patient sees it: whether the report is signed, never what it says.
type PatientStudy struct {
	ID        uuid.UUID `json:"id"`
	Number    string    `json:"number"`
	Modality  string    `json:"modality"`
	Study     string    `json:"study"`
	OrderedBy string    `json:"orderedBy"`
	OrderedAt time.Time `json:"orderedAt"`
	Ready     bool      `json:"ready"`
}

// OfPatient lists a patient's imaging studies, newest first, without the cancelled ones.
func OfPatient(ctx context.Context, tx pgx.Tx, patient uuid.UUID, now time.Time) ([]PatientStudy, error) {
	q := radiologydb.New(tx)
	rows, err := q.OrdersOfPatient(ctx, patient)
	if err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	rows = slices.DeleteFunc(rows, func(o radiologydb.RadOrder) bool { return o.Status == "cancelled" })
	views, err := view(ctx, tx, q, rows, now)
	if err != nil {
		return nil, err
	}
	out := []PatientStudy{}
	for _, v := range views {
		out = append(out, PatientStudy{v.ID, v.Number, v.Modality, v.Study, v.OrderedBy, v.OrderedAt, v.Version > 0})
	}
	return out, nil
}

// Sheet is a study's printable report.
type Sheet = sheetOut

// PatientReport is the patient's own signed report: text only.
func (s *Service) PatientReport(ctx context.Context, tx pgx.Tx, order, patient uuid.UUID) (Sheet, error) {
	q := radiologydb.New(tx)
	o, err := q.Order(ctx, order)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && o.PatientID != patient {
		return Sheet{}, errNoCritical
	}
	if err != nil {
		return Sheet{}, fmt.Errorf("order: %w", err)
	}
	out, err := sheet(ctx, tx, q, o, s.Now())
	if err == nil && out.Report == nil {
		return Sheet{}, errNoCritical
	}
	return out, err
}
