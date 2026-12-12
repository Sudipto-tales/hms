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

// Branches are the tenant module's; settings changes them through these, inside its own
// hospital transaction (tx comes from db.InTenant).

type Branch struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Area   string    `json:"area"`
	Main   bool      `json:"main"`
	Active bool      `json:"active"`
}

var (
	ErrBranchName = &httpx.Error{Status: http.StatusConflict, Code: "branch_exists", Message: "A branch with this name already exists."}
	ErrMainBranch = &httpx.Error{Status: http.StatusConflict, Code: "main_branch", Message: "The main branch can't be closed."}
	ErrNoBranch   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such branch."}
)

func BranchesOf(ctx context.Context, tx pgx.Tx, t Tenant) ([]Branch, error) {
	rows, err := tenantdb.New(tx).Branches(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("branches: %w", err)
	}
	out := make([]Branch, 0, len(rows))
	for _, r := range rows {
		out = append(out, Branch{r.ID, r.Name, r.Area, r.Main, r.Status == "active"})
	}
	return out, nil
}

func CountBranches(ctx context.Context, tx pgx.Tx, t Tenant) (int, error) {
	n, err := tenantdb.New(tx).CountBranches(ctx, t.ID)
	return int(n), err
}

// BranchTaken: another branch (not except) has this name.
func BranchTaken(ctx context.Context, tx pgx.Tx, t Tenant, name string, except uuid.UUID) (bool, error) {
	taken, err := tenantdb.New(tx).BranchNameTaken(ctx, tenantdb.BranchNameTakenParams{TenantID: t.ID, Name: name, ID: except})
	if err != nil {
		return false, fmt.Errorf("branch name: %w", err)
	}
	return taken, nil
}

func AddBranch(ctx context.Context, tx pgx.Tx, t Tenant, name, area string) (uuid.UUID, error) {
	id, err := tenantdb.New(tx).NewBranch(ctx, tenantdb.NewBranchParams{TenantID: t.ID, Name: name, Area: area})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrBranchName
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("add branch: %w", err)
	}
	return id, nil
}

func EditBranch(ctx context.Context, tx pgx.Tx, t Tenant, b Branch) error {
	q := tenantdb.New(tx)
	taken, err := BranchTaken(ctx, tx, t, b.Name, b.ID)
	if err != nil {
		return err
	}
	if taken {
		return ErrBranchName
	}
	status := "inactive"
	if b.Active {
		status = "active"
	}
	_, err = q.EditBranch(ctx, tenantdb.EditBranchParams{TenantID: t.ID, ID: b.ID, Name: b.Name, Area: b.Area, Status: status})
	if errors.Is(err, pgx.ErrNoRows) {
		branches, lerr := BranchesOf(ctx, tx, t)
		if lerr != nil {
			return lerr
		}
		for _, x := range branches {
			if x.ID == b.ID {
				return ErrMainBranch
			}
		}
		return ErrNoBranch
	}
	if err != nil {
		return fmt.Errorf("edit branch: %w", err)
	}
	return nil
}
