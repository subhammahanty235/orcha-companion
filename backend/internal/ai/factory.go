package ai

import (
	"net/http"

	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
)

// New builds a provider from configuration. It returns nil when no
// provider is configured; callers must handle that and tell the user.
func New(c config.AI) Provider {
	if !c.Configured() {
		return nil
	}
	hc := &http.Client{Timeout: c.Timeout}
	switch c.Provider {
	case "anthropic":
		return NewAnthropic(c.APIKey, c.BaseURL, c.Model, c.Effort, hc)
	case "openai":
		return &OpenAICompatible{BaseURL: c.BaseURL, APIKey: c.APIKey, Model: c.Model, Streaming: c.Streaming, Client: hc}
	}
	return nil
}
