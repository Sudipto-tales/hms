package hospitalauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errNoRole     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "No such role."}
	errRoleLocked = &httpx.Error{Status: http.StatusConflict, Code: "role_locked", Message: "Admin always has every permission and can't be edited. Clone it into a custom role instead."}
	errRoleSystem = &httpx.Error{Status: http.StatusConflict, Code: "system_role", Message: "Built-in roles can't be deleted."}
	errRoleInUse  = &httpx.Error{Status: http.StatusConflict, Code: "role_in_use", Message: "Move its employees to another role first."}
)

func (s *Service) roleRoutes(r routes) {
	r(http.MethodGet, "/roles", "role:manage", s.handleRoles)
	r(http.MethodPost, "/roles", "role:manage", s.handleAddRole)
	r(http.MethodPut, "/roles/{id}", "role:manage", s.handleEditRole)
	r(http.MethodDelete, "/roles/{id}", "role:manage", s.handleDropRole)
}

// SeedRoles gives a hospital the admin and system roles it lacks. Roles it has keep their permissions.
func (s *Service) SeedRoles(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant) error {
	if err := q.AddAdminRole(ctx, t.ID); err != nil {
		return err
	}
	for _, r := range SystemRoles {
		key := r.Key
		id, err := q.SeedRole(ctx, hospitaldb.SeedRoleParams{TenantID: t.ID, Name: r.Name, SystemKey: &key, Description: r.Description})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("seed role %s: %w", r.Key, err)
		}
		if err := q.AddRolePerms(ctx, hospitaldb.AddRolePermsParams{TenantID: t.ID, RoleID: id, Perms: r.Perms}); err != nil {
			return err
		}
	}
	return nil
}

// SeedAllRoles runs at start-up, for hospitals made before system roles existed.
func (s *Service) SeedAllRoles(ctx context.Context) error {
	all, err := s.Tenants.All(ctx)
	if err != nil {
		return err
	}
	for _, t := range all {
		if err := s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error { return s.SeedRoles(ctx, q, t) }); err != nil {
			return err
		}
	}
	return nil
}

// on: the modules the hospital has, so the picker can grey out the rest.
func (s *Service) modulesOn(ctx context.Context, t tenant.Tenant) (map[string]bool, error) {
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return nil, err
	}
	on := map[string]bool{}
	for k := range st.Modules {
		on[k] = true
	}
	return on, nil
}

func (s *Service) handleRoles(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var out struct {
		Roles     []roleOut       `json:"roles"`
		Catalogue []PermGroup     `json:"catalogue"`
		Modules   map[string]bool `json:"modules"`
	}
	var err error
	if out.Modules, err = s.modulesOn(ctx, t); err != nil {
		return err
	}
	out.Catalogue = Catalogue
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		out.Roles, err = s.roleList(ctx, q, t)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type roleBody struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	From        string `json:"from"` // a role to copy the permissions of

	from *uuid.UUID
}

func (b *roleBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 60)
	if len([]rune(b.Name)) < 3 {
		f.Add("name", "Give the role a name (3+ characters).")
	}
	f.Optional("description", &b.Description, 200)
	b.from = optionalID(f, "from", b.From)
}

func (s *Service) nameFree(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, name string, id uuid.UUID) error {
	taken, err := q.RoleNameTaken(ctx, hospitaldb.RoleNameTakenParams{TenantID: t.ID, Name: name, ID: id})
	if err == nil && taken {
		return &httpx.Error{Status: http.StatusConflict, Code: "role_exists", Message: "A role with this name exists.",
			Fields: validate.Fields{"name": "A role with this name exists."}}
	}
	return err
}

// mayAdd: nobody can put into a role what they can't do everywhere themselves (Doc 05 §4.4).
func mayAdd(p Principal, perms []string, on map[string]bool) error {
	for _, k := range perms {
		x, ok := permByKey[k]
		switch {
		case !ok:
			return httpx.Invalid(validate.Fields{"perms": "Unknown permission " + k + "."})
		case x.Module != "" && !on[x.Module]:
			return &httpx.Error{Status: http.StatusConflict, Code: "module_off", Message: fmt.Sprintf("“%s” needs a module your plan doesn't have.", x.Label)}
		case !p.Everywhere(k):
			return &httpx.Error{Status: http.StatusForbidden, Code: "beyond_own", Message: fmt.Sprintf("You can't give “%s”: you don't have it yourself at every branch.", x.Label)}
		}
	}
	return nil
}

func (s *Service) handleAddRole(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b roleBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	on, err := s.modulesOn(ctx, t)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		var perms []string
		if b.from != nil {
			src, err := q.LockRole(ctx, hospitaldb.LockRoleParams{TenantID: t.ID, ID: *b.from})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Invalid(validate.Fields{"from": "Choose a role from the list."})
			}
			if err != nil {
				return err
			}
			if str(src.SystemKey) == AdminRole {
				perms = allPerms()
			} else if perms, err = q.RolePerms(ctx, hospitaldb.RolePermsParams{TenantID: t.ID, RoleID: src.ID}); err != nil {
				return err
			}
			// A module that's off has nothing to copy yet.
			perms = slices.DeleteFunc(perms, func(k string) bool { m := permByKey[k].Module; return m != "" && !on[m] })
		}
		if err := mayAdd(p, perms, on); err != nil {
			return err
		}
		if err := s.nameFree(ctx, q, t, b.Name, uuid.Nil); err != nil {
			return err
		}
		var err error
		id, err = q.NewRole(ctx, hospitaldb.NewRoleParams{TenantID: t.ID, Name: b.Name, Description: b.Description})
		if errors.Is(err, pgx.ErrNoRows) { // the same name, saved a moment ago
			return &httpx.Error{Status: http.StatusConflict, Code: "role_exists", Message: "A role with this name exists.", Fields: validate.Fields{"name": "A role with this name exists."}}
		}
		if err != nil {
			return err
		}
		if err := q.AddRolePerms(ctx, hospitaldb.AddRolePermsParams{TenantID: t.ID, RoleID: id, Perms: perms}); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, roleEvent(s, p, "role.created", id, c, map[string]string{"name": b.Name, "perms": fmt.Sprint(len(perms))}))
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

func roleEvent(s *Service, p Principal, action string, id uuid.UUID, c httpx.Client, d map[string]string) audit.Event {
	e := s.change(p, action, id, c, d)
	e.TargetType = "role"
	return e
}

type editRoleBody struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Perms       []string `json:"perms"`
}

func (b *editRoleBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 60)
	if len([]rune(b.Name)) < 3 {
		f.Add("name", "Give the role a name (3+ characters).")
	}
	f.Optional("description", &b.Description, 200)
	if b.Perms == nil {
		f.Add("perms", "Send the permissions, even if none.")
	}
	if len(b.Perms) > len(permByKey) {
		f.Add("perms", "Too many permissions.")
	}
	for _, k := range b.Perms {
		if !Known(k) {
			f.Add("perms", "Unknown permission.")
			break
		}
	}
}

func (s *Service) lockedRole(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, r *http.Request) (hospitaldb.Role, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return hospitaldb.Role{}, errNoRole
	}
	role, err := q.LockRole(ctx, hospitaldb.LockRoleParams{TenantID: t.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return role, errNoRole
	}
	return role, err
}

func (s *Service) handleEditRole(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b editRoleBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	on, err := s.modulesOn(ctx, t)
	if err != nil {
		return err
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		role, err := s.lockedRole(ctx, q, t, r)
		if err != nil {
			return err
		}
		if str(role.SystemKey) == AdminRole {
			return errRoleLocked
		}
		if err := s.nameFree(ctx, q, t, b.Name, role.ID); err != nil {
			return err
		}
		had, err := q.RolePerms(ctx, hospitaldb.RolePermsParams{TenantID: t.ID, RoleID: role.ID})
		if err != nil {
			return err
		}
		var add, drop []string
		for _, k := range b.Perms {
			if !slices.Contains(had, k) && !slices.Contains(add, k) {
				add = append(add, k)
			}
		}
		for _, k := range had {
			if !slices.Contains(b.Perms, k) {
				drop = append(drop, k)
			}
		}
		if err := mayAdd(p, add, on); err != nil {
			return err
		}
		if err := q.EditRole(ctx, hospitaldb.EditRoleParams{TenantID: t.ID, ID: role.ID, Name: b.Name, Description: b.Description, At: s.Now()}); err != nil {
			return err
		}
		if err := q.AddRolePerms(ctx, hospitaldb.AddRolePermsParams{TenantID: t.ID, RoleID: role.ID, Perms: add}); err != nil {
			return err
		}
		if err := q.DropRolePerms(ctx, hospitaldb.DropRolePermsParams{TenantID: t.ID, RoleID: role.ID, Perms: drop}); err != nil {
			return err
		}
		d := map[string]string{"name": b.Name}
		if len(add) > 0 {
			d["added"] = fmt.Sprint(add)
		}
		if len(drop) > 0 {
			d["removed"] = fmt.Sprint(drop)
		}
		if err := audit.Tenant(ctx, tx, t.ID, roleEvent(s, p, "role.updated", role.ID, c, d)); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

func (s *Service) handleDropRole(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		role, err := s.lockedRole(ctx, q, t, r)
		if err != nil {
			return err
		}
		if role.SystemKey != nil {
			return errRoleSystem
		}
		n, err := q.DropRole(ctx, hospitaldb.DropRoleParams{TenantID: t.ID, ID: role.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return errRoleInUse
		}
		if err := audit.Tenant(ctx, tx, t.ID, roleEvent(s, p, "role.deleted", role.ID, c, map[string]string{"name": role.Name})); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
