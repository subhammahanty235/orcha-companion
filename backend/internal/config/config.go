// Package config loads settings from environment variables.
package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// AI describes one model endpoint.
type AI struct {
	// Provider is "anthropic", "openai" (any OpenAI-compatible API such as the
	// Orcha gateway, llama-server, Qwen/DashScope, OpenRouter) or "" for none.
	Provider string
	BaseURL  string
	APIKey   string
	Model    string
	// Streaming is false for backends that reject stream=true (the Orcha
	// gateway before its M4 milestone). Replies then arrive as one chunk.
	Streaming       bool
	ContextTokens   int
	MaxOutputTokens int
	Temperature     *float64
	Timeout         time.Duration
	// Effort is the Anthropic output_config.effort level.
	Effort string
}

// Configured reports whether a provider is set up.
func (a AI) Configured() bool { return a.Provider != "" }

// Embedding describes an OpenAI-compatible /v1/embeddings endpoint.
type Embedding struct {
	BaseURL string
	APIKey  string
	Model   string
}

// Configured reports whether embeddings are set up.
func (e Embedding) Configured() bool { return e.BaseURL != "" && e.Model != "" }

// Stripe holds optional billing settings.
type Stripe struct {
	SecretKey     string
	PriceID       string
	WebhookSecret string
}

// Configured reports whether Stripe checkout can be used.
func (s Stripe) Configured() bool { return s.SecretKey != "" && s.PriceID != "" }

// Config is the full application configuration.
type Config struct {
	Env            string
	HTTPAddr       string
	DatabaseURL    string
	AppBaseURL     string
	AllowedOrigins []string
	CookieSecure   bool
	SessionTTL     time.Duration
	RunWorkers     bool
	// TrustProxy makes rate limits use X-Real-IP from a reverse proxy.
	TrustProxy bool
	// SignupInviteOnly requires an invite code (invite_codes table) to
	// register. On by default in production.
	SignupInviteOnly bool
	// MemoryExtraction saves memories from chats with the utility model.
	// Turn it off when the utility model can't produce the JSON.
	MemoryExtraction bool
	// DeferFailedReplies hides replies that fail for a temporary reason
	// (model unreachable, timeout, busy) and sends them later, with a short
	// apology, instead of showing an error.
	DeferFailedReplies bool

	// PromptStyle is "rich" (detailed system prompt, for large models) or
	// "compact" (the one-line persona config the Orcha fine-tune was trained on).
	PromptStyle string

	Chat AI
	// Utility is used for memory extraction, summaries and proactive
	// messages. It defaults to Chat; set it to a stronger model when Chat is
	// a small fine-tune that cannot produce reliable JSON.
	Utility   AI
	Embedding Embedding
	Stripe    Stripe

	// CrisisResources is shown in the code-layer crisis response.
	CrisisResources string

	// EncryptionKey is the 32-byte master key that wraps every user's data
	// key. PreviousEncryptionKeys are older master keys still accepted
	// during rotation. DevEncryptionKey is set when the built-in development
	// key is in use.
	EncryptionKey          []byte
	PreviousEncryptionKeys [][]byte
	DevEncryptionKey       bool
}

// DevKey is the master key used in development when ENCRYPTION_KEY is unset.
// It is public, so production refuses it.
const DevKey = "ZGV2ZWxvcG1lbnQtb25seS1vcmNoYS1jb21wYW5pb24="

// Production reports whether the app runs in production mode.
func (c Config) Production() bool { return c.Env == "production" }

// Load reads the configuration from the environment.
func Load() (Config, error) {
	env := get("APP_ENV", "development")
	c := Config{
		Env:                env,
		HTTPAddr:           get("HTTP_ADDR", "127.0.0.1:8090"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		AppBaseURL:         strings.TrimRight(get("APP_BASE_URL", "http://localhost:3000"), "/"),
		CookieSecure:       getBool("COOKIE_SECURE", env == "production"),
		RunWorkers:         getBool("RUN_WORKERS", true),
		TrustProxy:         getBool("TRUST_PROXY", false),
		SignupInviteOnly:   getBool("SIGNUP_INVITE_ONLY", env == "production"),
		MemoryExtraction:   getBool("MEMORY_EXTRACTION", true),
		DeferFailedReplies: getBool("DEFER_FAILED_REPLIES", true),
		PromptStyle:        get("AI_PROMPT_STYLE", "rich"),
		Embedding: Embedding{
			BaseURL: strings.TrimRight(os.Getenv("EMBEDDING_BASE_URL"), "/"),
			APIKey:  os.Getenv("EMBEDDING_API_KEY"),
			Model:   os.Getenv("EMBEDDING_MODEL"),
		},
		Stripe: Stripe{
			SecretKey:     os.Getenv("STRIPE_SECRET_KEY"),
			PriceID:       os.Getenv("STRIPE_PRICE_ID"),
			WebhookSecret: os.Getenv("STRIPE_WEBHOOK_SECRET"),
		},
		CrisisResources: get("CRISIS_RESOURCES",
			"India: Tele-MANAS 14416 (free, 24/7) or emergency 112.\nElsewhere: findahelpline.com lists free, confidential helplines in your country."),
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	c.AllowedOrigins = []string{c.AppBaseURL}
	for o := range strings.SplitSeq(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			c.AllowedOrigins = append(c.AllowedOrigins, o)
		}
	}
	var err error
	if c.SessionTTL, err = getDuration("SESSION_TTL", 30*24*time.Hour); err != nil {
		return c, err
	}
	if c.PromptStyle != "rich" && c.PromptStyle != "compact" {
		return c, fmt.Errorf("AI_PROMPT_STYLE must be rich or compact, got %q", c.PromptStyle)
	}
	if err := c.loadKeys(); err != nil {
		return c, err
	}
	if c.Chat, err = loadAI("AI_", AI{}); err != nil {
		return c, err
	}
	if c.Utility, err = loadAI("AI_UTILITY_", c.Chat); err != nil {
		return c, err
	}
	return c, nil
}

func decodeKey(name, v string) ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil || len(k) != 32 {
		return nil, fmt.Errorf("%s must be 32 random bytes, base64 encoded (generate one with: openssl rand -base64 32)", name)
	}
	return k, nil
}

func (c *Config) loadKeys() error {
	v := os.Getenv("ENCRYPTION_KEY")
	if v == "" {
		if c.Production() {
			return fmt.Errorf("ENCRYPTION_KEY is required in production (generate one with: openssl rand -base64 32)")
		}
		v, c.DevEncryptionKey = DevKey, true
	}
	if c.Production() && v == DevKey {
		return fmt.Errorf("ENCRYPTION_KEY is the public development key; generate a real one with: openssl rand -base64 32")
	}
	var err error
	if c.EncryptionKey, err = decodeKey("ENCRYPTION_KEY", v); err != nil {
		return err
	}
	for p := range strings.SplitSeq(os.Getenv("ENCRYPTION_PREVIOUS_KEYS"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		k, err := decodeKey("ENCRYPTION_PREVIOUS_KEYS", p)
		if err != nil {
			return err
		}
		c.PreviousEncryptionKeys = append(c.PreviousEncryptionKeys, k)
	}
	return nil
}

// loadAI reads one AI block. Unset fields fall back to base.
func loadAI(prefix string, base AI) (AI, error) {
	a := base
	if v := os.Getenv(prefix + "PROVIDER"); v != "" {
		a = AI{Provider: v, Streaming: true, ContextTokens: 6000, MaxOutputTokens: 400,
			Timeout: 120 * time.Second, Effort: "low"}
	}
	if a.Provider == "" {
		return a, nil
	}
	switch a.Provider {
	case "anthropic", "openai":
	default:
		return a, fmt.Errorf("%sPROVIDER must be anthropic or openai, got %q", prefix, a.Provider)
	}
	a.BaseURL = strings.TrimRight(get(prefix+"BASE_URL", a.BaseURL), "/")
	a.APIKey = get(prefix+"API_KEY", a.APIKey)
	a.Model = get(prefix+"MODEL", a.Model)
	a.Effort = get(prefix+"EFFORT", a.Effort)
	a.Streaming = getBool(prefix+"STREAMING", a.Streaming)
	var err error
	if a.ContextTokens, err = getInt(prefix+"CONTEXT_TOKENS", a.ContextTokens); err != nil {
		return a, err
	}
	if a.MaxOutputTokens, err = getInt(prefix+"MAX_OUTPUT_TOKENS", a.MaxOutputTokens); err != nil {
		return a, err
	}
	if a.Timeout, err = getDuration(prefix+"TIMEOUT", a.Timeout); err != nil {
		return a, err
	}
	if v := os.Getenv(prefix + "TEMPERATURE"); v != "" {
		t, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return a, fmt.Errorf("%sTEMPERATURE: %w", prefix, err)
		}
		a.Temperature = &t
	}
	if a.Model == "" {
		if a.Provider == "anthropic" {
			a.Model = "claude-opus-5-5"
		} else {
			return a, fmt.Errorf("%sMODEL is required for the openai provider", prefix)
		}
	}
	if a.Provider == "openai" && a.BaseURL == "" {
		return a, fmt.Errorf("%sBASE_URL is required for the openai provider", prefix)
	}
	if a.ContextTokens < 512 {
		return a, fmt.Errorf("%sCONTEXT_TOKENS must be at least 512", prefix)
	}
	if a.MaxOutputTokens < 16 || a.MaxOutputTokens >= a.ContextTokens {
		return a, fmt.Errorf("%sMAX_OUTPUT_TOKENS must be between 16 and CONTEXT_TOKENS", prefix)
	}
	return a, nil
}

func get(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getBool(key string, def bool) bool {
	v := strings.ToLower(os.Getenv(key))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func getInt(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return n, nil
}

func getDuration(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return d, nil
}
