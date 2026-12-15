package patients

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/patients/patientsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

var (
	Sexes      = []string{"F", "M", "O"}
	BloodTypes = []string{"A+", "A-", "B+", "B-", "O+", "O-", "AB+", "AB-"}
	IDKinds    = []string{"aadhaar", "abha", "voter", "passport"}
	Purposes   = []string{"care", "share", "marketing"}

	idRules = map[string]struct {
		pattern *regexp.Regexp
		problem string
	}{
		"aadhaar":  {regexp.MustCompile(`^[2-9][0-9]{11}$`), "Enter the 12-digit Aadhaar number."},
		"abha":     {regexp.MustCompile(`^[0-9]{14}$`), "Enter the 14-digit ABHA number."},
		"voter":    {regexp.MustCompile(`^[A-Z]{3}[0-9]{7}$`), "Enter the voter ID, like ABC1234567."},
		"passport": {regexp.MustCompile(`^[A-Z][0-9]{7}$`), "Enter the passport number, like A1234567."},
	}
	idSpaces = strings.NewReplacer(" ", "", "-", "")
)

type consentBody struct {
	Care      bool `json:"care"`
	Share     bool `json:"share"`
	Marketing bool `json:"marketing"`
}

type patientBody struct {
	Key              string       `json:"key"`
	Name             string       `json:"name"`
	Phone            string       `json:"phone"`
	DOB              string       `json:"dob"`
	Sex              string       `json:"sex"`
	Blood            string       `json:"blood"`
	IDType           string       `json:"idType"`
	IDNumber         string       `json:"idNumber"`
	Address          string       `json:"address"`
	KinName          string       `json:"kinName"`
	KinRelation      string       `json:"kinRelation"`
	KinPhone         string       `json:"kinPhone"`
	Allergies        string       `json:"allergies"`
	Chronic          string       `json:"chronic"`
	Payer            string       `json:"payer"`
	Policy           string       `json:"policy"`
	Consent          *consentBody `json:"consent"`
	ConfirmDuplicate bool         `json:"confirmDuplicate"`
	Version          int32        `json:"version"`

	editing bool
	now     time.Time
	key     uuid.UUID
	dob     *time.Time
	blood   *string
	kin     *string
}

func (b *patientBody) Validate(f validate.Fields) {
	if b.editing {
		if b.Key != "" || b.Consent != nil {
			f.Add("key", "Consent and the form key are set at registration.")
		}
		if b.Version < 1 {
			f.Add("version", "Reload the record and try again.")
		}
	} else {
		if id, err := uuid.Parse(b.Key); err != nil {
			f.Add("key", "Reload the form and try again.")
		} else {
			b.key = id
		}
		if b.Consent == nil || !b.Consent.Care {
			f.Add("consent", "Consent is needed to register.")
		}
	}
	f.Text("name", &b.Name, 100)
	f.Phone("phone", &b.Phone)
	if b.DOB = strings.TrimSpace(b.DOB); b.DOB != "" {
		today := b.now.In(india)
		d := f.Date("dob", b.DOB, time.UTC, time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC))
		b.dob = &d
	}
	f.OneOf("sex", &b.Sex, Sexes...)
	if b.Blood = strings.TrimSpace(b.Blood); b.Blood != "" {
		f.OneOf("blood", &b.Blood, BloodTypes...)
		b.blood = &b.Blood
	}
	b.IDType = strings.TrimSpace(b.IDType)
	b.IDNumber = strings.ToUpper(idSpaces.Replace(strings.TrimSpace(b.IDNumber)))
	switch rule, known := idRules[b.IDType]; {
	case b.IDType == "" || b.IDType == "none":
		b.IDType = ""
		if b.IDNumber != "" {
			f.Add("idType", "Choose the kind of ID.")
		}
	case !known:
		f.Add("idType", "Choose from the list.")
	case b.IDNumber == "" && b.editing:
		// keeps the number already on file
	case !rule.pattern.MatchString(b.IDNumber):
		f.Add("idNumber", rule.problem)
	}
	f.Note("address", &b.Address, 300)
	f.Optional("kinName", &b.KinName, 100)
	f.Optional("kinRelation", &b.KinRelation, 30)
	if b.KinPhone = strings.TrimSpace(b.KinPhone); b.KinPhone != "" {
		f.Phone("kinPhone", &b.KinPhone)
		b.kin = &b.KinPhone
	}
	if b.KinName == "" && (b.KinPhone != "" || b.KinRelation != "") {
		f.Add("kinName", "Add their name too.")
	}
	f.Optional("allergies", &b.Allergies, 300)
	f.Optional("chronic", &b.Chronic, 300)
	if f.Optional("payer", &b.Payer, 60); strings.EqualFold(b.Payer, "self-pay") {
		b.Payer = ""
	}
	f.Optional("policy", &b.Policy, 40)
	if b.Payer == "" && b.Policy != "" {
		f.Add("payer", "Choose the payer for this policy.")
	}
}

type listItem struct {
	ID         uuid.UUID `json:"id"`
	MRN        string    `json:"mrn"`
	Name       string    `json:"name"`
	Sex        string    `json:"sex"`
	Age        *int      `json:"age"`
	Phone      string    `json:"phone"` // last 4 digits
	HomeBranch uuid.UUID `json:"homeBranchId"`
	Registered time.Time `json:"registered"`
	Insurance  string    `json:"insurance"`
	Consent    bool      `json:"consent"`
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	words, filter := searchWords(r.URL.Query().Get("q")), r.URL.Query().Get("filter")
	out := map[string]any{}
	err := s.in(ctx, func(_ pgx.Tx, db *patientsdb.Queries) error {
		if len(words) == 0 && strings.TrimSpace(r.URL.Query().Get("q")) != "" {
			out["patients"], out["short"] = []listItem{}, true
			return nil
		}
		rows, err := search(ctx, db, words, filter == "insured", filter == "noconsent", 50)
		if err != nil {
			return fmt.Errorf("search: %w", err)
		}
		ids := make([]uuid.UUID, len(rows))
		for i, p := range rows {
			ids[i] = p.ID
		}
		payers, err := db.Insured(ctx, ids)
		if err != nil {
			return fmt.Errorf("insured: %w", err)
		}
		consented, err := db.CareConsented(ctx, ids)
		if err != nil {
			return fmt.Errorf("consented: %w", err)
		}
		payer, ok := map[uuid.UUID]string{}, map[uuid.UUID]bool{}
		for _, x := range payers {
			payer[x.PatientID] = x.Payer
		}
		for _, id := range consented {
			ok[id] = true
		}
		items := make([]listItem, len(rows))
		for i, p := range rows {
			items[i] = listItem{ID: p.ID, MRN: p.Mrn, Name: p.Name, Sex: p.Sex, Age: AgeOn(p.Dob, now), Phone: last4(p.Phone),
				HomeBranch: p.HomeBranchID, Registered: p.CreatedAt, Insurance: payer[p.ID], Consent: ok[p.ID]}
		}
		out["patients"] = items
		return nil
	})
	if err != nil {
		return err
	}
	out["canRegister"] = hospitalauth.From(ctx).Can("patient:create")
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// handleCounts is apart from the list so a search doesn't recount the whole registry.
func (s *Service) handleCounts(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	t := s.Now().In(india)
	var c patientsdb.CountsRow
	err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) (err error) {
		c, err = q.Counts(ctx, time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, india))
		return err
	})
	if err != nil {
		return fmt.Errorf("counts: %w", err)
	}
	httpx.Write(w, http.StatusOK, map[string]int64{"total": c.Total, "thisMonth": c.ThisMonth, "insured": c.Insured, "noConsent": c.Total - c.Consented})
	return nil
}

type match struct {
	ID   uuid.UUID `json:"id"`
	MRN  string    `json:"mrn"`
	Name string    `json:"name"`
	Age  *int      `json:"age"`
	Sex  string    `json:"sex"`
}

func matches(rows []patientsdb.Patient, now time.Time) []match {
	out := make([]match, len(rows))
	for i, p := range rows {
		out[i] = match{ID: p.ID, MRN: p.Mrn, Name: p.Name, Age: AgeOn(p.Dob, now), Sex: p.Sex}
	}
	return out
}

func (s *Service) handleDuplicates(w http.ResponseWriter, r *http.Request) error {
	ctx, phone := r.Context(), r.URL.Query().Get("phone")
	f := validate.Fields{}
	if f.Phone("phone", &phone); len(f) > 0 {
		httpx.Write(w, http.StatusOK, map[string]any{"matches": []match{}})
		return nil
	}
	var rows []patientsdb.Patient
	err := s.in(ctx, func(_ pgx.Tx, q *patientsdb.Queries) (err error) {
		rows, err = q.SamePhone(ctx, phone)
		return err
	})
	if err != nil {
		return fmt.Errorf("same phone: %w", err)
	}
	httpx.Write(w, http.StatusOK, map[string]any{"matches": matches(rows, s.Now())})
	return nil
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func sameDay(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

// replayed rolls a registration back when its form key was already used: the first save stands.
type replayed struct{ p patientsdb.Patient }

func (replayed) Error() string { return "replayed" }

type duplicate struct{ found []match }

func (duplicate) Error() string { return "duplicate" }

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) error {
	ctx, p, t := r.Context(), hospitalauth.From(r.Context()), tenant.From(r.Context())
	b := patientBody{now: s.Now()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	var made patientsdb.Patient
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		n, err := q.NextMRN(ctx) // locks the hospital's counter until commit
		if err != nil {
			return fmt.Errorf("next mrn: %w", err)
		}
		if old, err := q.ByClientKey(ctx, b.key); err == nil {
			return replayed{old}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("by key: %w", err)
		}
		if !b.ConfirmDuplicate {
			same, err := q.SamePhone(ctx, b.Phone)
			if err != nil {
				return fmt.Errorf("same phone: %w", err)
			}
			var dup []patientsdb.Patient
			for _, x := range same {
				if sameName(x.Name, b.Name) && sameDay(x.Dob, b.dob) {
					dup = append(dup, x)
				}
			}
			if len(dup) > 0 {
				return duplicate{matches(dup, b.now)}
			}
		}
		branch, err := homeBranch(ctx, tx)
		if err != nil {
			return err
		}
		made, err = q.AddPatient(ctx, patientsdb.AddPatientParams{Mrn: MRN(MRNPrefix(t.Slug), n), Name: b.Name, Dob: b.dob, Sex: b.Sex,
			BloodGroup: b.blood, Phone: b.Phone, Address: b.Address, Allergies: b.Allergies, Chronic: b.Chronic,
			HomeBranchID: branch, ClientKey: b.key, CreatedBy: p.User.ID})
		if err != nil {
			return fmt.Errorf("add patient: %w", err)
		}
		if err := saveTerms(ctx, q, made.ID, made.Name, made.Phone, made.Mrn); err != nil {
			return err
		}
		if err := s.saveExtras(ctx, q, made.ID, &b, p.User.ID); err != nil {
			return err
		}
		for purpose, on := range map[string]bool{"care": b.Consent.Care, "share": b.Consent.Share, "marketing": b.Consent.Marketing} {
			if !on {
				continue
			}
			if err := q.Grant(ctx, patientsdb.GrantParams{PatientID: made.ID, Purpose: purpose, GrantedBy: p.User.ID}); err != nil {
				return fmt.Errorf("grant %s: %w", purpose, err)
			}
		}
		return s.record(ctx, tx, r, "registered", made.ID, map[string]string{"share": yes(b.Consent.Share), "marketing": yes(b.Consent.Marketing)})
	})
	var again replayed
	var dup duplicate
	switch {
	case errors.As(err, &again):
		httpx.Write(w, http.StatusOK, map[string]any{"id": again.p.ID, "mrn": again.p.Mrn})
		return nil
	case errors.As(err, &dup):
		httpx.Write(w, http.StatusConflict, map[string]any{"error": &httpx.Error{Code: "duplicate",
			Message: "This patient may already be registered: same name, phone and date of birth."}, "matches": dup.found})
		return nil
	case err != nil:
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": made.ID, "mrn": made.Mrn})
	return nil
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// saveExtras writes the ID proof, next of kin and insurance; empty ones are removed.
func (s *Service) saveExtras(ctx context.Context, q *patientsdb.Queries, id uuid.UUID, b *patientBody, by uuid.UUID) error {
	ids, err := q.Identifiers(ctx, id)
	if err != nil {
		return fmt.Errorf("identifiers: %w", err)
	}
	for _, x := range ids {
		if x.Kind == b.IDType && b.IDNumber == "" {
			continue // edit kept the number on file
		}
		if _, err := q.DropIdentifier(ctx, patientsdb.DropIdentifierParams{PatientID: id, Kind: x.Kind}); err != nil {
			return fmt.Errorf("drop identifier: %w", err)
		}
	}
	if b.IDType != "" && b.IDNumber != "" {
		arg := patientsdb.SetIdentifierParams{PatientID: id, Kind: b.IDType, Last4: b.IDNumber[len(b.IDNumber)-4:], CreatedBy: by}
		if b.IDType != "aadhaar" {
			sealed, keyID, err := s.Box.Seal([]byte(b.IDNumber), id.String()+"/"+b.IDType)
			if err != nil {
				return fmt.Errorf("seal id: %w", err)
			}
			arg.Sealed, arg.KeyID = sealed, &keyID
		}
		if err := q.SetIdentifier(ctx, arg); err != nil {
			return fmt.Errorf("set identifier: %w", err)
		}
	}
	if b.KinName == "" {
		err = q.DropKin(ctx, id)
	} else {
		err = q.SetKin(ctx, patientsdb.SetKinParams{PatientID: id, Name: b.KinName, Relation: b.KinRelation, Phone: b.kin})
	}
	if err != nil {
		return fmt.Errorf("kin: %w", err)
	}
	if b.Payer == "" {
		err = q.DropInsurance(ctx, id)
	} else {
		err = q.SetInsurance(ctx, patientsdb.SetInsuranceParams{PatientID: id, Payer: b.Payer, PolicyNo: b.Policy})
	}
	if err != nil {
		return fmt.Errorf("insurance: %w", err)
	}
	return nil
}

type consentView struct {
	Purpose     string     `json:"purpose"`
	GrantedAt   time.Time  `json:"grantedAt"`
	WithdrawnAt *time.Time `json:"withdrawnAt"`
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	ctx, now := r.Context(), s.Now()
	full := hospitalauth.From(ctx).Can("patient:update")
	var out map[string]any
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		p, err := s.patient(ctx, q, r, false)
		if err != nil {
			return err
		}
		ids, err := q.Identifiers(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("identifiers: %w", err)
		}
		var proof map[string]string
		if len(ids) > 0 {
			proof = map[string]string{"kind": ids[0].Kind, "last4": ids[0].Last4}
		}
		var kin map[string]string
		if k, err := q.Kin(ctx, p.ID); err == nil {
			kin = map[string]string{"name": k.Name, "relation": k.Relation, "phone": ""}
			if k.Phone != nil {
				kin["phone"] = shown(*k.Phone, full)
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("kin: %w", err)
		}
		var cover map[string]string
		if c, err := q.Insurance(ctx, p.ID); err == nil {
			cover = map[string]string{"payer": c.Payer, "policy": c.PolicyNo}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("insurance: %w", err)
		}
		cs, err := q.Consents(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("consents: %w", err)
		}
		consents := make([]consentView, len(cs))
		for i, c := range cs {
			consents[i] = consentView{Purpose: c.Purpose, GrantedAt: c.GrantedAt, WithdrawnAt: c.WithdrawnAt}
		}
		var dob *string
		if p.Dob != nil {
			d := p.Dob.Format(time.DateOnly)
			dob = &d
		}
		out = map[string]any{"id": p.ID, "mrn": p.Mrn, "name": p.Name, "dob": dob, "age": AgeOn(p.Dob, now), "sex": p.Sex, "blood": p.BloodGroup,
			"phone": shown(p.Phone, full), "address": p.Address, "allergies": p.Allergies, "chronic": p.Chronic,
			"homeBranchId": p.HomeBranchID, "registered": p.CreatedAt, "version": p.Version,
			"idProof": proof, "kin": kin, "insurance": cover, "consents": consents, "canEdit": full,
			"temporary": p.Temporary, "mergedInto": p.MergedInto, "canMerge": hospitalauth.From(ctx).Can("patient:merge") && p.Temporary && p.MergedInto == nil}
		return s.record(ctx, tx, r, "viewed", p.ID, nil)
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, out)
	return nil
}

// shown gives the whole number only to people who may edit the record.
func shown(phone string, full bool) string {
	if full {
		return phone
	}
	return "•••• " + last4(phone)
}

func (s *Service) handleEdit(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	b := patientBody{editing: true, now: s.Now()}
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
		old, err := s.patient(ctx, q, r, true)
		if err != nil {
			return err
		}
		if old.Version != b.Version {
			return errStale
		}
		if old.MergedInto != nil {
			return errMerged
		}
		if b.IDType != "" && b.IDNumber == "" {
			ids, err := q.Identifiers(ctx, old.ID)
			if err != nil {
				return fmt.Errorf("identifiers: %w", err)
			}
			if len(ids) == 0 || ids[0].Kind != b.IDType {
				return httpx.Invalid(validate.Fields{"idNumber": idRules[b.IDType].problem})
			}
		}
		changed := []string{}
		for _, c := range []struct {
			name string
			diff bool
		}{{"name", old.Name != b.Name}, {"dob", !sameDay(old.Dob, b.dob)}, {"sex", old.Sex != b.Sex},
			{"blood", deref(old.BloodGroup) != b.Blood}, {"phone", old.Phone != b.Phone}, {"address", old.Address != b.Address},
			{"allergies", old.Allergies != b.Allergies}, {"chronic", old.Chronic != b.Chronic}} {
			if c.diff {
				changed = append(changed, c.name)
			}
		}
		if err := q.EditPatient(ctx, patientsdb.EditPatientParams{ID: old.ID, Name: b.Name, Dob: b.dob, Sex: b.Sex, BloodGroup: b.blood,
			Phone: b.Phone, Address: b.Address, Allergies: b.Allergies, Chronic: b.Chronic}); err != nil {
			return fmt.Errorf("edit patient: %w", err)
		}
		if err := saveTerms(ctx, q, old.ID, b.Name, b.Phone, old.Mrn); err != nil {
			return err
		}
		if err := s.saveExtras(ctx, q, old.ID, &b, p.User.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "updated", old.ID, map[string]string{"fields": strings.Join(changed, ",")})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"saved": true, "version": b.Version + 1})
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Service) handleConsent(grant bool) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		ctx, by := r.Context(), hospitalauth.From(r.Context()).User.ID
		purpose := chi.URLParam(r, "purpose")
		f := validate.Fields{}
		if f.OneOf("purpose", &purpose, Purposes...); len(f) > 0 {
			return httpx.Invalid(f)
		}
		err := s.in(ctx, func(tx pgx.Tx, q *patientsdb.Queries) error {
			p, err := s.patient(ctx, q, r, true)
			if err != nil {
				return err
			}
			if grant {
				cs, err := q.Consents(ctx, p.ID)
				if err != nil {
					return fmt.Errorf("consents: %w", err)
				}
				for _, c := range cs {
					if c.Purpose == purpose && c.WithdrawnAt == nil {
						return nil
					}
				}
				if err := q.Grant(ctx, patientsdb.GrantParams{PatientID: p.ID, Purpose: purpose, GrantedBy: by}); err != nil {
					return fmt.Errorf("grant: %w", err)
				}
				return s.record(ctx, tx, r, "consent_given", p.ID, map[string]string{"purpose": purpose})
			}
			n, err := q.Withdraw(ctx, patientsdb.WithdrawParams{PatientID: p.ID, Purpose: purpose, WithdrawnBy: &by})
			if err != nil {
				return fmt.Errorf("withdraw: %w", err)
			}
			if n == 0 {
				return nil
			}
			return s.record(ctx, tx, r, "consent_withdrawn", p.ID, map[string]string{"purpose": purpose})
		})
		if err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"saved": true})
		return nil
	}
}
