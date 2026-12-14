package doctors

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"hms/internal/doctors/doctorsdb"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/validate"
)

// Specialties doctors are listed under.
var Specialties = []string{"General Medicine", "Cardiology", "Pediatrics", "Orthopedics", "Dermatology", "Gynecology & Obstetrics",
	"ENT", "Ophthalmology", "Neurology", "Psychiatry", "Pulmonology", "Gastroenterology", "Nephrology", "Urology", "Oncology",
	"Endocrinology", "General Surgery", "Anaesthesiology", "Radiology", "Pathology", "Dentistry", "Physiotherapy", "Emergency Medicine"}

var (
	slotLengths = []int{5, 10, 15, 20, 30, 45, 60}
	regPattern  = regexp.MustCompile(`^[A-Z0-9/.-]{4,30}$`)
	maxFee      = int64(10000000) // ₹1,00,000
)

// ---- output ----

type sessionOut struct {
	BranchID    uuid.UUID `json:"branchId"`
	Weekday     int       `json:"weekday"`
	Starts      string    `json:"starts"`
	Ends        string    `json:"ends"`
	SlotMinutes int       `json:"slotMinutes"`
	MaxPatients *int      `json:"maxPatients"`
}

func sessionsOut(rows []doctorsdb.DoctorSchedule) []sessionOut {
	out := make([]sessionOut, 0, len(rows))
	for _, r := range rows {
		x := toSession(r)
		out = append(out, sessionOut{x.Branch, x.Weekday, Clock(x.Starts), Clock(x.Ends), x.Slot, x.Max})
	}
	return out
}

type profileOut struct {
	Specialty     string `json:"specialty"`
	RegNo         string `json:"regNo"`
	Council       string `json:"council"`
	Qualification string `json:"qualification"`
	FeePaise      int64  `json:"feePaise"`
	FollowupPaise int64  `json:"followupPaise"`
	FollowupDays  int32  `json:"followupDays"`
	Room          string `json:"room"`
}

func profileOf(p doctorsdb.DoctorProfile) *profileOut {
	return &profileOut{p.Specialty, p.RegNo, p.Council, p.Qualification, p.FeePaise, p.FollowupPaise, p.FollowupDays, p.Room}
}

// todayOut is the doctor's day at the person's branch: working, off, leave or holiday.
type todayOut struct {
	Status string   `json:"status"`
	Hours  []string `json:"hours"`
}

type doctorOut struct {
	ID           uuid.UUID    `json:"id"`
	Code         string       `json:"code"`
	Name         string       `json:"name"`
	BranchID     *uuid.UUID   `json:"branchId"`
	DepartmentID *uuid.UUID   `json:"departmentId"`
	HasLogin     bool         `json:"hasLogin"`
	Profile      *profileOut  `json:"profile"`
	Sessions     []sessionOut `json:"sessions"`
	Today        todayOut     `json:"today"`
	CanEdit      bool         `json:"canEdit"`
	CanSchedule  []uuid.UUID  `json:"canSchedule"` // branches where this person may set hours; leave needs the home branch
	CanLeave     bool         `json:"canLeave"`
}

func (s *Service) out(p hospitalauth.Principal, d hospitalauth.Doctor, prof *profileOut, rows []doctorsdb.DoctorSchedule, r Rules, branches []uuid.UUID) doctorOut {
	o := doctorOut{ID: d.ID, Code: d.Code, Name: d.Name, BranchID: d.BranchID, DepartmentID: d.DepartmentID, HasLogin: d.HasLogin,
		Profile: prof, Sessions: sessionsOut(rows), CanEdit: p.CanAt("doctor:update", d.BranchID), CanLeave: p.CanAt("schedule:manage", d.BranchID),
		CanSchedule: []uuid.UUID{}}
	for _, b := range branches {
		if p.CanAt("schedule:manage", &b) {
			o.CanSchedule = append(o.CanSchedule, b)
		}
	}
	day := s.today()
	here := func(x Session) bool { return p.Branch == nil || x.Branch == *p.Branch }
	o.Today = todayOut{Status: "off", Hours: []string{}}
	planned := 0
	for _, x := range r.Planned(day) {
		if here(x) {
			planned++
		}
	}
	switch {
	case planned == 0:
	case r.OnLeave(day):
		o.Today.Status = "leave"
	default:
		for _, x := range r.Open(day) {
			if here(x) {
				o.Today.Hours = append(o.Today.Hours, Clock(x.Starts)+"–"+Clock(x.Ends))
			}
		}
		o.Today.Status = "working"
		if len(o.Today.Hours) == 0 {
			o.Today.Status = "holiday"
		}
	}
	return o
}

func (s *Service) branchIDs(r *http.Request, tx pgx.Tx) ([]uuid.UUID, error) {
	bs, err := tenantBranches(r.Context(), tx)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out, nil
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	out := []doctorOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		people, err := hospitalauth.Doctors(ctx, tx)
		if err != nil {
			return err
		}
		profiles, err := q.Profiles(ctx)
		if err != nil {
			return fmt.Errorf("profiles: %w", err)
		}
		byUser := map[uuid.UUID]*profileOut{}
		for _, x := range profiles {
			byUser[x.UserID] = profileOf(x)
		}
		all, err := q.AllSessions(ctx)
		if err != nil {
			return fmt.Errorf("sessions: %w", err)
		}
		sessions := map[uuid.UUID][]doctorsdb.DoctorSchedule{}
		for _, x := range all {
			sessions[x.UserID] = append(sessions[x.UserID], x)
		}
		day := s.today()
		leaves, err := q.LeavesOn(ctx, day)
		if err != nil {
			return fmt.Errorf("leaves: %w", err)
		}
		exc, err := q.ExceptionsOn(ctx, day)
		if err != nil {
			return fmt.Errorf("exceptions: %w", err)
		}
		holidays, err := holidaysOn(ctx, tx, day)
		if err != nil {
			return err
		}
		branches, err := s.branchIDs(r, tx)
		if err != nil {
			return err
		}
		for _, d := range people {
			rows := sessions[d.ID]
			at := make([]uuid.UUID, 0, len(rows))
			rules := Rules{Holidays: holidays}
			for _, x := range rows {
				at = append(at, x.BranchID)
				rules.Sessions = append(rules.Sessions, toSession(x))
			}
			if !visible(p, "doctor:read", d, at) {
				continue
			}
			for _, l := range leaves {
				if l.UserID == d.ID {
					rules.Leaves = append(rules.Leaves, Leave{l.FromDay, l.ToDay})
				}
			}
			for _, x := range exc {
				if x.UserID == d.ID {
					rules.Exceptions = append(rules.Exceptions, toException(x))
				}
			}
			out = append(out, s.out(p, d, byUser[d.ID], rows, rules, branches))
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"doctors": out, "specialties": Specialties, "slotLengths": slotLengths, "today": s.today().Format(time.DateOnly)})
	return nil
}

func idParam(r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	return id, err == nil
}

type leaveOut struct {
	ID     uuid.UUID `json:"id"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
}

type exceptionOut struct {
	ID          uuid.UUID `json:"id"`
	BranchID    uuid.UUID `json:"branchId"`
	Day         string    `json:"day"`
	Kind        string    `json:"kind"`
	Starts      string    `json:"starts,omitempty"`
	Ends        string    `json:"ends,omitempty"`
	SlotMinutes *int      `json:"slotMinutes"`
	MaxPatients *int      `json:"maxPatients"`
	Note        string    `json:"note"`
}

func (s *Service) handleOne(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	if !ok {
		return errNoDoctor
	}
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		d, rows, err := s.doctor(ctx, tx, q, id, "doctor:read")
		if err != nil {
			return err
		}
		var prof *profileOut
		switch x, err := q.Profile(ctx, id); {
		case err == nil:
			prof = profileOf(x)
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("profile: %w", err)
		}
		day := s.today()
		rules, err := s.rules(ctx, tx, q, id, day, day)
		if err != nil {
			return err
		}
		branches, err := s.branchIDs(r, tx)
		if err != nil {
			return err
		}
		leaves, err := q.LeavesFrom(ctx, doctorsdb.LeavesFromParams{UserID: id, Since: day})
		if err != nil {
			return fmt.Errorf("leaves: %w", err)
		}
		lo := make([]leaveOut, 0, len(leaves))
		for _, l := range leaves {
			lo = append(lo, leaveOut{l.ID, l.FromDay.Format(time.DateOnly), l.ToDay.Format(time.DateOnly), l.Reason})
		}
		exc, err := q.ExceptionsFrom(ctx, doctorsdb.ExceptionsFromParams{UserID: id, Since: day})
		if err != nil {
			return fmt.Errorf("exceptions: %w", err)
		}
		eo := make([]exceptionOut, 0, len(exc))
		for _, x := range exc {
			e := exceptionOut{ID: x.ID, BranchID: x.BranchID, Day: x.Day.Format(time.DateOnly), Kind: x.Kind, Note: x.Note, MaxPatients: maxOf(x.MaxPatients), SlotMinutes: maxOf(x.SlotMinutes)}
			if x.Kind == "hours" {
				e.Starts, e.Ends = Clock(minutes(x.Starts)), Clock(minutes(x.Ends))
			}
			eo = append(eo, e)
		}
		body = map[string]any{"doctor": s.out(p, d, prof, rows, rules, branches), "leaves": lo, "exceptions": eo,
			"specialties": Specialties, "slotLengths": slotLengths, "today": day.Format(time.DateOnly)}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

type slotOut struct {
	BranchID uuid.UUID `json:"branchId"`
	Start    string    `json:"start"` // 10:15, the branch's time
	End      string    `json:"end"`
}

func (s *Service) handleSlots(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	id, ok := idParam(r, "id")
	if !ok {
		return errNoDoctor
	}
	f := validate.Fields{}
	today := s.today()
	day := f.Date("date", r.URL.Query().Get("date"), time.UTC, today.AddDate(0, 0, -7), today.AddDate(1, 0, 0))
	var branch *uuid.UUID
	if b := r.URL.Query().Get("branch"); b != "" {
		if x, err := uuid.Parse(b); err != nil {
			f.Add("branch", "Choose from the list.")
		} else {
			branch = &x
		}
	}
	if len(f) > 0 {
		return httpx.Invalid(f)
	}
	var body map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		if _, _, err := s.doctor(ctx, tx, q, id, "doctor:read"); err != nil {
			return err
		}
		rules, err := s.rules(ctx, tx, q, id, day, day)
		if err != nil {
			return err
		}
		slots, err := s.Slots(ctx, tx, id, branch, day)
		if err != nil {
			return err
		}
		out := make([]slotOut, 0, len(slots))
		for _, x := range slots {
			out = append(out, slotOut{x.Branch, x.Start.In(india).Format("15:04"), x.End.In(india).Format("15:04")})
		}
		body = map[string]any{"date": day.Format(time.DateOnly), "onLeave": rules.OnLeave(day), "slots": out}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, body)
	return nil
}

// ---- profile ----

type profileBody struct {
	Specialty     string `json:"specialty"`
	RegNo         string `json:"regNo"`
	Council       string `json:"council"`
	Qualification string `json:"qualification"`
	FeePaise      int64  `json:"feePaise"`
	FollowupPaise int64  `json:"followupPaise"`
	FollowupDays  int32  `json:"followupDays"`
	Room          string `json:"room"`
}

func fee(f validate.Fields, field string, n int64) {
	if n < 0 || n > maxFee {
		f.Add(field, fmt.Sprintf("Enter ₹0 to ₹%d.", maxFee/100))
	}
}

func (b *profileBody) Validate(f validate.Fields) {
	f.OneOf("specialty", &b.Specialty, Specialties...)
	b.RegNo = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(b.RegNo), " ", ""))
	if f.Text("regNo", &b.RegNo, 30); f["regNo"] == "" && !regPattern.MatchString(b.RegNo) {
		f.Add("regNo", "Use 4–30 letters, digits, / . or -, as on the registration certificate.")
	}
	f.Optional("council", &b.Council, 80)
	f.Optional("qualification", &b.Qualification, 120)
	fee(f, "feePaise", b.FeePaise)
	fee(f, "followupPaise", b.FollowupPaise)
	if b.FollowupDays < 0 || b.FollowupDays > 90 {
		f.Add("followupDays", "Enter 0 to 90 days.")
	}
	if b.FollowupDays > 0 && b.FollowupPaise > b.FeePaise {
		f.Add("followupPaise", "The follow-up fee can't be more than the consultation fee.")
	}
	f.Optional("room", &b.Room, 40)
}

func (s *Service) handleProfile(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	if !ok {
		return errNoDoctor
	}
	var b profileBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	created := false
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		d, _, err := s.doctor(ctx, tx, q, id, "doctor:read")
		if err != nil {
			return err
		}
		if !p.CanAt("doctor:update", d.BranchID) {
			return errNoDoctor
		}
		old, err := q.LockProfile(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("profile: %w", err)
		}
		if taken, err := q.RegTaken(ctx, doctorsdb.RegTakenParams{RegNo: b.RegNo, UserID: id}); err != nil || taken {
			if err != nil {
				return fmt.Errorf("reg: %w", err)
			}
			return errRegTaken
		}
		created, err = q.SaveProfile(ctx, doctorsdb.SaveProfileParams{UserID: id, Specialty: b.Specialty, RegNo: b.RegNo, Council: b.Council,
			Qualification: b.Qualification, FeePaise: b.FeePaise, FollowupPaise: b.FollowupPaise, FollowupDays: b.FollowupDays, Room: b.Room})
		if unique(err) {
			return errRegTaken
		}
		if err != nil {
			return fmt.Errorf("save profile: %w", err)
		}
		changed := []string{}
		add := func(name string, diff bool) {
			if diff {
				changed = append(changed, name)
			}
		}
		add("specialty", old.Specialty != b.Specialty)
		add("regNo", old.RegNo != b.RegNo)
		add("council", old.Council != b.Council)
		add("qualification", old.Qualification != b.Qualification)
		add("fee", old.FeePaise != b.FeePaise)
		add("followup", old.FollowupPaise != b.FollowupPaise || old.FollowupDays != b.FollowupDays)
		add("room", old.Room != b.Room)
		if len(changed) == 0 {
			return nil
		}
		return s.record(ctx, tx, r, "profile_saved", id, map[string]string{"changed": strings.Join(changed, ","), "fee": strconv.FormatInt(b.FeePaise, 10)})
	})
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.Write(w, status, map[string]any{"saved": true})
	return nil
}

func unique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

// ---- weekly schedule ----

type sessionBody struct {
	Weekday     int    `json:"weekday"`
	Starts      string `json:"starts"`
	Ends        string `json:"ends"`
	SlotMinutes int    `json:"slotMinutes"`
	MaxPatients *int   `json:"maxPatients"`
}

type scheduleBody struct {
	Sessions []sessionBody `json:"sessions"`
	parsed   []Session
}

// hours checks one stretch of hours; prefix names its fields.
func hours(f validate.Fields, prefix, starts, ends string, slot int, max *int) Session {
	var s Session
	var ok1, ok2 bool
	if s.Starts, ok1 = ParseClock(starts); !ok1 {
		f.Add(prefix+"starts", "Enter a time like 09:30.")
	}
	if s.Ends, ok2 = ParseClock(ends); !ok2 {
		f.Add(prefix+"ends", "Enter a time like 13:00.")
	}
	if ok1 && ok2 && s.Ends <= s.Starts {
		f.Add(prefix+"ends", "End after the start.")
	}
	ok := false
	for _, n := range slotLengths {
		ok = ok || n == slot
	}
	if !ok {
		f.Add(prefix+"slotMinutes", "Choose a slot length from the list.")
	} else if ok1 && ok2 && s.Ends-s.Starts < slot {
		f.Add(prefix+"ends", "Leave room for at least one slot.")
	}
	if max != nil && (*max < 1 || *max > 500) {
		f.Add(prefix+"maxPatients", "Enter 1 to 500, or leave it empty.")
	}
	s.Slot, s.Max = slot, max
	return s
}

func (b *scheduleBody) Validate(f validate.Fields) {
	if b.Sessions == nil {
		f.Add("sessions", "Send the week's sessions (an empty list clears them).")
		return
	}
	if len(b.Sessions) > 28 {
		f.Add("sessions", "Use at most 4 sessions a day.")
		return
	}
	for i, x := range b.Sessions {
		prefix := fmt.Sprintf("sessions.%d.", i)
		if x.Weekday < 0 || x.Weekday > 6 {
			f.Add(prefix+"weekday", "Choose a day.")
		}
		s := hours(f, prefix, x.Starts, x.Ends, x.SlotMinutes, x.MaxPatients)
		s.Weekday = x.Weekday
		b.parsed = append(b.parsed, s)
	}
}

// small converts numbers Validate has already bounded (weekday, slot, max patients).
func small(n int) int16 {
	if n < 0 || n > 500 {
		panic(fmt.Sprintf("doctors: %d was not validated", n))
	}
	return int16(n)
}

func max16(n *int) *int16 {
	if n == nil {
		return nil
	}
	v := small(*n)
	return &v
}

func (s *Service) handleSchedule(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	branch, ok2 := idParam(r, "branch")
	if !ok || !ok2 {
		return errNoDoctor
	}
	var b scheduleBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		if _, _, err := s.doctor(ctx, tx, q, id, "doctor:read"); err != nil {
			return err
		}
		if !p.CanAt("schedule:manage", &branch) {
			return errNoBranch
		}
		if err := s.branch(ctx, tx, branch); err != nil {
			return err
		}
		if _, err := q.LockProfile(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoProfile
		} else if err != nil {
			return fmt.Errorf("profile: %w", err)
		}
		day := s.today()
		rules, err := s.rules(ctx, tx, q, id, day, day.AddDate(1, 0, 0))
		if err != nil {
			return err
		}
		next := []Session{}
		for _, x := range rules.Sessions {
			if x.Branch != branch {
				next = append(next, x)
			}
		}
		for _, x := range b.parsed {
			x.Branch = branch
			next = append(next, x)
		}
		if c := Overlap(next); c != nil {
			return overlapError(c, "")
		}
		// A one-day change elsewhere must still fit around the new week.
		rules.Sessions = next
		for _, x := range rules.Exceptions {
			if c := Overlap(rules.Planned(x.Day)); c != nil {
				return overlapError(c, x.Day.Format("2 Jan 2006"))
			}
		}
		if err := q.DropSessions(ctx, doctorsdb.DropSessionsParams{UserID: id, BranchID: branch}); err != nil {
			return fmt.Errorf("drop sessions: %w", err)
		}
		for _, x := range b.parsed {
			if err := q.AddSession(ctx, doctorsdb.AddSessionParams{UserID: id, BranchID: branch, Weekday: small(x.Weekday), Starts: clockTime(x.Starts),
				Ends: clockTime(x.Ends), SlotMinutes: small(x.Slot), MaxPatients: max16(x.Max)}); err != nil {
				if unique(err) {
					return overlapError(&Clash{x, x}, "")
				}
				return fmt.Errorf("add session: %w", err)
			}
		}
		return s.record(ctx, tx, r, "schedule_saved", id, map[string]string{"branch": branch.String(), "sessions": strconv.Itoa(len(b.parsed))})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
	return nil
}

// ---- leave ----

type leaveBody struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`

	today, from, to time.Time
}

func (b *leaveBody) Validate(f validate.Fields) {
	b.from = f.Date("from", b.From, time.UTC, b.today, b.today.AddDate(1, 0, 0))
	b.to = f.Date("to", b.To, time.UTC, b.today, b.today.AddDate(1, 0, 0))
	if f["from"] == "" && f["to"] == "" && b.to.Before(b.from) {
		f.Add("to", "End on or after the first day.")
	}
	f.Optional("reason", &b.Reason, 200)
}

func (s *Service) handleAddLeave(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	if !ok {
		return errNoDoctor
	}
	b := leaveBody{today: s.today()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var leave uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		d, _, err := s.doctor(ctx, tx, q, id, "doctor:read")
		if err != nil {
			return err
		}
		if !p.CanAt("schedule:manage", d.BranchID) {
			return errNoDoctor
		}
		if _, err := q.LockProfile(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoProfile
		} else if err != nil {
			return fmt.Errorf("profile: %w", err)
		}
		clash, err := q.LeaveClash(ctx, doctorsdb.LeaveClashParams{UserID: id, FromDay: b.from, ToDay: b.to})
		if err != nil {
			return fmt.Errorf("leave clash: %w", err)
		}
		if clash {
			return errLeaveSame
		}
		if leave, err = q.AddLeave(ctx, doctorsdb.AddLeaveParams{UserID: id, FromDay: b.from, ToDay: b.to, Reason: b.Reason, CreatedBy: p.User.ID}); err != nil {
			return fmt.Errorf("add leave: %w", err)
		}
		return s.record(ctx, tx, r, "leave_added", id, map[string]string{"from": b.From, "to": b.To})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": leave})
	return nil
}

func (s *Service) handleDropLeave(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	leave, ok2 := idParam(r, "leave")
	if !ok || !ok2 {
		return errNotFound
	}
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		d, _, err := s.doctor(ctx, tx, q, id, "doctor:read")
		if err != nil {
			return err
		}
		if !p.CanAt("schedule:manage", d.BranchID) {
			return errNoDoctor
		}
		if _, err := q.LockProfile(ctx, id); err != nil {
			return errNotFound
		}
		l, err := q.LeaveByID(ctx, doctorsdb.LeaveByIDParams{UserID: id, ID: leave})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return fmt.Errorf("leave: %w", err)
		}
		if l.ToDay.Before(s.today()) {
			return errPast
		}
		if err := q.DropLeave(ctx, leave); err != nil {
			return fmt.Errorf("drop leave: %w", err)
		}
		return s.record(ctx, tx, r, "leave_removed", id, map[string]string{"from": l.FromDay.Format(time.DateOnly), "to": l.ToDay.Format(time.DateOnly)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- one-day changes ----

type exceptionBody struct {
	BranchID    string `json:"branchId"`
	Day         string `json:"day"`
	Kind        string `json:"kind"`
	Starts      string `json:"starts"`
	Ends        string `json:"ends"`
	SlotMinutes int    `json:"slotMinutes"`
	MaxPatients *int   `json:"maxPatients"`
	Note        string `json:"note"`

	today  time.Time
	day    time.Time
	branch uuid.UUID
	hours  Session
}

func (b *exceptionBody) Validate(f validate.Fields) {
	if id, err := uuid.Parse(b.BranchID); err != nil {
		f.Add("branchId", "Choose a branch.")
	} else {
		b.branch = id
	}
	b.day = f.Date("day", b.Day, time.UTC, b.today, b.today.AddDate(1, 0, 0))
	f.OneOf("kind", &b.Kind, "off", "hours")
	switch b.Kind {
	case "hours":
		b.hours = hours(f, "", b.Starts, b.Ends, b.SlotMinutes, b.MaxPatients)
	case "off":
		if b.Starts != "" || b.Ends != "" || b.SlotMinutes != 0 || b.MaxPatients != nil {
			f.Add("kind", "A day off has no hours.")
		}
	}
	f.Optional("note", &b.Note, 200)
}

func (s *Service) handleAddException(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	if !ok {
		return errNoDoctor
	}
	b := exceptionBody{today: s.today()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var exc uuid.UUID
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		if _, _, err := s.doctor(ctx, tx, q, id, "doctor:read"); err != nil {
			return err
		}
		if !p.CanAt("schedule:manage", &b.branch) {
			return errNoBranch
		}
		if err := s.branch(ctx, tx, b.branch); err != nil {
			return err
		}
		if _, err := q.LockProfile(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return errNoProfile
		} else if err != nil {
			return fmt.Errorf("profile: %w", err)
		}
		rules, err := s.rules(ctx, tx, q, id, b.day, b.day)
		if err != nil {
			return err
		}
		x := Exception{Branch: b.branch, Day: b.day, Off: b.Kind == "off", Hours: b.hours}
		rules.Exceptions = append(rules.Exceptions, x)
		if c := Overlap(rules.Planned(b.day)); c != nil {
			return overlapError(c, b.day.Format("2 Jan 2006"))
		}
		params := doctorsdb.AddExceptionParams{UserID: id, BranchID: b.branch, Day: b.day, Kind: b.Kind, Note: b.Note}
		if !x.Off {
			slot := small(b.hours.Slot)
			params.Starts, params.Ends, params.SlotMinutes, params.MaxPatients = clockTime(b.hours.Starts), clockTime(b.hours.Ends), &slot, max16(b.hours.Max)
		}
		exc, err = q.AddException(ctx, params)
		if errors.Is(err, pgx.ErrNoRows) {
			return errExcSame
		}
		if err != nil {
			return fmt.Errorf("add exception: %w", err)
		}
		return s.record(ctx, tx, r, "exception_added", id, map[string]string{"branch": b.branch.String(), "day": b.Day, "kind": b.Kind})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": exc})
	return nil
}

func (s *Service) handleDropException(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	id, ok := idParam(r, "id")
	exc, ok2 := idParam(r, "exception")
	if !ok || !ok2 {
		return errNotFound
	}
	err := s.in(ctx, func(tx pgx.Tx, q *doctorsdb.Queries) error {
		if _, _, err := s.doctor(ctx, tx, q, id, "doctor:read"); err != nil {
			return err
		}
		if _, err := q.LockProfile(ctx, id); err != nil {
			return errNotFound
		}
		x, err := q.ExceptionByID(ctx, doctorsdb.ExceptionByIDParams{UserID: id, ID: exc})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.CanAt("schedule:manage", &x.BranchID) {
			return errNotFound
		}
		if err != nil {
			return fmt.Errorf("exception: %w", err)
		}
		if x.Day.Before(s.today()) {
			return errPast
		}
		// Going back to the weekly hours must not clash with another branch's change that day.
		rules, err := s.rules(ctx, tx, q, id, x.Day, x.Day)
		if err != nil {
			return err
		}
		rules.Exceptions = slicesWithout(rules.Exceptions, x.BranchID, x.Day)
		if c := Overlap(rules.Planned(x.Day)); c != nil {
			return overlapError(c, x.Day.Format("2 Jan 2006"))
		}
		if err := q.DropException(ctx, exc); err != nil {
			return fmt.Errorf("drop exception: %w", err)
		}
		return s.record(ctx, tx, r, "exception_removed", id, map[string]string{"branch": x.BranchID.String(), "day": x.Day.Format(time.DateOnly)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func slicesWithout(xs []Exception, branch uuid.UUID, day time.Time) []Exception {
	out := []Exception{}
	for _, x := range xs {
		if x.Branch != branch || !sameDay(x.Day, day) {
			out = append(out, x)
		}
	}
	return out
}
