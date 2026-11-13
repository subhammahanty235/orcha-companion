package conversation

import (
	"context"
	"sync"
	"time"
)

// Whether the chat model can be reached, for the app to show her as
// offline instead of available while the VM or tunnel is down. Providers
// with a Ping method (the self-hosted OpenAI-compatible server) are checked
// at most every healthTTL, in the background; hosted APIs count as online.

const healthTTL = 15 * time.Second

type pinger interface {
	Ping(ctx context.Context) error
}

type modelHealth struct {
	mu      sync.Mutex
	online  bool
	checked time.Time
	probing bool
}

// Online reports the last known reachability. The first call checks right
// away (so the first page load is right); later calls return the cached
// value and refresh it in the background when it is stale.
func (s *Service) Online() bool {
	p, ok := s.Provider.(pinger)
	if !ok {
		return s.Provider != nil
	}
	h := &s.health
	h.mu.Lock()
	first := h.checked.IsZero()
	stale := time.Since(h.checked) > healthTTL
	if stale && !h.probing {
		h.probing = true
		if first {
			h.mu.Unlock()
			s.probe(p)
			h.mu.Lock()
		} else {
			go s.probe(p)
		}
	}
	defer h.mu.Unlock()
	// Until the first check has finished, assume online.
	return h.online || h.checked.IsZero()
}

func (s *Service) probe(p pinger) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := p.Ping(ctx)
	s.noteModel(err == nil)
	s.health.mu.Lock()
	s.health.probing = false
	s.health.mu.Unlock()
}

// noteModel records reachability seen by a probe or a real request.
func (s *Service) noteModel(online bool) {
	h := &s.health
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.online != online && !h.checked.IsZero() && s.Log != nil {
		s.Log.Info("chat model reachability changed", "online", online)
	}
	h.online, h.checked = online, time.Now()
}
