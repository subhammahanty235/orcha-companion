// Package app wires the services and routes together.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/account"
	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/billing"
	"github.com/subhammahanty235/orcha-companion/backend/internal/companion"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/conversation"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/memory"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
	"github.com/subhammahanty235/orcha-companion/backend/internal/safety"
	"github.com/subhammahanty235/orcha-companion/backend/internal/scheduler"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// App holds the wired services.
type App struct {
	Cfg        config.Config
	DB         *pgxpool.Pool
	Vault      *vault.Vault
	Log        *slog.Logger
	Auth       *auth.Service
	Companions *companion.Store
	Memories   *memory.Store
	Chat       *conversation.Service
	Worker     *jobs.Worker
	Scheduler  *scheduler.Proactive
}

// Options lets tests replace providers.
type Options struct {
	ChatProvider    ai.Provider
	UtilityProvider ai.Provider
	Mailer          auth.Mailer
}

// New builds the app. v encrypts user content at rest.
func New(cfg config.Config, db *pgxpool.Pool, v *vault.Vault, log *slog.Logger, opt Options) *App {
	a := &App{Cfg: cfg, DB: db, Vault: v, Log: log}
	mailer := opt.Mailer
	if mailer == nil {
		if cfg.Production() {
			mailer = auth.DisabledMailer{Log: log}
		} else {
			mailer = auth.LogMailer{Log: log}
		}
	}
	a.Auth = &auth.Service{DB: db, Mailer: mailer, AppBaseURL: cfg.AppBaseURL, CookieSecure: cfg.CookieSecure, SessionTTL: cfg.SessionTTL,
		InviteOnly: cfg.SignupInviteOnly}
	a.Companions = &companion.Store{DB: db}
	a.Memories = &memory.Store{DB: db, Vault: v, Log: log}
	if cfg.Embedding.Configured() {
		a.Memories.Embedder = &ai.Embedder{BaseURL: cfg.Embedding.BaseURL, APIKey: cfg.Embedding.APIKey, Model: cfg.Embedding.Model}
	}
	a.Chat = &conversation.Service{DB: db, Companions: a.Companions, Memories: a.Memories, Vault: v, Provider: opt.ChatProvider,
		AI: cfg.Chat, PromptStyle: cfg.PromptStyle, Safety: safety.Rules{}, Resources: cfg.CrisisResources, Log: log,
		ExtractMemories: cfg.MemoryExtraction, DeferReplies: cfg.DeferFailedReplies}
	extractor := &memory.Extractor{Store: a.Memories, Provider: opt.UtilityProvider, MinConfidence: 0.6}
	summarizer := &conversation.Summarizer{Svc: a.Chat, Provider: opt.UtilityProvider}
	extract := extractor.Run
	if !cfg.MemoryExtraction {
		// Jobs queued before it was turned off finish without running.
		extract = func(context.Context, json.RawMessage) error { return nil }
	}
	a.Worker = &jobs.Worker{DB: db, Log: log, Handlers: map[string]jobs.Handler{
		jobs.KindExtractMemories: extract,
		jobs.KindSummarize:       summarizer.Run,
		jobs.KindLateReply:       a.Chat.LateReply,
		jobs.KindOutfitChange:    a.Chat.OutfitChange,
	}}
	a.Scheduler = &scheduler.Proactive{DB: db, Gen: a.Chat, Memories: a.Memories, Log: log, MinInactive: 3 * time.Hour,
		MinUserMessages: 4, MinGap: 3 * time.Hour}
	return a
}

// Handler returns the HTTP handler.
func (a *App) Handler() http.Handler {
	cfg := a.Cfg
	authH := &auth.Handlers{Svc: a.Auth, Limiter: httpx.NewRateLimiter(10, 10), TrustProxy: cfg.TrustProxy,
		HasCompanion: a.Companions.Exists}
	compH := &companion.Handlers{Store: a.Companions}
	convH := &conversation.Handlers{Svc: a.Chat, Limiter: httpx.NewRateLimiter(20, 8)}
	memH := &memory.Handlers{Store: a.Memories}
	accH := &account.Handlers{DB: a.DB, Auth: a.Auth, Vault: a.Vault}
	billH := &billing.Handlers{DB: a.DB, Stripe: cfg.Stripe, AppBaseURL: cfg.AppBaseURL}

	mux := http.NewServeMux()
	public := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, h) }
	private := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, a.Auth.Require(h)) }

	public("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok", "ai": a.Chat.AIStatus()})
	})
	public("POST /api/auth/register", authH.Register)
	public("POST /api/auth/login", authH.Login)
	public("POST /api/auth/logout", authH.Logout)
	public("POST /api/auth/forgot-password", authH.ForgotPassword)
	public("POST /api/auth/reset-password", authH.ResetPassword)
	private("GET /api/auth/me", authH.Me)

	private("POST /api/companion", compH.Create)
	private("GET /api/companion", compH.Get)
	private("PATCH /api/companion", compH.UpdateIdentity)
	private("PATCH /api/companion/appearance", compH.UpdateAppearance)
	private("DELETE /api/companion/look", compH.ResetLook)
	private("PATCH /api/companion/personality", compH.UpdatePersonality)
	private("PATCH /api/companion/preferences", compH.UpdateRelationship)

	private("GET /api/conversation", convH.Get)
	private("GET /api/conversation/messages", convH.Messages)
	private("POST /api/conversation/messages", convH.Send)
	private("POST /api/conversation/messages/stream", convH.Stream)
	private("POST /api/conversation/messages/{id}/retry", convH.Retry)
	private("DELETE /api/conversation/messages", convH.Clear)

	private("GET /api/memories", memH.List)
	private("POST /api/memories", memH.Create)
	private("PATCH /api/memories/{id}", memH.Update)
	private("DELETE /api/memories/{id}", memH.Delete)
	private("DELETE /api/memories", memH.DeleteAll)
	private("GET /api/moments", memH.Moments)

	rhythmH := &rhythm.Handlers{DB: a.DB, AI: a.Chat.AIStatus}
	private("GET /api/companion/availability", rhythmH.Availability)
	private("PATCH /api/companion/availability/preferences", rhythmH.UpdateAvailability)
	private("GET /api/companion/daily-rhythm", rhythmH.Get)
	private("PATCH /api/companion/daily-rhythm", rhythmH.Update)
	private("GET /api/companion/daily-rhythm/preview", rhythmH.Preview)
	private("POST /api/companion/daily-rhythm/reset-learning", rhythmH.ResetLearning)
	private("DELETE /api/companion/daily-rhythm/activity", rhythmH.ClearActivity)

	private("GET /api/settings", accH.Get)
	private("PATCH /api/settings", accH.Update)
	private("GET /api/account/export", accH.Export)
	private("DELETE /api/account", accH.Delete)

	private("GET /api/billing", billH.Get)
	private("POST /api/billing/checkout", billH.Checkout)
	public("POST /api/billing/webhook", billH.Webhook)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, httpx.ErrNotFound) })

	return httpx.Chain(mux,
		httpx.Recover(a.Log),
		httpx.Logging(a.Log),
		httpx.SecurityHeaders,
		httpx.CORS(cfg.AllowedOrigins),
		httpx.OriginCheck(cfg.AllowedOrigins, "/api/billing/webhook"),
		httpx.BodyLimit(httpx.MaxBodyBytes),
	)
}

// RunBackground starts the job worker, the proactive scheduler and session
// cleanup. Safe to run on several instances.
func (a *App) RunBackground(ctx context.Context) {
	go a.Worker.Run(ctx)
	go a.Scheduler.Run(ctx)
	go func() {
		for {
			if err := a.Auth.CleanupExpired(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("session cleanup", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}()
}
