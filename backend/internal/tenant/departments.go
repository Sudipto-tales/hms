package tenant

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/httpx"
	"hms/internal/tenant/tenantdb"
)

// Departments are the tenant module's, like branches; tx is the caller's db.InTenant transaction.

type Department struct {
	ID       uuid.UUID  `json:"id"`
	BranchID uuid.UUID  `json:"branchId"`
	Name     string     `json:"name"`
	Location string     `json:"location"`
	Clinical bool       `json:"clinical"`
	HeadID   *uuid.UUID `json:"headId"`
	Active   bool       `json:"active"`
}

var (
	ErrDepartmentName = &httpx.Error{Status: http.StatusConflict, Code: "department_exists", Message: "This branch already has a department with this name."}
	ErrNoDepartment   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such department."}
)

// DepartmentsOf lists one branch's departments, or every branch's when branch is nil.
func DepartmentsOf(ctx context.Context, tx pgx.Tx, t Tenant, branch *uuid.UUID) ([]Department, error) {
	rows, err := tenantdb.New(tx).Departments(ctx, tenantdb.DepartmentsParams{TenantID: t.ID, Branch: branch})
	if err != nil {
		return nil, fmt.Errorf("departments: %w", err)
	}
	out := make([]Department, 0, len(rows))
	for _, r := range rows {
		out = append(out, Department{r.ID, r.BranchID, r.Name, r.Location, r.Clinical, r.HeadUserID, r.Status == "active"})
	}
	return out, nil
}

func (d Department) taken(ctx context.Context, q *tenantdb.Queries, t Tenant) error {
	taken, err := q.DepartmentTaken(ctx, tenantdb.DepartmentTakenParams{TenantID: t.ID, BranchID: d.BranchID, Name: d.Name, ID: d.ID})
	if err != nil {
		return fmt.Errorf("department name: %w", err)
	}
	if taken {
		return ErrDepartmentName
	}
	return nil
}

func AddDepartment(ctx context.Context, tx pgx.Tx, t Tenant, d Department) (uuid.UUID, error) {
	q := tenantdb.New(tx)
	if err := d.taken(ctx, q, t); err != nil {
		return uuid.Nil, err
	}
	id, err := q.NewDepartment(ctx, tenantdb.NewDepartmentParams{TenantID: t.ID, BranchID: d.BranchID, Name: d.Name, Location: d.Location, Clinical: d.Clinical, HeadUserID: d.HeadID})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrDepartmentName
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("add department: %w", err)
	}
	return id, nil
}

// EditDepartment keeps the department in its branch.
func EditDepartment(ctx context.Context, tx pgx.Tx, t Tenant, d Department) error {
	q := tenantdb.New(tx)
	if err := d.taken(ctx, q, t); err != nil {
		return err
	}
	status := "inactive"
	if d.Active {
		status = "active"
	}
	_, err := q.EditDepartment(ctx, tenantdb.EditDepartmentParams{TenantID: t.ID, ID: d.ID, Name: d.Name, Location: d.Location, Clinical: d.Clinical, HeadUserID: d.HeadID, Status: status})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoDepartment
	}
	if err != nil {
		return fmt.Errorf("edit department: %w", err)
	}
	return nil
}
