package patients

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Mover moves one module's records from a temporary patient to the real one, inside the merge's
// transaction, and says how many it moved. Each module brings its own (main.go wires them).
type Mover struct {
	Name string
	Move func(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (int64, error)
}

var (
	errNotTemporary = &httpx.Error{Status: http.StatusConflict, Code: "not_temporary", Message: "Only a temporary emergency record can be merged into another patient."}
	errMerged       = &httpx.Error{Status: http.StatusConflict, Code: "merged", Message: "This record was already merged into another patient."}
	errMergeSelf    = &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "invalid_input", Message: "Choose a different patient.",
		Fields: validate.Fields{"into": "Choose a different patient."}}
	errMergeClash = &httpx.Error{Status: http.StatusConflict, Code: "merge_clash",
		Message: "Both records have something that can only exist once (an open admission or emergency visit). Close one of them first."}
)

// Temp is an emergency patient registered with what is known: maybe not even a name.
type Temp struct {
	Name   string // "" → "Unknown male (~30)"
	Sex    string
	Age    *int
	Branch uuid.UUID
	Key    uuid.UUID
	By     uuid.UUID
	Now    time.Time
}

// TempName is what an unnamed emergency patient is called until identified.
func TempName(sex string, age *int) string {
	who := map[string]string{"F": "female", "M": "male", "O": "person"}[sex]
	if age == nil {
		return "Unknown " + who
	}
	return fmt.Sprintf("Unknown %s (~%d)", who, *age)
}

// AddTemporary registers a temporary record (no phone) inside the caller's transaction.
// The same key returns the same record.
func AddTemporary(ctx context.Context, tx pgx.Tx, in Temp) (Summary, error) {
	q := patientsdb.New(tx)
	if old, err := q.ByClientKey(ctx, in.Key); err == nil {
		return Get(ctx, tx, old.ID, in.Now)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Summary{}, fmt.Errorf("by key: %w", err)
	}
	n, err := q.NextMRN(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("next mrn: %w", err)
	}
	name := in.Name
	if name == "" {
		name = TempName(in.Sex, in.Age)
	}
	var dob *time.Time
	if in.Age != nil {
		d := in.Now.UTC().AddDate(-*in.Age, -6, 0) // an estimate, half a year past the last birthday
		d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		dob = &d
	}
	p, err := q.AddTemporary(ctx, patientsdb.AddTemporaryParams{Mrn: MRN(MRNPrefix(tenant.From(ctx).Slug), n), Name: name, Dob: dob, Sex: in.Sex,
		HomeBranchID: in.Branch, ClientKey: in.Key, CreatedBy: in.By})
	if err != nil {
		return Summary{}, fmt.Errorf("add temporary: %w", err)
	}
	if err := saveTerms(ctx, q, p.ID, p.Name, "", p.Mrn); err != nil {
		return Summary{}, err
	}
	return Summary{ID: p.ID, MRN: p.Mrn, Name: p.Name, Sex: p.Sex, Age: AgeOn(p.Dob, in.Now), Born: p.Dob, Temporary: true}, nil
}

type mergeBody struct {
	Into   string `json:"into"`
	Reason string `json:"reason"`
	into   uuid.UUID
}

func (b *mergeBody) Validate(f validate.Fields) {
	if id, err := uuid.Parse(b.Into); err != nil {
		f.Add("into", "Choose the patient this person really is.")
	} else {
		b.into = id
	}
	f.Text("reason", &b.Reason, 200)
	if f["reason"] == "" && len([]rune(b.Reason)) < 3 {
		f.Add("reason", "Say how they were identified.")
	}
}

// handleMerge moves everything of a temporary emergency record to the real patient. It can't be
// undone, so it needs the password again (route) and is audited with the counts per module.
func (s *Service) handleMerge(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b mergeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	moved := map[string]int64{}
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		from, err := s.patient(ctx, q, r, true)
		if err != nil {
			return err
		}
		if from.MergedInto != nil {
			if *from.MergedInto == b.into {
				moved = nil // already done: the same request again
				return nil
			}
			return errMerged
		}
		if !from.Temporary {
			return errNotTemporary
		}
		if from.ID == b.into {
			return errMergeSelf
		}
		into, err := q.LockPatient(ctx, b.into)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Invalid(validate.Fields{"into": "This patient isn't in your list."})
		}
		if err != nil {
			return fmt.Errorf("into: %w", err)
		}
		if into.MergedInto != nil {
			return httpx.Invalid(validate.Fields{"into": "That record was itself merged; choose the patient it went to."})
		}
		if err := q.StartMerge(ctx); err != nil {
			return fmt.Errorf("start merge: %w", err)
		}
		own := []Mover{{"files", func(ctx context.Context, _ pgx.Tx, f, i uuid.UUID) (int64, error) {
			return q.MoveFiles(ctx, patientsdb.MoveFilesParams{FromID: f, IntoID: i})
		}}, {"identifiers", func(ctx context.Context, _ pgx.Tx, f, i uuid.UUID) (int64, error) {
			return q.MoveIdentifiers(ctx, patientsdb.MoveIdentifiersParams{FromID: f, IntoID: i})
		}}, {"kin", func(ctx context.Context, _ pgx.Tx, f, i uuid.UUID) (int64, error) {
			return q.MoveKin(ctx, patientsdb.MoveKinParams{FromID: f, IntoID: i})
		}}, {"insurance", func(ctx context.Context, _ pgx.Tx, f, i uuid.UUID) (int64, error) {
			return q.MoveInsurance(ctx, patientsdb.MoveInsuranceParams{FromID: f, IntoID: i})
		}}}
		for _, m := range append(own, s.Movers...) {
			n, err := m.Move(ctx, tx, from.ID, into.ID)
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				return errMergeClash
			}
			if err != nil {
				return fmt.Errorf("move %s: %w", m.Name, err)
			}
			if n > 0 {
				moved[m.Name] = n
			}
		}
		if err := q.EndMerge(ctx); err != nil {
			return fmt.Errorf("end merge: %w", err)
		}
		if err := q.MergeAllergies(ctx, patientsdb.MergeAllergiesParams{ID: into.ID, Extra: from.Allergies}); err != nil {
			return fmt.Errorf("allergies: %w", err)
		}
		if err := q.MarkMerged(ctx, patientsdb.MarkMergedParams{ID: from.ID, MergedInto: &into.ID}); err != nil {
			return fmt.Errorf("mark merged: %w", err)
		}
		if err := q.DropTerms(ctx, from.ID); err != nil {
			return fmt.Errorf("drop terms: %w", err)
		}
		counts, err := json.Marshal(moved)
		if err != nil {
			return fmt.Errorf("counts: %w", err)
		}
		if err := q.AddMerge(ctx, patientsdb.AddMergeParams{FromID: from.ID, IntoID: into.ID, Moved: counts, Reason: b.Reason, ByUser: p.User.ID, At: s.Now()}); err != nil {
			return fmt.Errorf("add merge: %w", err)
		}
		details := map[string]string{"into": into.ID.String(), "moved": string(counts)}
		return s.record(ctx, tx, r, "merged", from.ID, details)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"into": b.into, "moved": moved})
	return nil
}
