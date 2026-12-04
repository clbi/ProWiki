// Package config loads ProWiki configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration.
type Config struct {
	// HTTPAddr is the listen address, for example ":8080".
	HTTPAddr string
	// BaseURL is the public URL of the installation, used for OIDC redirects and links.
	BaseURL string
	// DatabaseURL is a PostgreSQL connection string.
	DatabaseURL string
	// DatabaseSchema is the schema that holds ProWiki tables.
	DatabaseSchema string
	// MigrateOnStart applies pending migrations at startup.
	MigrateOnStart bool
	// LogLevel is debug, info, warn or error.
	LogLevel slog.Level
	// LogFormat is json or text.
	LogFormat string
	// ShutdownTimeout bounds graceful shutdown.
	ShutdownTimeout time.Duration
	// DevMode enables development helpers. Never enable in production.
	DevMode bool
}

// Load reads configuration from the environment.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	c := Config{
		HTTPAddr:        valueOr(getenv("PROWIKI_HTTP_ADDR"), ":8080"),
		BaseURL:         strings.TrimRight(valueOr(getenv("PROWIKI_BASE_URL"), "http://localhost:8080"), "/"),
		DatabaseURL:     getenv("PROWIKI_DATABASE_URL"),
		DatabaseSchema:  valueOr(getenv("PROWIKI_DATABASE_SCHEMA"), "prowiki"),
		LogFormat:       valueOr(getenv("PROWIKI_LOG_FORMAT"), "json"),
		ShutdownTimeout: 15 * time.Second,
	}

	var err error
	if c.MigrateOnStart, err = parseBool(getenv("PROWIKI_MIGRATE_ON_START"), true); err != nil {
		return c, fmt.Errorf("PROWIKI_MIGRATE_ON_START: %w", err)
	}
	if c.DevMode, err = parseBool(getenv("PROWIKI_DEV_MODE"), false); err != nil {
		return c, fmt.Errorf("PROWIKI_DEV_MODE: %w", err)
	}
	if v := getenv("PROWIKI_SHUTDOWN_TIMEOUT"); v != "" {
		if c.ShutdownTimeout, err = time.ParseDuration(v); err != nil {
			return c, fmt.Errorf("PROWIKI_SHUTDOWN_TIMEOUT: %w", err)
		}
	}
	if err := c.LogLevel.UnmarshalText([]byte(valueOr(getenv("PROWIKI_LOG_LEVEL"), "info"))); err != nil {
		return c, fmt.Errorf("PROWIKI_LOG_LEVEL: %w", err)
	}

	if c.DatabaseURL == "" {
		return c, fmt.Errorf("PROWIKI_DATABASE_URL is required")
	}
	if c.LogFormat != "json" && c.LogFormat != "text" {
		return c, fmt.Errorf("PROWIKI_LOG_FORMAT must be json or text")
	}
	if !validIdentifier(c.DatabaseSchema) {
		return c, fmt.Errorf("PROWIKI_DATABASE_SCHEMA must contain only lowercase letters, digits and underscores")
	}
	return c, nil
}

func valueOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func parseBool(v string, def bool) (bool, error) {
	if v == "" {
		return def, nil
	}
	return strconv.ParseBool(v)
}

func validIdentifier(s string) bool {
	if s == "" || len(s) > 63 || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
