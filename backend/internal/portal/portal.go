// Package portal is what patients see of a hospital: their own records, reports, bills and bookings
// (module K6). It is a realm of its own: no staff session works here, and none of this works there.
package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"hms/internal/access"
	"hms/internal/appointments"
	"hms/internal/audit"
	"hms/internal/billing"
	"hms/internal/db"
	"hms/internal/httpx"
	"hms/internal/lab"
	"hms/internal/mailer"
	"hms/internal/modules"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/portal/portaldb"
	"hms/internal/prescriptions"
	"hms/internal/radiology"
	"hms/internal/safe"
	"hms/internal/session"
	"hms/internal/tenant"
)

// Prefix is where the portal's API lives.
const Prefix = "/api/v1/portal"

const (
	module       = "portal"
	cookie       = "hms_pp_"
	idleTimeout  = 30 * time.Minute
	absoluteTime = 12 * time.Hour
)

// Texts sends through the hospital's own SMS or WhatsApp.
type Texts interface {
	Send(ctx context.Context, tenant uuid.UUID, m notify.Message) (uuid.UUID, error)
	CanText(ctx context.Context, tenant uuid.UUID, purpose, template string) (bool, error)
}

type Service struct {
	DB       *db.DB
	Redis    *redis.Client
	Modules  *modules.Service
	Ended    func(ctx context.Context, t tenant.Tenant) (bool, error)
	Tenants  *tenant.Service
	Texts    Texts
	Patients *patients.Service
	Appts    *appointments.Service
	Rx       *prescriptions.Service
	Lab      *lab.Service
	Rad      *radiology.Service
	Bills    *billing.Service
	// LocalMail, set only on a developer's machine, takes the codes of hospitals without SMS.
	LocalMail mailer.Mailer
	Secure    bool
	Now       func() time.Time
	// Later runs the sending of a code after the reply has gone; tests run it at once.
	Later func(name string, f func())
}

// Open fills in what doesn't differ between the API and its tests.
func Open(s Service) *Service {
	s.Now, s.Later = time.Now, safe.Go
	return &s
}

var (
	errSignIn   = &httpx.Error{Status: http.StatusUnauthorized, Code: "not_signed_in", Message: "Please sign in with your mobile number."}
	errIdle     = &httpx.Error{Status: http.StatusUnauthorized, Code: "idle_timeout", Message: "You were signed out after 30 minutes without activity."}
	errReadOnly = &httpx.Error{Status: http.StatusForbidden, Code: "read_only", Message: "The hospital's online services are view-only right now. Please call the hospital."}
	errNotYours = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This isn't in your records."}
)

// account is who is signed in and which patients they may see, read fresh on every request.
type account struct {
	portaldb.PortalAccount
	session uuid.UUID
	token   string
	own     []uuid.UUID           // registered with this phone
	family  []portaldb.PortalLink // approved by the hospital
	ended   bool                  // the hospital's subscription: look, don't touch
}

func (a account) sees(patient uuid.UUID) bool {
	return slices.Contains(a.own, patient) || slices.ContainsFunc(a.family, func(l portaldb.PortalLink) bool { return *l.PatientID == patient })
}

type accountKey struct{}

func from(ctx context.Context) account { a, _ := ctx.Value(accountKey{}).(account); return a }

func (s *Service) in(ctx context.Context, f func(tx pgx.Tx, q *portaldb.Queries) error) error {
	return s.DB.InTenant(ctx, tenant.From(ctx).ID, func(tx pgx.Tx) error { return f(tx, portaldb.New(tx)) })
}

func (s *Service) sessions(t tenant.Tenant) *session.Store {
	return &session.Store{Redis: s.Redis, Realm: tenant.SessionRealm(t.ID) + ":portal", Idle: idleTimeout, Absolute: absoluteTime, Now: s.Now}
}

// Guard checks a portal session. What an account may see is worked out again each time, so a changed
// phone number or a removed link ends access at once.
func (s *Service) Guard(_ http.ResponseWriter, r *http.Request, rule access.Rule) (*http.Request, error) {
	if rule.Public {
		return r, nil
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	c, err := r.Cookie(cookieName(t))
	if err != nil || c.Value == "" {
		return r, errSignIn
	}
	state, sess, err := s.sessions(t).Touch(ctx, c.Value)
	if err != nil {
		return r, err
	}
	if state == session.Idle {
		return r, errIdle
	}
	if state != session.Active {
		return r, errSignIn
	}
	a := account{session: sess.UserID, token: c.Value}
	err = s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		if a.PortalAccount, err = q.SessionAccount(ctx, sess.UserID); errors.Is(err, pgx.ErrNoRows) {
			return errSignIn
		} else if err != nil {
			return fmt.Errorf("portal account: %w", err)
		}
		if a.own, err = patients.IDsWithPhone(ctx, tx, a.Phone); err != nil {
			return err
		}
		if len(a.own) == 0 {
			return errSignIn // the number is nobody's here any more, and their family's links go with it
		}
		if a.family, err = q.Approved(ctx, a.ID); err != nil {
			return fmt.Errorf("portal links: %w", err)
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	if a.ended, err = s.Ended(ctx, t); err != nil {
		return r, err
	}
	if a.ended && !rule.OpenWhenEnded && r.Method != http.MethodGet {
		return r, errReadOnly
	}
	return r.WithContext(context.WithValue(ctx, accountKey{}, a)), nil
}

func cookieName(t tenant.Tenant) string { return cookie + strings.ReplaceAll(t.ID.String(), "-", "") }

func (s *Service) setCookie(w http.ResponseWriter, t tenant.Tenant, value string, maxAge int) {
	//nolint:gosec // Secure is off only on local http
	http.SetCookie(w, &http.Cookie{Name: cookieName(t), Value: value, Path: Prefix, MaxAge: maxAge,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteStrictMode})
}

// Routes are the patient's side.
func (s *Service) Routes(root *access.Router) {
	const get, post, del = http.MethodGet, http.MethodPost, http.MethodDelete
	r := root.Module(module, s.Modules.Gate)
	mine := access.SignedIn()
	r.Handle(get, "/door", access.Public(), s.handleDoor)
	r.Handle(post, "/auth/code", access.Public(), s.handleCode)
	r.Handle(post, "/auth/verify", access.Public(), s.handleVerify)
	r.Handle(get, "/auth/me", mine, s.handleMe)
	r.Handle(post, "/auth/logout", mine.WhenEnded(), s.handleLogout)
	r.Handle(post, "/links", mine, s.handleAsk)
	r.Handle(del, "/links/{link}", mine, s.handleUnlink)

	r.Handle(get, "/doctors", mine, s.with("appointments", s.handleDoctors))
	r.Handle(get, "/doctors/{doctor}/slots", mine, s.with("appointments", s.handleSlots))
	r.Handle(get, "/p/{patient}/card", mine, s.handleCard)
	r.Handle(get, "/p/{patient}/appointments", mine, s.with("appointments", s.handleVisits))
	r.Handle(post, "/p/{patient}/appointments", mine, s.with("appointments", s.handleBook))
	r.Handle(post, "/p/{patient}/appointments/{id}/move", mine, s.with("appointments", s.handleMove))
	r.Handle(post, "/p/{patient}/appointments/{id}/cancel", mine, s.with("appointments", s.handleCancel))
	r.Handle(get, "/p/{patient}/prescriptions", mine, s.with("prescriptions", s.handleRx))
	r.Handle(get, "/p/{patient}/prescriptions/{id}/pages/{page}", mine, s.with("prescriptions", s.handleRxPage))
	r.Handle(get, "/p/{patient}/lab", mine, s.with("lab", s.handleLab))
	r.Handle(get, "/p/{patient}/lab/{id}", mine, s.with("lab", s.handleLabReport))
	r.Handle(get, "/p/{patient}/scans", mine, s.with("radiology", s.handleScans))
	r.Handle(get, "/p/{patient}/scans/{id}", mine, s.with("radiology", s.handleScan))
	r.Handle(get, "/p/{patient}/bills", mine, s.with("billing", s.handleBills))
	r.Handle(get, "/p/{patient}/bills/{id}", mine, s.with("billing", s.handleBill))
	r.Handle(post, "/p/{patient}/bills/{id}/pay", mine, s.with("billing", s.handlePay))
}

// with adds the module a page needs to the portal's own.
func (s *Service) with(key string, h access.Handler) access.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		leave, err := s.Modules.Gate(r, key)
		if err != nil {
			return err
		}
		defer leave()
		return h(w, r)
	}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return id, errNotYours
	}
	return id, nil
}

// patientOf is the patient in the path, if the person signed in may see them. Every /p/ route starts here.
func patientOf(r *http.Request) (uuid.UUID, error) {
	id, err := pathID(r, "patient")
	if err != nil {
		return id, err
	}
	if !from(r.Context()).sees(id) {
		return id, errNotYours
	}
	return id, nil
}

// itemOf is the patient and the {id} in the path.
func itemOf(r *http.Request) (patient, id uuid.UUID, err error) {
	if patient, err = patientOf(r); err != nil {
		return patient, id, err
	}
	id, err = pathID(r, "id")
	return patient, id, err
}

// record writes the hospital's audit log. No staff member did this: the account says who.
func (s *Service) record(ctx context.Context, tx pgx.Tx, r *http.Request, action, kind string, id uuid.UUID) error {
	details := map[string]string{"by": "patient portal"}
	if a := from(ctx); a.ID != uuid.Nil {
		details["account"] = a.ID.String()
	}
	return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: s.Now(), Action: action, TargetType: kind, TargetID: id.String(), Client: httpx.ClientOf(r), Details: details})
}

// opened logs, once a visit, that a patient's records were looked at.
func (s *Service) opened(ctx context.Context, tx pgx.Tx, r *http.Request, patient uuid.UUID) error {
	key := "portal:" + tenant.From(ctx).ID.String() + ":opened:" + from(ctx).session.String() + ":" + patient.String()
	first, err := s.Redis.SetNX(ctx, key, 1, absoluteTime).Result()
	if err != nil || !first {
		return err
	}
	if err := s.record(ctx, tx, r, "portal.record_opened", "patient", patient); err != nil {
		return errors.Join(err, s.Redis.Del(ctx, key).Err())
	}
	return nil
}
