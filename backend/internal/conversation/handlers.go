package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes /api/conversation.
type Handlers struct {
	Svc *Service
	// Limiter throttles messages per user.
	Limiter *httpx.RateLimiter
}

// Get handles GET /api/conversation.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	conv, err := Get(r.Context(), h.Svc.DB, auth.UserFrom(r.Context()).ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	n, err := Count(r.Context(), h.Svc.DB, conv.ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversation": conv, "message_count": n, "ai": h.Svc.AIStatus()})
}

func queryInt(r *http.Request, key string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return max(n, 0)
}

// Messages handles GET /api/conversation/messages?before=&after=&limit=.
func (h *Handlers) Messages(w http.ResponseWriter, r *http.Request) {
	conv, err := Get(r.Context(), h.Svc.DB, auth.UserFrom(r.Context()).ID)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	limit := int(queryInt(r, "limit"))
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	ms, more, err := Page(r.Context(), h.Svc.DB, h.Svc.Vault, conv, queryInt(r, "before"), queryInt(r, "after"), limit)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"messages": ms, "has_more": more})
}

type sendInput struct {
	Content string `json:"content"`
}

func (h *Handlers) allow(w http.ResponseWriter, r *http.Request) bool {
	if !h.Limiter.Allow("msg:" + auth.UserFrom(r.Context()).ID) {
		httpx.WriteError(w, r, httpx.ErrRateLimited)
		return false
	}
	return true
}

// detached keeps generating after the client disconnects, so a reply is
// saved even if the tab closes mid-stream.
func (h *Handlers) detached(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), h.Svc.AI.Timeout+30*time.Second)
}

// Send handles POST /api/conversation/messages (non-streaming).
func (h *Handlers) Send(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	var in sendInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	ctx, cancel := h.detached(r)
	defer cancel()
	out := map[string]any{}
	status := http.StatusCreated
	err := h.Svc.Send(ctx, auth.UserFrom(r.Context()), in.Content, func(event string, data any) {
		d, _ := data.(map[string]any)
		switch event {
		case "user_message":
			out["user_message"] = d["message"]
		case "reply_done", "system_message":
			out["reply"] = d["message"]
		case "reply_error":
			out["reply"], out["error"] = d["message"], d["error"]
			status = http.StatusBadGateway
		case "reply_deferred":
			out["reply_deferred"] = true
		}
	})
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, status, out)
}

// sse writes Server-Sent Events. Headers are sent on the first event, so
// errors before generation starts can still be plain JSON errors.
type sse struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	rc      *http.ResponseController
	started bool
}

func (s *sse) start() {
	if s.started {
		return
	}
	s.started = true
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
	// Generation can outlast the server's default write deadline.
	_ = s.rc.SetWriteDeadline(time.Time{})
}

func (s *sse) emit(event string, data any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.start()
	b, _ := json.Marshal(data)
	// Write errors mean the client left; generation continues and is saved.
	_, _ = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b)
	_ = s.rc.Flush()
}

// ping keeps idle connections open while a slow model thinks.
func (s *sse) ping(done <-chan struct{}) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			s.mu.Lock()
			if s.started {
				_, _ = fmt.Fprint(s.w, ": ping\n\n")
				_ = s.rc.Flush()
			}
			s.mu.Unlock()
		}
	}
}

func (h *Handlers) stream(w http.ResponseWriter, r *http.Request, run func(ctx context.Context, emit Emit) error) {
	ctx, cancel := h.detached(r)
	defer cancel()
	s := &sse{w: w, rc: http.NewResponseController(w)}
	done := make(chan struct{})
	go s.ping(done)
	err := run(ctx, s.emit)
	close(done)
	if err != nil {
		s.mu.Lock()
		started := s.started
		s.mu.Unlock()
		if !started {
			httpx.WriteErr(w, r, err)
			return
		}
		s.emit("error", map[string]any{"error": map[string]string{"code": "internal", "message": "Something went wrong."}})
	}
}

// Stream handles POST /api/conversation/messages/stream.
func (h *Handlers) Stream(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	var in sendInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	user := auth.UserFrom(r.Context())
	h.stream(w, r, func(ctx context.Context, emit Emit) error { return h.Svc.Send(ctx, user, in.Content, emit) })
}

// Retry handles POST /api/conversation/messages/{id}/retry (SSE).
func (h *Handlers) Retry(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteErr(w, r, httpx.ErrNotFound)
		return
	}
	user := auth.UserFrom(r.Context())
	h.stream(w, r, func(ctx context.Context, emit Emit) error { return h.Svc.Retry(ctx, user, id, emit) })
}

// Clear handles DELETE /api/conversation/messages.
func (h *Handlers) Clear(w http.ResponseWriter, r *http.Request) {
	if err := h.Svc.Clear(r.Context(), auth.UserFrom(r.Context()).ID); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
