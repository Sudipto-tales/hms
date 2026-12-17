package portal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients"
	"hms/internal/portal/portaldb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Family members registered with another number. The person asks by MRN; the hospital decides. The
// portal's reply is the same whether or not the MRN is anyone's.

const maxPending = 5

var (
	mrnPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}-[0-9]{6,12}$`)
	relations  = []string{"mother", "father", "spouse", "son", "daughter", "brother", "sister", "guardian", "other"}

	errAsked     = &httpx.Error{Status: http.StatusConflict, Code: "already_asked", Message: "You have already asked for this. The hospital will check it."}
	errHave      = &httpx.Error{Status: http.StatusConflict, Code: "already_linked", Message: "This family member is already on your account."}
	errManyAsks  = &httpx.Error{Status: http.StatusConflict, Code: "too_many_requests", Message: "You have 5 requests waiting. Please wait for the hospital to check them."}
	errNoLink    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This request isn't in the list."}
	errDecided   = &httpx.Error{Status: http.StatusConflict, Code: "already_decided", Message: "Someone has already handled this request."}
	errNoSuchMRN = &httpx.Error{Status: http.StatusConflict, Code: "no_patient", Message: "No patient has this MRN. Reject the request, or ask the person to check the number."}
)

func containsID(ids []uuid.UUID, id uuid.UUID) bool { return slices.Contains(ids, id) }

type askBody struct {
	MRN      string `json:"mrn"`
	Relation string `json:"relation"`
}

func (b *askBody) Validate(f validate.Fields) {
	b.MRN = strings.ToUpper(strings.TrimSpace(b.MRN))
	if !mrnPattern.MatchString(b.MRN) {
		f.Add("mrn", "Enter the MRN as it is on the hospital card.")
	}
	f.OneOf("relation", &b.Relation, relations...)
}

func (s *Service) handleAsk(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), from(r.Context())
	var b askBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.allow(ctx, "link:"+a.ID.String(), 10, 24*time.Hour); err != nil {
		return err
	}
	var made portaldb.PortalLink
	err := s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		if err := q.LockAccount(ctx, a.ID); err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		// Only whom they can see already is named; anyone else's MRN gets the usual reply.
		p, err := patients.ByMRN(ctx, tx, b.MRN, s.Now())
		if err != nil && !errors.Is(err, patients.ErrNoPatient) {
			return err
		}
		if err == nil && a.sees(p.ID) {
			return errHave
		}
		ls, err := q.LinksOf(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("links: %w", err)
		}
		waiting := 0
		for _, l := range ls {
			if l.Status == "pending" {
				waiting++
			}
		}
		made, err = q.AskLink(ctx, portaldb.AskLinkParams{AccountID: a.ID, Mrn: b.MRN, Relation: b.Relation, RequestedAt: s.Now()})
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.ConstraintName == "one_live_portal_link" {
			return errAsked
		}
		if err != nil {
			return fmt.Errorf("ask: %w", err)
		}
		if waiting >= maxPending {
			return errManyAsks
		}
		return s.record(ctx, tx, r, "portal.link_requested", "portal_link", made.ID)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, askOut{made.ID, made.Mrn, made.Relation, made.Status, made.RequestedAt})
	return nil
}

// handleUnlink takes back a request, or lets go of a family member.
func (s *Service) handleUnlink(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), from(r.Context())
	id, err := pathID(r, "link")
	if err != nil {
		return err
	}
	err = s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		l, err := q.LockLink(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && (l.AccountID != a.ID || l.Status == "rejected") {
			return errNoLink
		}
		if err != nil {
			return fmt.Errorf("link: %w", err)
		}
		if l.Status == "removed" {
			return nil // a second tap
		}
		now := s.Now()
		if err := q.Decide(ctx, portaldb.DecideParams{ID: l.ID, Status: "removed", PatientID: l.PatientID, DecidedAt: &now}); err != nil {
			return fmt.Errorf("remove: %w", err)
		}
		return s.record(ctx, tx, r, "portal.link_removed", "portal_link", l.ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// HospitalRoutes are the desk's side: checking who asked.
func (s *Service) HospitalRoutes(root *access.Router) {
	r := root.Module(module, s.Modules.Gate)
	can := access.Can("portal:approve")
	r.Handle(http.MethodGet, "/portal/requests", can, s.handleRequests)
	r.Handle(http.MethodPost, "/portal/requests/{id}/approve", can, s.handleApprove)
	r.Handle(http.MethodPost, "/portal/requests/{id}/reject", can, s.handleReject)
	r.Handle(http.MethodPost, "/portal/requests/{id}/remove", can, s.handleRemove)
}

type requestPerson struct {
	Name  string `json:"name"`
	MRN   string `json:"mrn"`
	Age   *int   `json:"age"`
	Sex   string `json:"sex"`
	Phone string `json:"phone"` // last 4 digits
}

type requestOut struct {
	ID        uuid.UUID       `json:"id"`
	MRN       string          `json:"mrn"`
	Relation  string          `json:"relation"`
	Status    string          `json:"status"`
	Reason    string          `json:"reason"`
	Phone     string          `json:"phone"`   // last 4 digits of who asks
	Askers    []requestPerson `json:"askers"`  // registered with that number
	Patient   *requestPerson  `json:"patient"` // nil: no patient has this MRN
	At        time.Time       `json:"at"`
	DecidedBy string          `json:"decidedBy"`
	DecidedAt *time.Time      `json:"decidedAt"`
}

func (s *Service) handleRequests(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	if !slices.Contains([]string{"pending", "approved", "rejected", "removed"}, status) {
		return httpx.Invalid(validate.Fields{"status": "Choose one of the lists."})
	}
	out := []requestOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		rows, err := q.Requests(ctx, status)
		if err != nil {
			return fmt.Errorf("requests: %w", err)
		}
		var by []uuid.UUID
		for _, l := range rows {
			if l.DecidedBy != nil {
				by = append(by, *l.DecidedBy)
			}
		}
		names, err := hospitalauth.NamesOf(ctx, tx, by)
		if err != nil {
			return err
		}
		for _, l := range rows {
			o := requestOut{ID: l.ID, MRN: l.Mrn, Relation: l.Relation, Status: l.Status, Reason: l.Reason, Phone: l.Phone[len(l.Phone)-4:], Askers: []requestPerson{}, At: l.RequestedAt, DecidedAt: l.DecidedAt}
			if l.DecidedBy != nil {
				o.DecidedBy = names[*l.DecidedBy]
			}
			cards, err := patients.WithPhone(ctx, tx, l.Phone, now)
			if err != nil {
				return err
			}
			for _, c := range cards {
				o.Askers = append(o.Askers, requestPerson{c.Name, c.MRN, c.Age, c.Sex, c.Phone})
			}
			p, err := patients.ByMRN(ctx, tx, l.Mrn, now)
			switch {
			case err == nil:
				o.Patient = &requestPerson{p.Name, p.MRN, p.Age, p.Sex, p.Phone[max(0, len(p.Phone)-4):]}
			case !errors.Is(err, patients.ErrNoPatient):
				return err
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"requests": out})
	return nil
}

// decide moves a request forward; f says to what, with the request locked.
func (s *Service) decide(w http.ResponseWriter, r *http.Request, from, action string, f func(ctx context.Context, tx pgx.Tx, q *portaldb.Queries, l portaldb.PortalLink, d *portaldb.DecideParams) error) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(pathValue(r, "id"))
	if err != nil {
		return errNoLink
	}
	err = s.in(ctx, func(tx pgx.Tx, q *portaldb.Queries) error {
		l, err := q.LockLink(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoLink
		}
		if err != nil {
			return fmt.Errorf("link: %w", err)
		}
		if l.Status != from {
			return errDecided
		}
		now := s.Now()
		d := portaldb.DecideParams{ID: l.ID, PatientID: l.PatientID, DecidedBy: &p.User.ID, DecidedAt: &now}
		if err := f(ctx, tx, q, l, &d); err != nil {
			return err
		}
		if err := q.Decide(ctx, d); err != nil {
			return fmt.Errorf("decide: %w", err)
		}
		details := map[string]string{"relation": l.Relation}
		if d.PatientID != nil {
			details["patient"] = d.PatientID.String()
		}
		return audit.Tenant(ctx, tx, tenant.From(ctx).ID, audit.Event{At: now, UserID: &p.User.ID, Action: "portal." + action, TargetType: "portal_link", TargetID: l.ID.String(),
			Client: httpx.ClientOf(r), Details: details})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleApprove(w http.ResponseWriter, r *http.Request) error {
	return s.decide(w, r, "pending", "link_approved", func(ctx context.Context, tx pgx.Tx, q *portaldb.Queries, l portaldb.PortalLink, d *portaldb.DecideParams) error {
		a, err := q.AccountByID(ctx, l.AccountID)
		if err != nil {
			return fmt.Errorf("account: %w", err)
		}
		if ids, err := patients.IDsWithPhone(ctx, tx, a.Phone); err != nil {
			return err
		} else if len(ids) == 0 {
			return &httpx.Error{Status: http.StatusConflict, Code: "asker_gone", Message: "The number this was asked from no longer belongs to a patient here. Reject the request."}
		}
		pt, err := patients.ByMRN(ctx, tx, l.Mrn, s.Now())
		if errors.Is(err, patients.ErrNoPatient) {
			return errNoSuchMRN
		}
		if err != nil {
			return err
		}
		d.Status, d.PatientID = "approved", &pt.ID
		return nil
	})
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (b *reasonBody) Validate(f validate.Fields) { f.Text("reason", &b.Reason, 200) }

func (s *Service) handleReject(w http.ResponseWriter, r *http.Request) error {
	return s.withReason(w, r, "pending", "rejected", "link_rejected")
}

func (s *Service) handleRemove(w http.ResponseWriter, r *http.Request) error {
	return s.withReason(w, r, "approved", "removed", "link_removed")
}

func (s *Service) withReason(w http.ResponseWriter, r *http.Request, from, to, action string) error {
	var b reasonBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	return s.decide(w, r, from, action, func(_ context.Context, _ pgx.Tx, _ *portaldb.Queries, _ portaldb.PortalLink, d *portaldb.DecideParams) error {
		d.Status, d.Reason = to, b.Reason
		return nil
	})
}
