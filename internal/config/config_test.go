package config

import (
	"log/slog"
	"strings"
	"testing"
)

func fakeEnv(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func TestLoad(t *testing.T) {
	t.Parallel()

	const dbURL = "postgres://User:PassWord@localhost:5432/StoreDB"

	tests := []struct {
		name     string
		env      map[string]string
		want     Config
		wantErrs []string
	}{
		{
			name: "only DATABASE_URL set, defaults applied",
			env:  map[string]string{"DATABASE_URL": dbURL},
			want: Config{Env: "Production", DatabaseURL: dbURL, LogFormat: "text", LogLevel: slog.LevelInfo, StoreAddr: ":5200", AdminAddr: ":5194"},
		},
		{
			name: "every variable set",
			env: map[string]string{
				"DATABASE_URL": dbURL,
				"APP_ENV":      "Development",
				"LOG_FORMAT":   "json",
				"LOG_LEVEL":    "debug",
				"STORE_ADDR":   ":9000",
				"ADMIN_ADDR":   "127.0.0.1:9001",
			},
			want: Config{Env: "Development", DatabaseURL: dbURL, LogFormat: "json", LogLevel: slog.LevelDebug, StoreAddr: ":9000", AdminAddr: "127.0.0.1:9001"},
		},
		{
			name: "enum values are case-insensitive, the URL keeps its case",
			env:  map[string]string{"DATABASE_URL": dbURL, "APP_ENV": "sTaGiNg", "LOG_FORMAT": "JSON", "LOG_LEVEL": "WARN"},
			want: Config{Env: "Staging", DatabaseURL: dbURL, LogFormat: "json", LogLevel: slog.LevelWarn, StoreAddr: ":5200", AdminAddr: ":5194"},
		},
		{
			name:     "missing DATABASE_URL",
			env:      map[string]string{},
			wantErrs: []string{"DATABASE_URL is required"},
		},
		{
			name:     "whitespace-only DATABASE_URL counts as missing",
			env:      map[string]string{"DATABASE_URL": "   "},
			wantErrs: []string{"DATABASE_URL is required"},
		},
		{
			name:     "invalid APP_ENV reports the raw value",
			env:      map[string]string{"DATABASE_URL": dbURL, "APP_ENV": "Prod"},
			wantErrs: []string{"APP_ENV must be", `got "Prod"`},
		},
		{
			name:     "invalid LOG_FORMAT reports the raw value",
			env:      map[string]string{"DATABASE_URL": dbURL, "LOG_FORMAT": "XML"},
			wantErrs: []string{`LOG_FORMAT must be "text" or "json", got "XML"`},
		},
		{
			name:     "invalid LOG_LEVEL",
			env:      map[string]string{"DATABASE_URL": dbURL, "LOG_LEVEL": "verbose"},
			wantErrs: []string{`invalid LOG_LEVEL "verbose"`},
		},
		{
			name:     "every problem is reported at once",
			env:      map[string]string{"APP_ENV": "qa", "LOG_FORMAT": "xml", "LOG_LEVEL": "loud"},
			wantErrs: []string{"DATABASE_URL is required", `got "qa"`, `got "xml"`, `invalid LOG_LEVEL "loud"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Load(fakeEnv(tt.env))

			if len(tt.wantErrs) > 0 {
				if err == nil {
					t.Fatalf("Load() error = nil, want one containing %q", tt.wantErrs)
				}
				for _, want := range tt.wantErrs {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("Load() error = %q\nwant it to contain %q", err, want)
					}
				}
				if got != nil {
					t.Errorf("Load() config = %+v, want nil on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if *got != tt.want {
				t.Errorf("Load() =\n %+v\nwant\n %+v", *got, tt.want)
			}
		})
	}
}
