// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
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

	// GitHubWebhookSecret is the secret GitHub signs its webhook deliveries with;
	// the GitHub endpoint is off without it.
	GitHubWebhookSecret string
	// SecretKey (base64, 32 bytes) encrypts the signing secrets of outbound
	// webhooks; they cannot be created without it.
	SecretKey string
	// WebhookAllowPrivate lets outbound webhooks reach private and loopback
	// addresses. Off by default, so a webhook cannot be aimed at the internal network.
	WebhookAllowPrivate bool
	// DisableWorker runs the server without the background worker (webhook
	// delivery, reminders), for an instance that should only serve requests.
	DisableWorker bool
	// ReminderInterval is how often due and overdue reminders are sent.
	ReminderInterval time.Duration
	// EscalateAfterDays is how long a ticket stays overdue before maintainers hear of it.
	EscalateAfterDays int

	// RateLimit turns on the limits on failed sign-ins, rejected intake tokens and
	// webhook signatures, intake volume, and per-person API use. On by default.
	RateLimit bool
	// APIRatePerMinute caps one person's API requests per minute; 0 removes the cap.
	APIRatePerMinute int
	// TrustProxy reads the client address from the last X-Forwarded-For entry; set
	// it only behind exactly one reverse proxy that sets the header.
	TrustProxy bool
	// MetricsToken enables /metrics for callers presenting it as a bearer token.
	MetricsToken string
	// ReportCacheTTL is how long a report is reused before it is computed again; 0 turns the cache off.
	ReportCacheTTL time.Duration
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
	cfg.GitHubWebhookSecret = getenv("GSD_GITHUB_WEBHOOK_SECRET")
	cfg.SecretKey = strings.TrimSpace(getenv("GSD_SECRET_KEY"))
	if cfg.WebhookAllowPrivate, err = parseBool(getenv, "GSD_WEBHOOK_ALLOW_PRIVATE"); err != nil {
		return Config{}, err
	}
	if cfg.DisableWorker, err = parseBool(getenv, "GSD_DISABLE_WORKER"); err != nil {
		return Config{}, err
	}
	cfg.ReminderInterval = time.Hour
	if v := strings.TrimSpace(getenv("GSD_REMINDER_INTERVAL")); v != "" {
		if cfg.ReminderInterval, err = time.ParseDuration(v); err != nil || cfg.ReminderInterval < time.Minute {
			return Config{}, errors.New("GSD_REMINDER_INTERVAL must be a duration of at least a minute, such as 30m or 2h")
		}
	}
	cfg.EscalateAfterDays = 3
	if v := strings.TrimSpace(getenv("GSD_ESCALATE_AFTER_DAYS")); v != "" {
		if cfg.EscalateAfterDays, err = strconv.Atoi(v); err != nil || cfg.EscalateAfterDays < 1 || cfg.EscalateAfterDays > 365 {
			return Config{}, errors.New("GSD_ESCALATE_AFTER_DAYS must be a whole number of days from 1 to 365")
		}
	}

	cfg.RateLimit = true
	if v := strings.TrimSpace(getenv("GSD_RATE_LIMIT")); v != "" {
		if cfg.RateLimit, err = strconv.ParseBool(v); err != nil {
			return Config{}, fmt.Errorf("GSD_RATE_LIMIT: %w", err)
		}
	}
	cfg.APIRatePerMinute = 1200
	if v := strings.TrimSpace(getenv("GSD_RATE_LIMIT_API_PER_MINUTE")); v != "" {
		if cfg.APIRatePerMinute, err = strconv.Atoi(v); err != nil || cfg.APIRatePerMinute < 0 || cfg.APIRatePerMinute > 1000000 {
			return Config{}, errors.New("GSD_RATE_LIMIT_API_PER_MINUTE must be a whole number of requests a minute, or 0 for no cap")
		}
	}
	if cfg.TrustProxy, err = parseBool(getenv, "GSD_TRUST_PROXY"); err != nil {
		return Config{}, err
	}
	cfg.ReportCacheTTL = 30 * time.Second
	if v := strings.TrimSpace(getenv("GSD_REPORT_CACHE")); v != "" {
		if cfg.ReportCacheTTL, err = time.ParseDuration(v); err != nil || cfg.ReportCacheTTL < 0 || cfg.ReportCacheTTL > time.Hour {
			return Config{}, errors.New("GSD_REPORT_CACHE must be a duration from 0 to 1h, such as 30s")
		}
	}
	cfg.MetricsToken = strings.TrimSpace(getenv("GSD_METRICS_TOKEN"))
	if cfg.MetricsToken != "" && len(cfg.MetricsToken) < 16 {
		return Config{}, errors.New("GSD_METRICS_TOKEN must be at least 16 characters")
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
