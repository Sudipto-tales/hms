package lab

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/lab/labdb"
)

// PatientOrder is one lab order as its patient sees it: what is ready, what isn't. Never a value.
type PatientOrder struct {
	ID        uuid.UUID `json:"id"`
	Number    string    `json:"number"`
	OrderedBy string    `json:"orderedBy"`
	OrderedAt time.Time `json:"orderedAt"`
	Ready     []string  `json:"ready"`
	Pending   []string  `json:"pending"`
}

// OfPatient lists a patient's lab orders, newest first, without the cancelled tests.
func OfPatient(ctx context.Context, tx pgx.Tx, patient uuid.UUID) ([]PatientOrder, error) {
	q := labdb.New(tx)
	orders, err := q.OrdersOfPatient(ctx, patient)
	if err != nil {
		return nil, fmt.Errorf("orders: %w", err)
	}
	ids, docs := []uuid.UUID{}, []uuid.UUID{}
	for _, o := range orders {
		ids = append(ids, o.ID)
		if o.DoctorID != nil {
			docs = append(docs, *o.DoctorID)
		}
	}
	items, err := q.ItemsOfOrders(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("items: %w", err)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, docs)
	if err != nil {
		return nil, err
	}
	out := []PatientOrder{}
	for _, o := range orders {
		v := PatientOrder{ID: o.ID, Number: o.Number, OrderedBy: o.OutsideDoctor, OrderedAt: o.CreatedAt, Ready: []string{}, Pending: []string{}}
		if o.DoctorID != nil {
			v.OrderedBy = names[*o.DoctorID]
		}
		for _, x := range items {
			switch {
			case x.OrderID != o.ID || x.Status == "cancelled":
			case x.Status == "released":
				v.Ready = append(v.Ready, x.Name)
			default:
				v.Pending = append(v.Pending, x.Name)
			}
		}
		if len(v.Ready)+len(v.Pending) > 0 {
			out = append(out, v)
		}
	}
	return out, nil
}

// Report is an order's printable report.
type Report = reportOut

// PatientReport is the patient's own order, verified results only.
func (s *Service) PatientReport(ctx context.Context, tx pgx.Tx, order, patient uuid.UUID) (Report, error) {
	q := labdb.New(tx)
	o, err := q.Order(ctx, order)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && o.PatientID != patient {
		return Report{}, errNoOrder
	}
	if err != nil {
		return Report{}, fmt.Errorf("order: %w", err)
	}
	out, err := s.report(ctx, tx, q, o, s.Now())
	if err == nil && len(out.Tests) == 0 {
		return Report{}, errNoOrder
	}
	return out, err
}
