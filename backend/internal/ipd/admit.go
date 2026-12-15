package ipd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/billing"
	"hms/internal/doctors"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/ipd/ipddb"
	"hms/internal/patients"
	"hms/internal/settings"
	"hms/internal/validate"
	"hms/internal/wards"
)

type admitBody struct {
	Key       string `json:"key"`
	PatientID string `json:"patientId"`
	BedID     string `json:"bedId"`
	DoctorID  string `json:"doctorId"`
	Reason    string `json:"reason"`
	ERVisitID string `json:"erVisitId"`

	key, patient, bed, doctor uuid.UUID
	visit                     *uuid.UUID
}

func parseID(f validate.Fields, field, v, msg string, out *uuid.UUID) {
	id, err := uuid.Parse(v)
	if err != nil {
		f.Add(field, msg)
		return
	}
	*out = id
}

func (b *admitBody) Validate(f validate.Fields) {
	parseID(f, "key", b.Key, "Missing request key.", &b.key)
	parseID(f, "patientId", b.PatientID, "Choose the patient.", &b.patient)
	parseID(f, "bedId", b.BedID, "Choose a free bed.", &b.bed)
	parseID(f, "doctorId", b.DoctorID, "Choose the admitting doctor.", &b.doctor)
	f.Text("reason", &b.Reason, 200)
	if f["reason"] == "" && len([]rune(b.Reason)) < 3 {
		f.Add("reason", "Say why they are admitted.")
	}
	if b.ERVisitID != "" {
		var v uuid.UUID
		parseID(f, "erVisitId", b.ERVisitID, "Unknown emergency visit.", &v)
		b.visit = &v
	}
}

// isDoctor: the person is one of the hospital's doctors.
func isDoctor(ctx context.Context, tx pgx.Tx, id uuid.UUID) (doctors.Info, error) {
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return doctors.Info{}, err
	}
	i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == id })
	if i < 0 {
		return doctors.Info{}, httpx.Invalid(validate.Fields{"doctorId": "Choose one of the hospital's doctors."})
	}
	return roster[i], nil
}

// freeBed locks a bed and checks it can take a patient at branch.
func freeBed(ctx context.Context, tx pgx.Tx, id, branch uuid.UUID) (wards.Bed, error) {
	bd, err := wards.LockBed(ctx, tx, id)
	if errors.Is(err, wards.ErrNoBed) || err == nil && bd.BranchID != branch {
		return bd, httpx.Invalid(validate.Fields{"bedId": "Choose a free bed at this branch."})
	}
	if err != nil {
		return bd, err
	}
	if !bd.Usable || bd.Status != "available" {
		return bd, errBedTaken
	}
	return bd, nil
}

func (s *Service) handleAdmit(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b admitBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var made ipddb.Admission
	var erBranch *uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		if old, err := q.AdmissionByKey(ctx, b.key); err == nil {
			made = old
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		bd, err := wards.LockBed(ctx, tx, b.bed)
		if errors.Is(err, wards.ErrNoBed) || err == nil && !p.CanAt("bed:manage", &bd.BranchID) {
			return httpx.Invalid(validate.Fields{"bedId": "Choose a free bed at a branch you work at."})
		}
		if err != nil {
			return err
		}
		if !bd.Usable || bd.Status != "available" {
			return errBedTaken
		}
		pt, err := patients.Get(ctx, tx, b.patient, now)
		if err != nil {
			return httpx.Invalid(validate.Fields{"patientId": "This patient isn't in your list."})
		}
		if _, err := isDoctor(ctx, tx, b.doctor); err != nil {
			return err
		}
		if b.visit != nil {
			v, err := q.LockVisit(ctx, *b.visit)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && (v.PatientID != pt.ID || v.BranchID != bd.BranchID) {
				return httpx.Invalid(validate.Fields{"erVisitId": "This emergency visit is for another patient or branch."})
			}
			if err != nil {
				return fmt.Errorf("visit: %w", err)
			}
			if v.ClosedAt != nil {
				return errClosed
			}
			if err := q.CloseVisit(ctx, ipddb.CloseVisitParams{ID: v.ID, Status: "admitted", OutcomeNote: "Admitted to " + bd.WardName + " " + bd.Code, ClosedAt: &now}); err != nil {
				return fmt.Errorf("close visit: %w", err)
			}
			erBranch = &v.BranchID
		}
		number, err := next(ctx, q, "IP")
		if err != nil {
			return err
		}
		made, err = q.AddAdmission(ctx, ipddb.AddAdmissionParams{BranchID: bd.BranchID, Number: number, PatientID: pt.ID, BedID: bd.ID, DoctorID: b.doctor,
			Reason: b.Reason, ErVisitID: b.visit, AdmittedAt: now, ClientKey: b.key, CreatedBy: p.User.ID})
		if unique(err, "admission_patient") {
			return errInBed
		}
		if unique(err, "admission_bed") {
			return errBedTaken
		}
		if err != nil {
			return fmt.Errorf("add admission: %w", err)
		}
		if err := q.AddStay(ctx, ipddb.AddStayParams{AdmissionID: made.ID, BedID: bd.ID, WardID: bd.WardID, FromAt: now, Reason: "Admitted", ByUser: p.User.ID}); err != nil {
			return fmt.Errorf("add stay: %w", err)
		}
		if err := wards.SetStatus(ctx, tx, bd.ID, "occupied"); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "ipd.admitted", "admission", made.ID, map[string]string{"number": number, "patient": pt.ID.String(), "bed": bd.Code, "ward": bd.WardName})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "beds", made.BranchID)
	if erBranch != nil {
		s.changed(ctx, "er", *erBranch)
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": made.ID, "number": made.Number})
	return nil
}

// admission locks an admission the person may handle at its branch.
func admission(ctx context.Context, q *ipddb.Queries, r *http.Request, perm string, lock bool) (ipddb.Admission, error) {
	id, ok := idParam(r)
	if !ok {
		return ipddb.Admission{}, errNoAdmission
	}
	get := q.Admission
	if lock {
		get = q.LockAdmission
	}
	a, err := get(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !hospitalauth.From(ctx).CanAt(perm, &a.BranchID) {
		return a, errNoAdmission
	}
	if err != nil {
		return a, fmt.Errorf("admission: %w", err)
	}
	return a, nil
}

type moveBody struct {
	BedID   string `json:"bedId"`
	Reason  string `json:"reason"`
	Version int32  `json:"version"`
	bed     uuid.UUID
}

func (b *moveBody) Validate(f validate.Fields) {
	parseID(f, "bedId", b.BedID, "Choose a free bed.", &b.bed)
	f.Optional("reason", &b.Reason, 200)
}

func (s *Service) handleTransfer(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b moveBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var a ipddb.Admission
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if a, err = admission(ctx, q, r, "bed:manage", true); err != nil {
			return err
		}
		if a.Status == "discharged" {
			return errDischarged
		}
		if a.BedID == b.bed {
			return nil // the same request again
		}
		if a.Version != b.Version {
			return errStale
		}
		old, err := wards.LockBed(ctx, tx, a.BedID)
		if err != nil {
			return err
		}
		to, err := freeBed(ctx, tx, b.bed, a.BranchID)
		if err != nil {
			return err
		}
		if err := q.EndStay(ctx, ipddb.EndStayParams{AdmissionID: a.ID, ToAt: &now}); err != nil {
			return fmt.Errorf("end stay: %w", err)
		}
		if err := q.AddStay(ctx, ipddb.AddStayParams{AdmissionID: a.ID, BedID: to.ID, WardID: to.WardID, FromAt: now, Reason: b.Reason, ByUser: p.User.ID}); err != nil {
			return fmt.Errorf("add stay: %w", err)
		}
		if err := q.MoveBed(ctx, ipddb.MoveBedParams{ID: a.ID, BedID: to.ID}); unique(err, "admission_bed") {
			return errBedTaken
		} else if err != nil {
			return fmt.Errorf("move bed: %w", err)
		}
		if err := wards.SetStatus(ctx, tx, old.ID, "cleaning"); err != nil {
			return err
		}
		if err := wards.SetStatus(ctx, tx, to.ID, "occupied"); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "ipd.transferred", "admission", a.ID, map[string]string{"from": old.WardName + " " + old.Code, "to": to.WardName + " " + to.Code, "reason": b.Reason})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "beds", a.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

func (s *Service) handleAdvise(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var a ipddb.Admission
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if a, err = admission(ctx, q, r, "bed:manage", true); err != nil {
			return err
		}
		switch a.Status {
		case "discharged":
			return errDischarged
		case "advised":
			return nil
		}
		now := s.Now()
		if err := q.Advise(ctx, ipddb.AdviseParams{ID: a.ID, AdvisedAt: &now}); err != nil {
			return fmt.Errorf("advise: %w", err)
		}
		return s.record(ctx, tx, r, "ipd.discharge_advised", "admission", a.ID, nil)
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "beds", a.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

var dischargeKinds = []string{"recovered", "referred", "lama", "died"}

type dischargeBody struct {
	Kind    string `json:"kind"`
	Version int32  `json:"version"`
}

func (b *dischargeBody) Validate(f validate.Fields) { f.OneOf("kind", &b.Kind, dischargeKinds...) }

// handleDischarge ends the stay: remaining bed-days go to the charges, the bed goes to cleaning.
// Going home or to another hospital needs a signed summary; leaving against advice or death doesn't wait for one.
func (s *Service) handleDischarge(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var b dischargeBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	now := s.Now()
	var a ipddb.Admission
	var missing []string
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		var err error
		if a, err = admission(ctx, q, r, "bed:manage", true); err != nil {
			return err
		}
		if a.Status == "discharged" {
			if a.DischargeKind != nil && *a.DischargeKind == b.Kind {
				return nil
			}
			return errDischarged
		}
		if a.Version != b.Version {
			return errStale
		}
		if b.Kind == "recovered" || b.Kind == "referred" {
			sums, err := q.Summaries(ctx, a.ID)
			if err != nil {
				return fmt.Errorf("summaries: %w", err)
			}
			if len(sums) == 0 {
				return errNeedSummary
			}
		}
		bd, err := wards.LockBed(ctx, tx, a.BedID)
		if err != nil {
			return err
		}
		if err := q.EndStay(ctx, ipddb.EndStayParams{AdmissionID: a.ID, ToAt: &now}); err != nil {
			return fmt.Errorf("end stay: %w", err)
		}
		if err := q.Discharge(ctx, ipddb.DischargeParams{ID: a.ID, DischargedAt: &now, DischargeKind: &b.Kind}); err != nil {
			return fmt.Errorf("discharge: %w", err)
		}
		a.Status, a.DischargedAt = "discharged", &now
		if missing, err = s.postDays(ctx, tx, q, a, dayOf(now), true); err != nil {
			return err
		}
		if err := wards.SetStatus(ctx, tx, bd.ID, "cleaning"); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "ipd.discharged", "admission", a.ID, map[string]string{"kind": b.Kind, "bed": bd.WardName + " " + bd.Code})
	})
	if err != nil {
		return err
	}
	s.changed(ctx, "beds", a.BranchID)
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true, "noPrice": missing})
	return nil
}

func stays(ctx context.Context, q *ipddb.Queries, id uuid.UUID) ([]ipddb.BedStay, []Stay, error) {
	rows, err := q.Stays(ctx, id)
	if err != nil {
		return nil, nil, fmt.Errorf("stays: %w", err)
	}
	out := make([]Stay, len(rows))
	for i, x := range rows {
		out[i] = Stay{Ward: x.WardID, Bed: x.BedID, From: x.FromAt, To: x.ToAt}
	}
	return rows, out, nil
}

// postDays adds each bed-day before upto (a date) to the patient's charges at the ward's price per
// bed-day. Each day has its own reference, so running it again adds nothing. Wards with no price
// are returned by name and nothing is charged for them.
func (s *Service) postDays(ctx context.Context, tx pgx.Tx, q *ipddb.Queries, a ipddb.Admission, upto time.Time, discharged bool) ([]string, error) {
	_, st, err := stays(ctx, q, a.ID)
	if err != nil {
		return nil, err
	}
	days := BedDays(st, upto, discharged)
	beds := make([]uuid.UUID, 0, len(st))
	for _, x := range st {
		beds = append(beds, x.Bed)
	}
	info, err := wards.BedsOf(ctx, tx, beds)
	if err != nil {
		return nil, err
	}
	tariff := map[uuid.UUID]wards.Bed{}
	for _, b := range info {
		tariff[b.WardID] = b
	}
	var missing []string
	for _, d := range days {
		w := tariff[d.Ward]
		if w.TariffID == nil {
			if !slices.Contains(missing, w.WardName) {
				missing = append(missing, w.WardName)
			}
			continue
		}
		at := time.Date(d.Day.Year(), d.Day.Month(), d.Day.Day(), 12, 0, 0, 0, ist)
		err := billing.Post(ctx, tx, billing.Posted{Source: "bed", Ref: dayRef(a.ID, d.Day), BranchID: a.BranchID, PatientID: a.PatientID,
			DoctorID: &a.DoctorID, TariffID: *w.TariffID, Qty: 1, At: at})
		if errors.Is(err, billing.ErrNoPrice) {
			if !slices.Contains(missing, w.WardName) {
				missing = append(missing, w.WardName)
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("post bed-day: %w", err)
		}
	}
	return missing, nil
}

var bedDayNS = uuid.MustParse("6f1d7c8e-5b0a-4e5b-9a39-3c8f2d1e0b21")

func dayRef(admission uuid.UUID, day time.Time) uuid.UUID {
	return uuid.NewSHA1(bedDayNS, append(admission[:], []byte(day.Format(time.DateOnly))...))
}

// ---- reading ----

type admissionOut struct {
	ID         uuid.UUID        `json:"id"`
	Number     string           `json:"number"`
	Patient    patients.Summary `json:"patient"`
	BedID      uuid.UUID        `json:"bedId"`
	Bed        string           `json:"bed"`
	Ward       string           `json:"ward"`
	DoctorID   uuid.UUID        `json:"doctorId"`
	Doctor     string           `json:"doctor"`
	Reason     string           `json:"reason"`
	Status     string           `json:"status"`
	Kind       *string          `json:"dischargeKind"`
	AdmittedAt time.Time        `json:"admittedAt"`
	AdvisedAt  *time.Time       `json:"advisedAt"`
	LeftAt     *time.Time       `json:"dischargedAt"`
	Days       int              `json:"days"`
	Version    int32            `json:"version"`
}

func (s *Service) views(ctx context.Context, tx pgx.Tx, list []ipddb.Admission) ([]admissionOut, error) {
	now := s.Now()
	ids, beds := make([]uuid.UUID, 0, len(list)), make([]uuid.UUID, 0, len(list))
	for _, a := range list {
		ids, beds = append(ids, a.PatientID), append(beds, a.BedID)
	}
	pts, err := patients.Many(ctx, tx, ids, now)
	if err != nil {
		return nil, err
	}
	bs, err := wards.BedsOf(ctx, tx, beds)
	if err != nil {
		return nil, err
	}
	roster, err := doctors.Roster(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]admissionOut, 0, len(list))
	for _, a := range list {
		doc := ""
		if i := slices.IndexFunc(roster, func(d doctors.Info) bool { return d.ID == a.DoctorID }); i >= 0 {
			doc = roster[i].Name
		}
		end := now
		if a.DischargedAt != nil {
			end = *a.DischargedAt
		}
		days := int(dayOf(end).Sub(dayOf(a.AdmittedAt)).Hours() / 24)
		if days < 1 {
			days = 1
		}
		b := bs[a.BedID]
		out = append(out, admissionOut{a.ID, a.Number, pts[a.PatientID], a.BedID, b.Code, b.WardName, a.DoctorID, doc, a.Reason, a.Status, a.DischargeKind,
			a.AdmittedAt, a.AdvisedAt, a.DischargedAt, days, a.Version})
	}
	return out, nil
}

func (s *Service) handleAdmissions(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		b, err := branch(ctx, tx, r.URL.Query().Get("branch"), "bed:manage")
		if err != nil {
			return err
		}
		open, err := q.OpenAdmissions(ctx, b.ID)
		if err != nil {
			return fmt.Errorf("open: %w", err)
		}
		gone, err := q.RecentDischarges(ctx, ipddb.RecentDischargesParams{BranchID: b.ID, DischargedAt: ptr(s.Now().AddDate(0, 0, -7))})
		if err != nil {
			return fmt.Errorf("discharges: %w", err)
		}
		openOut, err := s.views(ctx, tx, open)
		if err != nil {
			return err
		}
		goneOut, err := s.views(ctx, tx, gone)
		if err != nil {
			return err
		}
		roster, err := doctors.Roster(ctx, tx)
		if err != nil {
			return err
		}
		docs := make([]map[string]any, 0, len(roster))
		for _, d := range roster {
			docs = append(docs, map[string]any{"id": d.ID, "name": d.Name, "specialty": d.Specialty})
		}
		p := hospitalauth.From(ctx)
		body = map[string]any{"branch": b, "admitted": openOut, "discharged": goneOut, "doctors": docs,
			"canSign": p.CanAt("discharge:sign", &b.ID)}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

func ptr[T any](v T) *T { return &v }

type stayOut struct {
	Bed    string     `json:"bed"`
	Ward   string     `json:"ward"`
	From   time.Time  `json:"from"`
	To     *time.Time `json:"to"`
	Reason string     `json:"reason"`
}

type dayOut struct {
	Day        string `json:"day"`
	Ward       string `json:"ward"`
	PricePaise *int64 `json:"pricePaise"`
}

type summaryOut struct {
	Version      int32     `json:"version"`
	Diagnosis    string    `json:"diagnosis"`
	Course       string    `json:"course"`
	Procedures   string    `json:"procedures"`
	Condition    string    `json:"condition"`
	Medications  string    `json:"medications"`
	Advice       string    `json:"advice"`
	FollowUp     string    `json:"followUp"`
	ChangeReason string    `json:"changeReason"`
	SignedBy     string    `json:"signedBy"`
	SignedAt     time.Time `json:"signedAt"`
}

// handleAdmission is one admission: its beds, the bed-days so far with their prices, and the
// newest signed summary. Opening it is audited (patient data).
func (s *Service) handleAdmission(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		a, err := admission(ctx, q, r, "bed:manage", false)
		if err != nil {
			return err
		}
		v, err := s.views(ctx, tx, []ipddb.Admission{a})
		if err != nil {
			return err
		}
		rows, st, err := stays(ctx, q, a.ID)
		if err != nil {
			return err
		}
		bedIDs := make([]uuid.UUID, len(rows))
		for i, x := range rows {
			bedIDs[i] = x.BedID
		}
		bs, err := wards.BedsOf(ctx, tx, bedIDs)
		if err != nil {
			return err
		}
		prices, err := settings.PricesAt(ctx, tx, a.BranchID)
		if err != nil {
			return err
		}
		wardOf := map[uuid.UUID]wards.Bed{}
		stayList := make([]stayOut, len(rows))
		for i, x := range rows {
			b := bs[x.BedID]
			wardOf[x.WardID] = b
			stayList[i] = stayOut{b.Code, b.WardName, x.FromAt, x.ToAt, x.Reason}
		}
		upto := dayOf(s.Now()).AddDate(0, 0, 1) // today counts on the running estimate
		discharged := a.DischargedAt != nil
		if discharged {
			upto = dayOf(*a.DischargedAt)
		}
		var days []dayOut
		var total int64
		for _, d := range BedDays(st, upto, discharged) {
			b := wardOf[d.Ward]
			o := dayOut{Day: d.Day.Format(time.DateOnly), Ward: b.WardName}
			if b.TariffID != nil {
				if i := slices.IndexFunc(prices, func(p settings.Price) bool { return p.ID == *b.TariffID && p.Active }); i >= 0 {
					o.PricePaise = &prices[i].PricePaise
					total += prices[i].PricePaise
				}
			}
			days = append(days, o)
		}
		sums, err := q.Summaries(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("summaries: %w", err)
		}
		var latest *summaryOut
		if len(sums) > 0 {
			x := sums[0]
			who, err := hospitalauth.ContactOf(ctx, tx, x.SignedBy)
			if err != nil {
				return err
			}
			latest = &summaryOut{x.Version, x.Diagnosis, x.Course, x.Procedures, x.Condition, x.Medications, x.Advice, x.FollowUp, x.ChangeReason, who.Name, x.SignedAt}
		}
		head, err := settings.LetterheadOf(ctx, tx)
		if err != nil {
			return err
		}
		p := hospitalauth.From(ctx)
		body = map[string]any{"admission": v[0], "stays": stayList, "bedDays": days, "bedTotalPaise": total, "summary": latest, "versions": len(sums),
			"canSign": p.CanAt("discharge:sign", &a.BranchID), "letterhead": head}
		return s.record(ctx, tx, r, "ipd.viewed", "admission", a.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

type summaryBody struct {
	Diagnosis    string `json:"diagnosis"`
	Course       string `json:"course"`
	Procedures   string `json:"procedures"`
	Condition    string `json:"condition"`
	Medications  string `json:"medications"`
	Advice       string `json:"advice"`
	FollowUp     string `json:"followUp"`
	ChangeReason string `json:"changeReason"`
	Versions     int32  `json:"versions"` // how many the writer saw: a newer one in between is refused
}

func (b *summaryBody) Validate(f validate.Fields) {
	f.Text("diagnosis", &b.Diagnosis, 500)
	f.Optional("course", &b.Course, 4000)
	f.Optional("procedures", &b.Procedures, 1000)
	f.Optional("condition", &b.Condition, 300)
	f.Optional("medications", &b.Medications, 2000)
	f.Optional("advice", &b.Advice, 1000)
	f.Optional("followUp", &b.FollowUp, 200)
	f.Optional("changeReason", &b.ChangeReason, 200)
	if b.Versions > 0 && len([]rune(b.ChangeReason)) < 3 && f["changeReason"] == "" {
		f.Add("changeReason", "Say what changed and why.")
	}
	if len([]rune(b.Diagnosis)) < 2 && f["diagnosis"] == "" {
		f.Add("diagnosis", "Enter the final diagnosis.")
	}
}

// handleSummary signs a new version of the discharge summary; signed versions never change.
func (s *Service) handleSummary(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	var b summaryBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var version int32
	err := s.in(ctx, func(tx pgx.Tx, q *ipddb.Queries) error {
		a, err := admission(ctx, q, r, "discharge:sign", true)
		if err != nil {
			return err
		}
		sums, err := q.Summaries(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("summaries: %w", err)
		}
		n := int32(len(sums)) //nolint:gosec // at most 50
		if n == b.Versions+1 && sums[0].SignedBy == p.User.ID && same(sums[0], b) {
			version = n // the same request again
			return nil
		}
		if n != b.Versions {
			return errStale
		}
		if n >= 50 {
			return httpx.Invalid(validate.Fields{"diagnosis": "This summary has too many versions."})
		}
		version = n + 1
		reason := b.ChangeReason
		if version == 1 {
			reason = ""
		}
		if err := q.AddSummary(ctx, ipddb.AddSummaryParams{AdmissionID: a.ID, Version: version, Diagnosis: b.Diagnosis, Course: b.Course, Procedures: b.Procedures,
			Condition: b.Condition, Medications: b.Medications, Advice: b.Advice, FollowUp: b.FollowUp, ChangeReason: reason, SignedBy: p.User.ID, SignedAt: s.Now()}); err != nil {
			return fmt.Errorf("add summary: %w", err)
		}
		return s.record(ctx, tx, r, "ipd.summary_signed", "admission", a.ID, map[string]string{"version": fmt.Sprint(version), "reason": reason})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"version": version})
	return nil
}

func same(x ipddb.DischargeSummary, b summaryBody) bool {
	return x.Diagnosis == b.Diagnosis && x.Course == b.Course && x.Procedures == b.Procedures && x.Condition == b.Condition &&
		x.Medications == b.Medications && x.Advice == b.Advice && x.FollowUp == b.FollowUp
}

// MovePatient moves admissions and emergency visits when an emergency record is merged.
func MovePatient(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (int64, error) {
	q := ipddb.New(tx)
	a, err := q.MovePatientAdmissions(ctx, ipddb.MovePatientAdmissionsParams{FromID: from, IntoID: into})
	if err != nil {
		return 0, fmt.Errorf("admissions: %w", err)
	}
	v, err := q.MovePatientVisits(ctx, ipddb.MovePatientVisitsParams{FromID: from, IntoID: into})
	if err != nil {
		return a, fmt.Errorf("visits: %w", err)
	}
	return a + v, nil
}
