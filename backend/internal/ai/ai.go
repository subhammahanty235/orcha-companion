// Package ai is the model provider abstraction. The rest of the app depends
// only on Provider, so Claude, Qwen (through the Orcha gateway or any
// OpenAI-compatible API) or another model can be swapped by configuration.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Role of a chat message.
type Role string

// Roles.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn of history.
type Message struct {
	Role    Role
	Content string
}

// ChatRequest is a provider-neutral request.
type ChatRequest struct {
	// System is the stable persona prompt. Keep it identical across turns so
	// prompt caches (Anthropic cache_control, llama-server prefix cache) hit.
	System string
	// Context is per-turn information (retrieved memories, conversation
	// summary, time of day). Providers place it late in the prompt so it
	// does not invalidate the cached prefix.
	Context string
	// Messages alternate user/assistant and end with a user message.
	Messages    []Message
	MaxTokens   int
	Temperature *float64
	// RepeatPenalty and RepeatLastN are llama-server sampling options, sent
	// only on a retry after a repeated reply (conversation/repeat.go).
	// Providers that do not support them ignore them.
	RepeatPenalty float64
	RepeatLastN   int
}

// StreamChunk is one piece of a streamed reply. The channel is closed after
// the final chunk; a chunk with Err set is always the last one.
type StreamChunk struct {
	Delta string
	Err   error
}

// Provider generates replies.
type Provider interface {
	Name() string
	// Streams reports whether replies arrive token by token. When false the
	// whole reply arrives as one chunk.
	Streams() bool
	GenerateResponse(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error)
}

// ErrorKind classifies provider failures for the UI and for retries.
type ErrorKind string

// Error kinds.
const (
	KindUnavailable ErrorKind = "provider_unavailable"
	KindRateLimited ErrorKind = "provider_rate_limited"
	KindTimeout     ErrorKind = "provider_timeout"
	KindRefused     ErrorKind = "provider_refused"
	KindBadRequest  ErrorKind = "provider_bad_request"
	KindAuth        ErrorKind = "provider_auth"
	KindEmpty       ErrorKind = "empty_response"
)

// Error is a provider failure. Message is safe to log; it never contains
// API keys.
type Error struct {
	Kind    ErrorKind
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("%s (status %d): %s", e.Kind, e.Status, e.Message) }

// Retryable reports whether trying again later may succeed.
func (e *Error) Retryable() bool {
	switch e.Kind {
	case KindUnavailable, KindRateLimited, KindTimeout, KindEmpty:
		return true
	}
	return false
}

// KindOf returns the kind of err, or KindUnavailable for unknown errors.
func KindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return KindTimeout
	}
	return KindUnavailable
}

// ErrNotConfigured is returned when no provider is set up.
var ErrNotConfigured = errors.New("AI provider is not configured")

// Collect reads a whole reply.
func Collect(ctx context.Context, p Provider, req ChatRequest) (string, error) {
	ch, err := p.GenerateResponse(ctx, req)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for c := range ch {
		if c.Err != nil {
			return "", c.Err
		}
		b.WriteString(c.Delta)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "", &Error{Kind: KindEmpty, Message: "model returned an empty reply"}
	}
	return out, nil
}

func classifyStatus(status int, msg string) *Error {
	k := KindUnavailable
	switch {
	case status == 401 || status == 403:
		k = KindAuth
	case status == 429:
		k = KindRateLimited
	case status == 408 || status == 504:
		k = KindTimeout
	case status >= 400 && status < 500:
		k = KindBadRequest
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return &Error{Kind: k, Status: status, Message: msg}
}
