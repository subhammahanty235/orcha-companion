// Command server runs the companion API, background jobs and the proactive
// message scheduler. `server invites ...` manages sign-up invite codes.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/app"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
	"github.com/subhammahanty235/orcha-companion/backend/migrations"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "invites" {
		if err := runInvites(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	migrateOnly := flag.Bool("migrate", false, "apply database migrations and exit")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	if err := run(log, *migrateOnly); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, migrateOnly bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if cfg.DevEncryptionKey {
		log.Warn("ENCRYPTION_KEY is not set: using the public development key. Never use it with real user data.")
	}
	v, err := vault.New(db, cfg.EncryptionKey, cfg.PreviousEncryptionKeys...)
	if err != nil {
		return err
	}
	if err := database.Migrate(ctx, db, migrations.FS, migrations.Steps(v), log); err != nil {
		return err
	}
	if migrateOnly {
		log.Info("migrations applied")
		return nil
	}

	chat := ai.New(cfg.Chat)
	utility := ai.New(cfg.Utility)
	if chat == nil {
		log.Warn("AI_PROVIDER is not set: chat will return ai_not_configured until a provider is configured")
	} else {
		log.Info("AI provider", "chat", chat.Name(), "streaming", chat.Streams(), "utility", utility.Name(),
			"prompt_style", cfg.PromptStyle, "context_tokens", cfg.Chat.ContextTokens)
	}
	log.Info("memory search", "semantic", cfg.Embedding.Configured())

	a := app.New(cfg, db, v, log, app.Options{ChatProvider: chat, UtilityProvider: utility})
	if cfg.RunWorkers {
		a.RunBackground(ctx)
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Streaming handlers clear their own write deadline.
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr, "env", cfg.Env)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
