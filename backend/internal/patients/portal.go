package patients

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
)

// Card is what the patient portal (step 23) shows a person about themselves.
type Card struct {
	ID         uuid.UUID `json:"id"`
	MRN        string    `json:"mrn"`
	Name       string    `json:"name"`
	Sex        string    `json:"sex"`
	Age        *int      `json:"age"`
	Blood      *string   `json:"blood"`
	Phone      string    `json:"phone"` // last 4 digits
	Allergies  string    `json:"allergies"`
	Registered time.Time `json:"registered"`
	Payer      string    `json:"payer"`
	Kin        string    `json:"kin"`
	Branch     string    `json:"branch"`
}

func cardsOf(ctx context.Context, tx pgx.Tx, q *patientsdb.Queries, rows []patientsdb.Patient, now time.Time) ([]Card, error) {
	bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(rows))
	for _, p := range rows {
		c := Card{ID: p.ID, MRN: p.Mrn, Name: p.Name, Sex: p.Sex, Age: AgeOn(p.Dob, now), Blood: p.BloodGroup, Phone: last4(p.Phone), Allergies: p.Allergies, Registered: p.CreatedAt}
		for _, b := range bs {
			if b.ID == p.HomeBranchID {
				c.Branch = b.Name
			}
		}
		if i, err := q.Insurance(ctx, p.ID); err == nil {
			c.Payer = i.Payer
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("insurance: %w", err)
		}
		if k, err := q.Kin(ctx, p.ID); err == nil {
			c.Kin = k.Name
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("kin: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

// WithPhone lists the patients registered with this number. Emergency records not yet identified,
// and records merged into another, are nobody's to see.
func WithPhone(ctx context.Context, tx pgx.Tx, phone string, now time.Time) ([]Card, error) {
	q := patientsdb.New(tx)
	rows, err := q.OwnPhone(ctx, phone)
	if err != nil {
		return nil, fmt.Errorf("with phone: %w", err)
	}
	return cardsOf(ctx, tx, q, rows, now)
}

// CardOf reads one patient's card.
func CardOf(ctx context.Context, tx pgx.Tx, id uuid.UUID, now time.Time) (Card, error) {
	q := patientsdb.New(tx)
	p, err := q.Patient(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (p.Temporary || p.MergedInto != nil) {
		return Card{}, errNoPatient
	}
	if err != nil {
		return Card{}, fmt.Errorf("patient: %w", err)
	}
	cs, err := cardsOf(ctx, tx, q, []patientsdb.Patient{p}, now)
	if err != nil {
		return Card{}, err
	}
	return cs[0], nil
}

// ByMRN finds an identified patient by the number on their card.
func ByMRN(ctx context.Context, tx pgx.Tx, mrn string, now time.Time) (Summary, error) {
	p, err := patientsdb.New(tx).ByMRN(ctx, mrn)
	if errors.Is(err, pgx.ErrNoRows) {
		return Summary{}, errNoPatient
	}
	if err != nil {
		return Summary{}, fmt.Errorf("by mrn: %w", err)
	}
	return Get(ctx, tx, p.ID, now)
}

// IDsWithPhone lists the same patients as WithPhone.
func IDsWithPhone(ctx context.Context, tx pgx.Tx, phone string) ([]uuid.UUID, error) {
	rows, err := patientsdb.New(tx).OwnPhone(ctx, phone)
	if err != nil {
		return nil, fmt.Errorf("with phone: %w", err)
	}
	out := make([]uuid.UUID, 0, len(rows))
	for _, p := range rows {
		out = append(out, p.ID)
	}
	return out, nil
}
