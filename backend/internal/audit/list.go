package audit

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/audit/auditdb"
	"hms/internal/httpx"
	"hms/internal/validate"
)

const (
	PageSize  = 50
	ExportMax = 50_000
)

// India for now (decision 06): "from" and "to" dates are days in India.
var zone = time.FixedZone("IST", 5*3600+1800)

// Filter is one audit search. Zero fields don't filter.
type Filter struct {
	User       *uuid.UUID
	Action     string // a prefix: "platform.team." finds every team action
	TargetType string
	TargetID   string
	Since      time.Time
	Until      time.Time
	beforeAt   *time.Time
	beforeSeq  int64
}

// ParseFilter reads ?user=&action=&target=type:id&from=YYYY-MM-DD&to=YYYY-MM-DD&before=cursor.
func ParseFilter(r *http.Request) (f Filter, err error) {
	q := r.URL.Query()
	bad := validate.Fields{}
	if v := q.Get("user"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			bad["user"] = "Choose a person from the list."
		}
		f.User = &id
	}
	f.Action = strings.TrimSpace(q.Get("action"))
	if len(f.Action) > 100 || strings.ContainsAny(f.Action, "%_\\") {
		bad["action"] = "Use letters, dots and hyphens only."
	}
	if v := q.Get("target"); v != "" {
		typ, id, ok := strings.Cut(v, ":")
		if !ok || typ == "" || id == "" || len(v) > 200 {
			bad["target"] = "Use type:id, for example tenant:…"
		}
		f.TargetType, f.TargetID = typ, id
	}
	f.Since, f.Until = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Now().Add(24*time.Hour)
	day := func(name string, into *time.Time, plus int) {
		if v := q.Get(name); v != "" {
			d, err := time.ParseInLocation(time.DateOnly, v, zone)
			if err != nil {
				bad[name] = "Use a date like 2026-12-31."
				return
			}
			*into = d.AddDate(0, 0, plus)
		}
	}
	day("from", &f.Since, 0)
	day("to", &f.Until, 1) // the whole "to" day
	if !f.Until.After(f.Since) {
		bad["to"] = "The end date is before the start."
	}
	if v := q.Get("before"); v != "" {
		at, seq, ok := strings.Cut(v, "_")
		ns, err1 := strconv.ParseInt(at, 10, 64)
		n, err2 := strconv.ParseInt(seq, 10, 64)
		if !ok || err1 != nil || err2 != nil {
			bad["before"] = "This page link is broken. Start from the first page."
		}
		t := time.Unix(0, ns)
		f.beforeAt, f.beforeSeq = &t, n
	}
	if len(bad) > 0 {
		return f, httpx.Invalid(bad)
	}
	return f, nil
}

// Row is one audit line as the pages show it.
type Row struct {
	Seq        int64           `json:"seq"`
	At         time.Time       `json:"at"`
	UserID     *uuid.UUID      `json:"userId"`
	By         string          `json:"by"` // empty: the system, or someone signed out
	Action     string          `json:"action"`
	TargetType string          `json:"targetType"`
	TargetID   string          `json:"targetId"`
	IP         string          `json:"ip"`
	Details    json.RawMessage `json:"details"`
}

func (f Filter) params(n int) auditdb.ListParams {
	p := auditdb.ListParams{UserID: f.User, TargetID: f.TargetID, Since: f.Since, Until: f.Until, BeforeAt: f.beforeAt, BeforeSeq: f.beforeSeq, N: int32(n)} //nolint:gosec // n is at most ExportMax+1
	if f.Action != "" {
		p.Action = &f.Action
	}
	if f.TargetType != "" {
		p.TargetType = &f.TargetType
	}
	return p
}

// List is the platform log, newest first: up to n rows.
func List(ctx context.Context, tx pgx.Tx, f Filter, n int) ([]Row, error) {
	q := auditdb.New(tx)
	if err := q.CustomPlans(ctx); err != nil {
		return nil, fmt.Errorf("audit list: %w", err)
	}
	rows, err := q.List(ctx, f.params(n))
	if err != nil {
		return nil, fmt.Errorf("audit list: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{r.Seq, r.At, r.UserID, "", r.Action, r.TargetType, r.TargetID, r.Ip, r.Details})
	}
	return out, nil
}

// ListTenant is the hospital's own log; tx must be InTenant.
func ListTenant(ctx context.Context, tx pgx.Tx, f Filter, n int) ([]Row, error) {
	q := auditdb.New(tx)
	if err := q.CustomPlans(ctx); err != nil {
		return nil, fmt.Errorf("audit list: %w", err)
	}
	rows, err := q.ListTenant(ctx, auditdb.ListTenantParams(f.params(n)))
	if err != nil {
		return nil, fmt.Errorf("audit list: %w", err)
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		out = append(out, Row{r.Seq, r.At, r.UserID, "", r.Action, r.TargetType, r.TargetID, r.Ip, r.Details})
	}
	return out, nil
}

// Page cuts a list read with PageSize+1 rows to a page and the cursor for the next one.
func Page(rows []Row) (page []Row, next string) {
	if len(rows) <= PageSize {
		return rows, ""
	}
	last := rows[PageSize-1]
	return rows[:PageSize], fmt.Sprintf("%d_%d", last.At.UnixNano(), last.Seq)
}

// WriteCSV sends rows as a spreadsheet file.
func WriteCSV(w http.ResponseWriter, name string, rows []Row) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	return writeCSV(w, rows)
}

func writeCSV(out io.Writer, rows []Row) error {
	c := csv.NewWriter(out)
	if err := c.Write([]string{"Time (IST)", "By", "Action", "Target type", "Target", "IP", "Details"}); err != nil {
		return err
	}
	for _, r := range rows {
		by := r.By
		if by == "" && r.UserID != nil {
			by = r.UserID.String()
		}
		cells := []string{r.At.In(zone).Format("2006-01-02 15:04:05"), by, r.Action, r.TargetType, r.TargetID, r.IP, string(r.Details)}
		for i, v := range cells {
			cells[i] = cell(v)
		}
		if err := c.Write(cells); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func cell(v string) string { return CSVCell(v) }

// CSVCell stops a spreadsheet from running a value as a formula: names and targets are typed by people.
func CSVCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// FailedSignIns counts failed sign-ins, codes and re-checks across the console and every hospital.
func FailedSignIns(ctx context.Context, db auditdb.DBTX, since time.Time) (int, error) {
	n, err := auditdb.New(db).FailedSignIns(ctx, since)
	if err != nil {
		return 0, fmt.Errorf("failed sign-ins: %w", err)
	}
	return int(n), nil
}
