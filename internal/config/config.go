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
	Store      string // "sqlite" or "d1"
	SQLitePath string
	// ClientIPHeader is the header with the visitor's real IP behind a proxy,
	// e.g. "CF-Connecting-IP" behind Cloudflare. Used to limit login attempts.
	ClientIPHeader string

	CFAccountID    string
	CFD1DatabaseID string
	CFAPIToken     string

	// Discord. The public key enables /webhooks/discord; the app ID, bot
	// token and optional guild ID are only used by "hlctl discord-register".
	DiscordPublicKey string
	DiscordAppID     string
	DiscordBotToken  string
	DiscordGuildID   string
}

// FromEnv loads Config from the environment and checks it.
func FromEnv() (Config, error) {
	c := Config{
		Port:           env("PORT", "8080"),
		Store:          strings.ToLower(env("STORE", "sqlite")),
		SQLitePath:     env("SQLITE_PATH", "./data/ledger.db"),
		ClientIPHeader: os.Getenv("CLIENT_IP_HEADER"),
		CFAccountID:    os.Getenv("CF_ACCOUNT_ID"),
		CFD1DatabaseID: os.Getenv("CF_D1_DATABASE_ID"),
		CFAPIToken:     os.Getenv("CF_API_TOKEN"),

		DiscordPublicKey: os.Getenv("DISCORD_PUBLIC_KEY"),
		DiscordAppID:     os.Getenv("DISCORD_APP_ID"),
		DiscordBotToken:  os.Getenv("DISCORD_BOT_TOKEN"),
		DiscordGuildID:   os.Getenv("DISCORD_GUILD_ID"),
	}
	if err := c.LogLevel.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	switch c.Store {
	case "sqlite":
	case "d1":
		var missing []string
		for _, kv := range [][2]string{
			{"CF_ACCOUNT_ID", c.CFAccountID}, {"CF_D1_DATABASE_ID", c.CFD1DatabaseID}, {"CF_API_TOKEN", c.CFAPIToken},
		} {
			if kv[1] == "" {
				missing = append(missing, kv[0])
			}
		}
		if len(missing) > 0 {
			return Config{}, fmt.Errorf("STORE=d1 needs %s", strings.Join(missing, ", "))
		}
	default:
		return Config{}, errors.New(`STORE must be "sqlite" or "d1"`)
	}
	return c, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
