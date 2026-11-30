// Command server runs the household ledger HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "time/tzdata" // embed timezone data so household timezones work in minimal containers

	"github.com/ZayYarNaing98/household-ledger/internal/app"
	"github.com/ZayYarNaing98/household-ledger/internal/chatops"
	"github.com/ZayYarNaing98/household-ledger/internal/chatops/discord"
	"github.com/ZayYarNaing98/household-ledger/internal/config"
	"github.com/ZayYarNaing98/household-ledger/internal/httpapi"
	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	// Stop cleanly on Ctrl+C or a container stop signal.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, closeDB, err := app.OpenDB(cfg)
	if err != nil {
		return err
	}
	defer closeDB()

	// A local SQLite file is migrated on start so `make dev` just works.
	// D1 is migrated explicitly with `hlctl migrate`.
	if cfg.Store == "sqlite" {
		applied, err := app.Migrate(ctx, db)
		if err != nil {
			return err
		}
		for _, name := range applied {
			log.Info("applied migration", "name", name)
		}
	}

	svc := ledger.NewService(store.New(db))
	opts := httpapi.Options{UI: web.FS, ClientIPHeader: cfg.ClientIPHeader}
	if cfg.DiscordPublicKey != "" {
		h, err := discord.NewHandler(chatops.New(svc), cfg.DiscordPublicKey, log)
		if err != nil {
			return err
		}
		opts.Discord = h
		log.Info("discord interactions enabled", "path", "/webhooks/discord")
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.New(svc, log, opts),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "url", "http://localhost:"+cfg.Port, "store", cfg.Store)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}
	return nil
}
