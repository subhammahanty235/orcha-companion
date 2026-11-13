package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OpenAICompatible talks to any /v1/chat/completions API: the Orcha gateway,
// llama-server directly, Qwen on DashScope, OpenRouter, vLLM, Ollama...
type OpenAICompatible struct {
	BaseURL   string // without /v1
	APIKey    string
	Model     string
	Streaming bool
	Client    *http.Client
}

// Name implements Provider.
func (p *OpenAICompatible) Name() string { return "openai-compatible:" + p.Model }

// Streams implements Provider.
func (p *OpenAICompatible) Streams() bool { return p.Streaming }

type oaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type oaRequest struct {
	Model       string      `json:"model,omitempty"`
	Messages    []oaMessage `json:"messages"`
	MaxTokens   int         `json:"max_tokens,omitempty"`
	Temperature *float64    `json:"temperature,omitempty"`
	Stream      bool        `json:"stream,omitempty"`
	// llama-server extensions; omitted unless set.
	RepeatPenalty float64 `json:"repeat_penalty,omitempty"`
	RepeatLastN   int     `json:"repeat_last_n,omitempty"`
}

// buildMessages places System first and Context as a system message after
// the newest message, so it is the very last thing before her reply. The
// Orcha fine-tune was trained with its context block (time, state, dates,
// facts, mood) between the user's message and her reply. The prompt cache
// still hits: the context is never stored in history, so everything before
// it is the same prefix as last turn plus the new messages.
func buildMessages(req ChatRequest) []oaMessage {
	out := make([]oaMessage, 0, len(req.Messages)+2)
	if req.System != "" {
		out = append(out, oaMessage{"system", req.System})
	}
	for _, m := range req.Messages {
		out = append(out, oaMessage{string(m.Role), m.Content})
	}
	if req.Context != "" {
		out = append(out, oaMessage{"system", req.Context})
	}
	return out
}

func (p *OpenAICompatible) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return http.DefaultClient
}

// GenerateResponse implements Provider.
func (p *OpenAICompatible) GenerateResponse(ctx context.Context, req ChatRequest) (<-chan StreamChunk, error) {
	body, err := json.Marshal(oaRequest{Model: p.Model, Messages: buildMessages(req), MaxTokens: req.MaxTokens,
		Temperature: req.Temperature, RepeatPenalty: req.RepeatPenalty, RepeatLastN: req.RepeatLastN, Stream: p.Streaming})
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.client().Do(hreq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, &Error{Kind: KindTimeout, Message: "model request timed out"}
		}
		return nil, &Error{Kind: KindUnavailable, Message: "could not reach the model API"}
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, classifyStatus(resp.StatusCode, errorMessage(b))
	}
	ch := make(chan StreamChunk, 16)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		if p.Streaming {
			readSSE(ctx, resp.Body, ch)
		} else {
			readWhole(resp.Body, ch)
		}
	}()
	return ch, nil
}

func errorMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(b))
}

func readWhole(r io.Reader, ch chan<- StreamChunk) {
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 8<<20)).Decode(&out); err != nil {
		ch <- StreamChunk{Err: &Error{Kind: KindUnavailable, Message: "invalid response from model API"}}
		return
	}
	if len(out.Choices) == 0 {
		ch <- StreamChunk{Err: &Error{Kind: KindEmpty, Message: "model returned no choices"}}
		return
	}
	ch <- StreamChunk{Delta: out.Choices[0].Message.Content}
}

func readSSE(ctx context.Context, r io.Reader, ch chan<- StreamChunk) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			return
		}
		var ev struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if ev.Error != nil {
			ch <- StreamChunk{Err: &Error{Kind: KindUnavailable, Message: ev.Error.Message}}
			return
		}
		if len(ev.Choices) > 0 && ev.Choices[0].Delta.Content != "" {
			select {
			case ch <- StreamChunk{Delta: ev.Choices[0].Delta.Content}:
			case <-ctx.Done():
				return
			}
		}
	}
	if err := sc.Err(); err != nil {
		kind := KindUnavailable
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			kind = KindTimeout
		}
		ch <- StreamChunk{Err: &Error{Kind: kind, Message: "stream interrupted"}}
	}
}

// Embedder turns text into vectors through an OpenAI-compatible
// /v1/embeddings endpoint.
type Embedder struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

// Embed returns one vector per input.
func (e *Embedder) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": e.Model, "input": inputs})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.BaseURL+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	c := e.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, classifyStatus(resp.StatusCode, errorMessage(b))
	}
	var out struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("embeddings: decode: %w", err)
	}
	if len(out.Data) != len(inputs) {
		return nil, fmt.Errorf("embeddings: got %d vectors for %d inputs", len(out.Data), len(inputs))
	}
	vecs := make([][]float32, len(inputs))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(vecs) {
			return nil, fmt.Errorf("embeddings: bad index %d", d.Index)
		}
		vecs[d.Index] = d.Embedding
	}
	return vecs, nil
}

// Ping reports whether the model server answers. llama-server returns 503
// from /v1/models while the model is loading.
func (p *OpenAICompatible) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+"/v1/models", nil)
	if err != nil {
		return err
	}
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.client().Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("model server: %s", resp.Status)
	}
	return nil
}
