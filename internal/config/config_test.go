package config

import (
	"log/slog"
	"testing"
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
			if !tt.wantErr && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
