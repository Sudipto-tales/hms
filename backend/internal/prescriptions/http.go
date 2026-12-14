package prescriptions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/doctors"
	"hms/internal/files"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory"
	"hms/internal/prescriptions/prescriptionsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// handleList: the branch's last 7 days (mine=1: what I wrote), or one patient's (patient=).
func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	v := r.URL.Query()
	now := s.Now()
	var out []rxOut
	err := s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		var rows []prescriptionsdb.Prescription
		if pid := v.Get("patient"); pid != "" {
			id, err := uuid.Parse(pid)
			if err != nil {
				return httpx.Invalid(validate.Fields{"patient": "Choose a patient."})
			}
			all, err := q.OfPatient(ctx, id)
			if err != nil {
				return fmt.Errorf("of patient: %w", err)
			}
			for _, x := range all {
				if p.CanAt("prescription:read", &x.BranchID) {
					rows = append(rows, x)
				}
			}
		} else {
			branch, err := here(ctx, "prescription:read")
			if err != nil {
				return err
			}
			var doctor *uuid.UUID
			if v.Get("mine") == "1" {
				doctor = &p.User.ID
			}
			if rows, err = q.Recent(ctx, prescriptionsdb.RecentParams{BranchID: branch, Since: now.AddDate(0, 0, -listDays), Doctor: doctor}); err != nil {
				return fmt.Errorf("recent: %w", err)
			}
		}
		var err error
		out, err = view(ctx, tx, q, rows, now)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"prescriptions": out, "canWrite": p.Can("prescription:write"), "canUpload": p.Can("prescription:upload")})
	return nil
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var out rxOut
	err := s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return errNoRx
		}
		x, err := q.Prescription(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("prescription:read", &x.BranchID) {
			return errNoRx
		}
		if err != nil {
			return fmt.Errorf("prescription: %w", err)
		}
		v, err := view(ctx, tx, q, []prescriptionsdb.Prescription{x}, s.Now())
		if err != nil {
			return err
		}
		out = v[0]
		return s.record(ctx, tx, r, "viewed", x.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

type drugOut struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Generic  string    `json:"generic"`
	Form     string    `json:"form"`
	Strength string    `json:"strength"`
	Rx       bool      `json:"rx"`
}

// handleDrugs searches the item list's medicines; with Inventory off, available is false and
// the doctor types the medicine freely.
func (s *Service) handleDrugs(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	leave, off := s.Gate(r, "inventory")
	if off != nil {
		httpx.Write(w, http.StatusOK, map[string]any{"available": false, "drugs": []drugOut{}})
		return nil
	}
	defer leave()
	n := strings.TrimSpace(r.URL.Query().Get("q"))
	out := []drugOut{}
	if len([]rune(n)) >= 2 && len(n) <= 60 {
		err := s.in(ctx, func(tx pgx.Tx, _ *prescriptionsdb.Queries) error {
			items, err := inventory.Search(ctx, tx, n, "medicine", 15)
			for _, x := range items {
				out = append(out, drugOut{x.ID, x.Name, x.Generic, x.Form, x.Strength, x.Rx()})
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	httpx.Write(w, http.StatusOK, map[string]any{"available": true, "drugs": out})
	return nil
}

type doctorOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// handleDoctors: who can be named as the writer of an uploaded paper.
func (s *Service) handleDoctors(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []doctorOut{}
	err := s.in(ctx, func(tx pgx.Tx, _ *prescriptionsdb.Queries) error {
		roster, err := doctors.Roster(ctx, tx)
		for _, d := range roster {
			out = append(out, doctorOut{d.ID, d.Name})
		}
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"doctors": out})
	return nil
}

type writeBody struct {
	Key         string `json:"key"`
	PatientID   string `json:"patientId"`
	EncounterID string `json:"encounterId"`
	Diagnosis   string `json:"diagnosis"`
	Advice      string `json:"advice"`
	Lines       []Line `json:"lines"`

	key, patient uuid.UUID
	encounter    *uuid.UUID
}

func (b *writeBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	b.patient = uuidOf(f, "patientId", b.PatientID, "Choose a patient.")
	b.encounter = optionalUUID(f, "encounterId", b.EncounterID, "Reload the consultation and try again.")
	f.Text("diagnosis", &b.Diagnosis, 200)
	f.Note("advice", &b.Advice, 1000)
	checkLines(f, b.Lines)
}

type replayed struct{ id uuid.UUID }

func (replayed) Error() string { return "replayed" }

// added answers a save, or its resend, with the prescription's id.
func added(w http.ResponseWriter, id uuid.UUID, err error) error {
	var again replayed
	if errors.As(err, &again) {
		httpx.Write(w, http.StatusOK, map[string]any{"id": again.id})
		return nil
	}
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

// handleWrite issues a typed prescription, signed by the doctor who writes it.
func (s *Service) handleWrite(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b writeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "prescription:write")
	if err != nil {
		return err
	}
	var made prescriptionsdb.Prescription
	err = s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		if old, err := q.ByClientKey(ctx, b.key); err == nil {
			return replayed{old.ID}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(roster, func(d doctors.Info) bool { return d.ID == p.User.ID }) {
			return errNotDoctor
		}
		if _, err := patientOf(ctx, tx, b.patient, s.Now()); err != nil {
			return err
		}
		if err := encounterFor(ctx, tx, b.encounter, b.patient); err != nil {
			return err
		}
		// A listed medicine keeps its name as the item list has it today.
		for i := range b.Lines {
			l := &b.Lines[i]
			if l.item == nil {
				continue
			}
			it, err := inventory.Get(ctx, tx, *l.item)
			if errors.Is(err, inventory.ErrNoItem) {
				return httpx.Invalid(validate.Fields{fmt.Sprintf("lines.%d.drug", i): "Choose the medicine from the list."})
			}
			if err != nil {
				return err
			}
			l.Drug = strings.TrimSpace(it.Name + " " + it.Strength)
		}
		no, err := number(ctx, q)
		if err != nil {
			return err
		}
		if made, err = q.Add(ctx, prescriptionsdb.AddParams{Number: no, BranchID: branch, PatientID: b.patient, EncounterID: b.encounter, Kind: "typed",
			DoctorID: &p.User.ID, Diagnosis: b.Diagnosis, Advice: b.Advice, ClientKey: b.key, CreatedBy: p.User.ID}); err != nil {
			return fmt.Errorf("add: %w", err)
		}
		for i, l := range b.Lines {
			if err := q.AddLine(ctx, prescriptionsdb.AddLineParams{PrescriptionID: made.ID, Position: int16(i), ItemID: l.item, //nolint:gosec // at most maxLines
				Drug: l.Drug, Frequency: l.Frequency, Duration: l.Duration, Note: l.Note}); err != nil {
				return fmt.Errorf("add line: %w", err)
			}
		}
		return s.record(ctx, tx, r, "issued", made.ID, map[string]string{"number": made.Number, "lines": fmt.Sprint(len(b.Lines))})
	})
	return added(w, made.ID, err)
}

// handlePage stores one photo or scan page before the prescription is saved.
func (s *Service) handlePage(w http.ResponseWriter, r *http.Request) error {
	ctx, t, who := r.Context(), tenant.From(r.Context()), hospitalauth.From(r.Context())
	if _, err := here(ctx, "prescription:upload"); err != nil {
		return err
	}
	data, mime, ext, err := files.Document(w, r, pageSize)
	if err != nil {
		return err
	}
	f, err := s.Files.Put(ctx, t.ID, "prescriptions", mime, ext, data)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	var page prescriptionsdb.RxPage
	err = s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		if err := s.Room(ctx, tx, t, int64(len(data))); err != nil {
			return err
		}
		if page, err = q.AddPage(ctx, prescriptionsdb.AddPageParams{FileKey: f.Key, Mime: mime, SizeBytes: int64(len(data)), UploadedBy: who.User.ID}); err != nil {
			return fmt.Errorf("add page: %w", err)
		}
		return files.Record(ctx, tx, t.ID, f, who.User.ID)
	})
	if err != nil {
		s.Files.Remove(ctx, f.Key)
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": page.ID, "type": mime})
	return nil
}

type scanBody struct {
	Key           string   `json:"key"`
	PatientID     string   `json:"patientId"`
	DoctorID      string   `json:"doctorId"`
	OutsideDoctor string   `json:"outsideDoctor"`
	Diagnosis     string   `json:"diagnosis"`
	Pages         []string `json:"pages"`

	key, patient uuid.UUID
	doctor       *uuid.UUID
	pages        []uuid.UUID
}

func (b *scanBody) Validate(f validate.Fields) {
	b.key = uuidOf(f, "key", b.Key, "Reload the form and try again.")
	b.patient = uuidOf(f, "patientId", b.PatientID, "Choose a patient.")
	b.doctor = optionalUUID(f, "doctorId", b.DoctorID, "Choose a doctor from the list.")
	f.Optional("outsideDoctor", &b.OutsideDoctor, 80)
	if (b.doctor == nil) == (b.OutsideDoctor == "") {
		f.Add("doctorId", "Choose the doctor who wrote it, or name the outside doctor.")
	}
	f.Optional("diagnosis", &b.Diagnosis, 200)
	switch {
	case len(b.Pages) == 0:
		f.Add("pages", "Add at least one page.")
	case len(b.Pages) > maxPages:
		f.Add("pages", fmt.Sprintf("At most %d pages.", maxPages))
	}
	b.pages = nil
	for _, s := range b.Pages {
		id, err := uuid.Parse(s)
		if err != nil || slices.Contains(b.pages, id) {
			f.Add("pages", "Upload the pages again.")
			return
		}
		b.pages = append(b.pages, id)
	}
}

// handleScan saves an uploaded paper prescription to the patient's record.
func (s *Service) handleScan(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b scanBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	branch, err := here(ctx, "prescription:upload")
	if err != nil {
		return err
	}
	var made prescriptionsdb.Prescription
	err = s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		if old, err := q.ByClientKey(ctx, b.key); err == nil {
			return replayed{old.ID}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if _, err := patientOf(ctx, tx, b.patient, s.Now()); err != nil {
			return err
		}
		if b.doctor != nil {
			roster, err := doctors.Roster(ctx, tx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(roster, func(d doctors.Info) bool { return d.ID == *b.doctor }) {
				return errNoDoctor
			}
		}
		// Only pages this person uploaded and nobody has used yet.
		for _, id := range b.pages {
			pg, err := q.LockLoosePage(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && pg.UploadedBy != p.User.ID {
				return httpx.Invalid(validate.Fields{"pages": "Upload the pages again."})
			}
			if err != nil {
				return fmt.Errorf("page: %w", err)
			}
		}
		no, err := number(ctx, q)
		if err != nil {
			return err
		}
		if made, err = q.Add(ctx, prescriptionsdb.AddParams{Number: no, BranchID: branch, PatientID: b.patient, Kind: "scan", DoctorID: b.doctor,
			OutsideDoctor: b.OutsideDoctor, Diagnosis: b.Diagnosis, ClientKey: b.key, CreatedBy: p.User.ID}); err != nil {
			return fmt.Errorf("add: %w", err)
		}
		for i, id := range b.pages {
			n := int16(i) //nolint:gosec // at most maxPages
			if err := q.AttachPage(ctx, prescriptionsdb.AttachPageParams{ID: id, PrescriptionID: &made.ID, Position: &n}); err != nil {
				return fmt.Errorf("attach page: %w", err)
			}
		}
		return s.record(ctx, tx, r, "uploaded", made.ID, map[string]string{"number": made.Number, "pages": fmt.Sprint(len(b.pages))})
	})
	return added(w, made.ID, err)
}

// handleOpenPage gives a short-lived link to one page; every open is audited.
func (s *Service) handleOpenPage(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var link string
	err := s.in(ctx, func(tx pgx.Tx, q *prescriptionsdb.Queries) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		n, ok := pageParam(r)
		if err != nil || !ok {
			return errNoPage
		}
		x, err := q.Prescription(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("prescription:read", &x.BranchID) {
			return errNoRx
		}
		if err != nil {
			return fmt.Errorf("prescription: %w", err)
		}
		pg, err := q.Page(ctx, prescriptionsdb.PageParams{PrescriptionID: &x.ID, Position: &n})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoPage
		}
		if err != nil {
			return fmt.Errorf("page: %w", err)
		}
		if link, err = s.Files.Link(ctx, pg.FileKey); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "page_opened", x.ID, map[string]string{"page": fmt.Sprint(n + 1)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"url": link})
	return nil
}
