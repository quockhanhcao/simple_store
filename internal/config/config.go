// Package config turns environment variables into a validated Config.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

type Config struct {
	Env         string // "Production" (default) | "Development" | "Staging"
	DatabaseURL string // required
	LogFormat   string // "text" (default) | "json"
	LogLevel    slog.Level
	StoreAddr   string // default ":5200"
	AdminAddr   string // default ":5194"
}

const (
	defaultStoreAddr = ":5200"
	defaultAdminAddr = ":5194"
)

// Load reads the configuration through getenv (os.Getenv in main, a map in tests).
// It collects every problem and reports them together, so a broken .env is fixed in one pass.
func Load(getenv func(string) string) (*Config, error) {
	var errs []error

	// The URL is used exactly as given: user names, passwords and database names are case-sensitive.
	dbURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if dbURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	var env string
	switch strings.ToLower(getenv("APP_ENV")) {
	case "", "production":
		env = "Production"
	case "development":
		env = "Development"
	case "staging":
		env = "Staging"
	default:
		errs = append(errs, fmt.Errorf(`APP_ENV must be "Production", "Development" or "Staging", got %q`, getenv("APP_ENV")))
	}

	var logFormat string
	switch strings.ToLower(getenv("LOG_FORMAT")) {
	case "", "text":
		logFormat = "text"
	case "json":
		logFormat = "json"
	default:
		errs = append(errs, fmt.Errorf(`LOG_FORMAT must be "text" or "json", got %q`, getenv("LOG_FORMAT")))
	}

	logLevel, err := parseLogLevel(getenv("LOG_LEVEL"))
	if err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &Config{
		Env:         env,
		DatabaseURL: dbURL,
		LogFormat:   logFormat,
		LogLevel:    logLevel,
		StoreAddr:   orDefault(getenv("STORE_ADDR"), defaultStoreAddr),
		AdminAddr:   orDefault(getenv("ADMIN_ADDR"), defaultAdminAddr),
	}, nil
}

func (c *Config) IsDevelopment() bool { return c.Env == "Development" }

func parseLogLevel(s string) (slog.Level, error) {
	if s == "" {
		return slog.LevelInfo, nil
	}
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(s)); err != nil {
		return 0, fmt.Errorf("invalid LOG_LEVEL %q: %w", s, err)
	}
	return lvl, nil
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}
