package conversation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
)

type pingProvider struct {
	fakeProvider
	down  atomic.Bool
	pings atomic.Int32
}

func (p *pingProvider) Ping(context.Context) error {
	p.pings.Add(1)
	if p.down.Load() {
		return errors.New("connection refused")
	}
	return nil
}

func TestOnline(t *testing.T) {
	// Hosted providers without Ping count as online; no provider is offline.
	if !(&Service{Provider: &fakeProvider{}}).Online() || (&Service{}).Online() {
		t.Fatal("non-pinging providers")
	}

	p := &pingProvider{}
	p.down.Store(true)
	s := &Service{Provider: p}
	if s.Online() {
		t.Fatal("first check should see the server down")
	}
	// Cached: no new ping within the TTL, even after it comes back.
	p.down.Store(false)
	s.Online()
	if n := p.pings.Load(); n != 1 {
		t.Fatalf("pings = %d, want 1", n)
	}
	// A successful reply marks it online right away.
	s.noteModel(true)
	if !s.Online() {
		t.Fatal("noteModel(true) ignored")
	}
	// Stale: the next call returns the cached value and refreshes in the background.
	s.health.mu.Lock()
	s.health.checked = time.Now().Add(-time.Minute)
	s.health.mu.Unlock()
	p.down.Store(true)
	s.Online()
	for i := 0; i < 100 && s.Online(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if s.Online() {
		t.Fatal("background refresh did not see the server go down")
	}
}

func TestOpenAIPing(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	p := &ai.OpenAICompatible{BaseURL: srv.URL, APIKey: "k"}
	if err := p.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	status = http.StatusServiceUnavailable // loading the model
	if p.Ping(context.Background()) == nil {
		t.Fatal("503 should be offline")
	}
	if (&ai.OpenAICompatible{BaseURL: "http://127.0.0.1:1"}).Ping(context.Background()) == nil {
		t.Fatal("unreachable should be offline")
	}
}
