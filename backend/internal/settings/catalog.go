package settings

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/access"
	"hms/internal/audit"
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/settings/settingsdb"
	"hms/internal/tenant"
	"hms/internal/validate"
)

// Departments (tenant's table, through its functions) and the service price list (step 12b).

func (s *Service) catalogRoutes(r *access.Router, can access.Rule) {
	r.Handle(http.MethodGet, "/settings/departments", can, s.handleDepartments)
	r.Handle(http.MethodPost, "/settings/departments", can, s.handleAddDepartment)
	r.Handle(http.MethodPut, "/settings/departments/{id}", can, s.handleEditDepartment)
	r.Handle(http.MethodGet, "/settings/tariffs", can, s.handleTariffs)
	r.Handle(http.MethodPost, "/settings/tariffs", can, s.handleAddTariff)
	r.Handle(http.MethodPut, "/settings/tariffs/{id}", can, s.handleEditTariff)
	r.Handle(http.MethodPut, "/settings/tariffs/{id}/branches/{branch}", can, s.handleBranchPrice)
	r.Handle(http.MethodGet, "/settings/tariffs.csv", can, s.handleExport)
	r.Handle(http.MethodPost, "/settings/tariffs.csv", can, s.handleImport)
}

func optionalUUID(s string) (*uuid.UUID, bool) {
	if s == "" {
		return nil, true
	}
	id, err := uuid.Parse(s)
	return &id, err == nil
}

func (s *Service) handleDepartments(w http.ResponseWriter, r *http.Request) error {
	branch, ok := optionalUUID(r.URL.Query().Get("branch"))
	if !ok {
		return httpx.Invalid(validate.Fields{"branch": "Unknown branch."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		deps, err := tenant.DepartmentsOf(ctx, tx, t, branch)
		if err != nil {
			return err
		}
		people, err := hospitalauth.People(ctx, tx)
		if err != nil {
			return err
		}
		tariffs, err := settingsdb.New(tx).Tariffs(ctx, settingsdb.TariffsParams{TenantID: t.ID})
		if err != nil {
			return err
		}
		services := map[uuid.UUID][]string{}
		for _, x := range tariffs {
			if x.DepartmentID != nil && x.Active {
				services[*x.DepartmentID] = append(services[*x.DepartmentID], x.Name)
			}
		}
		type row struct {
			tenant.Department
			Services []string `json:"services"`
		}
		out := make([]row, 0, len(deps))
		for _, d := range deps {
			out = append(out, row{d, append([]string{}, services[d.ID]...)})
		}
		httpx.Write(w, http.StatusOK, map[string]any{"departments": out, "people": people})
		return nil
	})
}

type departmentBody struct {
	BranchID string `json:"branchId"` // add only
	Name     string `json:"name"`
	Location string `json:"location"`
	Clinical bool   `json:"clinical"`
	HeadID   string `json:"headId"`
	Active   *bool  `json:"active"` // edit only
	head     *uuid.UUID
}

func (b *departmentBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 100)
	f.Note("location", &b.Location, 100)
	if strings.Contains(b.Location, "\n") {
		f.Add("location", "Keep it on one line.")
	}
	head, ok := optionalUUID(b.HeadID)
	if !ok {
		f.Add("headId", "Choose someone from the list.")
	}
	b.head = head
}

var errNoHead = httpx.Invalid(validate.Fields{"headId": "Choose an active person from the list."})

// checkHead: the head must be one of this hospital's active people.
func checkHead(ctx context.Context, tx pgx.Tx, head *uuid.UUID) error {
	if head == nil {
		return nil
	}
	people, err := hospitalauth.People(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(people, func(p hospitalauth.Person) bool { return p.ID == *head }) {
		return errNoHead
	}
	return nil
}

func (s *Service) handleAddDepartment(w http.ResponseWriter, r *http.Request) error {
	var b departmentBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		branches, err := tenant.BranchesOf(ctx, tx, t)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(branches, func(x tenant.Branch) bool { return x.ID.String() == b.BranchID && x.Active })
		if i < 0 {
			return httpx.Invalid(validate.Fields{"branchId": "Choose an open branch."})
		}
		if err := checkHead(ctx, tx, b.head); err != nil {
			return err
		}
		d := tenant.Department{BranchID: branches[i].ID, Name: b.Name, Location: b.Location, Clinical: b.Clinical, HeadID: b.head, Active: true}
		if d.ID, err = tenant.AddDepartment(ctx, tx, t, d); err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "department_added", "department", d.ID.String(), map[string]string{"name": d.Name, "branch": branches[i].Name}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusCreated, map[string]any{"department": d})
		return nil
	})
}

func (s *Service) handleEditDepartment(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return tenant.ErrNoDepartment
	}
	var b departmentBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if b.Active == nil {
		return httpx.Invalid(validate.Fields{"active": "This is required."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.DB.InTenant(ctx, t.ID, func(tx pgx.Tx) error {
		all, err := tenant.DepartmentsOf(ctx, tx, t, nil)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(d tenant.Department) bool { return d.ID == id })
		if i < 0 {
			return tenant.ErrNoDepartment
		}
		if err := checkHead(ctx, tx, b.head); err != nil {
			return err
		}
		d := tenant.Department{ID: id, BranchID: all[i].BranchID, Name: b.Name, Location: b.Location, Clinical: b.Clinical, HeadID: b.head, Active: *b.Active}
		if err := tenant.EditDepartment(ctx, tx, t, d); err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "department_changed", "department", id.String(), map[string]string{"name": d.Name, "active": strconv.FormatBool(d.Active)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"department": d})
		return nil
	})
}

type Tariff struct {
	ID           uuid.UUID  `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	DepartmentID *uuid.UUID `json:"departmentId"`
	TaxRuleID    uuid.UUID  `json:"taxRuleId"`
	PricePaise   int64      `json:"pricePaise"`
	BranchPaise  *int64     `json:"branchPaise"` // this branch's own price; nil: PricePaise
	Active       bool       `json:"active"`
}

func (s *Service) handleTariffs(w http.ResponseWriter, r *http.Request) error {
	branch, ok := optionalUUID(r.URL.Query().Get("branch"))
	if !ok {
		return httpx.Invalid(validate.Fields{"branch": "Unknown branch."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(_ pgx.Tx, q *settingsdb.Queries) error {
		rows, err := q.Tariffs(ctx, settingsdb.TariffsParams{TenantID: t.ID, Branch: branch})
		if err != nil {
			return err
		}
		out := make([]Tariff, 0, len(rows))
		for _, x := range rows {
			out = append(out, Tariff{x.ID, x.Code, x.Name, x.DepartmentID, x.TaxRuleID, x.PricePaise, x.BranchPaise, x.Active})
		}
		httpx.Write(w, http.StatusOK, map[string]any{"tariffs": out})
		return nil
	})
}

const maxPrice = 100000000 // ₹10 lakh, in paise

var tariffCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)

type tariffBody struct {
	Code         string `json:"code"` // add only: the key CSV rows match on
	Name         string `json:"name"`
	DepartmentID string `json:"departmentId"`
	TaxRuleID    string `json:"taxRuleId"`
	PricePaise   int64  `json:"pricePaise"`
	Active       *bool  `json:"active"` // edit only
	department   *uuid.UUID
	tax          uuid.UUID
}

func (b *tariffBody) Validate(f validate.Fields) {
	f.Text("name", &b.Name, 120)
	b.Code = strings.ToUpper(strings.TrimSpace(b.Code))
	dep, ok := optionalUUID(b.DepartmentID)
	if !ok {
		f.Add("departmentId", "Choose a department from the list.")
	}
	b.department = dep
	tax, err := uuid.Parse(b.TaxRuleID)
	if err != nil {
		f.Add("taxRuleId", "Choose a tax type.")
	}
	b.tax = tax
	if b.PricePaise < 0 || b.PricePaise > maxPrice {
		f.Add("pricePaise", "Enter ₹0 to ₹10,00,000.")
	}
}

var (
	errTaxFirst = &httpx.Error{Status: http.StatusConflict, Code: "tax_first", Message: "Save the tax list in Tax & billing first: each price needs its tax type."}
	errCode     = &httpx.Error{Status: http.StatusConflict, Code: "code_exists", Message: "Another service already has this code."}
	errNoTariff = &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such service."}
)

// refs checks the department and tax type belong to this hospital.
func refs(ctx context.Context, tx pgx.Tx, q *settingsdb.Queries, t tenant.Tenant, dep *uuid.UUID, tax uuid.UUID) error {
	rules, err := q.TaxRules(ctx, t.ID)
	if err != nil {
		return err
	}
	if len(rules) == 0 {
		return errTaxFirst
	}
	if !slices.ContainsFunc(rules, func(x settingsdb.TaxRulesRow) bool { return x.ID == tax }) {
		return httpx.Invalid(validate.Fields{"taxRuleId": "Choose a tax type."})
	}
	if dep == nil {
		return nil
	}
	deps, err := tenant.DepartmentsOf(ctx, tx, t, nil)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(deps, func(d tenant.Department) bool { return d.ID == *dep }) {
		return httpx.Invalid(validate.Fields{"departmentId": "Choose a department from the list."})
	}
	return nil
}

func (s *Service) handleAddTariff(w http.ResponseWriter, r *http.Request) error {
	var b tariffBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if !tariffCode.MatchString(b.Code) {
		return httpx.Invalid(validate.Fields{"code": "Use up to 20 capital letters, digits or -, like CONS-GEN."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := refs(ctx, tx, q, t, b.department, b.tax); err != nil {
			return err
		}
		id, err := q.AddTariff(ctx, settingsdb.AddTariffParams{TenantID: t.ID, Code: b.Code, Name: b.Name, DepartmentID: b.department, TaxRuleID: b.tax, PricePaise: b.PricePaise, Active: true})
		if errors.Is(err, pgx.ErrNoRows) {
			return errCode
		}
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "tariff_added", "tariff", id.String(), map[string]string{"code": b.Code, "pricePaise": strconv.FormatInt(b.PricePaise, 10)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusCreated, map[string]any{"tariff": Tariff{id, b.Code, b.Name, b.department, b.tax, b.PricePaise, nil, true}})
		return nil
	})
}

func (s *Service) handleEditTariff(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoTariff
	}
	var b tariffBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	if b.Active == nil {
		return httpx.Invalid(validate.Fields{"active": "This is required."})
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		if err := refs(ctx, tx, q, t, b.department, b.tax); err != nil {
			return err
		}
		n, err := q.EditTariff(ctx, settingsdb.EditTariffParams{TenantID: t.ID, ID: id, Name: b.Name, DepartmentID: b.department, TaxRuleID: b.tax, PricePaise: b.PricePaise, Active: *b.Active})
		if err != nil {
			return err
		}
		if n == 0 {
			return errNoTariff
		}
		if err := s.record(ctx, tx, r, "tariff_changed", "tariff", id.String(), map[string]string{"name": b.Name, "pricePaise": strconv.FormatInt(b.PricePaise, 10), "active": strconv.FormatBool(*b.Active)}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

type branchPriceBody struct {
	PricePaise *int64 `json:"pricePaise"` // nil: use the tariff's own price
}

func (b *branchPriceBody) Validate(f validate.Fields) {
	if b.PricePaise != nil && (*b.PricePaise < 0 || *b.PricePaise > maxPrice) {
		f.Add("pricePaise", "Enter ₹0 to ₹10,00,000.")
	}
}

func (s *Service) handleBranchPrice(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return errNoTariff
	}
	var b branchPriceBody
	if err := httpx.Decode(w, r, &b); err != nil {
		return err
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		br, err := s.branch(ctx, tx, t, r)
		if err != nil {
			return err
		}
		ok, err := q.TariffExists(ctx, settingsdb.TariffExistsParams{TenantID: t.ID, ID: id})
		if err != nil {
			return err
		}
		if !ok {
			return errNoTariff
		}
		price := "base"
		if b.PricePaise == nil {
			err = q.DropBranchPrice(ctx, settingsdb.DropBranchPriceParams{TenantID: t.ID, TariffID: id, BranchID: br.ID})
		} else {
			price = strconv.FormatInt(*b.PricePaise, 10)
			err = q.SetBranchPrice(ctx, settingsdb.SetBranchPriceParams{TenantID: t.ID, TariffID: id, BranchID: br.ID, PricePaise: *b.PricePaise})
		}
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, r, "branch_price_set", "tariff", id.String(), map[string]string{"branch": br.Name, "pricePaise": price}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}

// The price list as a spreadsheet: code, name, department, tax, price (₹), then one column per
// branch for that branch's own price.
var csvHead = []string{"code", "name", "department", "tax", "price"}

const branchCol = "price: "

func rupees(paise int64) string {
	if paise%100 == 0 {
		return strconv.FormatInt(paise/100, 10)
	}
	return fmt.Sprintf("%d.%02d", paise/100, paise%100)
}

var rupeeText = regexp.MustCompile(`^([0-9]{1,7})(\.([0-9]{1,2}))?$`)

// paiseOf reads "500", "499.5" or "1,250.00" as paise, never through a float.
func paiseOf(s string) (int64, bool) {
	m := rupeeText.FindStringSubmatch(strings.ReplaceAll(strings.TrimSpace(s), ",", ""))
	if m == nil {
		return 0, false
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64)
	frac := int64(0)
	if m[3] != "" {
		frac, _ = strconv.ParseInt((m[3] + "0")[:2], 10, 64)
	}
	p := whole*100 + frac
	return p, p <= maxPrice
}

type catalogue struct {
	branches []tenant.Branch
	deps     []tenant.Department
	rules    []settingsdb.TaxRulesRow
}

func (s *Service) catalogueOf(ctx context.Context, tx pgx.Tx, q *settingsdb.Queries, t tenant.Tenant) (c catalogue, err error) {
	if c.branches, err = tenant.BranchesOf(ctx, tx, t); err != nil {
		return c, err
	}
	if c.deps, err = tenant.DepartmentsOf(ctx, tx, t, nil); err != nil {
		return c, err
	}
	c.rules, err = q.TaxRules(ctx, t.ID)
	return c, err
}

func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		c, err := s.catalogueOf(ctx, tx, q, t)
		if err != nil {
			return err
		}
		rows, err := q.Tariffs(ctx, settingsdb.TariffsParams{TenantID: t.ID})
		if err != nil {
			return err
		}
		own, err := q.BranchPrices(ctx, t.ID)
		if err != nil {
			return err
		}
		prices := map[[2]uuid.UUID]int64{}
		for _, p := range own {
			prices[[2]uuid.UUID{p.TariffID, p.BranchID}] = p.PricePaise
		}
		head := slices.Clone(csvHead)
		for _, b := range c.branches {
			head = append(head, branchCol+b.Name)
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="price-list.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		out := csv.NewWriter(w)
		if err := out.Write(head); err != nil {
			return err
		}
		for _, x := range rows {
			if !x.Active {
				continue
			}
			dep, tax := "", ""
			for _, d := range c.deps {
				if x.DepartmentID != nil && d.ID == *x.DepartmentID {
					dep = d.Name
				}
			}
			for _, rule := range c.rules {
				if rule.ID == x.TaxRuleID {
					tax = rule.Service
				}
			}
			line := []string{x.Code, x.Name, dep, tax, rupees(x.PricePaise)}
			for _, b := range c.branches {
				v := ""
				if p, ok := prices[[2]uuid.UUID{x.ID, b.ID}]; ok {
					v = rupees(p)
				}
				line = append(line, v)
			}
			for i := range line {
				line[i] = audit.CSVCell(line[i])
			}
			if err := out.Write(line); err != nil {
				return err
			}
		}
		out.Flush()
		return out.Error()
	})
}

const (
	maxCSV      = 1 << 20
	maxRows     = 2000
	maxProblems = 100 // shown; the message gives the total
)

func tooBig(err error) bool {
	var e *http.MaxBytesError
	return errors.As(err, &e)
}

var errNotCSV = &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "not_csv", Message: "Upload a .csv file."}

type csvRow struct {
	code, name string
	dep        *uuid.UUID
	tax        uuid.UUID
	price      int64
	branch     map[uuid.UUID]*int64 // nil value: drop that branch's own price
}

// read checks every row; problems are keyed "row.column" (row 1 is the header), so the page can
// list them all at once.
func (c catalogue) read(raw io.Reader) ([]csvRow, validate.Fields, int, error) {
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
		return nil, bad, problems, nil //nolint:nilerr // a bad file is the user's problem, shown as such
	}
	for i := range head {
		head[i] = strings.TrimSpace(strings.TrimPrefix(head[i], "\ufeff"))
	}
	if len(head) < len(csvHead) || !slices.EqualFunc(head[:len(csvHead)], csvHead, strings.EqualFold) {
		put("1.file", "The first row must be: "+strings.Join(csvHead, ", ")+". Download the template.")
		return nil, bad, problems, nil
	}
	branchOf := map[int]uuid.UUID{}
	for i, h := range head[len(csvHead):] {
		name, ok := strings.CutPrefix(strings.ToLower(h), branchCol)
		j := slices.IndexFunc(c.branches, func(b tenant.Branch) bool { return strings.EqualFold(b.Name, strings.TrimSpace(name)) })
		if !ok || j < 0 {
			put("1."+h, "Unknown column. Branch columns look like \"price: Main\".")
			continue
		}
		branchOf[len(csvHead)+i] = c.branches[j].ID
	}
	var out []csvRow
	seen := map[string]int{}
	for n := 2; ; n++ {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		at := func(col string) string { return fmt.Sprintf("%d.%s", n, col) }
		if err != nil {
			put(at("file"), "This row can't be read: check its quotes.")
			break
		}
		if len(out) >= maxRows {
			put(at("file"), fmt.Sprintf("At most %d rows at a time.", maxRows))
			break
		}
		for len(rec) < len(head) {
			rec = append(rec, "")
		}
		row := csvRow{code: strings.ToUpper(strings.TrimSpace(rec[0])), name: strings.TrimSpace(rec[1]), branch: map[uuid.UUID]*int64{}}
		if !tariffCode.MatchString(row.code) {
			put(at("code"), "Use up to 20 capital letters, digits or -.")
		} else if first, dup := seen[row.code]; dup {
			put(at("code"), fmt.Sprintf("Same code as row %d.", first))
		} else {
			seen[row.code] = n
		}
		f := validate.Fields{}
		if f.Text("name", &row.name, 120); f["name"] != "" {
			put(at("name"), f["name"])
		}
		if dep := strings.TrimSpace(rec[2]); dep != "" {
			var match []tenant.Department
			for _, d := range c.deps {
				if strings.EqualFold(d.Name, dep) {
					match = append(match, d)
				}
			}
			switch len(match) {
			case 0:
				put(at("department"), "No department with this name.")
			case 1:
				row.dep = &match[0].ID
			default:
				put(at("department"), "More than one branch has a department with this name; leave it empty and set it on the page.")
			}
		}
		i := slices.IndexFunc(c.rules, func(x settingsdb.TaxRulesRow) bool { return strings.EqualFold(x.Service, strings.TrimSpace(rec[3])) })
		if i < 0 {
			put(at("tax"), "Use a tax type from Tax & billing, spelled the same.")
		} else {
			row.tax = c.rules[i].ID
		}
		if p, ok := paiseOf(rec[4]); ok {
			row.price = p
		} else {
			put(at("price"), "Enter rupees, like 500 or 499.50 (at most 10,00,000).")
		}
		for col, b := range branchOf {
			v := strings.TrimSpace(rec[col])
			if v == "" {
				row.branch[b] = nil
				continue
			}
			if p, ok := paiseOf(v); ok {
				row.branch[b] = &p
			} else {
				put(at(head[col]), "Enter rupees, or leave it empty for the main price.")
			}
		}
		out = append(out, row)
	}
	if len(out) == 0 && len(bad) == 0 {
		put("2.file", "There are no rows under the header.")
	}
	return out, bad, problems, nil
}

// handleImport adds or updates every row by its code, or changes nothing if any row is wrong.
func (s *Service) handleImport(w http.ResponseWriter, r *http.Request) error {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || (ct != "text/csv" && ct != "application/vnd.ms-excel") {
		return errNotCSV
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCSV))
	if tooBig(err) {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_big", Message: "The file is over 1 MB. Split it into smaller files."}
	}
	if err != nil {
		return fmt.Errorf("read csv: %w", err)
	}
	ctx, t := r.Context(), tenant.From(r.Context())
	return s.in(ctx, t, func(tx pgx.Tx, q *settingsdb.Queries) error {
		c, err := s.catalogueOf(ctx, tx, q, t)
		if err != nil {
			return err
		}
		if len(c.rules) == 0 {
			return errTaxFirst
		}
		rows, bad, problems, err := c.read(bytes.NewReader(raw))
		if err != nil {
			return err
		}
		if problems > 0 {
			msg := "Nothing was imported: 1 problem to fix."
			if problems > 1 {
				msg = fmt.Sprintf("Nothing was imported: %d problems to fix.", problems)
			}
			if problems > len(bad) {
				msg = fmt.Sprintf("Nothing was imported: %d problems to fix; the first %d are listed.", problems, len(bad))
			}
			return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "csv_invalid", Message: msg, Fields: bad}
		}
		added := 0
		for _, x := range rows {
			existed, err := q.TariffCodeTaken(ctx, settingsdb.TariffCodeTakenParams{TenantID: t.ID, Code: x.code})
			if err != nil {
				return err
			}
			if !existed {
				added++
			}
			id, err := q.UpsertTariff(ctx, settingsdb.UpsertTariffParams{TenantID: t.ID, Code: x.code, Name: x.name, DepartmentID: x.dep, TaxRuleID: x.tax, PricePaise: x.price})
			if err != nil {
				return err
			}
			for b, p := range x.branch {
				if p == nil {
					err = q.DropBranchPrice(ctx, settingsdb.DropBranchPriceParams{TenantID: t.ID, TariffID: id, BranchID: b})
				} else {
					err = q.SetBranchPrice(ctx, settingsdb.SetBranchPriceParams{TenantID: t.ID, TariffID: id, BranchID: b, PricePaise: *p})
				}
				if err != nil {
					return err
				}
			}
		}
		if err := s.record(ctx, tx, r, "tariffs_imported", "tenant", t.ID.String(), map[string]string{"rows": strconv.Itoa(len(rows)), "added": strconv.Itoa(added)}); err != nil {
			return err
		}
		httpx.Write(w, http.StatusOK, map[string]any{"rows": len(rows), "added": added, "updated": len(rows) - added})
		return nil
	})
}
