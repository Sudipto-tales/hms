package portal

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/appointments"
	"hms/internal/billing"
	"hms/internal/doctors"
	"hms/internal/httpx"
	"hms/internal/lab"
	"hms/internal/patients"
	"hms/internal/portal/portaldb"
	"hms/internal/prescriptions"
	"hms/internal/radiology"
	"hms/internal/tenant"
	"hms/internal/validate"
)

func pathValue(r *http.Request, name string) string { return chi.URLParam(r, name) }

var india = time.FixedZone("IST", 5*3600+1800)

// read answers with what f finds for the patient in the path, and logs that their records were opened.
func (s *Service) read(w http.ResponseWriter, r *http.Request, f func(tx pgx.Tx, patient uuid.UUID) (any, error)) error {
	ctx := r.Context()
	patient, err := patientOf(r)
	if err != nil {
		return err
	}
	var out any
	err = s.in(ctx, func(tx pgx.Tx, _ *portaldb.Queries) error {
		if out, err = f(tx, patient); err != nil {
			return err
		}
		return s.opened(ctx, tx, r, patient)
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// readOne is read for one item of the patient's, each opening logged as action.
func (s *Service) readOne(w http.ResponseWriter, r *http.Request, action, kind string, f func(tx pgx.Tx, patient, id uuid.UUID) (any, error)) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		out, err := f(tx, patient, id)
		if err != nil {
			return nil, err
		}
		return out, s.record(r.Context(), tx, r, action, kind, id)
	})
}

func (s *Service) handleCard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		c, err := patients.CardOf(ctx, tx, patient, s.Now())
		if err != nil {
			return nil, err
		}
		token, err := s.Patients.CardToken(tenant.From(ctx).ID, patient)
		return map[string]any{"card": c, "token": token}, err
	})
}

func (s *Service) handleRx(w http.ResponseWriter, r *http.Request) error {
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		xs, err := prescriptions.OfPatient(r.Context(), tx, patient, s.Now())
		return map[string]any{"prescriptions": xs}, err
	})
}

func (s *Service) handleRxPage(w http.ResponseWriter, r *http.Request) error {
	n, err := strconv.ParseInt(pathValue(r, "page"), 10, 16)
	if err != nil || n < 1 {
		return errNotYours
	}
	return s.readOne(w, r, "prescription.page_opened", "prescription", func(tx pgx.Tx, patient, id uuid.UUID) (any, error) {
		url, err := s.Rx.PatientPage(r.Context(), tx, id, patient, int16(n-1)) //nolint:gosec // parsed as 16 bits
		return map[string]string{"url": url}, err
	})
}

func (s *Service) handleLab(w http.ResponseWriter, r *http.Request) error {
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		xs, err := lab.OfPatient(r.Context(), tx, patient)
		return map[string]any{"orders": xs}, err
	})
}

func (s *Service) handleLabReport(w http.ResponseWriter, r *http.Request) error {
	return s.readOne(w, r, "lab.report_opened", "lab_order", func(tx pgx.Tx, patient, id uuid.UUID) (any, error) {
		return s.Lab.PatientReport(r.Context(), tx, id, patient)
	})
}

func (s *Service) handleScans(w http.ResponseWriter, r *http.Request) error {
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		xs, err := radiology.OfPatient(r.Context(), tx, patient, s.Now())
		return map[string]any{"studies": xs}, err
	})
}

func (s *Service) handleScan(w http.ResponseWriter, r *http.Request) error {
	return s.readOne(w, r, "radiology.report_opened", "rad_order", func(tx pgx.Tx, patient, id uuid.UUID) (any, error) {
		return s.Rad.PatientReport(r.Context(), tx, id, patient)
	})
}

func (s *Service) handleBills(w http.ResponseWriter, r *http.Request) error {
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		bs, err := billing.OfPatient(r.Context(), tx, patient)
		if err != nil {
			return nil, err
		}
		online, err := billing.PaysOnline(r.Context(), tx)
		return map[string]any{"bills": bs, "payOnline": online}, err
	})
}

func (s *Service) handleBill(w http.ResponseWriter, r *http.Request) error {
	return s.readOne(w, r, "bill.opened", "bill", func(tx pgx.Tx, patient, id uuid.UUID) (any, error) {
		return billing.PatientBillOf(r.Context(), tx, id, patient)
	})
}

// handlePay gives the gateway's page for what is due. Nothing is paid until its webhook says so.
func (s *Service) handlePay(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), from(r.Context())
	patient, id, err := itemOf(r)
	if err != nil {
		return err
	}
	url, err := s.Bills.PayOnline(ctx, id, patient, a.ID, a.Phone, s.Tenants.URL(tenant.From(ctx))+"/portal/bills?back=1", httpx.ClientOf(r))
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]string{"url": url})
	return nil
}

func (s *Service) handleVisits(w http.ResponseWriter, r *http.Request) error {
	return s.read(w, r, func(tx pgx.Tx, patient uuid.UUID) (any, error) {
		xs, err := appointments.OfPatient(r.Context(), tx, patient, s.Now())
		return map[string]any{"appointments": xs}, err
	})
}

type doctorOut struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Specialty     string    `json:"specialty"`
	Qualification string    `json:"qualification"`
	FeePaise      int64     `json:"feePaise"`
	Branches      []string  `json:"branches"`
}

// handleDoctors lists who can be booked: doctors with weekly hours at a branch that is open.
func (s *Service) handleDoctors(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []doctorOut{}
	err := s.in(ctx, func(tx pgx.Tx, _ *portaldb.Queries) error {
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		bs, err := tenant.BranchesOf(ctx, tx, tenant.From(ctx))
		if err != nil {
			return err
		}
		for _, d := range roster {
			o := doctorOut{d.ID, d.Name, d.Specialty, d.Qualification, d.FeePaise, []string{}}
			for _, b := range bs {
				if b.Active && containsID(d.Branches, b.ID) {
					o.Branches = append(o.Branches, b.Name)
				}
			}
			if len(o.Branches) > 0 {
				out = append(out, o)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"doctors": out, "daysAhead": appointments.OnlineDays})
	return nil
}

func (s *Service) handleSlots(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	doctor, err := pathID(r, "doctor")
	if err != nil {
		return err
	}
	day, err := time.Parse(time.DateOnly, r.URL.Query().Get("day"))
	if err != nil {
		return httpx.Invalid(validate.Fields{"day": "Choose a day."})
	}
	var out []appointments.OnlineSlot
	err = s.in(ctx, func(tx pgx.Tx, _ *portaldb.Queries) error {
		out, err = s.Appts.OnlineSlots(ctx, tx, doctor, day)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"slots": out})
	return nil
}

type startBody struct {
	StartsAt string `json:"startsAt"`

	start time.Time
}

func (b *startBody) Validate(f validate.Fields) { b.start = startOf(f, b.StartsAt) }

func startOf(f validate.Fields, v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		f.Add("startsAt", "Choose a time.")
	}
	return t.In(india)
}

type bookBody struct {
	Key      string `json:"key"`
	DoctorID string `json:"doctorId"`
	StartsAt string `json:"startsAt"`
	Notes    string `json:"notes"`

	key, doctor uuid.UUID
	start       time.Time
}

func (b *bookBody) Validate(f validate.Fields) {
	var err error
	if b.key, err = uuid.Parse(b.Key); err != nil {
		f.Add("key", "Reload the page and try again.")
	}
	if b.doctor, err = uuid.Parse(b.DoctorID); err != nil {
		f.Add("doctorId", "Choose a doctor.")
	}
	b.start = startOf(f, b.StartsAt)
	f.Optional("notes", &b.Notes, 200)
}

func (s *Service) handleBook(w http.ResponseWriter, r *http.Request) error {
	ctx, a := r.Context(), from(r.Context())
	patient, err := patientOf(r)
	if err != nil {
		return err
	}
	var b bookBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.allow(ctx, "book:"+a.ID.String(), 20, time.Hour); err != nil {
		return err
	}
	var id uuid.UUID
	err = s.change(r, "appointment.booked", func(tx pgx.Tx) (uuid.UUID, appointments.After, error) {
		var after appointments.After
		id, after, err = s.Appts.BookOnline(ctx, tx, appointments.Online{Key: b.key, Patient: patient, Doctor: b.doctor, Account: a.ID, Start: b.start, Notes: b.Notes})
		return id, after, err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": id})
	return nil
}

// change runs one booking change, logs it, and after it is saved sends the message.
func (s *Service) change(r *http.Request, action string, f func(tx pgx.Tx) (uuid.UUID, appointments.After, error)) error {
	ctx := r.Context()
	var after appointments.After
	err := s.in(ctx, func(tx pgx.Tx, _ *portaldb.Queries) error {
		var id uuid.UUID
		var err error
		if id, after, err = f(tx); err != nil || after == nil {
			return err
		}
		return s.record(ctx, tx, r, action, "appointment", id)
	})
	if err != nil {
		return err
	}
	if after != nil {
		after(ctx)
	}
	return nil
}

func (s *Service) handleMove(w http.ResponseWriter, r *http.Request) error {
	patient, id, err := itemOf(r)
	if err != nil {
		return err
	}
	var b startBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if err := s.allow(r.Context(), "book:"+from(r.Context()).ID.String(), 20, time.Hour); err != nil {
		return err
	}
	err = s.change(r, "appointment.moved", func(tx pgx.Tx) (uuid.UUID, appointments.After, error) {
		after, err := s.Appts.MoveOnline(r.Context(), tx, id, patient, b.start)
		return id, after, err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	patient, id, err := itemOf(r)
	if err != nil {
		return err
	}
	err = s.change(r, "appointment.cancelled", func(tx pgx.Tx) (uuid.UUID, appointments.After, error) {
		after, err := s.Appts.CancelOnline(r.Context(), tx, id, patient)
		return id, after, err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
