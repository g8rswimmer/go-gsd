// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// Config is the runtime configuration of the gsd server.
type Config struct {
	Addr        string
	DatabaseURL string
	LogLevel    slog.Level
	AutoMigrate bool
	DefaultOrg  string

	// AdminEmail and AdminPassword, when both set, bootstrap an org admin on
	// startup if no user with that email exists.
	AdminEmail    string
	AdminPassword string

	// CookieSecure marks the session cookie Secure. Enable behind HTTPS.
	CookieSecure bool
}

// Load reads configuration using getenv (typically os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:       valueOr(getenv("GSD_ADDR"), ":8080"),
		DefaultOrg: valueOr(getenv("GSD_DEFAULT_ORG"), "default"),
	}

	cfg.AdminEmail = strings.TrimSpace(getenv("GSD_ADMIN_EMAIL"))
	cfg.AdminPassword = getenv("GSD_ADMIN_PASSWORD")
	if (cfg.AdminEmail == "") != (cfg.AdminPassword == "") {
		return Config{}, errors.New("GSD_ADMIN_EMAIL and GSD_ADMIN_PASSWORD must be set together")
	}

	cfg.DatabaseURL = getenv("GSD_DATABASE_URL")
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("GSD_DATABASE_URL is required")
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(valueOr(getenv("GSD_LOG_LEVEL"), "info"))); err != nil {
		return Config{}, fmt.Errorf("GSD_LOG_LEVEL: %w", err)
	}

	var err error
	if cfg.AutoMigrate, err = parseBool(getenv, "GSD_AUTO_MIGRATE"); err != nil {
		return Config{}, err
	}
	if cfg.CookieSecure, err = parseBool(getenv, "GSD_COOKIE_SECURE"); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func parseBool(getenv func(string) string, name string) (bool, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return false, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return b, nil
}

func valueOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
