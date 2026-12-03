// Package config reads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Config is the whole app configuration.
type Config struct {
	Port       string // HTTP listen port
	LogLevel   slog.Level
	Store      string // "sqlite" or "postgres"
	SQLitePath string
	// DatabaseURL is the PostgreSQL connection URL, used when Store is "postgres".
	DatabaseURL string
	// ClientIPHeader is the header with the visitor's real IP behind a proxy,
	// e.g. "X-Real-IP" behind nginx. Used to limit login attempts.
	ClientIPHeader string
}

// FromEnv loads Config from the environment and checks it.
func FromEnv() (Config, error) {
	c := Config{
		Port:           env("PORT", "8080"),
		Store:          strings.ToLower(env("STORE", "sqlite")),
		SQLitePath:     env("SQLITE_PATH", "./data/ledger.db"),
		ClientIPHeader: os.Getenv("CLIENT_IP_HEADER"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
	}
	if err := c.LogLevel.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	switch c.Store {
	case "sqlite":
	case "postgres":
		if c.DatabaseURL == "" {
			return Config{}, errors.New("STORE=postgres needs DATABASE_URL")
		}
	default:
		return Config{}, errors.New(`STORE must be "sqlite" or "postgres"`)
	}
	return c, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
