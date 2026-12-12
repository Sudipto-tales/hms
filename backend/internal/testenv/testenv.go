// Package testenv connects tests to the real test Postgres and Redis started by `make check`.
package testenv

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"hms/internal/config"
	"hms/internal/files"
	"hms/internal/platform"
)

// Open fails the test when the test services are missing: a skipped test would look like a pass.
func Open(t *testing.T) (config.Config, *platform.Deps) {
	t.Helper()
	app, admin, redis := need(t, "TEST_DATABASE_URL"), need(t, "TEST_ADMIN_DATABASE_URL"), need(t, "TEST_REDIS_ADDR")
	cfg := config.Config{Env: "local", Version: "test", DatabaseURL: app, AdminDatabaseURL: admin, RedisAddr: redis, BaseDomain: "localhost",
		ConsoleURL: "http://admin.localhost:5173", SMTPFrom: "HMS <no-reply@hms.localhost>",
		S3Bucket: "hms-test", S3Region: "ap-south-1", S3Key: "hmslocal", S3Secret: "hmslocalsecret", S3Endpoint: need(t, "TEST_S3_ENDPOINT"),
		MasterKeys: "test:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("t"), 32))}
	deps, err := platform.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open test services: %v", err)
	}
	t.Cleanup(deps.Close)

	var name string
	if err := deps.DB.QueryRow(context.Background(), "SELECT current_database()").Scan(&name); err != nil {
		t.Fatalf("test database: %v", err)
	}
	if name != "hms_test" {
		t.Fatalf("refusing to run tests on database %q", name)
	}
	return cfg, deps
}

// Files opens the test file storage.
func Files(t *testing.T, cfg config.Config, deps *platform.Deps) *files.Store {
	t.Helper()
	s, err := files.Open(cfg, deps.Redis)
	if err == nil {
		err = s.MakeBucket(context.Background())
	}
	if err != nil {
		t.Fatalf("file storage: %v", err)
	}
	return s
}

// Owner signs in as the tables' owner, for setup the app itself isn't allowed to do.
func Owner(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(context.Background(), need(t, "TEST_OWNER_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func need(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Fatalf("%s is not set: run `make check` or `make test`", name)
	}
	return v
}
