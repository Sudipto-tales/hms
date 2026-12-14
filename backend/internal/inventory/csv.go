package inventory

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
	"hms/internal/hospitalauth"
	"hms/internal/httpx"
	"hms/internal/inventory/inventorydb"
	"hms/internal/validate"
)

// Excel users save the sheet as CSV: Excel's "CSV UTF-8" keeps Indian-language names.
var csvHead = []string{"code", "name", "kind", "generic", "manufacturer", "form", "strength", "base unit", "pack 1", "size 1", "pack 2", "size 2",
	"hsn", "gst %", "schedule", "barcode", "category", "batch tracked", "chargeable"}

const (
	maxCSV      = 2 << 20
	maxRows     = 5000
	maxProblems = 100
)

var (
	errNotCSV = &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "not_csv", Message: "Upload a .csv file. In Excel: File › Save As › CSV UTF-8."}
	errBigCSV = &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "too_big", Message: "The file is over 2 MB. Split it into smaller files."}
)

func yesNo(s string, def bool) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return def, true
	case "yes", "y", "true", "1":
		return true, true
	case "no", "n", "false", "0":
		return false, true
	}
	return false, false
}

func gstOf(s string) (int32, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	n, err := strconv.ParseInt(s, 10, 16)
	if err != nil {
		return 0, false
	}
	bp := int32(n) * 100
	return bp, slices.Contains(GSTRates, bp)
}

type row struct {
	fields
	category string // name; a new one is added
}

// read checks every row; problems are keyed "row.column" (row 1 is the header).
func read(raw io.Reader) ([]row, validate.Fields, int) {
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
	if len(head) != len(csvHead) || !slices.EqualFunc(head, csvHead, strings.EqualFold) {
		put("1.file", "The first row must be: "+strings.Join(csvHead, ", ")+". Download the template.")
		return nil, bad, problems
	}
	var out []row
	seen, barcodes := map[string]int{}, map[string]int{}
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
		for len(rec) < len(csvHead) {
			rec = append(rec, "")
		}
		c := func(i int) string { return strings.TrimSpace(rec[i]) }
		x := row{fields: fields{Code: c(0), Name: c(1), Kind: strings.ToLower(c(2)), Generic: c(3), Manufacturer: c(4), Form: c(5), Strength: c(6),
			BaseUnit: c(7), HSN: c(12), Schedule: c(14), Barcode: c(15)}, category: c(16)}
		for i := 8; i <= 10; i += 2 {
			if c(i) == "" && c(i+1) == "" {
				continue
			}
			size, err := strconv.ParseInt(strings.ReplaceAll(c(i+1), ",", ""), 10, 32)
			if err != nil {
				put(at(csvHead[i+1]), "Enter how many base units the pack holds.")
				continue
			}
			x.Units = append(x.Units, Unit{c(i), int32(size)})
		}
		if bp, ok := gstOf(c(13)); ok {
			x.GSTBp = bp
		} else {
			put(at("gst %"), "Enter 0, 5, 18 or 40.")
			x.GSTBp = 0
		}
		medical := x.Kind == "medicine" || x.Kind == "reagent"
		var ok bool
		if x.BatchTracked, ok = yesNo(c(17), medical); !ok {
			put(at("batch tracked"), "Enter yes or no.")
		}
		if x.Chargeable, ok = yesNo(c(18), true); !ok {
			put(at("chargeable"), "Enter yes or no.")
		}
		if len([]rune(x.category)) > 60 {
			put(at("category"), "Use up to 60 letters.")
		}
		f := validate.Fields{}
		x.check(f)
		cols := map[string]string{"code": "code", "name": "name", "kind": "kind", "generic": "generic", "manufacturer": "manufacturer", "form": "form",
			"strength": "strength", "hsn": "hsn", "gstBp": "gst %", "schedule": "schedule", "barcode": "barcode", "baseUnit": "base unit", "units": "pack 1"}
		for k, v := range f {
			if k == "gstBp" {
				continue // reported above
			}
			put(at(cols[k]), v)
		}
		if first, dup := seen[x.Code]; dup && x.Code != "" {
			put(at("code"), fmt.Sprintf("Same code as row %d.", first))
		}
		seen[x.Code] = n
		if x.Barcode != "" {
			if first, dup := barcodes[x.Barcode]; dup {
				put(at("barcode"), fmt.Sprintf("Same barcode as row %d.", first))
			}
			barcodes[x.Barcode] = n
		}
		out = append(out, x)
	}
	if len(out) == 0 && problems == 0 {
		put("2.file", "There are no rows under the header.")
	}
	return out, bad, problems
}

// handleImport adds or updates every row by its code, or changes nothing if any row is wrong.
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
	rows, bad, problems := read(bytes.NewReader(raw))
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
	ctx, p := r.Context(), hospitalauth.From(r.Context())
	added := 0
	err = s.in(ctx, func(tx pgx.Tx, q *inventorydb.Queries) error {
		cats, err := q.Categories(ctx)
		if err != nil {
			return fmt.Errorf("categories: %w", err)
		}
		for n, x := range rows {
			if x.category != "" {
				i := slices.IndexFunc(cats, func(c inventorydb.ItemCategory) bool { return strings.EqualFold(c.Name, x.category) })
				if i < 0 {
					c, err := q.AddCategory(ctx, x.category)
					if err != nil {
						return fmt.Errorf("add category: %w", err)
					}
					cats = append(cats, c)
					i = len(cats) - 1
				}
				x.fields.category = &cats[i].ID
			}
			old, err := q.ByCode(ctx, x.Code)
			var id = &old.ID
			if errors.Is(err, pgx.ErrNoRows) {
				id = nil
				added++
			} else if err != nil {
				return fmt.Errorf("by code: %w", err)
			}
			if _, err := save(ctx, q, id, &x.fields, nil, p.User.ID); err != nil {
				var e *httpx.Error
				if errors.As(err, &e) {
					return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: "csv_invalid", Message: "Nothing was imported: 1 problem to fix.",
						Fields: validate.Fields{fmt.Sprintf("%d.%s", n+2, map[string]string{"code_taken": "code", "barcode_taken": "barcode"}[e.Code]): e.Message}}
				}
				return err
			}
		}
		return s.record(ctx, tx, r, "imported", "tenant", "", map[string]string{"rows": strconv.Itoa(len(rows)), "added": strconv.Itoa(added)})
	})
	if err != nil {
		return err
	}
	httpx.Write(w, http.StatusOK, map[string]any{"rows": len(rows), "added": added, "updated": len(rows) - added})
	return nil
}

// handleExport gives every item in the upload's layout; with no items it is the empty template.
func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	return s.in(ctx, func(_ pgx.Tx, q *inventorydb.Queries) error {
		rows, err := q.List(ctx, inventorydb.ListParams{Status: "all", Lim: 100000})
		if err != nil {
			return fmt.Errorf("items: %w", err)
		}
		items, err := withUnits(ctx, q, rows)
		if err != nil {
			return err
		}
		cats, err := q.Categories(ctx)
		if err != nil {
			return fmt.Errorf("categories: %w", err)
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="item-list.csv"`)
		w.Header().Set("Cache-Control", "no-store")
		out := csv.NewWriter(w)
		if err := out.Write(csvHead); err != nil {
			return err
		}
		yes := map[bool]string{true: "yes", false: "no"}
		for _, x := range items {
			cat := ""
			for _, c := range cats {
				if x.CategoryID != nil && c.ID == *x.CategoryID {
					cat = c.Name
				}
			}
			sched := strings.ToUpper(x.Schedule)
			if sched == "NONE" {
				sched = ""
			}
			line := []string{x.Code, x.Name, x.Kind, x.Generic, x.Manufacturer, x.Form, x.Strength, x.BaseUnit, "", "", "", "",
				x.HSN, strconv.Itoa(int(x.GSTBp / 100)), sched, x.Barcode, cat, yes[x.BatchTracked], yes[x.Chargeable]}
			for i, u := range x.Units[:min(2, len(x.Units))] {
				line[8+2*i], line[9+2*i] = u.Name, strconv.Itoa(int(u.PerBase))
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
