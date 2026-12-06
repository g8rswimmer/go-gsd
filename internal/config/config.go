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
}

// Load reads configuration using getenv (typically os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:       valueOr(getenv("GSD_ADDR"), ":8080"),
		DefaultOrg: valueOr(getenv("GSD_DEFAULT_ORG"), "default"),
	}

	cfg.DatabaseURL = getenv("GSD_DATABASE_URL")
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("GSD_DATABASE_URL is required")
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(valueOr(getenv("GSD_LOG_LEVEL"), "info"))); err != nil {
		return Config{}, fmt.Errorf("GSD_LOG_LEVEL: %w", err)
	}

	if v := strings.TrimSpace(getenv("GSD_AUTO_MIGRATE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("GSD_AUTO_MIGRATE: %w", err)
		}
		cfg.AutoMigrate = b
	}

	return cfg, nil
}

func valueOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
