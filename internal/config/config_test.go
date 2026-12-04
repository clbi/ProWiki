package config

import (
	"log/slog"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || c.DatabaseSchema != "prowiki" || !c.MigrateOnStart || c.DevMode {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.LogLevel != slog.LevelInfo || c.ShutdownTimeout != 15*time.Second {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"missing db":   {},
		"bad schema":   {"PROWIKI_DATABASE_URL": "x", "PROWIKI_DATABASE_SCHEMA": "Bad-Schema"},
		"bad bool":     {"PROWIKI_DATABASE_URL": "x", "PROWIKI_DEV_MODE": "maybe"},
		"bad level":    {"PROWIKI_DATABASE_URL": "x", "PROWIKI_LOG_LEVEL": "loud"},
		"bad format":   {"PROWIKI_DATABASE_URL": "x", "PROWIKI_LOG_FORMAT": "xml"},
		"bad duration": {"PROWIKI_DATABASE_URL": "x", "PROWIKI_SHUTDOWN_TIMEOUT": "soon"},
	}
	for name, m := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := load(env(m)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestBaseURLTrailingSlash(t *testing.T) {
	c, err := load(env(map[string]string{"PROWIKI_DATABASE_URL": "x", "PROWIKI_BASE_URL": "https://wiki.example.com/"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://wiki.example.com" {
		t.Fatalf("got %q", c.BaseURL)
	}
}
