package hospitalauth

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/tenant"
)

// Grants is what a person's roles allow: at one branch, or everywhere.
type Grants struct {
	wide bool // some role holds at every branch
	all  map[string]bool
	at   map[uuid.UUID]map[string]bool
}

func (s *Service) grants(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, user uuid.UUID) (Grants, error) {
	rows, err := q.Grants(ctx, hospitaldb.GrantsParams{TenantID: t.ID, UserID: user})
	if err != nil {
		return Grants{}, err
	}
	g := Grants{all: map[string]bool{}, at: map[uuid.UUID]map[string]bool{}}
	for _, r := range rows {
		set := g.all
		if r.BranchID == nil {
			g.wide = true
		} else {
			if g.at[*r.BranchID] == nil {
				g.at[*r.BranchID] = map[string]bool{}
			}
			set = g.at[*r.BranchID]
		}
		if r.Perm != nil {
			set[*r.Perm] = true
		}
	}
	return g, nil
}

// principalOf adds the person's grants.
func (s *Service) principalOf(ctx context.Context, t tenant.Tenant, p hospitaldb.PersonRow) (out Principal, err error) {
	out = Principal{User: p.User, Admin: p.Admin, Accepted: p.Accepted}
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		out.grants, err = s.grants(ctx, q, t, p.User.ID)
		return err
	})
	return out, err
}

// Can: allowed at the branch the browser works in.
func (p Principal) Can(perm string) bool { return p.CanAt(perm, p.Branch) }

// CanAt: allowed at this branch; nil: only what holds everywhere counts.
func (p Principal) CanAt(perm string, branch *uuid.UUID) bool {
	if p.Admin || p.grants.all[perm] {
		return true
	}
	return branch != nil && p.grants.at[*branch][perm]
}

// Everywhere: allowed at every branch.
func (p Principal) Everywhere(perm string) bool { return p.Admin || p.grants.all[perm] }

// Perms lists what the person may do at the current branch.
func (p Principal) Perms() []string {
	out := []string{}
	for _, g := range Catalogue {
		for _, x := range g.Perms {
			if p.Can(x.Key) {
				out = append(out, x.Key)
			}
		}
	}
	return out
}

func (p Principal) wide() bool { return p.Admin || p.grants.wide }

// BranchHeader names the branch the browser works in.
const BranchHeader = "X-Branch-Id"

var errBranch = &httpx.Error{Status: http.StatusForbidden, Code: "branch_forbidden", Message: "You have no access at this branch."}

// branchOf reads the browser's branch: one of the person's, or any open one for someone who works everywhere.
func (s *Service) branchOf(r *http.Request, p Principal) (*uuid.UUID, error) {
	raw := r.Header.Get(BranchHeader)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, errBranch
	}
	if _, ok := p.grants.at[id]; ok && !p.wide() {
		return &id, nil
	}
	bs, err := s.branchesFor(r.Context(), tenant.From(r.Context()), p)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(bs, func(b tenant.Branch) bool { return b.ID == id }) {
		return nil, errBranch
	}
	return &id, nil
}

// branchesFor lists the open branches where the person has a role.
func (s *Service) branchesFor(ctx context.Context, t tenant.Tenant, p Principal) (out []tenant.Branch, err error) {
	var all []tenant.Branch
	err = s.in(ctx, t, func(tx pgx.Tx, _ *hospitaldb.Queries) error {
		all, err = tenant.BranchesOf(ctx, tx, t)
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, b := range all {
		if _, here := p.grants.at[b.ID]; b.Active && (p.wide() || here) {
			out = append(out, b)
		}
	}
	return out, nil
}
