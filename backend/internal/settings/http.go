package settings

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/modules"
	"hms/internal/settings/settingsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const perm = "settings:manage"

func (s *Service) HospitalRoutes(r *access.Router) {
	can := access.Can(perm)
	r.Handle(http.MethodGet, "/setup", can, s.handleChecklist)
	r.Handle(http.MethodGet, "/settings/profile", can, s.handleProfile)
	r.Handle(http.MethodPut, "/settings/profile", can, s.handleSaveProfile)
	r.Handle(http.MethodGet, "/settings/branches", can, s.handleBranches)
	r.Handle(http.MethodPost, "/settings/branches", can, s.handleAddBranch)
	r.Handle(http.MethodPut, "/settings/branches/{id}", can, s.handleEditBranch)
	r.Handle(http.MethodGet, "/settings/tax", can, s.handleTax)
	r.Handle(http.MethodPut, "/settings/tax", can, s.handleSaveTax)
	r.Handle(http.MethodGet, "/settings/hours/{branch}", can, s.handleHours)
	r.Handle(http.MethodPut, "/settings/hours/{branch}", can, s.handleSaveHours)
	r.Handle(http.MethodPost, "/settings/hours/{branch}/holidays", can, s.handleAddHoliday)
	r.Handle(http.MethodDelete, "/settings/holidays/{id}", can, s.handleDropHoliday)
	r.Handle(http.MethodGet, "/settings/security", can, s.handleSecurity)
	// A support session must never loosen a hospital's security.
	r.Handle(http.MethodPut, "/settings/security", can.Again().Own(), s.handleSaveSecurity)
	r.Handle(http.MethodGet, "/settings/plan", can, s.handlePlan)
	s.catalogRoutes(r, can)
	s.accountRoutes(r, can)
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, targetType, targetID string, details map[string]string) error {
	p := hospitalauth.From(ctx)
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), UserID: &p.User.ID, Action: "settings." + action,
		TargetType: targetType, TargetID: targetID, Client: httpx.ClientOf(r), Details: details})
}

func (s *Service) handleChecklist(w http.ResponseWriter, r *http.Request) error {
	items, err := s.Checklist(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"steps": items})
	return nil
}

type profile struct {
	LegalName string `json:"legalName"`
	RegNo     string `json:"regNo"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	Address   string `json:"address"`
}

var (
	regNo     = regexp.MustCompile(`^[A-Za-z0-9/.\- ]{1,60}$`)
	landline  = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{5,19}$`)
	errNoPlan = &httpx.Error{Status: http.StatusPaymentRequired, Code: "no_plan", Message: "This hospital has no plan yet. Please contact HMS support."}
)

func (b *profile) Validate(f validate.Fields) {
	f.Text("legalName", &b.LegalName, 150)
	if f.Text("regNo", &b.RegNo, 60); f["regNo"] == "" && !regNo.MatchString(b.RegNo) {
		f.Add("regNo", "Use letters, digits, spaces and / . - only.")
	}
	if f.Text("phone", &b.Phone, 20); f["phone"] == "" && !landline.MatchString(b.Phone) {
		f.Add("phone", "Enter a phone number, with the area code.")
	}
	f.Email("email", &b.Email)
	f.Text("address", &b.Address, 300)
}

func (s *Service) handleProfile(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return err
	}
	out := profile{Address: buyer.Address}
	err = s.in(ctx, t, func(_ pgx.Tx, q *settingsdb.Queries) error {
		p, err := q.Profile(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the wizard's address is the starting point
		}
		out = profile{p.LegalName, p.RegNo, p.Phone, p.Email, p.Address}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"profile": out, "name": t.Name, "slug": t.Slug, "gstin": buyer.GSTIN, "state": buyer.State})
	return nil
}

func (s *Service) handleSaveProfile(w http.ResponseWriter, r *http.Request) error {
	var b profile
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.SaveProfile(ctx, settingsdb.SaveProfileParams{TenantID: t.ID, LegalName: b.LegalName, RegNo: b.RegNo, Phone: b.Phone, Email: b.Email, Address: b.Address}); err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "profile_saved", "tenant", t.ID.String(), nil); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"profile": b})
		return nil
	})
}

func (s *Service) handleBranches(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var out []tenant.Branch
	err := s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) (err error) {
		out, err = tenant.BranchesOf(ctx, tx, t)
		return err
	})
	if err != nil {
		return err
	}
	st, err := s.Modules.State(ctx, t)
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"branches": out, "limit": st.Limits.Branches})
	return nil
}

type branchBody struct {
	Name   string `json:"name"`
	Area   string `json:"area"`
	Active *bool  `json:"active"` // edit only
}

func (b *branchBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Text("area", &b.Area, 100)
}

func (s *Service) handleAddBranch(w http.ResponseWriter, r *http.Request) error {
	var b branchBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		taken, err := tenant.BranchTaken(ctx, tx, t, b.Name, uuid.Nil)
		if err != nil {
			return err
		}
		if taken {
			return tenant.ErrBranchName
		}
		// Waits for anyone else adding a branch, so two at once can't both take the last place.
		if err := s.Modules.RoomFor(ctx, tx, t, modules.Branches, func(ctx context.Context, tx pgx.Tx) (int, error) { return tenant.CountBranches(ctx, tx, t) }); err != nil {
			return err
		}
		id, err := tenant.AddBranch(ctx, tx, t, b.Name, b.Area)
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "branch_added", "branch", id.String(), map[string]string{"name": b.Name}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusCreated, map[string]any{"branch": tenant.Branch{ID: id, Name: b.Name, Area: b.Area, Active: true}})
		return nil
	})
}

func (s *Service) handleEditBranch(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return tenant.ErrNoBranch
	}
	var b branchBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if b.Active == nil {
		return httpx.Invalid(validate.Fields{"active": "This is required."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		before, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(before, func(x tenant.Branch) bool { return x.ID == id })
		if i < 0 {
			return tenant.ErrNoBranch
		}
		// Opening a closed branch takes a place in the plan again.
		if *b.Active && !before[i].Active {
			if err := s.Modules.RoomFor(ctx, tx, t, modules.Branches, func(ctx context.Context, tx pgx.Tx) (int, error) { return tenant.CountBranches(ctx, tx, t) }); err != nil {
				return err
			}
		}
		if err := tenant.EditBranch(ctx, tx, t, tenant.Branch{ID: id, Name: b.Name, Area: b.Area, Active: *b.Active}); err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "branch_changed", "branch", id.String(), map[string]string{"name": b.Name, "active": strconv.FormatBool(*b.Active)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"branch": tenant.Branch{ID: id, Name: b.Name, Area: b.Area, Main: before[i].Main, Active: *b.Active}})
		return nil
	})
}

type taxBody struct {
	Rules    []taxIn `json:"rules"`
	Prefix   string  `json:"invoicePrefix"`
	Rounding string  `json:"rounding"`
	FYStart  int     `json:"fyStart"`
}

type taxIn struct {
	ID      *uuid.UUID `json:"id"` // nil: a new rule
	Service string     `json:"service"`
	Code    string     `json:"code"`
	Exempt  bool       `json:"exempt"`
	Rate    string     `json:"rate"` // percent, as typed: "5" or "0.25"
	bp      int
}

var (
	taxCode = regexp.MustCompile(`^[0-9]{0,8}$`)
	prefix  = regexp.MustCompile(`^[A-Z0-9/-]{1,10}$`)
	rate    = regexp.MustCompile(`^([0-9]{1,2})(\.([0-9]{1,2}))?$`)
)

// percentBP reads "5", "0.25" or "18.0" into basis points, refusing anything over 40%.
func percentBP(s string) (int, bool) {
	m := rate.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	whole, _ := strconv.Atoi(m[1])
	frac := 0
	if m[3] != "" {
		frac, _ = strconv.Atoi((m[3] + "0")[:2])
	}
	bp := whole*100 + frac
	return bp, bp <= 4000
}

func (b *taxBody) Validate(f validate.Fields) {
	if len(b.Rules) == 0 || len(b.Rules) > 50 {
		f.Add("rules", "Keep between 1 and 50 service types.")
	}
	seen, ids := map[string]bool{}, map[uuid.UUID]bool{}
	for i := range b.Rules {
		x := &b.Rules[i]
		k := fmt.Sprintf("rules.%d.", i)
		if x.ID != nil {
			if ids[*x.ID] {
				f.Add("rules", "A rule is listed twice.")
			}
			ids[*x.ID] = true
		}
		f.Text(k+"service", &x.Service, 80)
		if key := strings.ToLower(x.Service); seen[key] {
			f.Add(k+"service", "This service type is listed twice.")
		} else {
			seen[key] = true
		}
		x.Code = strings.TrimSpace(x.Code)
		if !taxCode.MatchString(x.Code) {
			f.Add(k+"code", "HSN or SAC is up to 8 digits.")
		}
		if x.Exempt {
			x.bp = 0
			continue
		}
		bp, ok := percentBP(x.Rate)
		if !ok {
			f.Add(k+"rate", "Enter a rate from 0 to 40%, like 5 or 0.25.")
		}
		x.bp = bp
	}
	b.Prefix = strings.ToUpper(strings.TrimSpace(b.Prefix))
	if !prefix.MatchString(b.Prefix) {
		f.Add("invoicePrefix", "Use up to 10 capital letters, digits, / or -.")
	}
	f.OneOf("rounding", &b.Rounding, "rupee", "none")
	if b.FYStart != 1 && b.FYStart != 4 {
		f.Add("fyStart", "Choose April or January.")
	}
}

type taxOut struct {
	Rules    []TaxRule `json:"rules"`
	Prefix   string    `json:"invoicePrefix"`
	Rounding string    `json:"rounding"`
	FYStart  int       `json:"fyStart"`
	Reviewed bool      `json:"reviewed"` // false: these are HMS's defaults, not yet checked
}

func (s *Service) handleTax(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	out := taxOut{Rules: DefaultTax, Prefix: "INV-", Rounding: "rupee", FYStart: 4}
	err := s.in(ctx, t, func(_ pgx.Tx, q *settingsdb.Queries) error {
		b, err := q.Billing(ctx, t.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out.Prefix, out.Rounding, out.FYStart, out.Reviewed = b.InvoicePrefix, b.Rounding, int(b.FyStart), b.TaxReviewedAt != nil
		rules, err := q.TaxRules(ctx, t.ID)
		if err != nil || len(rules) == 0 {
			return err
		}
		out.Rules = nil
		for _, x := range rules {
			out.Rules = append(out.Rules, TaxRule{&x.ID, x.Service, x.Code, x.Exempt, int(x.RateBp)})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

var errTaxChanged = &httpx.Error{Status: http.StatusConflict, Code: "tax_changed", Message: "Someone else changed the tax list. Reload the page and try again."}

// handleSaveTax makes the list what was sent, keeping each rule's id so prices stay linked. A rule
// still used by a price can't go. Step 17 copies a rule onto each bill line, so issued bills never
// change with it.
func (s *Service) handleSaveTax(w http.ResponseWriter, r *http.Request) error {
	var b taxBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.LockTax(ctx, t.ID); err != nil {
			return err
		}
		keep := []uuid.UUID{}
		for _, x := range b.Rules {
			if x.ID != nil {
				keep = append(keep, *x.ID)
			}
		}
		used, err := q.TaxInUse(ctx, settingsdb.TaxInUseParams{TenantID: t.ID, Keep: keep})
		if err != nil {
			return err
		}
		if len(used) > 0 {
			return &httpx.Error{Status: http.StatusConflict, Code: "tax_in_use", Message: fmt.Sprintf("%q is used by service prices. Move those prices to another tax type first.", used[0])}
		}
		if err := q.DropTaxRules(ctx, settingsdb.DropTaxRulesParams{TenantID: t.ID, Keep: keep}); err != nil {
			return err
		}
		if err := q.ParkTaxRules(ctx, t.ID); err != nil {
			return err
		}
		out := taxOut{Prefix: b.Prefix, Rounding: b.Rounding, FYStart: b.FYStart, Reviewed: true}
		for i, x := range b.Rules {
			id := x.ID
			if id == nil {
				nid, err := q.AddTaxRule(ctx, settingsdb.AddTaxRuleParams{TenantID: t.ID, Service: x.Service, Code: x.Code, Exempt: x.Exempt, RateBp: int32(x.bp), Position: int32(i)}) //nolint:gosec // validated: at most 4000 and 50
				if err != nil {
					return err
				}
				id = &nid
			} else {
				n, err := q.UpdateTaxRule(ctx, settingsdb.UpdateTaxRuleParams{TenantID: t.ID, ID: *x.ID, Service: x.Service, Code: x.Code, Exempt: x.Exempt, RateBp: int32(x.bp), Position: int32(i)}) //nolint:gosec // as above
				if err != nil {
					return err
				}
				if n == 0 {
					return errTaxChanged
				}
			}
			out.Rules = append(out.Rules, TaxRule{id, x.Service, x.Code, x.Exempt, x.bp})
		}
		if err := q.SaveBilling(ctx, settingsdb.SaveBillingParams{TenantID: t.ID, InvoicePrefix: b.Prefix, Rounding: b.Rounding, FyStart: int16(b.FYStart)}); err != nil { //nolint:gosec // 1 or 4
			return err
		}
		if err := s.record(ctx, tx, r, "tax_saved", "tenant", t.ID.String(), map[string]string{"rules": strconv.Itoa(len(b.Rules)), "prefix": b.Prefix}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, out)
		return nil
	})
}

type span struct {
	Opens  string `json:"opens"`
	Closes string `json:"closes"`
}

type holiday struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Day  string    `json:"day"`
}

// branch reads {branch} and checks it is this hospital's.
func (s *Service) branch(ctx context.Context, tx pgx.Tx, t tenant.Tenant, r *http.Request) (tenant.Branch, error) {
	id, err := uuid.Parse(chi.URLParam(r, "branch"))
	if err != nil {
		return tenant.Branch{}, tenant.ErrNoBranch
	}
	all, err := tenant.BranchesOf(ctx, tx, t)
	if err != nil {
		return tenant.Branch{}, err
	}
	i := slices.IndexFunc(all, func(b tenant.Branch) bool { return b.ID == id })
	if i < 0 {
		return tenant.Branch{}, tenant.ErrNoBranch
	}
	return all[i], nil
}

func (s *Service) handleHours(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		b, err := s.branch(ctx, tx, t, r)
		if err != nil {
			return err
		}
		hours := map[string]span{}
		for k, v := range defaultHours {
			hours[k] = span{v[0], v[1]}
		}
		rows, err := q.Hours(ctx, settingsdb.HoursParams{TenantID: t.ID, BranchID: b.ID})
		if err != nil {
			return err
		}
		for _, x := range rows {
			hours[x.Service] = span{x.Opens, x.Closes}
		}
		days, err := q.Holidays(ctx, settingsdb.HolidaysParams{TenantID: t.ID, BranchID: b.ID})
		if err != nil {
			return err
		}
		out := make([]holiday, 0, len(days))
		for _, d := range days {
			out = append(out, holiday{d.ID, d.Name, d.Day.Time.Format(time.DateOnly)})
		}
		httpx.Write(w, http.StatusOK, map[string]any{"hours": hours, "holidays": out, "saved": len(rows) > 0})
		return nil
	})
}

type hoursBody struct {
	Hours map[string]span `json:"hours"`
}

var clock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func (b *hoursBody) Validate(f validate.Fields) {
	for k := range b.Hours {
		if !slices.Contains(HourServices, k) {
			f.Add("hours", "Unknown service: "+k)
		}
	}
	for _, k := range HourServices {
		h, ok := b.Hours[k]
		switch {
		case !ok:
			f.Add("hours."+k, "This is required.")
		case !clock.MatchString(h.Opens) || !clock.MatchString(h.Closes):
			f.Add("hours."+k, "Use a time like 09:00.")
		case h.Closes <= h.Opens:
			f.Add("hours."+k, "Closing must be after opening.")
		}
	}
}

func (s *Service) handleSaveHours(w http.ResponseWriter, r *http.Request) error {
	var b hoursBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		br, err := s.branch(ctx, tx, t, r)
		if err != nil {
			return err
		}
		for _, k := range HourServices {
			if err := q.SaveHours(ctx, settingsdb.SaveHoursParams{TenantID: t.ID, BranchID: br.ID, Service: k, Opens: b.Hours[k].Opens, Closes: b.Hours[k].Closes}); err != nil {
				return err
			}
		}
		if err := s.record(ctx, tx, r, "hours_saved", "branch", br.ID.String(), map[string]string{"branch": br.Name}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"hours": b.Hours})
		return nil
	})
}

type holidayBody struct {
	Name string `json:"name"`
	Day  string `json:"day"`
	day  time.Time
}

func (b *holidayBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 80)
	now := time.Now()
	b.day = f.Date("day", b.Day, time.UTC, now.AddDate(-1, 0, 0), now.AddDate(3, 0, 0))
}

var errHolidayTaken = &httpx.Error{Status: http.StatusConflict, Code: "holiday_exists", Message: "This branch already has a holiday on that day."}

func (s *Service) handleAddHoliday(w http.ResponseWriter, r *http.Request) error {
	var b holidayBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		br, err := s.branch(ctx, tx, t, r)
		if err != nil {
			return err
		}
		id, err := q.AddHoliday(ctx, settingsdb.AddHolidayParams{TenantID: t.ID, BranchID: br.ID, Name: b.Name, Day: pgtype.Date{Time: b.day, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return errHolidayTaken
		}
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "holiday_added", "branch", br.ID.String(), map[string]string{"name": b.Name, "day": b.day.Format(time.DateOnly)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusCreated, map[string]any{"holiday": holiday{id, b.Name, b.day.Format(time.DateOnly)}})
		return nil
	})
}

var errNoHoliday = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This holiday was already removed."}

func (s *Service) handleDropHoliday(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoHoliday
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		name, err := q.DropHoliday(ctx, settingsdb.DropHolidayParams{TenantID: t.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoHoliday
		}
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "holiday_removed", "holiday", id.String(), map[string]string{"name": name}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

type securityBody struct {
	IdleMinutes      int    `json:"idleMinutes"`
	StaffSecondCheck bool   `json:"staffSecondCheck"`
	SupportAccess    string `json:"supportAccess"`
	PasswordDays     int    `json:"passwordDays"` // 0: never
}

func (b *securityBody) Validate(f validate.Fields) {
	if b.PasswordDays != 0 && (b.PasswordDays < 30 || b.PasswordDays > 365) {
		f.Add("passwordDays", "Choose 30 to 365 days, or 0 for never.")
	}
	if b.IdleMinutes < 5 || b.IdleMinutes > hospitalauth.DefaultPolicy.IdleMinutes {
		f.Add("idleMinutes", fmt.Sprintf("Choose 5 to %d minutes.", hospitalauth.DefaultPolicy.IdleMinutes))
	}
	f.OneOf("supportAccess", &b.SupportAccess, "approval", "never")
}

func (s *Service) handleSecurity(w http.ResponseWriter, r *http.Request) error {
	p, err := s.Policy(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, securityBody{p.IdleMinutes, p.StaffSecondCheck, p.SupportAccess, p.PasswordDays})
	return nil
}

func (s *Service) handleSaveSecurity(w http.ResponseWriter, r *http.Request) error {
	var b securityBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	err := s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.SaveSecurity(ctx, settingsdb.SaveSecurityParams{TenantID: t.ID, IdleMinutes: int16(b.IdleMinutes), StaffSecondCheck: b.StaffSecondCheck, SupportAccess: b.SupportAccess, PasswordDays: int16(b.PasswordDays)}); err != nil { //nolint:gosec // 5–30, 0–365
			return err
		}
		return s.record(ctx, tx, r, "security_saved", "tenant", t.ID.String(), map[string]string{"idleMinutes": strconv.Itoa(b.IdleMinutes),
			"staffSecondCheck": strconv.FormatBool(b.StaffSecondCheck), "supportAccess": b.SupportAccess, "passwordDays": strconv.Itoa(b.PasswordDays)})
	})
	if err != nil {
		return err
	}
	// After the commit: a request in between would cache the old answer again.
	if err := s.Redis.Del(ctx, policyKey(t)).Err(); err != nil {
		return fmt.Errorf("policy cache: %w", err)
	}
	httpx.Write(w, http.StatusOK, b)
	return nil
}

func (s *Service) handlePlan(w http.ResponseWriter, r *http.Request) error {
	st, err := s.Modules.State(r.Context(), tenant.From(r.Context()))
	if err != nil {
		return err
	}
	if st.Plan == "" {
		return errNoPlan
	}
	type row struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		Status string `json:"status"` // on, paused, off
	}
	category := tenant.From(r.Context()).Category
	out := []row{}
	for _, m := range modules.Catalogue {
		if m.Offers[category] == modules.No {
			continue
		}
		status := "off"
		if v, ok := st.Modules[m.Key]; ok {
			status = string(v)
		}
		out = append(out, row{m.Key, m.Name, status})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"plan": st.Plan, "limits": st.Limits, "modules": out})
	return nil
}
