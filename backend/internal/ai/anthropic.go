package ai

import (
	"context"
	"errors"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Anthropic calls Claude through the official SDK.
type Anthropic struct {
	client anthropic.Client
	Model  string
	Effort string
}

// NewAnthropic builds the provider. baseURL may be empty.
func NewAnthropic(apiKey, baseURL, model, effort string, httpClient *http.Client) *Anthropic {
	opts := []option.RequestOption{option.WithMaxRetries(2)}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	if httpClient != nil {
		opts = append(opts, option.WithHTTPClient(httpClient))
	}
	return &Anthropic{client: anthropic.NewClient(opts...), Model: model, Effort: effort}
}

// Name implements Provider.
func (p *Anthropic) Name() string { return "anthropic:" + p.Model }

// Streams implements Provider.
func (p *Anthropic) Streams() bool { return true }

func (p *Anthropic) params(req ChatRequest) anthropic.MessageNewParams {
	msgs := req.Messages
	// The Messages API requires the first message to be from the user. A
	// timeline can start with a proactive companion message; drop those.
	for len(msgs) > 0 && msgs[0].Role != RoleUser {
		msgs = msgs[1:]
	}
	out := make([]anthropic.MessageParam, 0, len(msgs))
	for i, m := range msgs {
		last := i == len(msgs)-1
		var blocks []anthropic.ContentBlockParamUnion
		if last && req.Context != "" {
			// Per-turn context goes into the newest user turn, after the
			// cached history, so it does not invalidate the cache.
			blocks = append(blocks, anthropic.NewTextBlock("<context>\n"+req.Context+"\n</context>"))
		}
		tb := anthropic.TextBlockParam{Text: m.Content}
		if i == len(msgs)-2 {
			// Cache the history up to the previous turn.
			tb.CacheControl = anthropic.NewCacheControlEphemeralParam()
		}
		blocks = append(blocks, anthropic.ContentBlockParamUnion{OfText: &tb})
		if m.Role == RoleUser {
			out = append(out, anthropic.NewUserMessage(blocks...))
		} else {
			out = append(out, anthropic.NewAssistantMessage(blocks...))
		}
	}
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(p.Model),
		MaxTokens: int64(req.MaxTokens),
		System: []anthropic.TextBlockParam{{
			Text:         req.System,
			CacheControl: anthropic.NewCacheControlEphemeralParam(),
		}},
		Messages: out,
	}
	if p.Effort != "" {
		params.OutputConfig = anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort(p.Effort)}
	}
	return params
}

// GenerateResponse implements Provider.
func (p *Anthropic) GenerateResponse(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error) {
	stream := p.client.Messages.NewStreaming(ctx, p.params(req))
	ch := make(chan StreamChunk, 16)
	go func() {
		defer close(ch)
		defer stream.Close()
		refused := false
		for stream.Next() {
			switch ev := stream.Current().AsAny().(type) {
			case anthropic.ContentBlockDeltaEvent:
				if d, ok := ev.Delta.AsAny().(anthropic.TextDelta); ok && d.Text != "" {
					select {
					case ch <- StreamChunk{Delta: d.Text}:
					case <-ctx.Done():
						return
					}
				}
			case anthropic.MessageDeltaEvent:
				if ev.Delta.StopReason == anthropic.StopReasonRefusal {
					refused = true
				}
			}
		}
		if err := stream.Err(); err != nil {
			ch <- StreamChunk{Err: anthropicError(err)}
			return
		}
		if refused {
			ch <- StreamChunk{Err: &Error{Kind: KindRefused, Message: "the model declined to answer"}}
		}
	}()
	return ch, nil
}

func anthropicError(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return classifyStatus(apiErr.StatusCode, apiErr.Error())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: "model request timed out"}
	}
	return &Error{Kind: KindUnavailable, Message: "could not reach the model API"}
}
