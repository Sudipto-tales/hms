package lab

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/personal"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// linkDays: the patient's report link works this long (user's choice, 2026-12-14: the link alone, 30 days).
const linkDays = 30

var (
	errNoOrder  = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This lab order isn't in your list."}
	errNoReport = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This report link is wrong or has expired. Ask the hospital for a new one."}
	errNoResult = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This result isn't in your list."}
)

func linkOwner(t uuid.UUID) string { return "labreport/" + t.String() }

// reportToken seals the order and the link's end date for this hospital only.
func (s *Service) reportToken(t, order uuid.UUID, until time.Time) (string, error) {
	plain := make([]byte, 24)
	copy(plain, order[:])
	binary.BigEndian.PutUint64(plain[16:], uint64(until.Unix())) //nolint:gosec // a date after 1970
	sealed, keyID, err := s.Box.Seal(plain, linkOwner(t))
	if err != nil {
		return "", fmt.Errorf("seal report link: %w", err)
	}
	return keyID + "." + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Service) reportOrder(t uuid.UUID, token string, now time.Time) (uuid.UUID, bool) {
	keyID, enc, ok := strings.Cut(token, ".")
	if !ok || len(token) > 300 {
		return uuid.Nil, false
	}
	sealed, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return uuid.Nil, false
	}
	plain, err := s.Box.Open(sealed, keyID, linkOwner(t))
	if err != nil || len(plain) != 24 {
		return uuid.Nil, false
	}
	if now.Unix() > int64(binary.BigEndian.Uint64(plain[16:])) { //nolint:gosec // sealed by us
		return uuid.Nil, false
	}
	id, err := uuid.FromBytes(plain[:16])
	return id, err == nil
}

// The link carries the token after #, so it never reaches a server log.
func (s *Service) reportLink(ctx context.Context, order uuid.UUID, now time.Time) (string, error) {
	t := tenant.From(ctx)
	token, err := s.reportToken(t.ID, order, now.AddDate(0, 0, linkDays))
	if err != nil {
		return "", err
	}
	return s.Tenants.URL(t) + "/report#" + token, nil
}

// sent is the patient's report message, sent after the transaction is saved.
type sent struct {
	phone  string
	data   map[string]string
	doctor *uuid.UUID
}

// reportDue marks the order reported once every test is released or cancelled, and prepares the message.
func (s *Service) reportDue(ctx context.Context, tx pgx.Tx, q *labdb.Queries, order uuid.UUID, now time.Time) (*sent, error) {
	items, err := q.ItemsOfOrder(ctx, order)
	if err != nil {
		return nil, fmt.Errorf("items: %w", err)
	}
	if slices.ContainsFunc(items, func(x labdb.LabOrderItem) bool { return x.Status != "released" && x.Status != "cancelled" }) {
		return nil, nil
	}
	o, err := q.Order(ctx, order)
	if err != nil {
		return nil, fmt.Errorf("order: %w", err)
	}
	if o.ReportedAt != nil {
		return nil, nil
	}
	if err := q.MarkReported(ctx, labdb.MarkReportedParams{ID: order, ReportedAt: &now}); err != nil {
		return nil, fmt.Errorf("mark reported: %w", err)
	}
	pt, err := patients.Get(ctx, tx, o.PatientID, now)
	if err != nil {
		return nil, err
	}
	link, err := s.reportLink(ctx, order, now)
	if err != nil {
		return nil, err
	}
	return &sent{pt.Phone, map[string]string{"name": pt.Name, "order": o.Number, "link": link, "days": fmt.Sprint(linkDays), "hospital": tenant.From(ctx).Name}, o.DoctorID}, nil
}

func (s *Service) deliver(ctx context.Context, m *sent) {
	if m != nil && m.doctor != nil {
		s.Bell.Ring(ctx, tenant.From(ctx).ID, []uuid.UUID{*m.doctor}, personal.Notice{Kind: "lab_ready", Params: map[string]string{"order": m.data["order"]}, Link: "/lab"})
	}
	if m == nil || s.Messages == nil || m.phone == "" {
		return
	}
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: "report", Template: "lab_report", Phone: m.phone, Data: m.data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.WarnContext(ctx, "lab report message not queued", "err", err)
	}
}

type reportTest struct {
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Section      string     `json:"section"`
	Sample       string     `json:"sample"`
	SampleNumber string     `json:"sampleNumber"`
	Status       string     `json:"status"`
	Lines        []Line     `json:"lines"`
	Remark       string     `json:"remark"`
	Version      int16      `json:"version"`
	Reason       string     `json:"reason"`
	VerifiedBy   string     `json:"verifiedBy"`
	VerifiedAt   *time.Time `json:"verifiedAt"`
}

type reportOut struct {
	Hospital    map[string]string `json:"hospital"`
	Number      string            `json:"number"`
	Patient     patients.Summary  `json:"patient"`
	OrderedBy   string            `json:"orderedBy"`
	OrderedAt   time.Time         `json:"orderedAt"`
	CollectedAt *time.Time        `json:"collectedAt"`
	Tests       []reportTest      `json:"tests"`
	Pending     int               `json:"pending"` // tests not released yet: never shown
	Link        string            `json:"link,omitempty"`
}

// report builds an order's report from its verified results only.
func (s *Service) report(ctx context.Context, tx pgx.Tx, q *labdb.Queries, o labdb.LabOrder, now time.Time) (reportOut, error) {
	items, err := q.ItemsOfOrder(ctx, o.ID)
	if err != nil {
		return reportOut{}, fmt.Errorf("items: %w", err)
	}
	var ids, sids []uuid.UUID
	for _, x := range items {
		ids = append(ids, x.ID)
		if x.SampleID != nil {
			sids = append(sids, *x.SampleID)
		}
	}
	results, err := q.VerifiedOf(ctx, ids)
	if err != nil {
		return reportOut{}, fmt.Errorf("verified: %w", err)
	}
	samples, err := q.SamplesByID(ctx, sids)
	if err != nil {
		return reportOut{}, fmt.Errorf("samples: %w", err)
	}
	pt, err := patients.Get(ctx, tx, o.PatientID, now)
	if err != nil {
		return reportOut{}, err
	}
	lh, err := settings.LetterheadOf(ctx, tx)
	if err != nil {
		return reportOut{}, err
	}
	uids := []uuid.UUID{}
	for _, r := range results {
		uids = append(uids, *r.VerifiedBy)
	}
	if o.DoctorID != nil {
		uids = append(uids, *o.DoctorID)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, uids)
	if err != nil {
		return reportOut{}, err
	}
	out := reportOut{Hospital: map[string]string{"name": tenant.From(ctx).Name, "legalName": lh.LegalName, "regNo": lh.RegNo, "phone": lh.Phone, "email": lh.Email, "address": lh.Address},
		Number: o.Number, Patient: pt, OrderedAt: o.CreatedAt, Tests: []reportTest{}}
	if o.DoctorID != nil {
		out.OrderedBy = names[*o.DoctorID]
	} else {
		out.OrderedBy = o.OutsideDoctor
	}
	for _, x := range items {
		if x.Status == "cancelled" {
			continue
		}
		i := slices.IndexFunc(results, func(r labdb.LabResult) bool { return r.ItemID == x.ID })
		if x.Status != "released" || i < 0 {
			out.Pending++
			continue
		}
		r := results[i]
		ls, err := linesOf(r.Lines)
		if err != nil {
			return reportOut{}, err
		}
		t := reportTest{Code: x.Code, Name: x.Name, Section: x.Section, Sample: x.Sample, Status: x.Status, Lines: ls, Remark: r.Remark, Version: r.Version,
			Reason: r.Reason, VerifiedBy: names[*r.VerifiedBy], VerifiedAt: r.VerifiedAt}
		if j := slices.IndexFunc(samples, func(sm labdb.LabSample) bool { return x.SampleID != nil && sm.ID == *x.SampleID }); j >= 0 {
			t.SampleNumber = samples[j].Number
			if out.CollectedAt == nil || samples[j].CollectedAt.Before(*out.CollectedAt) {
				out.CollectedAt = &samples[j].CollectedAt
			}
		}
		out.Tests = append(out.Tests, t)
	}
	return out, nil
}

// handleReport: an order's report for staff, with a fresh 30-day link to share. Audited.
func (s *Service) handleReport(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoOrder
	}
	now := s.Now()
	var out reportOut
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		o, err := q.Order(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("lab:read", &o.BranchID) {
			return errNoOrder
		}
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if out, err = s.report(ctx, tx, q, o, now); err != nil {
			return err
		}
		if len(out.Tests) > 0 {
			if out.Link, err = s.reportLink(ctx, o.ID, now); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "lab.report_viewed", "lab_order", o.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type tokenBody struct {
	Token string `json:"token"`
}

func (b *tokenBody) Validate(f validate.Fields) {
	if b.Token == "" || len(b.Token) > 300 {
		f.Add("token", "Open the link from your message again.")
	}
}

// handlePublicReport is the patient's link: no sign-in, the sealed token is the key. The token
// comes in the body, never the URL, so logs don't keep it. Each open is audited.
func (s *Service) handlePublicReport(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	var b tokenBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	id, ok := s.reportOrder(t.ID, b.Token, now)
	if !ok {
		return errNoReport
	}
	var out reportOut
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		o, err := q.Order(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoReport
		}
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if out, err = s.report(ctx, tx, q, o, now); err != nil {
			return err
		}
		if len(out.Tests) == 0 {
			return errNoReport
		}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: now, Action: "lab.report_opened", TargetType: "lab_order", TargetID: o.ID.String(), Client: httpx.ClientOf(r),
			Details: map[string]string{"by": "patient link"}})
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type criticalOut struct {
	ResultID  uuid.UUID        `json:"resultId"`
	ItemID    uuid.UUID        `json:"itemId"`
	Number    string           `json:"number"`
	Patient   patients.Summary `json:"patient"`
	Test      string           `json:"test"`
	Lines     []Line           `json:"lines"` // the critical ones
	OrderedBy string           `json:"orderedBy"`
	Status    string           `json:"status"`
	At        time.Time        `json:"at"`
}

// handleCriticals: this branch's critical results of the last week that no doctor has acknowledged.
func (s *Service) handleCriticals(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	branch, err := here(ctx, "lab:read")
	if err != nil {
		return err
	}
	now := s.Now()
	out := []criticalOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		rows, err := q.Criticals(ctx, labdb.CriticalsParams{BranchID: branch, Since: now.AddDate(0, 0, -7)})
		if err != nil || len(rows) == 0 {
			return err
		}
		var ids []uuid.UUID
		for _, c := range rows {
			ids = append(ids, c.ItemID)
		}
		var items []labdb.LabOrderItem
		for _, id := range ids {
			x, err := q.Item(ctx, id)
			if err != nil {
				return fmt.Errorf("item: %w", err)
			}
			items = append(items, x)
		}
		views, err := view(ctx, tx, q, items, now)
		if err != nil {
			return err
		}
		for i, c := range rows {
			ls, err := linesOf(c.Lines)
			if err != nil {
				return err
			}
			ls = slices.DeleteFunc(ls, func(l Line) bool { return l.Flag != "LL" && l.Flag != "HH" })
			v := views[i]
			out = append(out, criticalOut{c.ID, v.ID, v.Number, v.Patient, v.Name, ls, v.OrderedBy, v.Status, c.EnteredAt})
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"criticals": out, "canAck": p.Can("lab:order")})
	return nil
}

// handleAck: a doctor (lab:order) has seen a critical result. Once per result version.
func (s *Service) handleAck(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoResult
	}
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		res, err := q.Result(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoResult
		}
		if err != nil {
			return fmt.Errorf("result: %w", err)
		}
		x, err := q.Item(ctx, res.ItemID)
		if err != nil {
			return fmt.Errorf("item: %w", err)
		}
		if !p.CanAt("lab:order", &x.BranchID) || !res.Critical {
			return errNoResult
		}
		n, err := q.Ack(ctx, labdb.AckParams{ResultID: res.ID, AckBy: p.User.ID, AckAt: s.Now()})
		if err != nil {
			return fmt.Errorf("ack: %w", err)
		}
		if n == 0 {
			return nil
		}
		return s.record(ctx, tx, r, "lab.critical_acknowledged", "lab_item", x.ID, map[string]string{"version": fmt.Sprint(res.Version)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
