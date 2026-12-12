package dashboard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hms/internal/apitest"
)

const board = "/api/v1/platform/dashboard"

func TestRolesSeeTheirOwnWork(t *testing.T) {
	s := apitest.New(t)
	if err := s.Board.Forget(context.Background()); err != nil {
		t.Fatal(err)
	}
	for role, see := range map[string][3]bool{ // payments, requests, checks
		"owner": {true, true, true}, "finance": {true, false, false}, "support": {false, true, false}, "viewer": {false, false, false}, "developer": {false, false, true},
	} {
		r := s.As(role).Do("GET", board, nil).Want(t, 200, "").Body
		tiles := r["tiles"].(map[string]any)
		if (tiles["payments"] != nil) != see[0] || (tiles["requests"] != nil) != see[1] || (tiles["alerts"] != nil) != see[2] {
			t.Errorf("%s: %v", role, tiles)
		}
		checks := 0
		for _, i := range r["attention"].([]any) {
			k := i.(map[string]any)["kind"]
			if !see[0] && (k == "payment" || k == "approval") || !see[1] && k == "reset" || !see[2] && k == "check" {
				t.Errorf("%s sees %s", role, k)
			}
			if k == "check" {
				checks++
			}
		}
		if see[2] && checks == 0 {
			t.Errorf("%s: the test setup has no mail server, so Platform email fails and shows here", role)
		}
		if _, ok := r["activity"].([]any); !ok {
			t.Errorf("%s: no activity", role)
		}
	}
	slug := "d" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Dash")
	s.Hospital(slug).Do("GET", board, nil).Want(t, 403, "wrong_origin")
}

func TestCachedForAMinute(t *testing.T) {
	s := apitest.New(t)
	ctx := context.Background()
	owner := s.As("owner")
	if err := s.Board.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	total := func() float64 {
		return owner.Do("GET", board, nil).Want(t, 200, "").Body["tiles"].(map[string]any)["total"].(float64)
	}
	before := total()
	s.AddHospital("d"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], "Later")
	if total() != before {
		t.Fatal("the second look within a minute comes from the cache")
	}
	if err := s.Board.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if total() <= before {
		t.Fatal("after the cache, the new hospital counts")
	}
}
