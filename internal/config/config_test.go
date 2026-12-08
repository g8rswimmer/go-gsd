package config

import (
	"log/slog"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			env:  map[string]string{"GSD_DATABASE_URL": "postgres://x"},
			want: Config{Addr: ":8080", DatabaseURL: "postgres://x", LogLevel: slog.LevelInfo, DefaultOrg: "default"},
		},
		{
			name: "overrides",
			env: map[string]string{
				"GSD_DATABASE_URL": "postgres://x",
				"GSD_ADDR":         ":9000",
				"GSD_LOG_LEVEL":    "debug",
				"GSD_AUTO_MIGRATE": "true",
				"GSD_DEFAULT_ORG":  "acme",
			},
			want: Config{Addr: ":9000", DatabaseURL: "postgres://x", LogLevel: slog.LevelDebug, AutoMigrate: true, DefaultOrg: "acme"},
		},
		{
			name: "admin bootstrap and secure cookie",
			env: map[string]string{
				"GSD_DATABASE_URL":   "postgres://x",
				"GSD_ADMIN_EMAIL":    " admin@example.com ",
				"GSD_ADMIN_PASSWORD": "a-long-password",
				"GSD_COOKIE_SECURE":  "1",
			},
			want: Config{Addr: ":8080", DatabaseURL: "postgres://x", LogLevel: slog.LevelInfo, DefaultOrg: "default",
				AdminEmail: "admin@example.com", AdminPassword: "a-long-password", CookieSecure: true},
		},
		{
			name: "integrations",
			env: map[string]string{
				"GSD_DATABASE_URL": "postgres://x", "GSD_GITHUB_WEBHOOK_SECRET": "s3cret", "GSD_SECRET_KEY": " abc= ",
				"GSD_WEBHOOK_ALLOW_PRIVATE": "true", "GSD_DISABLE_WORKER": "1", "GSD_REMINDER_INTERVAL": "30m", "GSD_ESCALATE_AFTER_DAYS": "5",
			},
			want: Config{Addr: ":8080", DatabaseURL: "postgres://x", LogLevel: slog.LevelInfo, DefaultOrg: "default",
				GitHubWebhookSecret: "s3cret", SecretKey: "abc=", WebhookAllowPrivate: true, DisableWorker: true,
				ReminderInterval: 30 * time.Minute, EscalateAfterDays: 5},
		},
		{
			name: "limits and metrics",
			env: map[string]string{
				"GSD_DATABASE_URL": "postgres://x", "GSD_RATE_LIMIT": "false", "GSD_RATE_LIMIT_API_PER_MINUTE": "0",
				"GSD_TRUST_PROXY": "true", "GSD_METRICS_TOKEN": " 0123456789abcdef ",
			},
			want: Config{Addr: ":8080", DatabaseURL: "postgres://x", LogLevel: slog.LevelInfo, DefaultOrg: "default",
				RateLimit: false, APIRatePerMinute: 0, TrustProxy: true, MetricsToken: "0123456789abcdef"},
		},
		{name: "report cache off", env: map[string]string{"GSD_DATABASE_URL": "postgres://x", "GSD_REPORT_CACHE": "0"},
			want: Config{Addr: ":8080", DatabaseURL: "postgres://x", LogLevel: slog.LevelInfo, DefaultOrg: "default", ReportCacheTTL: 0}},
		{name: "bad report cache", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_REPORT_CACHE": "forever"}, wantErr: true},
		{name: "bad rate limit", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_RATE_LIMIT": "lots"}, wantErr: true},
		{name: "negative api rate", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_RATE_LIMIT_API_PER_MINUTE": "-1"}, wantErr: true},
		{name: "short metrics token", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_METRICS_TOKEN": "short"}, wantErr: true},
		{name: "bad trust proxy", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_TRUST_PROXY": "maybe"}, wantErr: true},
		{name: "bad reminder interval", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_REMINDER_INTERVAL": "soon"}, wantErr: true},
		{name: "reminder interval too short", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_REMINDER_INTERVAL": "5s"}, wantErr: true},
		{name: "bad escalation days", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_ESCALATE_AFTER_DAYS": "0"}, wantErr: true},
		{name: "non-numeric escalation days", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_ESCALATE_AFTER_DAYS": "a few"}, wantErr: true},
		{name: "bad allow private", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_WEBHOOK_ALLOW_PRIVATE": "sure"}, wantErr: true},
		{name: "admin email without password", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_ADMIN_EMAIL": "a@b.c"}, wantErr: true},
		{name: "bad cookie secure", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_COOKIE_SECURE": "yes please"}, wantErr: true},
		{name: "missing database url", env: map[string]string{}, wantErr: true},
		{name: "bad log level", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_LOG_LEVEL": "loud"}, wantErr: true},
		{name: "bad auto migrate", env: map[string]string{"GSD_DATABASE_URL": "x", "GSD_AUTO_MIGRATE": "maybe"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(env(tt.env))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.want.ReminderInterval == 0 { // the defaults every case shares
				tt.want.ReminderInterval = time.Hour
			}
			if tt.name != "report cache off" && !tt.wantErr {
				if tt.want.ReportCacheTTL == 0 {
					tt.want.ReportCacheTTL = 30 * time.Second // the default every other case shares
				}
			}
			if tt.name != "limits and metrics" { // the defaults every other case shares
				tt.want.RateLimit, tt.want.APIRatePerMinute = true, 1200
			}
			if tt.want.EscalateAfterDays == 0 {
				tt.want.EscalateAfterDays = 3
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
