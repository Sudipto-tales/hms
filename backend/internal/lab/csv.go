package lab

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"hms/internal/audit"
	"hms/internal/httpx"
	"hms/internal/lab/labdb"
	"hms/internal/settings"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// One row per reference range; a test's and a parameter's own columns may be left empty after their first row.
var csvHead = []string{"code", "name", "section", "sample", "service code", "hours", "active", "parameter", "unit", "kind", "normal",
	"sex", "age from", "age to", "low", "high", "critical low", "critical high"}

const (
	maxCSV      = 1 << 20
	maxRows     = 5000
	maxProblems = 100
)

var (
	errNotCSV = &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "not_csv", Message: "Upload a .csv file. In Excel: File › Save As › CSV UTF-8."}
	errBigCSV = &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_big", Message: "The file is over 1 MB. Split it into smaller files."}
)

// csvTest is a test read from the file, with the rows its parts came from.
type csvTest struct {
	body      testBody
	row       int
	service   string
	paramRows []int
	rangeRows [][]int
}

func uncell(v string) string {
	if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
		return v[1:]
	}
	return v
}

// readCSV groups rows into tests and checks each; problems are keyed "row.column" (row 1 is the header).
func readCSV(raw io.Reader, services []settings.Price) ([]*csvTest, validate.Fields, int) {
	bad, problems := validate.Fields{}, 0
	put := func(k, v string) {
		problems++
		if len(bad) < maxProblems {
			bad.Add(k, v)
		}
	}
	in := csv.NewReader(raw)
	in.FieldsPerRecord = -1
	head, err := in.Read()
	if err != nil {
		put("1.file", "The file is empty or isn't a CSV.")
		return nil, bad, problems
	}
	for i := range head {
		head[i] = strings.TrimSpace(strings.TrimPrefix(head[i], "\ufeff"))
	}
	if !slices.EqualFunc(head, csvHead, strings.EqualFold) {
		put("1.file", "The first row must be: "+strings.Join(csvHead, ", ")+". Download the template.")
		return nil, bad, problems
	}
	var tests []*csvTest
	byCode := map[string]*csvTest{}
	n := 1
	for {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		n++
		at := func(col string) string { return fmt.Sprintf("%d.%s", n, col) }
		if err != nil {
			put(at("file"), "This row can't be read: check its quotes.")
			break
		}
		if n-1 > maxRows {
			put(at("file"), fmt.Sprintf("At most %d rows at a time.", maxRows))
			break
		}
		for len(rec) < len(csvHead) {
			rec = append(rec, "")
		}
		c := func(i int) string { return uncell(strings.TrimSpace(rec[i])) }
		code := strings.ToUpper(c(0))
		if code == "" {
			put(at("code"), "This is required.")
			continue
		}
		t, seen := byCode[code]
		if !seen {
			active, ok := yesNo(c(6))
			if !ok {
				put(at("active"), "Enter yes or no.")
			}
			hours, err := strconv.Atoi(c(5))
			if err != nil {
				hours = 0
			}
			t = &csvTest{body: testBody{Code: code, Name: c(1), Section: c(2), Sample: c(3), TATHours: hours, Active: active}, row: n, service: c(4)}
			byCode[code], tests = t, append(tests, t)
		} else {
			first := []string{"", t.body.Name, t.body.Section, t.body.Sample, t.service, strconv.Itoa(t.body.TATHours), ""}
			for i := 1; i <= 6; i++ {
				if c(i) != "" && i != 6 && !strings.EqualFold(c(i), first[i]) {
					put(at(csvHead[i]), fmt.Sprintf("Differs from row %d: leave it empty or the same.", t.row))
				}
			}
		}
		name := c(7)
		if name == "" {
			put(at("parameter"), "This is required.")
			continue
		}
		pi := slices.IndexFunc(t.body.Parameters, func(p Param) bool { return strings.EqualFold(p.Name, name) })
		if pi < 0 {
			kind := strings.ToLower(c(9))
			if kind == "" {
				kind = "number"
			}
			t.body.Parameters = append(t.body.Parameters, Param{Name: name, Unit: c(8), Kind: kind, Normal: c(10)})
			t.paramRows, t.rangeRows = append(t.paramRows, n), append(t.rangeRows, nil)
			pi = len(t.body.Parameters) - 1
		}
		if slices.ContainsFunc(rec[11:18], func(v string) bool { return strings.TrimSpace(v) != "" }) {
			sex := map[string]string{"": "", "any": "", "f": "F", "female": "F", "m": "M", "male": "M"}[strings.ToLower(c(11))]
			if sex == "" && c(11) != "" && !strings.EqualFold(c(11), "any") {
				sex = c(11) // reported by the range check
			}
			p := &t.body.Parameters[pi]
			p.Ranges = append(p.Ranges, Range{Sex: sex, AgeFrom: c(12), AgeTo: c(13), Low: c(14), High: c(15), CritLow: c(16), CritHigh: c(17)})
			t.rangeRows[pi] = append(t.rangeRows[pi], n)
		}
	}
	if len(tests) == 0 && problems == 0 {
		put("2.file", "There are no rows under the header.")
	}
	testCols := map[string]string{"code": "code", "name": "name", "section": "section", "sample": "sample", "tatHours": "hours", "parameters": "parameter"}
	paramCols := map[string]string{"name": "parameter", "unit": "unit", "kind": "kind", "normal": "normal", "ranges": "parameter"}
	rangeCols := map[string]string{"sex": "sex", "ageFrom": "age from", "ageTo": "age to", "low": "low", "high": "high", "critLow": "critical low", "critHigh": "critical high"}
	for _, t := range tests {
		if i := slices.IndexFunc(services, func(p settings.Price) bool { return strings.EqualFold(p.Code, t.service) }); i >= 0 {
			t.body.TariffID = services[i].ID.String()
		}
		f := validate.Fields{}
		t.body.Validate(f)
		for k, v := range f {
			parts := strings.Split(k, ".")
			switch {
			case k == "tariffId":
				put(fmt.Sprintf("%d.service code", t.row), "Enter the code of a service in Settings › Service prices.")
			case len(parts) == 1:
				put(fmt.Sprintf("%d.%s", t.row, testCols[k]), v)
			case len(parts) == 3:
				i, _ := strconv.Atoi(parts[1])
				put(fmt.Sprintf("%d.%s", t.paramRows[i], paramCols[parts[2]]), v)
			case len(parts) == 5:
				i, _ := strconv.Atoi(parts[1])
				j, _ := strconv.Atoi(parts[3])
				put(fmt.Sprintf("%d.%s", t.rangeRows[i][j], rangeCols[parts[4]]), v)
			}
		}
	}
	return tests, bad, problems
}

func yesNo(s string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "yes", "y", "true", "1":
		return true, true
	case "no", "n", "false", "0":
		return false, true
	}
	return false, false
}

// handleImport adds or replaces every test by its code, or changes nothing if any row is wrong.
func (s *Service) handleImport(w http.ResponseWriter, r *http.Request) error {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || (ct != "text/csv" && ct != "application/vnd.ms-excel") {
		return errNotCSV
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCSV))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return errBigCSV
	}
	if err != nil {
		return fmt.Errorf("read csv: %w", err)
	}
	ctx := r.Context()
	added, total := 0, 0
	err = s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		services, err := prices(ctx, tx)
		if err != nil {
			return err
		}
		tests, bad, problems := readCSV(bytes.NewReader(raw), services)
		if problems > 0 {
			msg := fmt.Sprintf("Nothing was imported: %d problems to fix.", problems)
			if problems == 1 {
				msg = "Nothing was imported: 1 problem to fix."
			}
			if problems > len(bad) {
				msg = fmt.Sprintf("Nothing was imported: %d problems to fix; the first %d are listed.", problems, len(bad))
			}
			return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "csv_invalid", Message: msg, Fields: bad}
		}
		total = len(tests)
		for _, t := range tests {
			old, err := q.TestByCode(ctx, t.body.Code)
			id := &old.ID
			if errors.Is(err, pgx.ErrNoRows) {
				id = nil
				added++
			} else if err != nil {
				return fmt.Errorf("by code: %w", err)
			}
			if _, err := s.save(ctx, tx, q, id, &t.body); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, r, "lab.tests_imported", "tenant", tenant.From(ctx).ID, map[string]string{"tests": strconv.Itoa(total), "added": strconv.Itoa(added)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"tests": total, "added": added, "updated": total - added})
	return nil
}

// handleExport gives every test in the upload's layout; with no tests it is the empty template.
func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return s.in(ctx, func(tx pgx.Tx, q *labdb.Queries) error {
		rows, err := q.Tests(ctx)
		if err != nil {
			return fmt.Errorf("tests: %w", err)
		}
		services, err := prices(ctx, tx)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="lab-tests.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		out := csv.NewWriter(w)
		if err := out.Write(csvHead); err != nil {
			return err
		}
		yes := map[bool]string{true: "yes", false: "no"}
		sexes := map[string]string{"": "any", "F": "female", "M": "male"}
		for _, t := range rows {
			ps, err := paramsOf(t.Parameters)
			if err != nil {
				return err
			}
			service := ""
			if i := slices.IndexFunc(services, func(p settings.Price) bool { return p.ID == t.TariffID }); i >= 0 {
				service = services[i].Code
			}
			first := true
			for _, p := range ps {
				ranges := p.Ranges
				if len(ranges) == 0 {
					ranges = []Range{{}}
				}
				for j, x := range ranges {
					line := make([]string, len(csvHead))
					if first {
						copy(line, []string{t.Code, audit.CSVCell(t.Name), audit.CSVCell(t.Section), t.Sample, service, strconv.Itoa(int(t.TatHours)), yes[t.Active]})
						first = false
					} else {
						line[0] = t.Code
					}
					line[7] = audit.CSVCell(p.Name)
					if j == 0 {
						line[8], line[9], line[10] = audit.CSVCell(p.Unit), p.Kind, audit.CSVCell(p.Normal)
					}
					if x != (Range{}) {
						copy(line[11:], []string{sexes[x.Sex], x.AgeFrom, x.AgeTo, x.Low, x.High, x.CritLow, x.CritHigh})
					}
					if err := out.Write(line); err != nil {
						return err
					}
				}
			}
		}
		out.Flush()
		return out.Error()
	})
}
