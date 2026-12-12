package audit

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestParseFilter(t *testing.T) {
	u := uuid.NewString()
	f, err := ParseFilter(httptest.NewRequest("GET", "/audit?user="+u+"&action=platform.team.&target=tenant:abc&from=2026-12-01&to=2026-12-01", nil))
	if err != nil {
		t.Fatal(err)
	}
	if f.User.String() != u || f.Action != "platform.team." || f.TargetType != "tenant" || f.TargetID != "abc" {
		t.Fatalf("%+v", f)
	}
	// A day is a day in India, and "to" takes the whole day.
	if f.Since.UTC().Format(time.RFC3339) != "2026-11-30T18:30:00Z" || f.Until.Sub(f.Since) != 24*time.Hour {
		t.Fatal(f.Since, f.Until)
	}
	for _, bad := range []string{"user=ravi", "action=50%25", "action=a_b", "target=tenant", "target=:x", "from=12/01/2026", "from=2026-12-02&to=2026-12-01", "before=abc", "before=1_x"} {
		if _, err := ParseFilter(httptest.NewRequest("GET", "/audit?"+bad, nil)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

func TestCSVCantRunFormulas(t *testing.T) {
	u := uuid.New()
	var b bytes.Buffer
	rows := []Row{{At: time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC), UserID: &u, By: "=HYPERLINK(\"x\")", Action: "a", TargetType: "tenant", TargetID: "+91", IP: "@1", Details: []byte(`{"a":"b, c"}`)},
		{At: time.Now(), UserID: &u, Action: "b"}}
	if err := writeCSV(&b, rows); err != nil {
		t.Fatal(err)
	}
	got, err := csv.NewReader(&b).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1][0] != "2026-12-01 10:00:00" || got[1][1] != `'=HYPERLINK("x")` || got[1][4] != "'+91" || got[1][5] != "'@1" || got[1][6] != `{"a":"b, c"}` {
		t.Fatal(got)
	}
	if got[2][1] != u.String() {
		t.Fatal("a name that isn't known shows the id:", got[2])
	}
}

// Doc i10: the audit list stays under 300 ms with a million rows. Rolled back afterwards.
func TestListIsFastWithAMillionRows(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	ctx := context.Background()
	inTx(t, func(tx pgx.Tx) {
		ravi, hospital := uuid.New(), uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO platform_audit_log (seq, at, user_id, action, target_type, target_id, ip, user_agent, details, hash)
			SELECT 1000000000000 + i, now() - (i * interval '30 seconds'),
				CASE WHEN i % 50 = 0 THEN $1::uuid ELSE gen_random_uuid() END,
				(ARRAY['platform.login', 'platform.tenant.updated', 'platform.team.invited', 'platform.payment.verified'])[1 + i % 4],
				'tenant', CASE WHEN i % 1000 = 0 THEN $2::text ELSE (i % 3000)::text END,
				'10.0.0.1', 'Firefox', '{"plan":"Hospital Pro"}', '\x00'
			FROM generate_series(1, 1000000) i`, ravi, hospital.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, "ANALYZE platform_audit_log"); err != nil {
			t.Fatal(err)
		}
		since, until := time.Now().AddDate(-2, 0, 0), time.Now().Add(time.Hour)
		day := time.Now().AddDate(0, 0, -10)
		target := Filter{TargetType: "tenant", TargetID: hospital.String(), Since: since, Until: until}
		for name, f := range map[string]Filter{
			"newest":            {Since: since, Until: until},
			"one person":        {User: &ravi, Since: since, Until: until},
			"one person, a day": {User: &ravi, Since: day, Until: day.Add(24 * time.Hour)},
			"one hospital":      target,
			"an action":         {Action: "platform.team.", Since: since, Until: until},
			"an action nobody":  {Action: "platform.nothing.", Since: since, Until: until},
			"one old day":       {Since: time.Now().AddDate(0, -10, 0), Until: time.Now().AddDate(0, -10, 1)},
		} {
			if _, err := List(ctx, tx, f, PageSize+1); err != nil { // first run: warm, as a page in use is
				t.Fatal(err)
			}
			start := time.Now()
			rows, err := List(ctx, tx, f, PageSize+1)
			took := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			if took > 300*time.Millisecond {
				t.Errorf("%s: %v for %d rows", name, took, len(rows))
			}
			if name == "one person" && len(rows) != PageSize+1 {
				t.Errorf("%s: %d rows", name, len(rows))
			}
		}

		// Paging walks every row once, in order.
		seen, f := 0, target
		var last *Row
		for {
			rows, err := List(ctx, tx, f, PageSize+1)
			if err != nil {
				t.Fatal(err)
			}
			page, next := Page(rows)
			for i := range page {
				newer := last != nil && (page[i].At.After(last.At) || page[i].At.Equal(last.At) && page[i].Seq >= last.Seq)
				if newer {
					t.Fatal("out of order")
				}
				last = &page[i]
			}
			seen += len(page)
			if next == "" {
				break
			}
			r := httptest.NewRequest("GET", "/audit?target=tenant:"+hospital.String()+"&before="+next, nil)
			if f, err = ParseFilter(r); err != nil {
				t.Fatal(err)
			}
			f.Since = since
		}
		if seen != 1000 {
			t.Fatal("paged over", seen, "rows")
		}
	})
}

func TestTenantListSeesOnlyItsHospital(t *testing.T) {
	ctx := context.Background()
	inTx(t, func(tx pgx.Tx) {
		var sun, moon uuid.UUID
		for _, id := range []*uuid.UUID{&sun, &moon} {
			if err := tx.QueryRow(ctx, "INSERT INTO tenants (slug, name) VALUES ($1, 'H') RETURNING id", "a"+strings.ReplaceAll(uuid.NewString(), "-", "")[:12]).Scan(id); err != nil {
				t.Fatal(err)
			}
			if err := Tenant(ctx, tx, *id, Event{At: time.Now(), Action: "test.one", TargetType: "x", TargetID: id.String()}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", sun.String()); err != nil {
			t.Fatal(err)
		}
		rows, err := ListTenant(ctx, tx, Filter{Since: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].TargetID != sun.String() {
			t.Fatal(rows)
		}
	})
}
