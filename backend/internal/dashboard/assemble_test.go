package dashboard

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/hospitalauth"
	"hms/internal/subscription"
	"hms/internal/syscheck"
	"hms/internal/tenant"
)

func TestAssemble(t *testing.T) {
	sun, moon, star, new := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	hospitals := []tenant.Tenant{
		{ID: sun, Name: "Sun", Slug: "sun", Status: "live", Category: "hospital"},
		{ID: moon, Name: "Moon", Slug: "moon", Status: "live", Category: "clinic"},
		{ID: star, Name: "Star", Slug: "star", Status: "inactive", Category: "hospital"},
		{ID: new, Name: "New", Slug: "new", Status: "setup", Category: "hospital"},
	}
	now := time.Now()
	billing := subscription.Board{
		Subscriptions: []subscription.BoardRow{
			{TenantID: sun, Name: "Sun", Status: "active", DaysLeft: 5, RenewsAt: now.AddDate(0, 0, 5), MonthlyPaise: 833250},
			{TenantID: moon, Name: "Moon", Status: "grace", DaysLeft: -2, MonthlyPaise: 100000},
			{TenantID: star, Name: "Star", Status: "active", DaysLeft: 40, MonthlyPaise: 999999}, // switched off: no revenue
			{TenantID: new, Name: "New", Status: "trial", DaysLeft: 9, MonthlyPaise: 50000},
		},
		Payments:  []subscription.BoardPayment{{TenantID: sun, TenantName: "Sun", AmountPaise: 11798800, Method: "bank", UTR: "HDFC1"}},
		Approvals: 2,
	}
	waiting := []hospitalauth.WaitingReset{{TenantID: moon, Hospital: "Moon", UserName: "Asha"}}
	b := assemble(hospitals, billing, waiting, []string{"hospital", "clinic", "pharmacy"}, Board{})

	if b.Tiles.Live != 2 || b.Tiles.Total != 4 || b.Tiles.Stuck != 1 || b.Tiles.Renewing7 != 1 || *b.Tiles.Payments != 3 || *b.Tiles.Requests != 1 {
		t.Fatalf("%+v", b.Tiles)
	}
	if b.Tiles.MRRPaise != 933250 {
		t.Fatal("MRR counts live hospitals that pay:", b.Tiles.MRRPaise)
	}
	if b.Categories[0] != (Category{"hospital", 1, 3, 833250}) || b.Categories[1] != (Category{"clinic", 1, 1, 100000}) || b.Categories[2].Total != 0 {
		t.Fatalf("%+v", b.Categories)
	}
	if b.Subs["active"] != 2 || b.Subs["grace"] != 1 || b.Subs["expired"] != 0 {
		t.Fatal(b.Subs)
	}
	var kinds []string
	for _, i := range b.Attention {
		kinds = append(kinds, i.Kind)
	}
	want := []string{"setup", "approval", "payment", "reset", "grace", "renewing"}
	if len(kinds) != len(want) {
		t.Fatal(kinds)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatal("most urgent first:", kinds)
		}
	}
}

func TestAssembleEmpty(t *testing.T) {
	b := assemble(nil, subscription.Board{}, nil, nil, Board{})
	if b.Attention == nil || b.Tiles.Total != 0 || *b.Tiles.Payments != 0 {
		t.Fatalf("%+v", b)
	}
}

type fakeChecks struct {
	r syscheck.Report
	n int
}

func (f fakeChecks) Report(context.Context) (syscheck.Report, error) { return f.r, nil }
func (f fakeChecks) OpenAlerts(context.Context) (int, error)         { return f.n, nil }

func TestChecksComeFirst(t *testing.T) {
	rows := []syscheck.Row{{Key: "a", Name: "A", Status: syscheck.Warn}, {Key: "b", Name: "B", Status: syscheck.OK}, {Key: "c", Name: "C", Status: syscheck.Fail}}
	s := &Service{Checks: fakeChecks{syscheck.Report{Groups: []syscheck.Group{{Checks: rows}}}, 2}}
	b := Board{Attention: []Item{{Kind: "payment"}}}
	s.addChecks(context.Background(), &b)
	var got []string
	for _, i := range b.Attention {
		got = append(got, i.Kind+":"+i.Check)
	}
	if strings.Join(got, " ") != "check:c check:a payment:" || *b.Tiles.Alerts != 2 {
		t.Fatal("failures, then warnings, then the rest:", got)
	}
}
