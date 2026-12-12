package usage_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hms/internal/apitest"
)

const console = "/api/v1/platform"

type body = apitest.Body

var ctx = context.Background()

func logo(t *testing.T) apitest.Upload {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func onPlan(t *testing.T, s *apitest.Server, owner *apitest.Browser, plan string) (id string) {
	t.Helper()
	slug := "u" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	id = s.AddHospital(slug, "Hospital "+slug)
	var planID string
	if err := s.Deps.DB.QueryRow(ctx, "SELECT id::text FROM plans WHERE name = $1", plan).Scan(&planID); err != nil {
		t.Fatal(err)
	}
	owner.Do("POST", console+"/tenants/"+id+"/plan", body{"planId": planID}).Want(t, 204, "")
	return id
}

func storage(t *testing.T, b *apitest.Browser, id string) map[string]any {
	t.Helper()
	m, _ := b.Do("GET", console+"/tenants/"+id+"/usage", nil).Want(t, 200, "").Body["storage"].(map[string]any)
	return m
}

func TestUploadRaisesStorageUsed(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	sun, moon := onPlan(t, s, owner, "Hospital Pro"), onPlan(t, s, owner, "Hospital Pro")
	if st := storage(t, owner, sun); st["usedBytes"] != 0.0 || st["limitBytes"] != float64(200<<30) || st["warn"] != false {
		t.Fatal(st)
	}
	pic := logo(t)
	owner.Do("PUT", console+"/tenants/"+sun+"/theme", body{"displayName": "Sun", "primary": "#4f46e5", "accent": "#ec4899"}).Want(t, 200, "")
	owner.Do("PUT", console+"/tenants/"+sun+"/theme/logo", pic).Want(t, 200, "")
	if st := storage(t, owner, sun); st["usedBytes"] != float64(len(pic)) {
		t.Fatal(st)
	}
	// Another hospital's files are its own.
	if st := storage(t, owner, moon); st["usedBytes"] != 0.0 {
		t.Fatal(st)
	}
	owner.Do("DELETE", console+"/tenants/"+sun+"/theme/logo", nil).Want(t, 200, "")
	if st := storage(t, owner, sun); st["usedBytes"] != 0.0 {
		t.Fatal(st)
	}
}

func addFile(t *testing.T, s *apitest.Server, id string, size int64) {
	t.Helper()
	if _, err := s.Deps.DB.Exec(ctx, "INSERT INTO files (tenant_id, key, type, size, sha256, uploaded_by) VALUES ($1::uuid, 'tenant/' || $1::text || '/test/' || gen_random_uuid() || '.bin', 'application/octet-stream', $2, '\\x00', gen_random_uuid())", id, size); err != nil {
		t.Fatal(err)
	}
}

func TestStorageWarnsAndBlocks(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	id := onPlan(t, s, owner, "Hospital Pro")
	limit := int64(200) << 30
	addFile(t, s, id, limit*9/10)
	if st := storage(t, owner, id); st["percent"] != 90.0 || st["warn"] != true || st["full"] != false {
		t.Fatal(st)
	}
	hosp, err := s.Use.Tenants.Get(ctx, uuid.MustParse(id))
	if err != nil {
		t.Fatal(err)
	}
	room := func(size int64) error {
		return s.Deps.Data.InTenant(ctx, hosp.ID, func(tx pgx.Tx) error { return s.Use.Room(ctx, tx, hosp, size) })
	}
	if err := room(limit / 10); err != nil {
		t.Fatal("the last byte fits:", err)
	}
	if err := room(limit/10 + 1); err == nil || !strings.Contains(err.Error(), "storage_full") {
		t.Fatal("one byte too many must be refused:", err)
	}
	addFile(t, s, id, limit/10)
	if st := storage(t, owner, id); st["full"] != true || st["percent"] != 100.0 {
		t.Fatal(st)
	}
}

func TestNoPlanOrUnlimited(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	id := s.AddHospital("u"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], "No plan")
	if st := storage(t, owner, id); st["limitBytes"] != nil || st["warn"] != false {
		t.Fatal(st)
	}
	hosp, err := s.Use.Tenants.Get(ctx, uuid.MustParse(id))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Deps.Data.InTenant(ctx, hosp.ID, func(tx pgx.Tx) error { return s.Use.Room(ctx, tx, hosp, 1) }); err == nil {
		t.Fatal("a hospital without a plan stores nothing")
	}
}

func TestFeatureUseIsSavedNightly(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	sun, moon := onPlan(t, s, owner, "Hospital Pro"), onPlan(t, s, owner, "Hospital Pro")
	now := time.Now()
	clock := func() time.Time { return now }
	s.Use.Now = clock
	for range 3 {
		s.Use.Count(ctx, uuid.MustParse(sun), "lab")
	}
	s.Use.Count(ctx, uuid.MustParse(sun), "billing")
	s.Use.Count(ctx, uuid.MustParse(moon), "lab")

	features := func(id string) map[string]map[string]any {
		out := map[string]map[string]any{}
		r := owner.Do("GET", console+"/tenants/"+id+"/usage", nil).Want(t, 200, "")
		for _, f := range r.Body["features"].([]any) {
			m := f.(map[string]any)
			out[m["module"].(string)] = m
		}
		return out
	}
	if f := features(sun); f["lab"]["today"] != 3.0 || f["lab"]["days30"] != 3.0 || f["billing"]["today"] != 1.0 || len(f) != 2 {
		t.Fatal(f)
	}

	// The next day, the worker saves yesterday; twice changes nothing.
	now = now.Add(24 * time.Hour)
	for range 2 {
		if err := s.Use.Daily(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s.Use.Count(ctx, uuid.MustParse(sun), "lab")
	f := features(sun)
	if f["lab"]["today"] != 1.0 || f["lab"]["days30"] != 4.0 {
		t.Fatal(f)
	}
	if f := features(moon); f["lab"]["days30"] != 1.0 || len(f) != 1 {
		t.Fatal(f)
	}
	r := owner.Do("GET", console+"/tenants/"+sun+"/usage", nil).Want(t, 200, "").Body
	if db, _ := r["database"].(map[string]any); db == nil || db["bytes"].(float64) <= 0 {
		t.Fatal("the nightly run estimates the database:", r["database"])
	}

	// More than 30 days ago drops off.
	now = now.Add(31 * 24 * time.Hour)
	if f := features(sun); len(f) != 0 {
		t.Fatal(f)
	}
}

func TestPeopleAndBranches(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	id, err := uuid.Parse(onPlan(t, s, owner, "Hospital Pro"))
	if err != nil {
		t.Fatal(err)
	}
	hosp, err := s.Use.Tenants.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Use.Of(ctx, hosp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Logins.Limit == nil || r.Branches.Limit == nil || r.Roles == nil || r.Features == nil || r.Database != nil {
		t.Fatalf("%+v", r)
	}
}

func TestOnlyTheConsoleSeesUsage(t *testing.T) {
	s := apitest.New(t)
	owner := s.As("owner")
	id := onPlan(t, s, owner, "Hospital Pro")
	for _, role := range []string{"owner", "finance", "support", "viewer"} {
		s.As(role).Do("GET", console+"/tenants/"+id+"/usage", nil).Want(t, 200, "")
	}
	slug := "u" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	s.AddHospital(slug, "Star")
	s.Hospital(slug).Do("GET", console+"/tenants/"+id+"/usage", nil).Want(t, 403, "wrong_origin")
	owner.Do("GET", console+"/tenants/"+uuid.NewString()+"/usage", nil).Want(t, 404, "not_found")
	owner.Do("GET", console+"/tenants/nope/usage", nil).Want(t, 404, "not_found")
}
