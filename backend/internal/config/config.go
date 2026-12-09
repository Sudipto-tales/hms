// Package config reads all settings from environment variables (Doc 04: nothing host-specific in code).
package config

import (
	"os"
	"time"
)

type Config struct {
	Env         string // local | staging | production
	Version     string
	HTTPAddr    string
	DatabaseURL string
	RedisAddr   string
	BaseDomain  string // e.g. localhost in dev, hms.com in production
	ShutdownTTL time.Duration
}

func Load() Config {
	return Config{
		Env:         get("APP_ENV", "local"),
		Version:     get("APP_VERSION", "dev"),
		HTTPAddr:    get("HTTP_ADDR", ":8080"),
		DatabaseURL: get("DATABASE_URL", "postgres://hms:hms@localhost:5432/hms?sslmode=disable"),
		RedisAddr:   get("REDIS_ADDR", "localhost:6379"),
		BaseDomain:  get("BASE_DOMAIN", "localhost"),
		ShutdownTTL: 10 * time.Second,
	}
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}
