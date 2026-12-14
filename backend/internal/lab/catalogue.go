package lab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/settings"
	"hms/internal/validate"
)

const (
	maxParams = 40
	maxRanges = 12
)

// Samples a test can take, as the database allows them.
var Samples = []string{"blood", "serum", "plasma", "urine", "stool", "swab", "sputum", "fluid", "other"}

var (
	codeRE   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	numberRE = regexp.MustCompile(`^-?[0-9]{1,7}(\.[0-9]{1,4})?$`)
	ageRE    = regexp.MustCompile(`^([0-9]{1,4})([dmy])$`)
)

// Range is a reference range for one sex and age band. The first range that fits a patient is used.
type Range struct {
	Sex      string `json:"sex"`     // "" any, "F", "M"
	AgeFrom  string `json:"ageFrom"` // "" or 30d, 6m, 18y: from this age
	AgeTo    string `json:"ageTo"`   // up to, not including
	Low      string `json:"low"`
	High     string `json:"high"`
	CritLow  string `json:"critLow"`
	CritHigh string `json:"critHigh"`
}

// Param is one line of a report, such as Haemoglobin in a CBC.
type Param struct {
	Name   string  `json:"name"`
	Unit   string  `json:"unit"`
	Kind   string  `json:"kind"`   // number or text
	Normal string  `json:"normal"` // text: the expected answer, such as Negative
	Ranges []Range `json:"ranges"` // number only
}

// ageDays reads 30d, 6m or 18y as a rough number of days, for ordering bands only.
func ageDays(s string) (float64, bool) {
	m := ageRE.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	per := map[string]float64{"d": 1, "m": 30.4375, "y": 365.25}[m[2]]
	days := float64(n) * per
	return days, days <= 150*365.25
}

func num(s string) (float64, bool) {
	if !numberRE.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

func checkRange(f validate.Fields, k string, x *Range) {
	x.Sex = strings.ToUpper(strings.TrimSpace(x.Sex))
	if !slices.Contains([]string{"", "F", "M"}, x.Sex) {
		f.Add(k+"sex", "Choose any, female or male.")
	}
	var ages [2]float64
	for i, a := range []*string{&x.AgeFrom, &x.AgeTo} {
		*a = strings.ToLower(strings.ReplaceAll(*a, " ", ""))
		if *a == "" {
			continue
		}
		d, ok := ageDays(*a)
		if !ok {
			f.Add(k+[]string{"ageFrom", "ageTo"}[i], "Write an age such as 30d, 6m or 18y.")
		}
		ages[i] = d
	}
	if x.AgeFrom != "" && x.AgeTo != "" && ages[0] >= ages[1] {
		f.Add(k+"ageTo", "Must be older than the starting age.")
	}
	vals := map[string]float64{}
	for name, v := range map[string]*string{"low": &x.Low, "high": &x.High, "critLow": &x.CritLow, "critHigh": &x.CritHigh} {
		*v = strings.TrimSpace(*v)
		if *v == "" {
			continue
		}
		n, ok := num(*v)
		if !ok {
			f.Add(k+name, "Enter a number, such as 13.5.")
			continue
		}
		vals[name] = n
	}
	has := func(n string) bool { _, ok := vals[n]; return ok }
	switch {
	case !has("low") && !has("high"):
		f.Add(k+"low", "Enter the low or the high end of normal.")
	case has("low") && has("high") && vals["low"] > vals["high"]:
		f.Add(k+"high", "Must not be below the low end.")
	case has("critLow") && has("low") && vals["critLow"] > vals["low"]:
		f.Add(k+"critLow", "Must not be above the low end of normal.")
	case has("critHigh") && has("high") && vals["critHigh"] < vals["high"]:
		f.Add(k+"critHigh", "Must not be below the high end of normal.")
	}
}

func checkParams(f validate.Fields, ps []Param) {
	switch {
	case len(ps) == 0:
		f.Add("parameters", "Add at least one line to report.")
		return
	case len(ps) > maxParams:
		f.Add("parameters", fmt.Sprintf("At most %d lines.", maxParams))
		return
	}
	seen := map[string]int{}
	for i := range ps {
		x, k := &ps[i], fmt.Sprintf("parameters.%d.", i)
		f.Text(k+"name", &x.Name, 80)
		if first, dup := seen[strings.ToLower(x.Name)]; dup && x.Name != "" {
			f.Add(k+"name", fmt.Sprintf("Same name as line %d.", first+1))
		}
		seen[strings.ToLower(x.Name)] = i
		f.Optional(k+"unit", &x.Unit, 20)
		f.OneOf(k+"kind", &x.Kind, "number", "text")
		if x.Kind == "text" {
			f.Optional(k+"normal", &x.Normal, 40)
			x.Ranges = nil
			continue
		}
		x.Normal = ""
		if len(x.Ranges) > maxRanges {
			f.Add(k+"ranges", fmt.Sprintf("At most %d ranges.", maxRanges))
			continue
		}
		for j := range x.Ranges {
			checkRange(f, fmt.Sprintf("%sranges.%d.", k, j), &x.Ranges[j])
		}
		if x.Ranges == nil {
			x.Ranges = []Range{}
		}
	}
}

type testBody struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Section    string  `json:"section"`
	Sample     string  `json:"sample"`
	TariffID   string  `json:"tariffId"`
	TATHours   int     `json:"tatHours"`
	Parameters []Param `json:"parameters"`
	Active     bool    `json:"active"`

	tariff uuid.UUID
}

func (b *testBody) Validate(f validate.Fields) {
	b.Code = strings.ToUpper(strings.TrimSpace(b.Code))
	if !codeRE.MatchString(b.Code) {
		f.Add("code", "Use capital letters, digits and dashes, up to 20, such as CBC.")
	}
	f.Text("name", &b.Name, 120)
	f.Text("section", &b.Section, 40)
	b.Sample = strings.ToLower(strings.TrimSpace(b.Sample))
	if !slices.Contains(Samples, b.Sample) {
		f.Add("sample", "Choose the sample this test takes.")
	}
	id, err := uuid.Parse(strings.TrimSpace(b.TariffID))
	if err != nil {
		f.Add("tariffId", "Choose the service it is billed as.")
	}
	b.tariff = id
	if b.TATHours < 1 || b.TATHours > 720 {
		f.Add("tatHours", "Enter 1 to 720 hours.")
	}
	checkParams(f, b.Parameters)
}

type testOut struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Section    string    `json:"section"`
	Sample     string    `json:"sample"`
	TariffID   uuid.UUID `json:"tariffId"`
	TATHours   int16     `json:"tatHours"`
	Parameters []Param   `json:"parameters"`
	Active     bool      `json:"active"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func paramsOf(raw []byte) ([]Param, error) {
	var ps []Param
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, fmt.Errorf("parameters: %w", err)
	}
	return ps, nil
}

func outOf(t labdb.LabTest) (testOut, error) {
	ps, err := paramsOf(t.Parameters)
	return testOut{t.ID, t.Code, t.Name, t.Section, t.Sample, t.TariffID, t.TatHours, ps, t.Active, t.UpdatedAt}, err
}

// prices is the price list as the person's branch bills it (the hospital's own price with no branch).
func prices(ctx context.Context, tx pgx.Tx) ([]settings.Price, error) {
	b := uuid.Nil
	if p := hospitalauth.From(ctx).Branch; p != nil {
		b = *p
	}
	return settings.PricesAt(ctx, tx, b)
}

// handleCatalogue: every test, with the price list to choose the billed service from.
func (s *Service) handleCatalogue(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []testOut{}
	var services []settings.Price
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		rows, err := q.Tests(ctx)
		if err != nil {
			return fmt.Errorf("tests: %w", err)
		}
		for _, t := range rows {
			o, err := outOf(t)
			if err != nil {
				return err
			}
			out = append(out, o)
		}
		services, err = prices(ctx, tx)
		return err
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tests": out, "services": services, "samples": Samples})
	return nil
}

func (s *Service) handleAddTest(w http.ResponseWriter, r *http.Request) error {
	var b testBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx := r.Context()
	var made labdb.LabTest
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		var err error
		if made, err = s.save(ctx, tx, q, nil, &b); err != nil {
			return err
		}
		return s.record(ctx, tx, r, "lab.test_added", "lab_test", made.ID, map[string]string{"code": made.Code})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusCreated, map[string]any{"id": made.ID})
	return nil
}

func (s *Service) handleSaveTest(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoTest
	}
	var b testBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx := r.Context()
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		saved, err := s.save(ctx, tx, q, &id, &b)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, r, "lab.test_saved", "lab_test", saved.ID, map[string]string{"code": saved.Code, "active": strconv.FormatBool(saved.Active)})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// save adds a test (id nil) or replaces one. A past order keeps what it copied.
func (s *Service) save(ctx context.Context, tx pgx.Tx, q *labdb.Queries, id *uuid.UUID, b *testBody) (labdb.LabTest, error) {
	ps, err := prices(ctx, tx)
	if err != nil {
		return labdb.LabTest{}, err
	}
	if !slices.ContainsFunc(ps, func(p settings.Price) bool { return p.ID == b.tariff }) {
		return labdb.LabTest{}, httpx.Invalid(validate.Fields{"tariffId": "Choose a service from the price list."})
	}
	raw, err := json.Marshal(b.Parameters)
	if err != nil {
		return labdb.LabTest{}, fmt.Errorf("parameters: %w", err)
	}
	by := hospitalauth.From(ctx).User.ID
	if id != nil {
		if _, err := q.Test(ctx, *id); errors.Is(err, pgx.ErrNoRows) {
			return labdb.LabTest{}, errNoTest
		} else if err != nil {
			return labdb.LabTest{}, fmt.Errorf("test: %w", err)
		}
	}
	if other, err := q.TestByCode(ctx, b.Code); err == nil && (id == nil || other.ID != *id) {
		return labdb.LabTest{}, errCodeTaken
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return labdb.LabTest{}, fmt.Errorf("by code: %w", err)
	}
	tat := int16(b.TATHours) //nolint:gosec // checked: 1–720
	if id == nil {
		t, err := q.AddTest(ctx, labdb.AddTestParams{Code: b.Code, Name: b.Name, Section: b.Section, Sample: b.Sample, TariffID: b.tariff, TatHours: tat,
			Parameters: raw, Active: b.Active, UpdatedBy: by})
		if errors.Is(err, pgx.ErrNoRows) {
			return t, errCodeTaken
		}
		if err != nil {
			return t, fmt.Errorf("add test: %w", err)
		}
		return t, nil
	}
	t, err := q.SaveTest(ctx, labdb.SaveTestParams{ID: *id, Code: b.Code, Name: b.Name, Section: b.Section, Sample: b.Sample, TariffID: b.tariff, TatHours: tat,
		Parameters: raw, Active: b.Active, UpdatedBy: by})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, errNoTest
	}
	if err != nil {
		return t, fmt.Errorf("save test: %w", err)
	}
	return t, nil
}

type orderableOut struct {
	ID         uuid.UUID `json:"id"`
	Code       string    `json:"code"`
	Name       string    `json:"name"`
	Section    string    `json:"section"`
	Sample     string    `json:"sample"`
	PricePaise int64     `json:"pricePaise"`
	Priced     bool      `json:"priced"` // the service is on in the price list
}

// handleOrderable: the active tests with their price at this branch, for the order form.
func (s *Service) handleOrderable(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	out := []orderableOut{}
	err := s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		rows, err := q.Tests(ctx)
		if err != nil {
			return fmt.Errorf("tests: %w", err)
		}
		ps, err := prices(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range rows {
			if !t.Active {
				continue
			}
			o := orderableOut{ID: t.ID, Code: t.Code, Name: t.Name, Section: t.Section, Sample: t.Sample}
			if i := slices.IndexFunc(ps, func(p settings.Price) bool { return p.ID == t.TariffID }); i >= 0 {
				o.PricePaise, o.Priced = ps[i].PricePaise, ps[i].Active
			}
			out = append(out, o)
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tests": out})
	return nil
}
