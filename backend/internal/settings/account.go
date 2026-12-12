package settings

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/mailer"
	"hms/internal/platformauth"
	"hms/internal/settings/settingsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Account Details (step 12c): legal identity, billing address, bank account and KYC papers.
// KYC is checked by hand (G30): an Owner or Finance member marks each paper on the console.

var KYCKinds = []string{"pan", "gst", "registration", "cheque"}

const kycLimit = 5 << 20

var businessTypes = []string{"private_limited", "llp", "partnership", "proprietorship", "trust", "government"}

func (s *Service) accountRoutes(r *access.Router, can access.Rule) {
	r.Handle(http.MethodGet, "/account", can, s.handleAccount)
	r.Handle(http.MethodPut, "/account/org", can, s.handleSaveOrg)
	r.Handle(http.MethodPut, "/account/contact", can, s.handleSaveContact)
	// Where patient money is paid out: the password again, and never a support session.
	r.Handle(http.MethodPut, "/account/bank", can.Again().Own(), s.handleSaveBank)
	r.Handle(http.MethodPut, "/account/kyc/{kind}", can.Own(), s.handleUploadKYC)
	r.Handle(http.MethodGet, "/account/kyc/{kind}/file", can, s.handleKYCFile)
}

func (s *Service) ConsoleRoutes(r *access.Router) {
	review := access.Can(platformauth.PermKYC)
	r.Handle(http.MethodGet, "/tenants/{id}/account", review, s.handleConsoleAccount)
	r.Handle(http.MethodGet, "/tenants/{id}/kyc/{kind}/file", review, s.handleConsoleKYCFile)
	r.Handle(http.MethodPost, "/tenants/{id}/kyc/{kind}/review", review, s.handleReviewKYC)
	r.Handle(http.MethodPost, "/tenants/{id}/bank/review", review, s.handleReviewBank)
}

type orgView struct {
	LegalName    string `json:"legalName"`
	DisplayName  string `json:"displayName"`
	BusinessType string `json:"businessType"`
	PAN          string `json:"pan"`
	GSTIN        string `json:"gstin"`
	CIN          string `json:"cin"`
	RegNo        string `json:"regNo"`
	Website      string `json:"website"`
}

type contactView struct {
	Name        string `json:"name"`
	Designation string `json:"designation"`
	Email       string `json:"email"`
	Mobile      string `json:"mobile"`
	Alt         string `json:"alt"`
	Line1       string `json:"line1"`
	Line2       string `json:"line2"`
	City        string `json:"city"`
	State       string `json:"state"`
	PIN         string `json:"pin"`
}

type review struct {
	Status     string     `json:"status"` // pending, verified, rejected
	Reason     string     `json:"reason"`
	ReviewedBy string     `json:"reviewedBy,omitempty"` // console only
	ReviewedAt *time.Time `json:"reviewedAt"`
	by         *uuid.UUID
}

type bankView struct {
	Holder    string    `json:"holder"`
	Last4     string    `json:"last4"`
	IFSC      string    `json:"ifsc"`
	Type      string    `json:"type"`
	ChangedAt time.Time `json:"changedAt"`
	review
}

type docView struct {
	Kind       string    `json:"kind"`
	FileName   string    `json:"fileName"`
	Size       int64     `json:"size"`
	UploadedAt time.Time `json:"uploadedAt"`
	review
}

type accountView struct {
	Org     orgView     `json:"org"`
	Contact contactView `json:"contact"`
	Bank    *bankView   `json:"bank"`
	Docs    []docView   `json:"docs"`
	Slug    string      `json:"slug"`
}

// account reads everything, in the hospital's own transaction.
func (s *Service) account(ctx context.Context, tx pgx.Tx, t tenant.Tenant) (out accountView, err error) {
	q := settingsdb.New(tx)
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return out, err
	}
	out = accountView{Slug: t.Slug, Docs: []docView{}}
	out.Org = orgView{DisplayName: t.Name, GSTIN: buyer.GSTIN}
	out.Contact = contactView{City: buyer.City, State: buyer.State, Line1: buyer.Address}
	if p, err := q.Profile(ctx, t.ID); err == nil {
		out.Org.LegalName, out.Org.RegNo = p.LegalName, p.RegNo
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if a, err := q.Account(ctx, t.ID); err == nil {
		out.Org.BusinessType, out.Org.CIN, out.Org.Website = a.BusinessType, a.Cin, a.Website
		if a.Pan != nil {
			out.Org.PAN = *a.Pan
		}
		// Saved once, the address lines are the hospital's own; before, the wizard's one line.
		if a.Line1 != "" {
			out.Contact.Line1, out.Contact.Line2, out.Contact.PIN = a.Line1, a.Line2, a.Pin
		}
		out.Contact.Name, out.Contact.Designation, out.Contact.Email, out.Contact.Mobile, out.Contact.Alt = a.ContactName, a.Designation, a.BillingEmail, a.Mobile, a.AltPhone
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if b, err := q.Bank(ctx, t.ID); err == nil {
		out.Bank = &bankView{b.Holder, b.Last4, b.Ifsc, b.AccountType, b.ChangedAt, review{Status: b.Status, Reason: b.Reason, ReviewedAt: b.ReviewedAt, by: b.ReviewedBy}}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	docs, err := q.Kyc(ctx, t.ID)
	if err != nil {
		return out, err
	}
	for _, d := range docs {
		out.Docs = append(out.Docs, docView{d.Kind, d.FileName, d.SizeBytes, d.UploadedAt, review{Status: d.Status, Reason: d.Reason, ReviewedAt: d.ReviewedAt, by: d.ReviewedBy}})
	}
	return out, nil
}

func (s *Service) handleAccount(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		out, err := s.account(ctx, tx, t)
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, out)
		return nil
	})
}

type orgBody struct {
	LegalName    string `json:"legalName"`
	BusinessType string `json:"businessType"`
	PAN          string `json:"pan"`
	GSTIN        string `json:"gstin"`
	CIN          string `json:"cin"`
	RegNo        string `json:"regNo"`
	Website      string `json:"website"`
}

var (
	cin     = regexp.MustCompile(`^([LU][0-9]{5}[A-Z]{2}[0-9]{4}[A-Z]{3}[0-9]{6}|[A-Z]{3}-[0-9]{4})$`) // CIN or LLPIN
	website = regexp.MustCompile(`^https://[A-Za-z0-9.-]+\.[A-Za-z]{2,}(/[^\s]*)?$`)
)

func (b *orgBody) Validate(f validate.Fields) {
	f.Text("legalName", &b.LegalName, 150)
	f.OneOf("businessType", &b.BusinessType, businessTypes...)
	f.PAN("pan", &b.PAN)
	f.GSTIN("gstin", &b.GSTIN)
	b.CIN = strings.ToUpper(strings.TrimSpace(b.CIN))
	if b.CIN != "" && !cin.MatchString(b.CIN) {
		f.Add("cin", "Enter the 21-character CIN or an LLPIN like AAA-1234, or leave it empty.")
	}
	if f.Text("regNo", &b.RegNo, 60); f["regNo"] == "" && !regNo.MatchString(b.RegNo) {
		f.Add("regNo", "Use letters, digits, spaces and / . - only.")
	}
	b.Website = strings.TrimSpace(b.Website)
	if b.Website != "" && (!website.MatchString(b.Website) || len(b.Website) > 200) {
		f.Add("website", "Enter an address starting with https://, or leave it empty.")
	}
}

func (s *Service) handleSaveOrg(w http.ResponseWriter, r *http.Request) error {
	var b orgBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return err
	}
	if b.GSTIN != "" {
		if p := validate.GSTINChecks(b.GSTIN, b.PAN, buyer.State); p != "" {
			return httpx.Invalid(validate.Fields{"gstin": p})
		}
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.SaveOrg(ctx, settingsdb.SaveOrgParams{TenantID: t.ID, BusinessType: b.BusinessType, Pan: &b.PAN, Cin: b.CIN, Website: b.Website}); err != nil {
			return err
		}
		if err := q.SaveLegal(ctx, settingsdb.SaveLegalParams{TenantID: t.ID, LegalName: b.LegalName, RegNo: b.RegNo}); err != nil {
			return err
		}
		if b.GSTIN != buyer.GSTIN {
			buyer.GSTIN = b.GSTIN
			if err := tenant.SetBuyer(ctx, tx, t, buyer); err != nil {
				return err
			}
		}
		if err := s.record(ctx, tx, r, "account.org_saved", "tenant", t.ID.String(), map[string]string{"pan": b.PAN, "gstin": b.GSTIN}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

type contactBody struct {
	Name        string `json:"name"`
	Designation string `json:"designation"`
	Email       string `json:"email"`
	Mobile      string `json:"mobile"`
	Alt         string `json:"alt"`
	Line1       string `json:"line1"`
	Line2       string `json:"line2"`
	City        string `json:"city"`
	State       string `json:"state"`
	PIN         string `json:"pin"`
}

var pinCode = regexp.MustCompile(`^[1-9][0-9]{5}$`)

func (b *contactBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Note("designation", &b.Designation, 80)
	f.Email("email", &b.Email)
	f.Phone("mobile", &b.Mobile)
	if b.Alt = strings.TrimSpace(b.Alt); b.Alt != "" && !landline.MatchString(b.Alt) {
		f.Add("alt", "Enter a phone number with the area code, or leave it empty.")
	}
	f.Text("line1", &b.Line1, 150)
	f.Note("line2", &b.Line2, 150)
	f.Text("city", &b.City, 100)
	f.OneOf("state", &b.State, validate.States...)
	if b.PIN = strings.TrimSpace(b.PIN); !pinCode.MatchString(b.PIN) {
		f.Add("pin", "Enter the 6-digit PIN code.")
	}
	for _, k := range []string{"designation", "line2"} {
		v := map[string]string{"designation": b.Designation, "line2": b.Line2}[k]
		if strings.Contains(v, "\n") {
			f.Add(k, "Keep it on one line.")
		}
	}
}

// oneLine is the address as tenants keeps it for platform invoices.
func (b contactBody) oneLine() string {
	parts := []string{b.Line1}
	if b.Line2 != "" {
		parts = append(parts, b.Line2)
	}
	line := strings.Join(append(parts, b.PIN), ", ")
	if utf8.RuneCountInString(line) > 300 {
		line = string([]rune(line)[:300])
	}
	return line
}

func (s *Service) handleSaveContact(w http.ResponseWriter, r *http.Request) error {
	var b contactBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	buyer, err := s.Tenants.BuyerOf(ctx, t.ID)
	if err != nil {
		return err
	}
	if buyer.GSTIN != "" && validate.StateCodes[b.State] != buyer.GSTIN[:2] {
		return httpx.Invalid(validate.Fields{"state": "Your GSTIN is registered in another state. Change the GSTIN first, under Organisation."})
	}
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.SaveContact(ctx, settingsdb.SaveContactParams{TenantID: t.ID, ContactName: b.Name, Designation: b.Designation, BillingEmail: b.Email,
			Mobile: b.Mobile, AltPhone: b.Alt, Line1: b.Line1, Line2: b.Line2, Pin: b.PIN}); err != nil {
			return err
		}
		buyer.City, buyer.State, buyer.Address = b.City, b.State, b.oneLine()
		if err := tenant.SetBuyer(ctx, tx, t, buyer); err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "account.contact_saved", "tenant", t.ID.String(), map[string]string{"state": b.State}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

type bankBody struct {
	Holder  string `json:"holder"`
	Number  string `json:"number"`
	Confirm string `json:"confirm"`
	IFSC    string `json:"ifsc"`
	Type    string `json:"type"`
}

var (
	accountNo = regexp.MustCompile(`^[0-9]{9,18}$`)
	ifsc      = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
)

func (b *bankBody) Validate(f validate.Fields) {
	f.Text("holder", &b.Holder, 120)
	b.Number = strings.ReplaceAll(strings.TrimSpace(b.Number), " ", "")
	b.Confirm = strings.ReplaceAll(strings.TrimSpace(b.Confirm), " ", "")
	if !accountNo.MatchString(b.Number) {
		f.Add("number", "Enter the account number: 9 to 18 digits.")
	} else if b.Confirm != b.Number {
		f.Add("confirm", "The two account numbers don't match.")
	}
	if b.IFSC = strings.ToUpper(strings.TrimSpace(b.IFSC)); !ifsc.MatchString(b.IFSC) {
		f.Add("ifsc", "Enter the 11-character IFSC, like HDFC0000052.")
	}
	f.OneOf("type", &b.Type, "current", "savings")
}

func bankOwner(t uuid.UUID) string { return "bank:" + t.String() }

func (s *Service) handleSaveBank(w http.ResponseWriter, r *http.Request) error {
	var b bankBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	who := hospitalauth.From(ctx)
	sealed, key, err := s.Box.Seal([]byte(b.Number), bankOwner(t.ID))
	if err != nil {
		return fmt.Errorf("seal bank number: %w", err)
	}
	last4 := b.Number[len(b.Number)-4:]
	err = s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := q.PutBank(ctx, settingsdb.PutBankParams{TenantID: t.ID, Holder: b.Holder, NumberBox: sealed, NumberKey: key, Last4: last4,
			Ifsc: b.IFSC, AccountType: b.Type, ChangedBy: who.User.ID, ChangedAt: s.Now()}); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "account.bank_changed", "tenant", t.ID.String(), map[string]string{"last4": last4, "ifsc": b.IFSC})
	})
	if err != nil {
		return err
	}
	// After the commit; a failed email doesn't undo the change, it is logged.
	msg := mailer.Message{Subject: "Bank account changed for " + t.Name,
		Text: fmt.Sprintf("The bank account of %s on HMS was changed by %s on %s.\n\nNew account: ending %s, IFSC %s.\nHMS checks it by hand against your cancelled cheque before using it.\n\nIf you didn't expect this, sign in and check Account Details now, and contact HMS support.",
			t.Name, who.User.Name, s.Now().In(india).Format("2 Jan 2006, 3:04 pm"), last4, b.IFSC)}
	if err := s.mailAdmins(ctx, t, msg); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var india = time.FixedZone("IST", 5*60*60+30*60)

func (s *Service) mailAdmins(ctx context.Context, t tenant.Tenant, m mailer.Message) error {
	admins, err := s.Admins.Admins(ctx, t.ID)
	if err != nil {
		return err
	}
	for _, a := range admins {
		m.To = a.Email
		if err := s.Mail.Send(context.WithoutCancel(ctx), m); err != nil {
			return fmt.Errorf("mail admins: %w", err)
		}
	}
	return nil
}

var errNoKind = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such document."}

func kindOf(r *http.Request) (string, error) {
	k := chi.URLParam(r, "kind")
	if !slices.Contains(KYCKinds, k) {
		return "", errNoKind
	}
	return k, nil
}

var fileName = regexp.MustCompile(`[^A-Za-z0-9._ -]+`)

// cleanName keeps the name the admin will recognise, without anything a header or page could misread.
func cleanName(name, ext string) string {
	name = strings.TrimSpace(fileName.ReplaceAllString(name, ""))
	if name == "" || len(name) > 120 {
		return "document." + ext
	}
	return name
}

func (s *Service) handleUploadKYC(w http.ResponseWriter, r *http.Request) error {
	kind, err := kindOf(r)
	if err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	data, mime, ext, err := files.Document(w, r, kycLimit)
	if err != nil {
		return err
	}
	f, err := s.Files.Put(ctx, t.ID, "kyc", mime, ext, data)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	who := hospitalauth.From(ctx)
	name := cleanName(r.URL.Query().Get("name"), ext)
	var old string
	err = s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := s.Room(ctx, tx, t, int64(len(data))); err != nil {
			return err
		}
		prev, err := q.KycOf(ctx, settingsdb.KycOfParams{TenantID: t.ID, Kind: kind})
		if err == nil {
			old = prev.FileKey
			if err := files.Drop(ctx, tx, t.ID, prev.FileKey); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.PutKyc(ctx, settingsdb.PutKycParams{TenantID: t.ID, Kind: kind, FileKey: f.Key, FileName: name, Mime: mime, SizeBytes: int64(len(data)),
			UploadedBy: who.User.ID, UploadedAt: s.Now()}); err != nil {
			return err
		}
		if err := files.Record(ctx, tx, t.ID, f, who.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "account.kyc_uploaded", "kyc", kind, map[string]string{"type": mime})
	})
	if err != nil {
		s.Files.Remove(ctx, f.Key)
		return err
	}
	if old != "" {
		s.Files.Remove(ctx, old)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var errNoFile = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "This document hasn't been uploaded."}

func (s *Service) kycLink(ctx context.Context, tx pgx.Tx, t uuid.UUID, kind string) (string, error) {
	d, err := settingsdb.New(tx).KycOf(ctx, settingsdb.KycOfParams{TenantID: t, Kind: kind})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errNoFile
	}
	if err != nil {
		return "", err
	}
	return s.Files.Link(ctx, d.FileKey)
}

func (s *Service) handleKYCFile(w http.ResponseWriter, r *http.Request) error {
	kind, err := kindOf(r)
	if err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		link, err := s.kycLink(ctx, tx, t.ID, kind)
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]string{"url": link})
		return nil
	})
}

// Console side.

func (s *Service) consoleTenant(r *http.Request) (tenant.Tenant, error) {
	id, err := tenant.IDOf(r)
	if err != nil {
		return tenant.Tenant{}, err
	}
	return s.Tenants.Get(r.Context(), id)
}

func (s *Service) handleConsoleAccount(w http.ResponseWriter, r *http.Request) error {
	t, err := s.consoleTenant(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		out, err := s.account(ctx, tx, t)
		if err != nil {
			return err
		}
		reviews := []*review{}
		if out.Bank != nil {
			reviews = append(reviews, &out.Bank.review)
		}
		for i := range out.Docs {
			reviews = append(reviews, &out.Docs[i].review)
		}
		ids := []uuid.UUID{}
		for _, v := range reviews {
			if v.by != nil {
				ids = append(ids, *v.by)
			}
		}
		names, err := s.Team.Names(ctx, ids)
		if err != nil {
			return err
		}
		for _, v := range reviews {
			if v.by != nil {
				v.ReviewedBy = names[*v.by]
			}
		}
		httpx.Write(w, http.StatusOK, out)
		return nil
	})
}

func (s *Service) handleConsoleKYCFile(w http.ResponseWriter, r *http.Request) error {
	t, err := s.consoleTenant(r)
	if err != nil {
		return err
	}
	kind, err := kindOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		link, err := s.kycLink(ctx, tx, t.ID, kind)
		if err != nil {
			return err
		}
		// Opening a hospital's papers is itself worth a line in the log.
		if err := audit.Tenant(ctx, tx, t.ID, consoleEvent(r, "account.kyc_opened", "kyc", kind, nil)); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]string{"url": link})
		return nil
	})
}

type reviewBody struct {
	Status string    `json:"status"`
	Reason string    `json:"reason"`
	Seen   time.Time `json:"seen"` // uploadedAt / changedAt the reviewer looked at
}

func (b *reviewBody) Validate(f validate.Fields) {
	f.OneOf("status", &b.Status, "verified", "rejected")
	f.Note("reason", &b.Reason, 300)
	if b.Status == "rejected" && b.Reason == "" {
		f.Add("reason", "Say what is wrong, so the hospital can fix it.")
	}
	if b.Status == "verified" {
		b.Reason = ""
	}
	if b.Seen.IsZero() {
		f.Add("seen", "This is required.")
	}
}

var errReviewChanged = &httpx.Error{Status: http.StatusConflict, Code: "changed", Message: "The hospital sent a new one since you opened this. Look at the new one first."}

func consoleEvent(r *http.Request, action, targetType, targetID string, details map[string]string) audit.Event {
	p := platformauth.From(r.Context())
	return audit.Event{At: time.Now(), UserID: &p.User.ID, Action: action, TargetType: targetType, TargetID: targetID, Client: httpx.ClientOf(r),
		Details: map[string]string{"by": p.User.Name, "reason": details["reason"], "status": details["status"]}}
}

// reviewed writes the hospital's row and both logs in one transaction: the platform's (who did it)
// and the hospital's (so its admins see it in their own log).
func (s *Service) reviewed(r *http.Request, t tenant.Tenant, action, target string, b reviewBody, write func(q *settingsdb.Queries, by uuid.UUID) (int64, error)) error {
	ctx := r.Context()
	p := platformauth.From(ctx)
	return s.DB.AsPlatform(ctx, func(tx pgx.Tx) error {
		n, err := write(settingsdb.New(tx), p.User.ID)
		if err != nil {
			return err
		}
		if n == 0 {
			return errReviewChanged
		}
		d := map[string]string{"status": b.Status, "reason": b.Reason}
		if err := audit.Tenant(ctx, tx, t.ID, consoleEvent(r, action, "kyc", target, d)); err != nil {
			return err
		}
		e := consoleEvent(r, "platform."+action, "tenant", t.ID.String(), d)
		e.Details["hospital"], e.Details["what"] = t.Name, target
		return audit.Platform(ctx, tx, e)
	})
}

func (s *Service) handleReviewKYC(w http.ResponseWriter, r *http.Request) error {
	t, err := s.consoleTenant(r)
	if err != nil {
		return err
	}
	kind, err := kindOf(r)
	if err != nil {
		return err
	}
	var b reviewBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err = s.reviewed(r, t, "account.kyc_reviewed", kind, b, func(q *settingsdb.Queries, by uuid.UUID) (int64, error) {
		return q.ReviewKyc(r.Context(), settingsdb.ReviewKycParams{TenantID: t.ID, Kind: kind, Status: b.Status, Reason: b.Reason, ReviewedBy: &by, ReviewedAt: ptr(s.Now()), Seen: b.Seen})
	})
	if err != nil {
		return err
	}
	return s.tellReview(w, r, t, kindLabel[kind], b)
}

func (s *Service) handleReviewBank(w http.ResponseWriter, r *http.Request) error {
	t, err := s.consoleTenant(r)
	if err != nil {
		return err
	}
	var b reviewBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err = s.reviewed(r, t, "account.bank_reviewed", "bank", b, func(q *settingsdb.Queries, by uuid.UUID) (int64, error) {
		return q.ReviewBank(r.Context(), settingsdb.ReviewBankParams{TenantID: t.ID, Status: b.Status, Reason: b.Reason, ReviewedBy: &by, ReviewedAt: ptr(s.Now()), Seen: b.Seen})
	})
	if err != nil {
		return err
	}
	return s.tellReview(w, r, t, "Bank account", b)
}

var kindLabel = map[string]string{"pan": "PAN card", "gst": "GST certificate", "registration": "Registration certificate", "cheque": "Cancelled cheque or bank letter"}

// tellReview emails the admins only when something needs fixing.
func (s *Service) tellReview(w http.ResponseWriter, r *http.Request, t tenant.Tenant, what string, b reviewBody) error {
	if b.Status == "rejected" {
		msg := mailer.Message{Subject: what + " needs another look — " + t.Name,
			Text: fmt.Sprintf("HMS couldn't verify the %s of %s.\n\nWhy: %s\n\nPlease sign in, open Account Details and upload or enter it again.", strings.ToLower(what), t.Name, b.Reason)}
		if err := s.mailAdmins(r.Context(), t, msg); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func ptr[T any](v T) *T { return &v }
