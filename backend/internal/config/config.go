// Package config reads all settings from environment variables (Doc 04: nothing host-specific in code).
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string // local | staging | production
	Version     string
	Commit      string // APP_COMMIT, set by the deploy
	DeployedBy  string // DEPLOYED_BY, set by the deploy
	HTTPAddr    string
	DatabaseURL string // as hms_app: hospital data
	RedisAddr   string
	// as hms_admin: the console
	AdminDatabaseURL string
	BaseDomain       string // e.g. localhost in dev, hms.com in production
	ShutdownTTL      time.Duration

	ConsoleURL string // the Platform Console's origin, no trailing slash
	APIURL     string // how the worker reaches the API, for the System Check
	// Disk the database may fill before the System Check warns (Doc 13: < 70%).
	DBBudgetBytes int64
	MasterKeys    string // secret: see internal/crypto
	SMTPAddr      string
	SMTPUser      string
	SMTPPass      string
	SMTPFrom      string

	S3Bucket string
	S3Region string
	S3Key    string
	S3Secret string // secret
	// Local development only: the address the API uses, and the one browsers use. Empty: Amazon S3.
	S3Endpoint       string
	S3PublicEndpoint string
}

func (c Config) Local() bool { return c.Env == "local" }

func Load() Config {
	c := Config{
		Env:              get("APP_ENV", "local"),
		Version:          get("APP_VERSION", "dev"),
		Commit:           get("APP_COMMIT", ""),
		DeployedBy:       get("DEPLOYED_BY", "local"),
		HTTPAddr:         get("HTTP_ADDR", ":8080"),
		DatabaseURL:      get("DATABASE_URL", "postgres://hms_app:hms_app@localhost:5432/hms?sslmode=disable"),
		AdminDatabaseURL: get("ADMIN_DATABASE_URL", "postgres://hms_admin:hms_admin@localhost:5432/hms?sslmode=disable"),
		RedisAddr:        get("REDIS_ADDR", "localhost:6379"),
		BaseDomain:       get("BASE_DOMAIN", "localhost"),
		ShutdownTTL:      10 * time.Second,
		MasterKeys:       get("MASTER_KEYS", ""),
		SMTPAddr:         get("SMTP_ADDR", "localhost:1025"),
		SMTPUser:         get("SMTP_USER", ""),
		SMTPPass:         get("SMTP_PASS", ""),
		SMTPFrom:         get("SMTP_FROM", "HMS <no-reply@hms.localhost>"),
		S3Bucket:         get("S3_BUCKET", ""),
		S3Region:         get("S3_REGION", "ap-south-1"), // Mumbai
		S3Key:            get("AWS_ACCESS_KEY_ID", ""),
		S3Secret:         get("AWS_SECRET_ACCESS_KEY", ""),
		S3Endpoint:       get("S3_ENDPOINT", ""),
		S3PublicEndpoint: get("S3_PUBLIC_ENDPOINT", ""),
	}
	console := "https://admin." + c.BaseDomain
	if c.Local() {
		console = "http://admin.localhost:5173"
	}
	c.ConsoleURL = strings.TrimRight(get("CONSOLE_URL", console), "/")
	c.APIURL = strings.TrimRight(get("API_URL", "http://localhost:8080"), "/")
	c.DBBudgetBytes = 20 << 30
	if n, err := strconv.ParseInt(get("DB_BUDGET_BYTES", ""), 10, 64); err == nil && n > 0 {
		c.DBBudgetBytes = n
	}
	return c
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}
