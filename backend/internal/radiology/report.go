package radiology

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/notify"
	"hms/internal/patients"
	"hms/internal/personal"
	"hms/internal/radiology/radiologydb"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

const (
	maxImages = 12
	imageSize = 10 << 20
	// linkDays: the patient's report link works this long, like lab reports (user's choice, 2026-12-14).
	linkDays = 30
)

var (
	errNoImage    = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This image isn't in your list."}
	errTooMany    = &httpx.Error{Status: http.StatusConflict, Code: "too_many", Message: "A study keeps at most 12 images."}
	errStale      = &httpx.Error{Status: http.StatusConflict, Code: "stale", Message: "The report was signed again meanwhile. Reload and check it."}
	errNoReport   = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This report link is wrong or has expired. Ask the hospital for a new one."}
	errNotReady   = &httpx.Error{Status: http.StatusConflict, Code: "not_ready", Message: "Mark the scan done before writing the report."}
	errNoCritical = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This report isn't in your list."}
)

type imageOut struct {
	ID         uuid.UUID `json:"id"`
	Type       string    `json:"type"`
	UploadedBy string    `json:"uploadedBy"`
	UploadedAt time.Time `json:"uploadedAt"`
}

type reportOut struct {
	ID         uuid.UUID `json:"id"`
	Version    int16     `json:"version"`
	Findings   string    `json:"findings"`
	Impression string    `json:"impression"`
	Critical   bool      `json:"critical"`
	Reason     string    `json:"reason"`
	SignedBy   string    `json:"signedBy"`
	SignedAt   time.Time `json:"signedAt"`
}

func reportsOf(ctx context.Context, tx pgx.Tx, rows []radiologydb.RadReport) ([]reportOut, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		ids = append(ids, r.SignedBy)
	}
	names, err := hospitalauth.NamesOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]reportOut, 0, len(rows))
	for _, r := range rows {
		out = append(out, reportOut{r.ID, r.Version, r.Findings, r.Impression, r.Critical, r.Reason, names[r.SignedBy], r.SignedAt})
	}
	return out, nil
}

// handleStudy: one study with its images and every signed report version, newest first. Audited.
func (s *Service) handleStudy(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	now := s.Now()
	var out map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		o, err := study(ctx, q, r, "rad:read", false)
		if err != nil {
			return err
		}
		views, err := view(ctx, tx, q, []radiologydb.RadOrder{o}, now)
		if err != nil {
			return err
		}
		imgs, err := q.Images(ctx, o.ID)
		if err != nil {
			return fmt.Errorf("images: %w", err)
		}
		var uids []uuid.UUID
		for _, i := range imgs {
			uids = append(uids, i.UploadedBy)
		}
		names, err := hospitalauth.NamesOf(ctx, tx, uids)
		if err != nil {
			return err
		}
		images := []imageOut{}
		for _, i := range imgs {
			images = append(images, imageOut{i.ID, i.Mime, names[i.UploadedBy], i.UploadedAt})
		}
		rows, err := q.Reports(ctx, o.ID)
		if err != nil {
			return fmt.Errorf("reports: %w", err)
		}
		reports, err := reportsOf(ctx, tx, rows)
		if err != nil {
			return err
		}
		out = map[string]any{"order": views[0], "images": images, "reports": reports,
			"canWork": p.CanAt("rad:work", &o.BranchID), "canReport": p.CanAt("rad:report", &o.BranchID)}
		return s.record(ctx, tx, r, "radiology.viewed", o.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// handleImage adds one image (JPG, PNG or PDF) to a study being scanned or waiting for its report.
func (s *Service) handleImage(w http.ResponseWriter, r *http.Request) error {
	ctx, t, who := r.Context(), tenant.From(r.Context()), hospitalauth.From(r.Context())
	data, mime, ext, err := files.Document(w, r, imageSize)
	if err != nil {
		return err
	}
	// Checked before the upload too, so a refused image costs no storage.
	if err := s.in(ctx, func(_ pgx.Tx, q *radiologydb.Queries) error { _, err := s.imageRoom(ctx, q, r); return err }); err != nil {
		return err
	}
	f, err := s.Files.Put(ctx, t.ID, "radiology", mime, ext, data)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	var img radiologydb.RadImage
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		o, err := s.imageRoom(ctx, q, r)
		if err != nil {
			return err
		}
		if err := s.Room(ctx, tx, t, int64(len(data))); err != nil {
			return err
		}
		if img, err = q.AddImage(ctx, radiologydb.AddImageParams{OrderID: o.ID, FileKey: f.Key, Mime: mime, SizeBytes: int64(len(data)), UploadedBy: who.User.ID, UploadedAt: s.Now()}); err != nil {
			return fmt.Errorf("add image: %w", err)
		}
		if err := files.Record(ctx, tx, t.ID, f, who.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "radiology.image_added", o.ID, nil)
	})
	if err != nil {
		s.Files.Remove(ctx, f.Key)
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": img.ID, "type": mime})
	return nil
}

func (s *Service) imageRoom(ctx context.Context, q *radiologydb.Queries, r *http.Request) (radiologydb.RadOrder, error) {
	o, err := study(ctx, q, r, "rad:work", true)
	if err != nil {
		return o, err
	}
	if o.Status != "scanning" && o.Status != "awaiting_report" {
		return o, errMoved
	}
	n, err := q.CountImages(ctx, o.ID)
	if err != nil {
		return o, fmt.Errorf("count images: %w", err)
	}
	if n >= maxImages {
		return o, errTooMany
	}
	return o, nil
}

// handleImageLink gives a short-lived link to one image, for staff who may see the study. Audited.
func (s *Service) handleImageLink(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoImage
	}
	var link string
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		img, err := q.Image(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoImage
		}
		if err != nil {
			return fmt.Errorf("image: %w", err)
		}
		o, err := q.Order(ctx, img.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if !hospitalauth.From(ctx).CanAt("rad:read", &o.BranchID) {
			return errNoImage
		}
		if link, err = s.Files.Link(ctx, img.FileKey); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "radiology.image_opened", o.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"url": link})
	return nil
}

type signBody struct {
	Version    int    `json:"version"` // the newest signed version the person saw; 0 for none
	Findings   string `json:"findings"`
	Impression string `json:"impression"`
	Critical   bool   `json:"critical"`
	Reason     string `json:"reason"` // a later version only
}

func (b *signBody) Validate(f validate.Fields) {
	if b.Version < 0 || b.Version > 98 {
		f.Add("version", "Reload and try again.")
	}
	f.Note("findings", &b.Findings, 4000)
	if b.Findings == "" {
		f.Add("findings", "Describe the findings.")
	}
	f.Note("impression", &b.Impression, 1000)
	if b.Impression == "" {
		f.Add("impression", "Write the impression.")
	}
	f.Note("reason", &b.Reason, 200)
	if b.Version > 0 && b.Reason == "" {
		f.Add("reason", "Say why the signed report changes.")
	}
}

type alert struct {
	contact hospitalauth.Contact
	data    map[string]string
}

type sent struct {
	phone string
	data  map[string]string
}

// handleSign signs the report: the first version completes the study and sends the patient's link;
// a later one (addendum or correction) keeps the earlier versions. A critical finding alerts the
// ordering doctor at once.
func (s *Service) handleSign(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b signBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var a *alert
	var msg *sent
	var saved radiologydb.RadReport
	var o radiologydb.RadOrder
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		var err error
		o, err = study(ctx, q, r, "rad:report", true)
		if err != nil {
			return err
		}
		rows, err := q.Reports(ctx, o.ID)
		if err != nil {
			return fmt.Errorf("reports: %w", err)
		}
		switch {
		case o.Status == "scheduled" || o.Status == "scanning":
			return errNotReady
		case o.Status == "cancelled":
			return errMoved
		case len(rows) != b.Version || len(rows) > 0 && int(rows[0].Version) != b.Version:
			return errStale
		}
		reason := b.Reason
		if b.Version == 0 {
			reason = ""
		}
		if saved, err = q.AddReport(ctx, radiologydb.AddReportParams{OrderID: o.ID, Version: int16(b.Version + 1), Findings: b.Findings, Impression: b.Impression, //nolint:gosec // ≤ 99
			Critical: b.Critical, Reason: reason, SignedBy: p.User.ID, SignedAt: now}); err != nil {
			return fmt.Errorf("add report: %w", err)
		}
		pt, err := patients.Get(ctx, tx, o.PatientID, now)
		if err != nil {
			return err
		}
		if o.Status == "awaiting_report" {
			if _, err := q.Move(ctx, radiologydb.MoveParams{ID: o.ID, Status: "reported", UpdatedAt: now}); err != nil {
				return fmt.Errorf("reported: %w", err)
			}
			link, err := s.reportLink(ctx, o.ID, now)
			if err != nil {
				return err
			}
			msg = &sent{pt.Phone, map[string]string{"name": pt.Name, "order": o.Number, "link": link, "days": strconv.Itoa(linkDays), "hospital": tenant.From(ctx).Name}}
		}
		if b.Critical && o.DoctorID != nil {
			c, err := hospitalauth.ContactOf(ctx, tx, *o.DoctorID)
			if err != nil {
				return err
			}
			a = &alert{c, map[string]string{"doctor": c.Name, "patient": pt.Name, "mrn": pt.MRN, "study": modalityName[o.Modality] + " " + o.Study,
				"impression": b.Impression, "order": o.Number, "hospital": tenant.From(ctx).Name}}
		}
		return s.record(ctx, tx, r, "radiology.signed", o.ID, map[string]string{"version": strconv.Itoa(int(saved.Version)), "critical": strconv.FormatBool(b.Critical)})
	})
	if err != nil {
		return err
	}
	if o.DoctorID != nil && *o.DoctorID != p.User.ID {
		kind := "rad_ready"
		if a != nil {
			kind = "rad_critical"
		}
		s.Bell.Ring(ctx, tenant.From(ctx).ID, []uuid.UUID{*o.DoctorID}, personal.Notice{Kind: kind, Params: map[string]string{"order": o.Number}, Link: "/radiology"})
	}
	s.send(ctx, "alert", "rad_critical", a)
	if msg != nil {
		s.send(ctx, "report", "rad_report", &alert{hospitalauth.Contact{Phone: msg.phone}, msg.data})
	}
	httpx.Write(w, http.StatusOK, map[string]any{"version": saved.Version, "alerted": a != nil, "sent": msg != nil && msg.phone != ""})
	return nil
}

var modalityName = map[string]string{"xray": "X-Ray", "ct": "CT", "mri": "MRI", "usg": "USG", "other": "Imaging"}

func (s *Service) send(ctx context.Context, purpose, template string, a *alert) {
	if a == nil || s.Messages == nil || a.contact.Phone == "" && a.contact.Email == "" {
		return
	}
	_, err := s.Messages.Send(ctx, tenant.From(ctx).ID, notify.Message{Purpose: purpose, Template: template, Phone: a.contact.Phone, Email: a.contact.Email, Data: a.data})
	if err != nil && !errors.Is(err, notify.ErrNoRoute) {
		slog.WarnContext(ctx, "radiology message not queued", "template", template, "err", err)
	}
}

func linkOwner(t uuid.UUID) string { return "radreport/" + t.String() }

func (s *Service) reportLink(ctx context.Context, order uuid.UUID, now time.Time) (string, error) {
	t := tenant.From(ctx)
	plain := make([]byte, 24)
	copy(plain, order[:])
	binary.BigEndian.PutUint64(plain[16:], uint64(now.AddDate(0, 0, linkDays).Unix())) //nolint:gosec // a date after 1970
	sealed, keyID, err := s.Box.Seal(plain, linkOwner(t.ID))
	if err != nil {
		return "", fmt.Errorf("seal report link: %w", err)
	}
	// After #, so the token never reaches a server log.
	return s.Tenants.URL(t) + "/imaging#" + keyID + "." + base64.RawURLEncoding.EncodeToString(sealed), nil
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
	if err != nil || len(plain) != 24 || now.Unix() > int64(binary.BigEndian.Uint64(plain[16:])) { //nolint:gosec // sealed by us
		return uuid.Nil, false
	}
	id, err := uuid.FromBytes(plain[:16])
	return id, err == nil
}

type sheetOut struct {
	Hospital    map[string]string `json:"hospital"`
	Order       orderOut          `json:"order"`
	Report      *reportOut        `json:"report"` // the newest signed version
	Versions    int               `json:"versions"`
	Images      int               `json:"images"`
	Link        string            `json:"link,omitempty"`
	FirstSigned *time.Time        `json:"firstSigned"`
}

// sheet is the printable report: only signed text, never images (staff see those in the study).
func sheet(ctx context.Context, tx pgx.Tx, q *radiologydb.Queries, o radiologydb.RadOrder, now time.Time) (sheetOut, error) {
	views, err := view(ctx, tx, q, []radiologydb.RadOrder{o}, now)
	if err != nil {
		return sheetOut{}, err
	}
	lh, err := settings.LetterheadOf(ctx, tx)
	if err != nil {
		return sheetOut{}, err
	}
	rows, err := q.Reports(ctx, o.ID)
	if err != nil {
		return sheetOut{}, fmt.Errorf("reports: %w", err)
	}
	n, err := q.CountImages(ctx, o.ID)
	if err != nil {
		return sheetOut{}, fmt.Errorf("images: %w", err)
	}
	out := sheetOut{Hospital: map[string]string{"name": tenant.From(ctx).Name, "legalName": lh.LegalName, "regNo": lh.RegNo, "phone": lh.Phone, "email": lh.Email, "address": lh.Address},
		Order: views[0], Versions: len(rows), Images: int(n)}
	if len(rows) > 0 {
		rs, err := reportsOf(ctx, tx, rows[:1])
		if err != nil {
			return out, err
		}
		out.Report, out.FirstSigned = &rs[0], &rows[len(rows)-1].SignedAt
	}
	return out, nil
}

// handleReport: the printable report for staff, with a fresh 30-day link to share. Audited.
func (s *Service) handleReport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	now := s.Now()
	var out sheetOut
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		o, err := study(ctx, q, r, "rad:read", false)
		if err != nil {
			return err
		}
		if out, err = sheet(ctx, tx, q, o, now); err != nil {
			return err
		}
		if out.Report != nil {
			if out.Link, err = s.reportLink(ctx, o.ID, now); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "radiology.report_viewed", o.ID, nil)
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

// handlePublicReport is the patient's link: no sign-in, the sealed token in the body is the key. Audited.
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
	var out sheetOut
	err := s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		o, err := q.Order(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoReport
		}
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if out, err = sheet(ctx, tx, q, o, now); err != nil {
			return err
		}
		if out.Report == nil {
			return errNoReport
		}
		return audit.Tenant(ctx, tx, t.ID, audit.Event{At: now, Action: "radiology.report_opened", TargetType: "rad_order", TargetID: o.ID.String(), Client: httpx.ClientOf(r),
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
	ReportID   uuid.UUID `json:"reportId"`
	Order      orderOut  `json:"order"`
	Impression string    `json:"impression"`
	At         time.Time `json:"at"`
}

// handleCriticals: this branch's critical findings of the last week no doctor has acknowledged.
func (s *Service) handleCriticals(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	branch, err := here(ctx, "rad:read")
	if err != nil {
		return err
	}
	now := s.Now()
	out := []criticalOut{}
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		rows, err := q.Criticals(ctx, radiologydb.CriticalsParams{BranchID: branch, Since: now.AddDate(0, 0, -7)})
		if err != nil || len(rows) == 0 {
			return err
		}
		var ids []uuid.UUID
		for _, c := range rows {
			ids = append(ids, c.OrderID)
		}
		orders, err := q.OrdersByID(ctx, ids)
		if err != nil {
			return fmt.Errorf("orders: %w", err)
		}
		views, err := view(ctx, tx, q, orders, now)
		if err != nil {
			return err
		}
		for _, c := range rows {
			if i := slices.IndexFunc(views, func(v orderOut) bool { return v.ID == c.OrderID }); i >= 0 {
				out = append(out, criticalOut{c.ID, views[i], c.Impression, c.SignedAt})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"criticals": out, "canAck": p.Can("rad:order")})
	return nil
}

// handleAck: a doctor (rad:order) has seen a critical finding. Once per report version.
func (s *Service) handleAck(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoCritical
	}
	err = s.in(ctx, func(tx pgx.Tx, q *radiologydb.Queries) error {
		rep, err := q.Report(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoCritical
		}
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}
		o, err := q.Order(ctx, rep.OrderID)
		if err != nil {
			return fmt.Errorf("order: %w", err)
		}
		if !p.CanAt("rad:order", &o.BranchID) || !rep.Critical {
			return errNoCritical
		}
		n, err := q.Ack(ctx, radiologydb.AckParams{ReportID: rep.ID, AckBy: p.User.ID, AckAt: s.Now()})
		if err != nil || n == 0 {
			return err
		}
		return s.record(ctx, tx, r, "radiology.critical_acknowledged", o.ID, map[string]string{"version": strconv.Itoa(int(rep.Version))})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
