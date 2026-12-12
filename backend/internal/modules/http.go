package modules

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/httpx"
	"hms/internal/modules/modulesdb"
	"hms/internal/platformauth"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func (s *Service) ConsoleRoutes(r *access.Router) {
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	view, plan := access.Can(platformauth.PermView), access.Can(platformauth.PermPlan)
	pause := access.Can(platformauth.PermModulePause)
	r.Handle(get, "/plans", view, s.handlePlans)
	r.Handle(post, "/plans", plan, s.handleAddPlan)
	r.Handle(http.MethodPatch, "/plans/{plan}", plan, s.handleUpdatePlan)
	r.Handle(put, "/plans/{plan}/draft", plan, s.handleDraft)
	r.Handle(http.MethodDelete, "/plans/{plan}/draft", plan, s.handleDropDraft)
	r.Handle(post, "/plans/{plan}/publish", plan.Again(), s.handlePublish)

	r.Handle(get, "/tenants/{id}/modules", view, s.handleTenant)
	r.Handle(put, "/tenants/{id}/modules/{key}", access.Can(platformauth.PermTenant), s.handleOverride)
	r.Handle(post, "/tenants/{id}/plan", access.Can(platformauth.PermTenant).Again(), s.handleMove)

	r.Handle(get, "/modules", access.Can(platformauth.PermModuleView), s.handleModules)
	r.Handle(get, "/modules/hospitals", pause, s.handleHospitals)
	r.Handle(post, "/modules/{key}/pause", pause.Again(), s.handleFlip(s.pause))
	r.Handle(post, "/modules/{key}/resume", pause.Again(), s.handleFlip(s.resume))
}

func actorOf(r *http.Request) actor {
	return actor{platformauth.From(r.Context()), httpx.ClientOf(r)}
}

func done(w http.ResponseWriter, err error) error {
	if err == nil {
		w.WriteHeader(http.StatusNoContent)
	}
	return err
}

func planID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "plan"))
	if err != nil {
		return id, errNoPlan
	}
	return id, nil
}

func (s *Service) tenantOf(r *http.Request) (t tenant.Tenant, err error) {
	id, err := tenant.IDOf(r)
	if err != nil {
		return t, err
	}
	return s.tenants.Get(r.Context(), id)
}

type versionItem struct {
	Version     int32      `json:"version"`
	Rev         int32      `json:"rev"`
	PriceMonth  *int64     `json:"priceMonth"` // paise before GST; null: custom
	PriceYear   *int64     `json:"priceYear"`
	Limits      Limits     `json:"limits"`
	Modules     []string   `json:"modules"`
	PublishedAt *time.Time `json:"publishedAt"`
}

func toVersion(v modulesdb.PlanVersion) *versionItem {
	return &versionItem{v.Version, v.Rev, v.PriceMonthPaise, v.PriceYearPaise, limitsOf(v), v.Modules, v.PublishedAt}
}

type planItem struct {
	ID        uuid.UUID    `json:"id"`
	Category  string       `json:"category"`
	Name      string       `json:"name"`
	Popular   bool         `json:"popular"`
	Retired   bool         `json:"retired"`
	Hospitals int64        `json:"hospitals"`
	Current   *versionItem `json:"current"`
	Draft     *versionItem `json:"draft"`
}

type categoryItem struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func (s *Service) handlePlans(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	categories, err := s.tenants.Categories(ctx)
	if err != nil {
		return err
	}
	cats := []categoryItem{}
	for _, c := range categories {
		cats = append(cats, categoryItem{c.Code, c.Name})
	}
	out := []*planItem{}
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		plans, err := q.Plans(ctx)
		if err != nil {
			return err
		}
		found := map[uuid.UUID]*planItem{}
		for _, p := range plans {
			i := &planItem{ID: p.ID, Category: p.Category, Name: p.Name, Popular: p.Popular, Retired: p.Retired}
			found[p.ID] = i
			out = append(out, i)
		}
		versions, err := q.Versions(ctx)
		if err != nil {
			return err
		}
		for _, v := range versions {
			if i := found[v.PlanID]; i == nil { // added since the first query
				continue
			} else if v.PublishedAt == nil {
				i.Draft = toVersion(v)
			} else {
				i.Current = toVersion(v)
			}
		}
		counts, err := q.Subscribers(ctx)
		for _, c := range counts {
			if i := found[c.PlanID]; i != nil {
				i.Hospitals = c.Hospitals
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"categories": cats, "plans": out})
	return nil
}

// number tells a missing field from a null one, which means unlimited or a custom price.
type number struct {
	given, wrong bool
	n            *int64
}

func (x *number) UnmarshalJSON(b []byte) error {
	x.given = true
	x.wrong = json.Unmarshal(b, &x.n) != nil
	return nil
}

func (x *number) check(f validate.Fields, field string, least, most int64) {
	switch {
	case !x.given:
		f.Add(field, "This is required.")
	case x.wrong:
		f.Add(field, "Enter a whole number.")
	case x.n != nil && (*x.n < least || *x.n > most):
		f.Add(field, "This number is too small or too large.")
	}
}

func (x *number) small() *int32 {
	if x.n == nil {
		return nil
	}
	n := int32(*x.n) //nolint:gosec // check keeps it under a million
	return &n
}

type draftBody struct {
	PriceMonth number   `json:"priceMonth"`
	PriceYear  number   `json:"priceYear"`
	Branches   number   `json:"branches"`
	Users      number   `json:"users"`
	StorageGB  number   `json:"storageGb"`
	Modules    []string `json:"modules"`
}

func (b *draftBody) Validate(f validate.Fields) {
	b.PriceMonth.check(f, "priceMonth", 100, 1_000_000_000)
	b.PriceYear.check(f, "priceYear", 100, 10_000_000_000)
	if len(f) == 0 && (b.PriceMonth.n == nil) != (b.PriceYear.n == nil) {
		f.Add("priceYear", "Set both prices, or neither for a custom price.")
	}
	b.Branches.check(f, "branches", 1, 100_000)
	b.Users.check(f, "users", 1, 100_000)
	b.StorageGB.check(f, "storageGb", 1, 100_000)
	slices.Sort(b.Modules)
	b.Modules = slices.Compact(b.Modules)
	if len(b.Modules) == 0 {
		f.Add("modules", "Choose at least one module.")
	}
}

func (b *draftBody) draft() draft {
	return draft{month: b.PriceMonth.n, year: b.PriceYear.n, modules: b.Modules,
		limits: Limits{b.Branches.small(), b.Users.small(), b.StorageGB.small()}}
}

type newPlanBody struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	draftBody
}

func (b *newPlanBody) Validate(f validate.Fields) {
	b.draftBody.Validate(f)
	f.Text("category", &b.Category, 50)
	f.Text("name", &b.Name, 60)
}

func (s *Service) handleAddPlan(w http.ResponseWriter, r *http.Request) error {
	var b newPlanBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	d := b.draft()
	d.category, d.name = b.Category, b.Name
	return done(w, s.addPlan(r.Context(), actorOf(r), d))
}

func (s *Service) handleDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := planID(r)
	if err != nil {
		return err
	}
	var b draftBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return done(w, s.editDraft(r.Context(), actorOf(r), id, b.draft()))
}

func (s *Service) handleDropDraft(w http.ResponseWriter, r *http.Request) error {
	id, err := planID(r)
	if err != nil {
		return err
	}
	return done(w, s.dropDraft(r.Context(), actorOf(r), id))
}

type publishBody struct {
	Rev int32 `json:"rev"`
}

func (b *publishBody) Validate(f validate.Fields) {
	if b.Rev < 1 {
		f.Add("rev", "This is required.")
	}
}

func (s *Service) handlePublish(w http.ResponseWriter, r *http.Request) error {
	id, err := planID(r)
	if err != nil {
		return err
	}
	var b publishBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return done(w, s.publish(r.Context(), actorOf(r), id, b.Rev))
}

type planBody struct {
	Name    string `json:"name"`
	Popular *bool  `json:"popular"`
	Retired *bool  `json:"retired"`
}

func (b *planBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 60)
	required(f, "popular", b.Popular)
	required(f, "retired", b.Retired)
}

func required(f validate.Fields, field string, b *bool) {
	if b == nil {
		f.Add(field, "This is required.")
	}
}

func (s *Service) handleUpdatePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := planID(r)
	if err != nil {
		return err
	}
	var b planBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return done(w, s.updatePlan(r.Context(), actorOf(r), id, b.Name, *b.Popular, *b.Retired))
}

type hospitalItem struct {
	ID       uuid.UUID `json:"id"`
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
}

func toHospital(t tenant.Tenant) hospitalItem { return hospitalItem{t.ID, t.Slug, t.Name, t.Category} }

type tenantPlanItem struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Version    int32     `json:"version"`
	Latest     int32     `json:"latest"`
	PriceMonth *int64    `json:"priceMonth"`
	PriceYear  *int64    `json:"priceYear"`
	Limits     Limits    `json:"limits"`
	// What the wizard agreed: null for a plan chosen without it.
	Cycle       *string    `json:"cycle"`
	TrialEndsAt *time.Time `json:"trialEndsAt"`
}

type overrideItem struct {
	Enabled bool      `json:"enabled"`
	Billed  bool      `json:"billed"`
	Reason  string    `json:"reason"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

type tenantModule struct {
	Module
	Offer    Offer         `json:"offer"`
	InPlan   bool          `json:"inPlan"`
	On       bool          `json:"on"`
	Paused   bool          `json:"paused"`
	Override *overrideItem `json:"override"`
}

func (s *Service) handleTenant(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t, err := s.tenantOf(r)
	if err != nil {
		return err
	}
	var plan *tenantPlanItem
	out := []tenantModule{}
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		row, err := q.TenantPlan(ctx, t.ID)
		if err == nil {
			v := row.PlanVersion
			plan = &tenantPlanItem{row.Plan.ID, row.Plan.Name, v.Version, row.Latest, v.PriceMonthPaise, v.PriceYearPaise, limitsOf(v), row.Cycle, row.TrialEndsAt}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rows, err := q.Overrides(ctx, t.ID)
		if err != nil {
			return err
		}
		pauses, err := q.PausedFor(ctx, t.ID)
		if err != nil {
			return err
		}
		overrides, items := map[string]bool{}, map[string]*overrideItem{}
		for _, o := range rows {
			overrides[o.ModuleKey] = o.Enabled
			items[o.ModuleKey] = &overrideItem{o.Enabled, o.Billed, o.Reason, o.ByName, o.At}
		}
		now := statuses(row.PlanVersion.Modules, overrides, pauses, t.Category)
		for _, m := range Catalogue {
			st, on := now[m.Key]
			out = append(out, tenantModule{m, m.Offers[t.Category], m.Core || slices.Contains(row.PlanVersion.Modules, m.Key), on, st == Paused, items[m.Key]})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tenant": toHospital(t), "plan": plan, "modules": out})
	return nil
}

type overrideBody struct {
	Enabled *bool  `json:"enabled"`
	Billed  *bool  `json:"billed"`
	Reason  string `json:"reason"`
}

func (b *overrideBody) Validate(f validate.Fields) {
	required(f, "enabled", b.Enabled)
	required(f, "billed", b.Billed)
	if len(f) == 0 && !*b.Enabled && *b.Billed {
		f.Add("billed", "Only an extra module can be billed.")
	}
	f.Text("reason", &b.Reason, 200)
}

func (s *Service) handleOverride(w http.ResponseWriter, r *http.Request) error {
	t, err := s.tenantOf(r)
	if err != nil {
		return err
	}
	var b overrideBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return done(w, s.override(r.Context(), actorOf(r), t, chi.URLParam(r, "key"), &b))
}

type moveBody struct {
	PlanID string `json:"planId"`
}

func (b *moveBody) Validate(f validate.Fields) {
	if uuid.Validate(b.PlanID) != nil {
		f.Add("planId", "Choose one of the listed plans.")
	}
}

func (s *Service) handleMove(w http.ResponseWriter, r *http.Request) error {
	t, err := s.tenantOf(r)
	if err != nil {
		return err
	}
	var b moveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return done(w, s.move(r.Context(), actorOf(r), t, uuid.MustParse(b.PlanID)))
}

type pauseItem struct {
	Hospital *hospitalItem `json:"hospital"` // null: everyone
	Reason   string        `json:"reason"`
	By       string        `json:"by"`
	At       time.Time     `json:"at"`
}

type moduleItem struct {
	Module
	Pauses []pauseItem `json:"pauses"`
}

func (s *Service) handleModules(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	tenants, err := s.tenants.All(ctx)
	if err != nil {
		return err
	}
	pauses := map[string][]pauseItem{}
	err = s.tx(ctx, func(_ pgx.Tx, q *modulesdb.Queries) error {
		all, err := q.Pauses(ctx)
		if err != nil {
			return err
		}
		for _, p := range all {
			pauses[p.ModuleKey] = append(pauses[p.ModuleKey], pauseItem{nil, p.Reason, p.ByName, p.At})
		}
		some, err := q.TenantPauses(ctx)
		for _, p := range some {
			for _, t := range tenants {
				if t.ID == p.TenantID {
					h := toHospital(t)
					pauses[p.ModuleKey] = append(pauses[p.ModuleKey], pauseItem{&h, p.Reason, p.ByName, p.At})
				}
			}
		}
		return err
	})
	if err != nil {
		return err
	}
	out := []moduleItem{}
	for _, m := range Catalogue {
		out = append(out, moduleItem{m, append([]pauseItem{}, pauses[m.Key]...)})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"modules": out})
	return nil
}

// handleHospitals is for choosing one to pause: a Developer may do that, but not see the tenants page.
func (s *Service) handleHospitals(w http.ResponseWriter, r *http.Request) error {
	tenants, err := s.tenants.All(r.Context())
	if err != nil {
		return err
	}
	out := []hospitalItem{}
	for _, t := range tenants {
		out = append(out, toHospital(t))
	}
	httpx.Write(w, http.StatusOK, map[string]any{"hospitals": out})
	return nil
}

type flipBody struct {
	Scope    string `json:"scope"` // said outright, so a forgotten hospital can't mean everyone
	TenantID string `json:"tenantId"`
	Reason   string `json:"reason"`
}

func (b *flipBody) Validate(f validate.Fields) {
	f.OneOf("scope", &b.Scope, "everyone", "hospital")
	if b.Scope == "hospital" && uuid.Validate(b.TenantID) != nil {
		f.Add("tenantId", "Choose a hospital.")
	}
	if b.Scope == "everyone" && b.TenantID != "" {
		f.Add("tenantId", "Leave this out when it's for everyone.")
	}
	f.Text("reason", &b.Reason, 200)
}

func (s *Service) handleFlip(do func(context.Context, actor, string, *tenant.Tenant, string) error) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		var b flipBody
		if err := httpx.Decode(w, r, &b); err != nil {
			return err
		}
		var t *tenant.Tenant
		if b.Scope == "hospital" {
			found, err := s.tenants.Get(r.Context(), uuid.MustParse(b.TenantID))
			if err != nil {
				return err
			}
			t = &found
		}
		return done(w, do(r.Context(), actorOf(r), chi.URLParam(r, "key"), t, b.Reason))
	}
}
