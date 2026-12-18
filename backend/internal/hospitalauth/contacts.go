package hospitalauth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/tenant"
)

// Contact is a hospital admin, as staff and HMS's own reminders reach them.
type Contact struct {
	Name  string `json:"name"`
	Email string `json:"-"`
	Phone string `json:"phone"`
}

// Subscriptions is step 08's view of a hospital, kept behind an interface: that module needs this one.
type Subscriptions interface {
	// Ended: only the routes marked WhenEnded still work.
	Ended(ctx context.Context, t tenant.Tenant) (bool, error)
	// Summary is what auth/me shows; nil when the hospital has no subscription.
	Summary(ctx context.Context, t tenant.Tenant) (any, error)
}

// Admins gives a hospital's active admins, oldest first.
func (s *Service) Admins(ctx context.Context, id uuid.UUID) (out []Contact, err error) {
	err = s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.Admins(ctx, id)
		for _, u := range rows {
			if u.Status == "active" {
				out = append(out, Contact{u.Name, u.Email, text(u.Phone)})
			}
		}
		return err
	})
	return out, err
}

// Logins counts the hospital's accounts that can sign in, as its plan limits them.
func (s *Service) Logins(ctx context.Context, id uuid.UUID) (n int64, err error) {
	err = s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		n, err = q.CountUsers(ctx, id)
		return err
	})
	return n, err
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// RoleUse is one role's people, and how many of them signed in lately.
type RoleUse struct {
	Name   string `json:"name"`
	People int64  `json:"people"`
	Active int64  `json:"active"`
}

// Use counts a hospital's people for the console's Usage tab: by role, and active since a time.
func (s *Service) Use(ctx context.Context, id uuid.UUID, since time.Time) (roles []RoleUse, active int64, err error) {
	roles = []RoleUse{}
	err = s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.UsageByRole(ctx, hospitaldb.UsageByRoleParams{TenantID: id, Since: since})
		if err != nil {
			return err
		}
		for _, r := range rows {
			roles = append(roles, RoleUse{r.Name, r.People, r.Active})
		}
		active, err = q.ActiveUsers(ctx, hospitaldb.ActiveUsersParams{TenantID: id, Since: since})
		return err
	})
	return roles, active, err
}

// AdminSafety per hospital: active admins, and those without a security question (only the
// emailed code protects them on a new device).
type AdminSafety struct{ Active, NoQuestion int }

func (s *Service) AdminSafety(ctx context.Context) (map[uuid.UUID]AdminSafety, error) {
	out := map[uuid.UUID]AdminSafety{}
	err := s.console(ctx, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.AdminSafety(ctx)
		for _, r := range rows {
			out[r.TenantID] = AdminSafety{int(r.Active), int(r.NoQuestion)}
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("admin safety: %w", err)
	}
	return out, nil
}

type Person struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// People are the hospital's active accounts, for pickers such as head of department. tx is the
// caller's db.InTenant transaction.
func People(ctx context.Context, tx pgx.Tx) ([]Person, error) {
	rows, err := hospitaldb.New(tx).ActivePeople(ctx)
	if err != nil {
		return nil, fmt.Errorf("people: %w", err)
	}
	out := make([]Person, 0, len(rows))
	for _, r := range rows {
		out = append(out, Person{r.ID, r.Name})
	}
	return out, nil
}

// Doctor is an employed person with job type doctor, for the doctors module. BranchID is their home branch.
type Doctor struct {
	ID           uuid.UUID
	Code, Name   string
	BranchID     *uuid.UUID
	DepartmentID *uuid.UUID
	HasLogin     bool
}

// Doctors lists them; tx is the caller's db.InTenant transaction.
func Doctors(ctx context.Context, tx pgx.Tx) ([]Doctor, error) {
	rows, err := hospitaldb.New(tx).DoctorPeople(ctx)
	if err != nil {
		return nil, fmt.Errorf("doctors: %w", err)
	}
	out := make([]Doctor, 0, len(rows))
	for _, r := range rows {
		out = append(out, Doctor{r.ID, r.Code, r.Name, r.BranchID, r.DepartmentID, r.Status != "none"})
	}
	return out, nil
}

// DoctorByID returns pgx.ErrNoRows when id isn't an employed doctor of this hospital.
func DoctorByID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Doctor, error) {
	r, err := hospitaldb.New(tx).DoctorPerson(ctx, id)
	if err != nil {
		return Doctor{}, err
	}
	return Doctor{r.ID, r.Code, r.Name, r.BranchID, r.DepartmentID, r.Status != "none"}, nil
}

// NamesOf gives the names of these accounts, active or not (who signed a record stays named).
func NamesOf(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := hospitaldb.New(tx).NamesOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("names: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

// ContactOf is how to reach one account, such as the doctor to alert about a critical result.
func ContactOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Contact, error) {
	r, err := hospitaldb.New(tx).UserContact(ctx, id)
	if err != nil {
		return Contact{}, fmt.Errorf("contact: %w", err)
	}
	return Contact{r.Name, r.Email, text(r.Phone)}, nil
}

// Employee is anyone on the hospital's staff list, with a login or not.
type Employee struct {
	ID           uuid.UUID
	Code, Name   string
	JobType      string
	BranchID     *uuid.UUID
	DepartmentID *uuid.UUID
	Joined       *time.Time
	Employed     bool
	Email, Phone string
}

// Employees lists them all, those who left too; tx is the caller's db.InTenant transaction.
func Employees(ctx context.Context, tx pgx.Tx) ([]Employee, error) {
	rows, err := hospitaldb.New(tx).EmployeeList(ctx)
	if err != nil {
		return nil, fmt.Errorf("employees: %w", err)
	}
	out := make([]Employee, 0, len(rows))
	for _, r := range rows {
		out = append(out, Employee{r.ID, r.Code, r.Name, r.JobType, r.BranchID, r.DepartmentID, r.JoinedOn, r.Employed, r.Email, text(r.Phone)})
	}
	return out, nil
}

// Holders are the people to tell about work waiting for perm at a branch. Admins are told only when
// nobody else can do it.
func Holders(ctx context.Context, tx pgx.Tx, perm string, branch uuid.UUID) ([]uuid.UUID, error) {
	rows, err := hospitaldb.New(tx).Holders(ctx, hospitaldb.HoldersParams{Branch: branch, Perm: perm})
	if err != nil {
		return nil, fmt.Errorf("holders: %w", err)
	}
	var staff, admins []uuid.UUID
	for _, r := range rows {
		if r.FullAccess {
			admins = append(admins, r.ID)
		} else {
			staff = append(staff, r.ID)
		}
	}
	if len(staff) > 0 {
		return staff, nil
	}
	return admins, nil
}
