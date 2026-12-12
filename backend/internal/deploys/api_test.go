package deploys_test

import (
	"cmp"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hms/internal/apitest"
	"hms/migrations"
)

const path = "/api/v1/platform/deployments"

func TestDeployments(t *testing.T) {
	s := apitest.New(t)
	ctx := context.Background()
	if _, err := s.Deps.DB.Exec(ctx, "DELETE FROM deployments"); err != nil {
		t.Fatal(err)
	}
	owner := s.As("owner")
	b := owner.Do("GET", path, nil).Want(t, 200, "").Body
	if b["live"].(map[string]any)["api"] != nil || len(b["releases"].([]any)) != 0 {
		t.Fatal("nothing recorded yet:", b)
	}
	sc := b["schema"].(map[string]any)
	if sc["version"] != float64(migrations.Latest()) || sc["expected"] != sc["version"] || !strings.HasPrefix(sc["name"].(string), "0000") {
		t.Fatal("the schema the database has and the code expects:", sc)
	}

	start := func(service, version string, at time.Duration) {
		t.Helper()
		s.Ships.Cfg.Version = version
		s.Ships.Now = func() time.Time { return time.Now().Add(at) }
		if err := s.Ships.Record(ctx, service); err != nil {
			t.Fatal(err)
		}
	}
	start("api", "v1.0.0", -2*time.Hour)
	start("worker", "v1.0.0", -2*time.Hour)
	start("api", "v1.1.0", -time.Minute)
	start("api", "v1.1.0", 0) // a restart is not a new release
	start("worker", "v1.1.0", 0)

	b = owner.Do("GET", path, nil).Want(t, 200, "").Body
	live := b["live"].(map[string]any)
	if live["api"].(map[string]any)["version"] != "v1.1.0" || live["worker"].(map[string]any)["version"] != "v1.1.0" {
		t.Fatal("the live version is shown:", live)
	}
	rel := b["releases"].([]any)
	if len(rel) != 2 {
		t.Fatal("one row a release:", rel)
	}
	first, second := rel[0].(map[string]any), rel[1].(map[string]any)
	if first["version"] != "v1.1.0" || first["status"] != "live" || first["starts"] != float64(3) || second["status"] != "previous" || first["by"] != cmp.Or(s.Ships.Cfg.DeployedBy, "unknown") {
		t.Fatal(first, second)
	}

	s.As("developer").Do("GET", path, nil).Want(t, 200, "")
	for _, role := range []string{"finance", "support", "viewer"} {
		s.As(role).Do("GET", path, nil).Want(t, 403, "forbidden")
	}
	slug := "d" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Dep")
	s.Hospital(slug).Do("GET", path, nil).Want(t, 403, "wrong_origin")
}
