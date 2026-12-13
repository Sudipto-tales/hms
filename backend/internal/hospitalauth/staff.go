package hospitalauth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth/hospitaldb"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/password"
	"hms/internal/session"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	errNoStaff     = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "No such employee."}
	errStaffTwin   = &httpx.Error{Status: http.StatusConflict, Code: "staff_exists", Message: "This person is already listed, with the same name and mobile."}
	errAdminOnly   = &httpx.Error{Status: http.StatusForbidden, Code: "admin_only", Message: "Only an admin can change another admin's account."}
	errOwnAccess   = &httpx.Error{Status: http.StatusForbidden, Code: "own_access", Message: "You can't change your own roles or login."}
	errLastAdmin   = &httpx.Error{Status: http.StatusConflict, Code: "last_admin", Message: "This is the hospital's last active admin. Make someone else an admin first."}
	errNotEmployed = &httpx.Error{Status: http.StatusConflict, Code: "not_employed", Message: "Reactivate the employee first."}
	errNoLogin     = &httpx.Error{Status: http.StatusConflict, Code: "no_login", Message: "This employee has no login."}
)

var india = time.FixedZone("IST", 5*60*60+30*60)

func (s *Service) staffRoutes(r routes) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	r(get, "/staff", "staff:read", s.handleStaffList)
	r(get, "/staff/options", "staff:read", s.handleStaffOptions)
	r(post, "/staff", "staff:create", s.handleStaffAdd)
	r(get, "/staff/{id}", "staff:read", s.handleStaffOne)
	r(put, "/staff/{id}", "staff:update", s.handleStaffEdit)
	r(post, "/staff/{id}/deactivate", "staff:deactivate", s.handleEmployed(false))
	r(post, "/staff/{id}/reactivate", "staff:deactivate", s.handleEmployed(true))
	r(post, "/staff/{id}/login", "credential:issue", s.handleIssueLogin)
	r(post, "/staff/{id}/login/request", "staff:update", s.handleRequestLogin)
	r(post, "/staff/{id}/login/disable", "credential:issue", s.handleLoginOnOff(false))
	r(post, "/staff/{id}/login/enable", "credential:issue", s.handleLoginOnOff(true))
	r(post, "/staff/{id}/signout", "credential:issue", s.handleSignOutEverywhere)
	r(put, "/staff/{id}/roles", "role:assign", s.handleSetRoles)
}

type routes func(method, path, perm string, h func(http.ResponseWriter, *http.Request) error)

// ---- reading ----

type roleHeld struct {
	RoleID   uuid.UUID  `json:"roleId"`
	Name     string     `json:"name"`
	Admin    bool       `json:"admin"`
	BranchID *uuid.UUID `json:"branchId"` // nil: every branch
}

type staffOut struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Phone        string     `json:"phone"`
	Username     string     `json:"username"`
	JobType      string     `json:"jobType"`
	DepartmentID *uuid.UUID `json:"departmentId"`
	BranchID     *uuid.UUID `json:"branchId"`
	Gender       string     `json:"gender"`
	JoinedOn     string     `json:"joinedOn"`
	Employed     bool       `json:"employed"`
	// none · invited (link sent) · active · disabled; temporary: signed in with a slip, not yet changed
	Login     string `json:"login"`
	Temporary bool   `json:"temporary"`
	// Waiting for an admin: a login asked for, or a role to choose.
	Owner          bool       `json:"owner"` // the hospital's owner (04d)
	LoginRequested bool       `json:"loginRequested"`
	RolePending    bool       `json:"rolePending"`
	LinkOpen       bool       `json:"linkOpen"`
	LastLogin      *time.Time `json:"lastLogin"`
	Roles          []roleHeld `json:"roles"`
	Self           bool       `json:"self"`
	// HMS support may view as this person (persona), until then; only on one employee's page.
	Support      bool       `json:"support"`
	SupportUntil *time.Time `json:"supportUntil"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func staffOf(u hospitaldb.User, roles []roleHeld, me uuid.UUID) staffOut {
	o := staffOut{ID: u.ID, Code: u.Code, Name: u.Name, Email: u.Email, Phone: str(u.Phone), Username: str(u.Username),
		JobType: u.JobType, DepartmentID: u.DepartmentID, BranchID: u.BranchID, Gender: str(u.Gender), Employed: u.Employed,
		Login: u.Status, Temporary: u.MustChangePassword, LastLogin: u.LastLoginAt, Roles: roles, Self: u.ID == me,
		LoginRequested: u.LoginRequestedAt != nil, RolePending: u.RolePending, Owner: u.Owner}
	if o.Roles == nil {
		o.Roles = []roleHeld{}
	}
	if u.JoinedOn != nil {
		o.JoinedOn = u.JoinedOn.Format(time.DateOnly)
	}
	return o
}

func heldBy(rows []hospitaldb.StaffRolesRow) map[uuid.UUID][]roleHeld {
	out := map[uuid.UUID][]roleHeld{}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], roleHeld{r.RoleID, r.Name, str(r.SystemKey) == AdminRole, r.BranchID})
	}
	return out
}

// scope: someone who holds perm everywhere sees every branch's staff; others only the current branch's.
func scope(p Principal, perm string) *uuid.UUID {
	if p.Everywhere(perm) {
		return nil
	}
	return p.Branch
}

func (s *Service) handleStaffList(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p := r.Context(), tenant.From(r.Context()), From(r.Context())
	branch := scope(p, "staff:read")
	var out []staffOut
	err := s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		rows, err := q.StaffList(ctx, hospitaldb.StaffListParams{TenantID: t.ID, Branch: branch, At: s.Now()})
		if err != nil {
			return err
		}
		roles, err := q.StaffRoles(ctx, hospitaldb.StaffRolesParams{TenantID: t.ID, Branch: branch})
		if err != nil {
			return err
		}
		held := heldBy(roles)
		for _, u := range rows {
			o := staffOf(hospitaldb.User{ID: u.ID, Code: u.Code, Name: u.Name, Email: u.Email, Phone: u.Phone, Username: u.Username,
				JobType: u.JobType, DepartmentID: u.DepartmentID, BranchID: u.BranchID, Status: u.Status, Employed: u.Employed,
				LastLoginAt: u.LastLoginAt, MustChangePassword: u.MustChangePassword, LoginRequestedAt: u.LoginRequestedAt, RolePending: u.RolePending, Owner: u.Owner}, held[u.ID], p.User.ID)
			o.LinkOpen = u.LinkOpen
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if out == nil {
		out = []staffOut{}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"staff": out})
	return nil
}

type roleOut struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	SystemKey   string    `json:"systemKey"` // empty: the hospital's own
	Description string    `json:"description"`
	Perms       []string  `json:"perms"`
	People      int32     `json:"people"`
}

func (s *Service) roleList(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant) ([]roleOut, error) {
	rows, err := q.Roles(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	out := make([]roleOut, 0, len(rows))
	for _, r := range rows {
		o := roleOut{r.ID, r.Name, str(r.SystemKey), r.Description, r.Perms, r.People}
		if o.SystemKey == AdminRole {
			o.Perms = allPerms()
		}
		out = append(out, o)
	}
	return out, nil
}

func allPerms() []string {
	out := []string{}
	for _, g := range Catalogue {
		for _, x := range g.Perms {
			out = append(out, x.Key)
		}
	}
	return out
}

// handleStaffOptions is what the employee form picks from.
func (s *Service) handleStaffOptions(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var out struct {
		JobTypes    map[string]string   `json:"jobTypes"` // job type → suggested role's system key
		Branches    []tenant.Branch     `json:"branches"`
		Departments []tenant.Department `json:"departments"`
		Roles       []roleOut           `json:"roles"`
		Catalogue   []PermGroup         `json:"catalogue"`
		Slug        string              `json:"slug"`
	}
	out.JobTypes, out.Catalogue, out.Slug = JobTypes, Catalogue, t.Slug
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		bs, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		out.Branches = slices.DeleteFunc(bs, func(b tenant.Branch) bool { return !b.Active })
		ds, err := tenant.DepartmentsOf(ctx, tx, t, nil)
		if err != nil {
			return err
		}
		out.Departments = slices.DeleteFunc(ds, func(d tenant.Department) bool { return !d.Active })
		out.Roles, err = s.roleList(ctx, q, t)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// employee loads one, if the caller may act on them with perm (Doc 05 §3.3: a branch's rights stay there).
func (s *Service) employee(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, p Principal, id uuid.UUID, perm string, lock bool) (hospitaldb.User, error) {
	var u hospitaldb.User
	var err error
	if lock {
		u, err = q.LockUser(ctx, hospitaldb.LockUserParams{TenantID: t.ID, ID: id})
	} else {
		u, err = q.UserByID(ctx, hospitaldb.UserByIDParams{TenantID: t.ID, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt(perm, u.BranchID) {
		return u, errNoStaff
	}
	return u, err
}

func (s *Service) handleStaffOne(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p := r.Context(), tenant.From(r.Context()), From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoStaff
	}
	var out staffOut
	err = s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) error {
		u, err := s.employee(ctx, q, t, p, id, "staff:read", false)
		if err != nil {
			return err
		}
		roles, err := q.StaffRoles(ctx, hospitaldb.StaffRolesParams{TenantID: t.ID, UserID: &id})
		if err != nil {
			return err
		}
		out = staffOf(u, heldBy(roles)[id], p.User.ID)
		c, err := q.Consent(ctx, hospitaldb.ConsentParams{TenantID: t.ID, UserID: id, At: s.Now()})
		if err == nil {
			out.Support, out.SupportUntil = true, c.ExpiresAt
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// ---- writing details ----

type staffBody struct {
	JobType      string `json:"jobType"`
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Gender       string `json:"gender"`
	JoinedOn     string `json:"joinedOn"`
	DepartmentID string `json:"departmentId"`
	BranchID     string `json:"branchId"`

	branch, department *uuid.UUID
	joined             *time.Time
}

func optionalID(f validate.Fields, field, s string) *uuid.UUID {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		f.Add(field, "Choose from the list.")
		return nil
	}
	return &id
}

func (b *staffBody) Validate(f validate.Fields) {
	f.OneOf("jobType", &b.JobType, keys(JobTypes)...)
	f.Text("name", &b.Name, 100)
	f.Phone("phone", &b.Phone)
	if f.Optional("email", &b.Email, 254); b.Email != "" {
		f.Email("email", &b.Email)
	}
	if f.Optional("gender", &b.Gender, 10); b.Gender != "" {
		f.OneOf("gender", &b.Gender, "female", "male", "other")
	}
	if f.Optional("joinedOn", &b.JoinedOn, 10); b.JoinedOn != "" && f["joinedOn"] == "" {
		now := time.Now().In(india)
		d := f.Date("joinedOn", b.JoinedOn, india, time.Date(1950, 1, 1, 0, 0, 0, 0, india), now.AddDate(1, 0, 0))
		b.joined = &d
	}
	if b.branch = optionalID(f, "branchId", b.BranchID); b.branch == nil && f["branchId"] == "" {
		f.Add("branchId", "Choose a branch.")
	}
	b.department = optionalID(f, "departmentId", b.DepartmentID)
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// place checks the branch and department belong to this hospital and are open.
func (s *Service) place(ctx context.Context, tx pgx.Tx, t tenant.Tenant, b *staffBody) error {
	bs, err := tenant.BranchesOf(ctx, tx, t)
	if err != nil {
		return err
	}
	f := validate.Fields{}
	if !slices.ContainsFunc(bs, func(x tenant.Branch) bool { return x.ID == *b.branch && x.Active }) {
		f.Add("branchId", "Choose an open branch.")
	}
	if b.department != nil {
		ds, err := tenant.DepartmentsOf(ctx, tx, t, b.branch)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(ds, func(d tenant.Department) bool { return d.ID == *b.department && d.Active }) {
			f.Add("departmentId", "Choose a department of this branch.")
		}
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	return nil
}

func (s *Service) emailFree(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, email string, id uuid.UUID) error {
	if email == "" {
		return nil
	}
	taken, err := q.EmailTaken(ctx, hospitaldb.EmailTakenParams{TenantID: t.ID, Email: email, ID: id})
	if err == nil && taken {
		return httpx.Invalid(validate.Fields{"email": "Someone here already uses this email."})
	}
	return err
}

type loginChoice struct {
	Mode     string `json:"mode"` // none · link (emailed) · slip (printed temporary password)
	Username string `json:"username"`
}

type addBody struct {
	staffBody
	RoleID string      `json:"roleId"`
	Login  loginChoice `json:"login"`
	// For someone who can't give logins: ask an admin to.
	RequestLogin bool `json:"requestLogin"`

	role *uuid.UUID
}

func (b *addBody) Validate(f validate.Fields) {
	b.staffBody.Validate(f)
	b.role = optionalID(f, "roleId", b.RoleID)
	b.Login.check(f, "login.", true)
	if b.RequestLogin && b.Login.Mode != "none" {
		f.Add("requestLogin", "Give the login now, or ask for one: not both.")
	}
}

// check: fresh, a slip needs a username; again, they keep the one they have.
func (l *loginChoice) check(f validate.Fields, prefix string, fresh bool) {
	f.OneOf(prefix+"mode", &l.Mode, "none", "link", "slip")
	f.Optional(prefix+"username", &l.Username, 40)
	if l.Username != "" || l.Mode == "slip" && fresh {
		f.Username(prefix+"username", &l.Username)
	}
}

type issued struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"` // a slip's temporary password, shown this once
	Emailed  string `json:"emailed,omitempty"`  // the address the link went to
}

func (s *Service) handleStaffAdd(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b addBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.CanAt("staff:create", b.branch) {
		return httpx.Invalid(validate.Fields{"branchId": "You can't add employees at this branch."})
	}
	var u hospitaldb.User
	var out issued
	var token string
	var asked []string
	err := s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) (err error) {
		if err := s.place(ctx, tx, t, &b.staffBody); err != nil {
			return err
		}
		if err := s.emailFree(ctx, q, t, b.Email, uuid.Nil); err != nil {
			return err
		}
		if err := q.LockStaff(ctx, t.ID); err != nil {
			return err
		}
		twin, err := q.StaffTwin(ctx, hospitaldb.StaffTwinParams{TenantID: t.ID, Name: b.Name, Phone: &b.Phone})
		if err != nil || twin {
			return cmp(err, errStaffTwin)
		}
		u, err = q.AddStaff(ctx, hospitaldb.AddStaffParams{TenantID: t.ID, Name: b.Name, Email: b.Email, Phone: &b.Phone,
			JobType: b.JobType, DepartmentID: b.department, BranchID: b.branch, Gender: nilIfEmpty(b.Gender), JoinedOn: b.joined})
		if err != nil {
			return err
		}
		if err := audit.Tenant(ctx, tx, t.ID, s.change(p, "staff.created", u.ID, c, map[string]string{"code": u.Code, "job": u.JobType})); err != nil {
			return err
		}
		if b.role != nil {
			if err := s.grant(ctx, tx, q, t, p, u, *b.role, b.branch, c); err != nil {
				return err
			}
		} else if !p.CanAt("role:assign", b.branch) {
			if err := q.SetRolePending(ctx, hospitaldb.SetRolePendingParams{TenantID: t.ID, ID: u.ID, RolePending: true}); err != nil {
				return err
			}
			asked = append(asked, "role")
		}
		if b.RequestLogin {
			if err := s.askLogin(ctx, tx, q, t, p, u, c); err != nil {
				return err
			}
			asked = append(asked, "login")
		}
		if b.Login.Mode != "none" {
			out, token, err = s.issue(ctx, tx, q, t, p, u, b.Login, c)
		}
		return err
	})
	if err != nil {
		return err
	}
	if token != "" {
		u.Email = out.Emailed
		if !s.mailStaffInvite(ctx, t, u, token) {
			out.Emailed = ""
		}
	}
	if len(asked) > 0 {
		s.tellAdmins(ctx, t, p, u, asked)
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": u.ID, "code": u.Code, "login": out})
	return nil
}

func cmp(err error, otherwise error) error {
	if err != nil {
		return err
	}
	return otherwise
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Service) change(p Principal, action string, target uuid.UUID, c httpx.Client, details map[string]string) audit.Event {
	return audit.Event{At: s.Now(), UserID: &p.User.ID, Action: action, TargetType: "user", TargetID: target.String(), Client: c, Details: details}
}

func (s *Service) handleStaffEdit(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoStaff
	}
	var b staffBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		u, err := s.employee(ctx, q, t, p, id, "staff:update", true)
		if err != nil {
			return err
		}
		if err := s.guardAdmin(ctx, q, t, p, u); err != nil {
			return err
		}
		if !p.CanAt("staff:update", b.branch) {
			return httpx.Invalid(validate.Fields{"branchId": "You can't move employees to this branch."})
		}
		if err := s.place(ctx, tx, t, &b); err != nil {
			return err
		}
		if b.Email == "" && u.Email != "" && u.Username == nil && u.Status != "none" {
			return httpx.Invalid(validate.Fields{"email": "They sign in with this email. Give them a username first, or keep it."})
		}
		if err := s.emailFree(ctx, q, t, b.Email, id); err != nil {
			return err
		}
		if _, err := q.EditStaff(ctx, hospitaldb.EditStaffParams{TenantID: t.ID, ID: id, Name: b.Name, Email: b.Email, Phone: &b.Phone,
			JobType: b.JobType, DepartmentID: b.department, BranchID: b.branch, Gender: nilIfEmpty(b.Gender), JoinedOn: b.joined, At: s.Now()}); err != nil {
			return err
		}
		if err := audit.Tenant(ctx, tx, t.ID, s.change(p, "staff.updated", id, c, changed(u, b))); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"id": id})
		return nil
	})
}

// changed names the fields that differ, never their values: contact details are personal.
func changed(u hospitaldb.User, b staffBody) map[string]string {
	var out []string
	add := func(name string, differs bool) {
		if differs {
			out = append(out, name)
		}
	}
	add("name", u.Name != b.Name)
	add("email", u.Email != b.Email)
	add("phone", str(u.Phone) != b.Phone)
	add("job", u.JobType != b.JobType)
	add("department", fmt.Sprint(u.DepartmentID) != fmt.Sprint(b.department))
	add("branch", fmt.Sprint(u.BranchID) != fmt.Sprint(b.branch))
	add("gender", str(u.Gender) != b.Gender)
	add("joined", fmt.Sprint(u.JoinedOn) != fmt.Sprint(b.joined))
	return map[string]string{"fields": strings.Join(out, ",")}
}

// ---- guardrails (Doc 05 §4.4) ----

func (s *Service) isAdmin(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, id uuid.UUID) (bool, error) {
	row, err := q.Person(ctx, hospitaldb.PersonParams{TenantID: t.ID, ID: id, Terms: TermsVersion})
	return row.Admin, err
}

// guardAdmin: only an admin may touch an admin's account.
func (s *Service) guardAdmin(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, p Principal, u hospitaldb.User) error {
	admin, err := s.isAdmin(ctx, q, t, u.ID)
	if err != nil || !admin || p.Admin {
		return err
	}
	return errAdminOnly
}

// lastAdmin refuses when u is the only active admin left.
func (s *Service) lastAdmin(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, u hospitaldb.User) error {
	admin, err := s.isAdmin(ctx, q, t, u.ID)
	if err != nil || !admin {
		return err
	}
	if err := q.LockAdmins(ctx, t.ID); err != nil {
		return err
	}
	others, err := q.ActiveAdmins(ctx, hospitaldb.ActiveAdminsParams{TenantID: t.ID, OtherThan: u.ID})
	if err != nil || others > 0 {
		return err
	}
	return errLastAdmin
}

// mayGrant: the caller holds every permission of the role at that branch, and role:assign there.
func (s *Service) mayGrant(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, p Principal, role hospitaldb.Role, branch *uuid.UUID) error {
	if str(role.SystemKey) == AdminRole {
		if !p.Admin {
			return &httpx.Error{Status: http.StatusForbidden, Code: "admin_only", Message: "Only an admin can make someone an admin."}
		}
		return nil
	}
	if !p.CanAt("role:assign", branch) {
		return &httpx.Error{Status: http.StatusForbidden, Code: "forbidden", Message: "You can't assign roles at this branch."}
	}
	perms, err := q.RolePerms(ctx, hospitaldb.RolePermsParams{TenantID: t.ID, RoleID: role.ID})
	if err != nil {
		return err
	}
	for _, perm := range perms {
		if !p.CanAt(perm, branch) {
			return &httpx.Error{Status: http.StatusForbidden, Code: "beyond_own",
				Message: fmt.Sprintf("“%s” allows things you can't do yourself (%s), so you can't hand it out.", role.Name, permByKey[perm].Label)}
		}
	}
	return nil
}

func (s *Service) grant(ctx context.Context, tx pgx.Tx, q *hospitaldb.Queries, t tenant.Tenant, p Principal, u hospitaldb.User, roleID uuid.UUID, branch *uuid.UUID, c httpx.Client) error {
	role, err := q.LockRole(ctx, hospitaldb.LockRoleParams{TenantID: t.ID, ID: roleID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Invalid(validate.Fields{"roleId": "Choose a role from the list."})
	}
	if err != nil {
		return err
	}
	if str(role.SystemKey) == AdminRole {
		branch = nil // an admin is one everywhere
	}
	if err := s.mayGrant(ctx, q, t, p, role, branch); err != nil {
		return err
	}
	if err := q.AddUserRole(ctx, hospitaldb.AddUserRoleParams{TenantID: t.ID, UserID: u.ID, RoleID: role.ID, BranchID: branch}); err != nil {
		return err
	}
	if err := q.SetRolePending(ctx, hospitaldb.SetRolePendingParams{TenantID: t.ID, ID: u.ID, RolePending: false}); err != nil {
		return err
	}
	return audit.Tenant(ctx, tx, t.ID, s.change(p, "role.assigned", u.ID, c, map[string]string{"role": role.Name, "branch": branchName(branch)}))
}

func branchName(b *uuid.UUID) string {
	if b == nil {
		return "every branch"
	}
	return b.String()
}

// ---- logins ----

const slipAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// temporaryPassword: 14 characters, easy to read off a slip, about 70 bits.
func temporaryPassword() string {
	var b strings.Builder
	for i := range 14 {
		if i == 4 || i == 9 {
			b.WriteByte('-')
			continue
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(slipAlphabet))))
		if err != nil {
			panic(err) // the system's random source failed: nothing is safe to hand out
		}
		b.WriteByte(slipAlphabet[n.Int64()])
	}
	return b.String()
}

// issue gives u a login, or a fresh start of it: the old password and sessions stop at once.
func (s *Service) issue(ctx context.Context, tx pgx.Tx, q *hospitaldb.Queries, t tenant.Tenant, p Principal, u hospitaldb.User, l loginChoice, c httpx.Client) (out issued, token string, err error) {
	if !u.Employed {
		return out, "", errNotEmployed
	}
	if l.Username == "" {
		l.Username = str(u.Username)
	}
	if l.Username != "" {
		taken, err := q.UsernameTaken(ctx, hospitaldb.UsernameTakenParams{TenantID: t.ID, Username: l.Username, ID: u.ID})
		if err != nil {
			return out, "", err
		}
		if taken {
			hint, err := s.freeUsername(ctx, q, t, l.Username)
			if err != nil {
				return out, "", err
			}
			return out, "", httpx.Invalid(validate.Fields{"login.username": "This username is taken. Try " + hint + "."})
		}
	}
	if l.Mode == "slip" && l.Username == "" {
		return out, "", httpx.Invalid(validate.Fields{"login.username": "Choose a username."})
	}
	if l.Mode == "link" && u.Email == "" {
		return out, "", httpx.Invalid(validate.Fields{"login.mode": "Add an email first, or print a slip."})
	}
	if u.Status == "none" || u.Status == "disabled" {
		if err := s.Modules.RoomFor(ctx, tx, t, modules.Users, func(ctx context.Context, _ pgx.Tx) (int, error) {
			n, err := q.CountUsers(ctx, t.ID)
			return int(n), err
		}); err != nil {
			return out, "", err
		}
	}
	action := "login.created"
	if u.Status != "none" {
		action = "login.reissued"
	}
	if err := q.RevokeInvites(ctx, hospitaldb.RevokeInvitesParams{TenantID: t.ID, UserID: u.ID, At: s.Now()}); err != nil {
		return out, "", err
	}
	if err := q.ClearLoginRequest(ctx, hospitaldb.ClearLoginRequestParams{TenantID: t.ID, ID: u.ID}); err != nil {
		return out, "", err
	}
	out.Username = l.Username
	switch l.Mode {
	case "link":
		if err := q.LoginByLink(ctx, hospitaldb.LoginByLinkParams{TenantID: t.ID, ID: u.ID, Username: nilIfEmpty(l.Username), At: s.Now()}); err != nil {
			return out, "", err
		}
		if token, err = s.invite(ctx, q, t, u.ID); err != nil {
			return out, "", err
		}
		out.Emailed = u.Email
	case "slip":
		out.Password = temporaryPassword()
		hash, err := password.Hash(ctx, out.Password)
		if err != nil {
			return out, "", err
		}
		if err := q.LoginBySlip(ctx, hospitaldb.LoginBySlipParams{TenantID: t.ID, ID: u.ID, Username: &l.Username, PasswordHash: &hash, At: s.Now()}); err != nil {
			return out, "", err
		}
	}
	if u.Status != "none" {
		if err := s.sessions(t).EndAll(ctx, u.ID); err != nil {
			return out, "", err
		}
	}
	return out, token, audit.Tenant(ctx, tx, t.ID, s.change(p, action, u.ID, c, map[string]string{"by": l.Mode}))
}

func (s *Service) freeUsername(ctx context.Context, q *hospitaldb.Queries, t tenant.Tenant, base string) (string, error) {
	base = strings.TrimRight(base, "0123456789")
	if len(base) > 36 {
		base = base[:36]
	}
	taken, err := q.Usernames(ctx, hospitaldb.UsernamesParams{TenantID: t.ID, Prefix: base})
	if err != nil {
		return "", err
	}
	for i := 2; ; i++ {
		if name := fmt.Sprintf("%s%d", base, i); !slices.Contains(taken, name) {
			return name, nil
		}
	}
}

func (s *Service) mailStaffInvite(ctx context.Context, t tenant.Tenant, u hospitaldb.User, token string) bool {
	name := ""
	if u.Username != nil {
		name = "\nYour username: " + *u.Username + " (you can also sign in with this email)\n"
	}
	err := s.Mail.Send(ctx, mailer.Message{To: u.Email, Subject: "Your " + t.Name + " HMS login", Text: fmt.Sprintf(
		"Hello %s,\n\n%s has given you a login to its hospital software. Open this link to set your password. It works once, for 24 hours:\n\n%s\n%s\nAfter that, sign in at %s\nOnly one device can be signed in at a time.\n",
		u.Name, t.Name, s.Tenants.URL(t)+"/invite#"+token, name, s.Tenants.URL(t))})
	if err != nil {
		slog.Error("staff invite email not sent", "user", u.ID, "err", err)
	}
	return err == nil
}

type issueBody struct {
	Login loginChoice `json:"login"`
}

func (b *issueBody) Validate(f validate.Fields) {
	b.Login.check(f, "login.", false)
	if b.Login.Mode == "none" {
		f.Add("login.mode", "Choose a link or a slip.")
	}
}

// onEmployee runs f on an employee the caller may act on with perm, who isn't the caller.
func (s *Service) onEmployee(r *http.Request, perm string, f func(tx pgx.Tx, q *hospitaldb.Queries, u hospitaldb.User) error) error {
	ctx, t, p := r.Context(), tenant.From(r.Context()), From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoStaff
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		u, err := s.employee(ctx, q, t, p, id, perm, true)
		if err != nil {
			return err
		}
		if u.ID == p.User.ID {
			return errOwnAccess
		}
		if err := s.guardAdmin(ctx, q, t, p, u); err != nil {
			return err
		}
		return f(tx, q, u)
	})
}

func (s *Service) handleIssueLogin(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b issueBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var out issued
	var token string
	var u hospitaldb.User
	err := s.onEmployee(r, "credential:issue", func(tx pgx.Tx, q *hospitaldb.Queries, who hospitaldb.User) (err error) {
		u = who
		if u.Owner { // the owner can't be shut out by a new password from someone else
			return errOwner
		}
		out, token, err = s.issue(ctx, tx, q, t, p, u, b.Login, c)
		return err
	})
	if err != nil {
		return err
	}
	if token != "" {
		u.Username = nilIfEmpty(out.Username)
		if !s.mailStaffInvite(ctx, t, u, token) {
			out.Emailed = ""
		}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"login": out})
	return nil
}

func (s *Service) handleLoginOnOff(on bool) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
		err := s.onEmployee(r, "credential:issue", func(tx pgx.Tx, q *hospitaldb.Queries, u hospitaldb.User) error {
			status, action := "disabled", "login.disabled"
			switch {
			case u.Status == "none":
				return errNoLogin
			case on && u.Status != "disabled", !on && u.Status == "disabled":
				return nil // already so
			case on:
				if !u.Employed {
					return errNotEmployed
				}
				if err := s.Modules.RoomFor(ctx, tx, t, modules.Users, func(ctx context.Context, _ pgx.Tx) (int, error) {
					n, err := q.CountUsers(ctx, t.ID)
					return int(n), err
				}); err != nil {
					return err
				}
				status, action = "invited", "login.enabled"
				if u.PasswordHash != nil {
					status = "active"
				}
			default:
				if u.Owner {
					return errOwner
				}
				if err := s.lastAdmin(ctx, q, t, u); err != nil {
					return err
				}
				if err := s.sessions(t).EndAll(ctx, u.ID); err != nil {
					return err
				}
			}
			if err := q.SetLoginStatus(ctx, hospitaldb.SetLoginStatusParams{TenantID: t.ID, ID: u.ID, Status: status, At: s.Now()}); err != nil {
				return err
			}
			return audit.Tenant(ctx, tx, t.ID, s.change(p, action, u.ID, c, nil))
		})
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

func (s *Service) handleSignOutEverywhere(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	err := s.onEmployee(r, "credential:issue", func(tx pgx.Tx, _ *hospitaldb.Queries, u hospitaldb.User) error {
		if err := s.sessions(t).EndAll(ctx, u.ID); err != nil {
			return err
		}
		return audit.Tenant(ctx, tx, t.ID, s.change(p, "session.ended_everywhere", u.ID, c, nil))
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleEmployed deactivates someone who left (their login stops too) or brings them back (the login stays off).
func (s *Service) handleEmployed(on bool) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
		err := s.onEmployee(r, "staff:deactivate", func(tx pgx.Tx, q *hospitaldb.Queries, u hospitaldb.User) error {
			if u.Employed == on {
				return nil
			}
			action := "staff.reactivated"
			if !on {
				action = "staff.deactivated"
				if u.Owner {
					return errOwner
				}
				if err := s.lastAdmin(ctx, q, t, u); err != nil {
					return err
				}
				if u.Status == "active" || u.Status == "invited" {
					if err := q.SetLoginStatus(ctx, hospitaldb.SetLoginStatusParams{TenantID: t.ID, ID: u.ID, Status: "disabled", At: s.Now()}); err != nil {
						return err
					}
				}
				if err := q.RevokeInvites(ctx, hospitaldb.RevokeInvitesParams{TenantID: t.ID, UserID: u.ID, At: s.Now()}); err != nil {
					return err
				}
				if err := s.sessions(t).EndAll(ctx, u.ID); err != nil {
					return err
				}
			}
			if err := q.SetEmployed(ctx, hospitaldb.SetEmployedParams{TenantID: t.ID, ID: u.ID, Employed: on, At: s.Now()}); err != nil {
				return err
			}
			return audit.Tenant(ctx, tx, t.ID, s.change(p, action, u.ID, c, nil))
		})
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}

// ---- roles held ----

type assignment struct {
	RoleID   string `json:"roleId"`
	BranchID string `json:"branchId"` // empty: every branch

	role   uuid.UUID
	branch *uuid.UUID
}

type rolesBody struct {
	Roles []assignment `json:"roles"`
}

func (b *rolesBody) Validate(f validate.Fields) {
	if len(b.Roles) > 50 {
		f.Add("roles", "Too many roles.")
		return
	}
	seen := map[string]bool{}
	for i := range b.Roles {
		a, k := &b.Roles[i], fmt.Sprintf("roles.%d.", i)
		id, err := uuid.Parse(a.RoleID)
		if err != nil {
			f.Add(k+"roleId", "Choose a role from the list.")
			continue
		}
		a.role, a.branch = id, optionalID(f, k+"branchId", a.BranchID)
		if key := a.RoleID + "@" + a.BranchID; seen[key] {
			f.Add(k+"roleId", "This role is listed twice for the same branch.")
		} else {
			seen[key] = true
		}
	}
}

func (s *Service) handleSetRoles(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b rolesBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.onEmployee(r, "role:assign", func(tx pgx.Tx, q *hospitaldb.Queries, u hospitaldb.User) error {
		held, err := q.StaffRoles(ctx, hospitaldb.StaffRolesParams{TenantID: t.ID, UserID: &u.ID})
		if err != nil {
			return err
		}
		branches, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		key := func(role uuid.UUID, branch *uuid.UUID) string { return role.String() + "@" + branchName(branch) }
		want := map[string]assignment{}
		for i, a := range b.Roles {
			if a.branch != nil && !slices.ContainsFunc(branches, func(x tenant.Branch) bool { return x.ID == *a.branch && x.Active }) {
				return httpx.Invalid(validate.Fields{fmt.Sprintf("roles.%d.branchId", i): "Choose an open branch."})
			}
			want[key(a.role, a.branch)] = a
		}
		for _, h := range held {
			if _, keep := want[key(h.RoleID, h.BranchID)]; keep {
				delete(want, key(h.RoleID, h.BranchID))
				continue
			}
			role, err := q.LockRole(ctx, hospitaldb.LockRoleParams{TenantID: t.ID, ID: h.RoleID})
			if err != nil {
				return err
			}
			if err := s.mayGrant(ctx, q, t, p, role, h.BranchID); err != nil {
				return err
			}
			if str(role.SystemKey) == AdminRole {
				if u.Owner {
					return errOwner
				}
				if err := s.lastAdmin(ctx, q, t, u); err != nil {
					return err
				}
			}
			if err := q.DropUserRole(ctx, hospitaldb.DropUserRoleParams{TenantID: t.ID, UserID: u.ID, RoleID: h.RoleID, BranchID: h.BranchID}); err != nil {
				return err
			}
			if err := audit.Tenant(ctx, tx, t.ID, s.change(p, "role.removed", u.ID, c, map[string]string{"role": role.Name, "branch": branchName(h.BranchID)})); err != nil {
				return err
			}
		}
		for _, a := range b.Roles {
			if _, add := want[key(a.role, a.branch)]; add {
				if err := s.grant(ctx, tx, q, t, p, u, a.role, a.branch, c); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- the person's own first password ----

type ownPasswordBody struct {
	Password string `json:"password"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// Question and answer may be left out by someone who has them already (an expired password).
func (b *ownPasswordBody) Validate(f validate.Fields) {
	f.Secret("password", b.Password, password.MaxLength)
	if b.Question == "" && b.Answer == "" {
		return
	}
	f.OneOf("question", &b.Question, Questions...)
	f.Text("answer", &b.Answer, 100)
	if len([]rune(b.Answer)) < 3 {
		f.Add("answer", "Use at least 3 characters.")
	}
}

// handleOwnPassword replaces the temporary password from a printed slip.
func (s *Service) handleOwnPassword(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b ownPasswordBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.User.MustChangePassword {
		return &httpx.Error{Status: http.StatusConflict, Code: "not_temporary", Message: "Your password is already your own."}
	}
	f := validate.Fields{}
	if problem := password.Problem(b.Password, p.User.Name, p.User.Email, str(p.User.Username)); problem != "" {
		f.Add("password", problem)
	} else if same, err := password.Verify(ctx, b.Password, str(p.User.PasswordHash)); err != nil {
		return err
	} else if same {
		f.Add("password", "Choose a new password, not the one on the slip.")
	}
	if b.Question == "" && p.User.Question == nil {
		f.Add("question", "Choose a question.")
	}
	if b.Answer != "" && strings.Contains(strings.ToLower(b.Password), tidy(b.Answer)) {
		f.Add("answer", "Don't use part of your password as the answer.")
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	hash, err := password.Hash(ctx, b.Password)
	if err != nil {
		return err
	}
	var question, answer *string
	if b.Question != "" {
		h, err := password.Hash(ctx, tidy(b.Answer))
		if err != nil {
			return err
		}
		question, answer = &b.Question, &h
	}
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.SetOwnPassword(ctx, hospitaldb.SetOwnPasswordParams{TenantID: t.ID, ID: p.User.ID, PasswordHash: &hash,
			Question: question, AnswerHash: answer, At: s.Now()})
		if err != nil || n != 1 {
			return cmp(err, signInAgain[session.None])
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&p.User.ID, "password.set", c, nil))
	})
	if err != nil {
		return err
	}
	pol, err := s.policy(ctx, t)
	if err != nil {
		return err
	}
	// A slip's first sign-in skipped the second check: with a question saved now, it comes next time.
	again := (p.Admin || pol.StaffSecondCheck) && p.User.Question == nil
	if again {
		if err := s.sessions(t).EndAll(ctx, p.User.ID); err != nil {
			return err
		}
		s.setCookie(w, t, sessionCookie, "", -1)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"signInAgain": again})
	return nil
}

var errStaffOnly = &httpx.Error{Status: http.StatusForbidden, Code: "own_choice", Message: "Admins decide their own support access, on their Support access page."}

type staffConsentBody struct {
	Allow bool `json:"allow"`
	Hours int  `json:"hours"`
}

// An admin's grant for someone else always ends by itself (Doc 09 §1: with a time limit).
func (b *staffConsentBody) Validate(f validate.Fields) {
	if b.Allow && b.Hours != 24 && b.Hours != 168 {
		f.Add("hours", "Choose 24 hours or 7 days.")
	}
}

func (s *Service) handleStaffConsent(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b staffConsentBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !p.Admin {
		return &httpx.Error{Status: http.StatusForbidden, Code: "admin_only", Message: "Only an admin can allow support access for someone else."}
	}
	var target uuid.UUID
	err := s.onEmployee(r, "credential:issue", func(_ pgx.Tx, q *hospitaldb.Queries, u hospitaldb.User) error {
		admin, err := s.isAdmin(ctx, q, t, u.ID)
		switch {
		case err != nil:
			return err
		case admin:
			return errStaffOnly
		case u.Status != "active":
			return errNoLogin
		}
		target = u.ID
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.setConsentFor(ctx, t, p, target, b.Allow, b.Hours, c); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var errHasLogin = &httpx.Error{Status: http.StatusConflict, Code: "has_login", Message: "This employee has a login already, or one was asked for."}

func (s *Service) askLogin(ctx context.Context, tx pgx.Tx, q *hospitaldb.Queries, t tenant.Tenant, p Principal, u hospitaldb.User, c httpx.Client) error {
	n, err := q.RequestLogin(ctx, hospitaldb.RequestLoginParams{TenantID: t.ID, ID: u.ID, At: s.Now(), By: p.User.ID})
	if err != nil || n == 0 {
		return cmp(err, errHasLogin)
	}
	return audit.Tenant(ctx, tx, t.ID, s.change(p, "login.requested", u.ID, c, nil))
}

// tellAdmins emails the hospital's admins what is waiting for them; what = login, role.
func (s *Service) tellAdmins(ctx context.Context, t tenant.Tenant, p Principal, u hospitaldb.User, what []string) {
	var admins []hospitaldb.User
	err := s.in(ctx, t, func(_ pgx.Tx, q *hospitaldb.Queries) (err error) {
		admins, err = q.Admins(ctx, t.ID)
		return err
	})
	if err != nil {
		slog.Error("admins not told", "err", err)
		return
	}
	asks := map[string]string{"login": "a login", "role": "a role"}
	var list []string
	for _, w := range what {
		list = append(list, asks[w])
	}
	for _, a := range admins {
		if a.Status == "active" && a.ID != p.User.ID {
			s.alert(a.Email, "Waiting for you at "+t.Name+": "+u.Name, fmt.Sprintf(
				"Hello %s,\n\n%s asked you to give %s (%s) %s.\n\nOpen Staff & Users at %s to do it.\n",
				a.Name, p.User.Name, u.Name, u.Code, strings.Join(list, " and "), s.Tenants.URL(t)+"/staff"))
		}
	}
}

func (s *Service) handleRequestLogin(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var u hospitaldb.User
	err := s.onEmployee(r, "staff:update", func(tx pgx.Tx, q *hospitaldb.Queries, who hospitaldb.User) error {
		u = who
		return s.askLogin(ctx, tx, q, t, p, u, c)
	})
	if err != nil {
		return err
	}
	s.tellAdmins(ctx, t, p, u, []string{"login"})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

const sameAsBefore = "Choose a new password, not the current one." //nolint:gosec // a message, not a secret

type changeBody struct {
	Password string `json:"password"`
}

func (b *changeBody) Validate(f validate.Fields) {
	f.Secret("password", b.Password, password.MaxLength)
}

// handleChangePassword: the person's own, after confirming the current one (the route asks again).
func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) error {
	ctx, t, p, c := r.Context(), tenant.From(r.Context()), From(r.Context()), httpx.ClientOf(r)
	var b changeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if problem := password.Problem(b.Password, p.User.Name, p.User.Email, str(p.User.Username)); problem != "" {
		return httpx.Invalid(validate.Fields{"password": problem})
	}
	if same, err := password.Verify(ctx, b.Password, str(p.User.PasswordHash)); err != nil {
		return err
	} else if same {
		return httpx.Invalid(validate.Fields{"password": sameAsBefore})
	}
	hash, err := password.Hash(ctx, b.Password)
	if err != nil {
		return err
	}
	err = s.in(ctx, t, func(tx pgx.Tx, q *hospitaldb.Queries) error {
		n, err := q.SetPassword(ctx, hospitaldb.SetPasswordParams{TenantID: t.ID, ID: p.User.ID, PasswordHash: &hash})
		if err != nil || n != 1 {
			return cmp(err, signInAgain[session.None])
		}
		return audit.Tenant(ctx, tx, t.ID, s.event(&p.User.ID, "password.changed", c, nil))
	})
	if err != nil {
		return err
	}
	s.alert(p.User.Email, "Your "+t.Name+" password was changed", fmt.Sprintf(
		"Hello %s,\n\nYour password was changed at %s.\n\nIf this wasn't you, tell your hospital's admin or HMS support now.", p.User.Name, clock(s.Now())))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleMyAccount is the signed-in person's own security facts, for the Account page.
func (s *Service) handleMyAccount(w http.ResponseWriter, r *http.Request) error {
	p := From(r.Context())
	owner, err := s.ownerName(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return err
	}
	var age *int // days since the password was set
	if at := p.User.PasswordChangedAt; at != nil {
		age = ptr(int(s.Now().Sub(*at).Hours() / 24))
	}
	httpx.Write(w, http.StatusOK, map[string]any{
		"passwordAgeDays": age, "owner": p.User.Owner, "ownerName": owner, "name": p.User.Name, "email": p.User.Email, "phone": str(p.User.Phone), "username": str(p.User.Username),
		"passwordChangedAt": p.User.PasswordChangedAt, "lastLoginAt": p.User.LastLoginAt, "question": p.User.Question != nil, "admin": p.Admin,
	})
	return nil
}
