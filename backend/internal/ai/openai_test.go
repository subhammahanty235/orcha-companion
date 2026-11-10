package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIStreaming(t *testing.T) {
	var got oaRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, s := range []string{"hey", "y ", "you"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", s)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	p := &OpenAICompatible{BaseURL: srv.URL, Model: "m", Streaming: true}
	out, err := Collect(context.Background(), p, ChatRequest{System: "S", Context: "C",
		Messages: []Message{{RoleUser, "a"}, {RoleAssistant, "b"}, {RoleUser, "c"}}, MaxTokens: 50})
	if err != nil || out != "heyy you" {
		t.Fatalf("Collect = %q, %v", out, err)
	}
	// Context is a system message after the newest message.
	roles := ""
	for _, m := range got.Messages {
		roles += m.Role[:1]
	}
	if roles != "suaus" || got.Messages[4].Content != "C" || !got.Stream {
		t.Fatalf("request messages = %+v", got.Messages)
	}
}

func TestOpenAINonStreaming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req oaRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Stream {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":{"message":"streaming is not supported","code":"stream_not_supported"}}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"whole reply"}}]}`)
	}))
	defer srv.Close()
	p := &OpenAICompatible{BaseURL: srv.URL, Model: "m", Streaming: false}
	out, err := Collect(context.Background(), p, ChatRequest{Messages: []Message{{RoleUser, "hi"}}})
	if err != nil || out != "whole reply" {
		t.Fatalf("Collect = %q, %v", out, err)
	}
}

func TestProviderFailures(t *testing.T) {
	cases := []struct {
		status int
		kind   ErrorKind
		retry  bool
	}{
		{429, KindRateLimited, true},
		{500, KindUnavailable, true},
		{502, KindUnavailable, true},
		{504, KindTimeout, true},
		{401, KindAuth, false},
		{400, KindBadRequest, false},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
			fmt.Fprint(w, `{"error":{"message":"boom"}}`)
		}))
		p := &OpenAICompatible{BaseURL: srv.URL, Model: "m", Streaming: true}
		_, err := Collect(context.Background(), p, ChatRequest{Messages: []Message{{RoleUser, "hi"}}})
		var e *Error
		if !errors.As(err, &e) || e.Kind != c.kind || e.Retryable() != c.retry {
			t.Errorf("status %d: err = %v, want kind %s", c.status, err, c.kind)
		}
		srv.Close()
	}
	// Unreachable server.
	p := &OpenAICompatible{BaseURL: "http://127.0.0.1:1", Model: "m"}
	if _, err := Collect(context.Background(), p, ChatRequest{Messages: []Message{{RoleUser, "hi"}}}); KindOf(err) != KindUnavailable {
		t.Errorf("unreachable: err = %v", err)
	}
	// Empty reply.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	p = &OpenAICompatible{BaseURL: srv.URL, Model: "m", Streaming: true}
	if _, err := Collect(context.Background(), p, ChatRequest{Messages: []Message{{RoleUser, "hi"}}}); KindOf(err) != KindEmpty {
		t.Errorf("empty: err = %v", err)
	}
}

func TestAnthropicParamsDropLeadingAssistant(t *testing.T) {
	p := NewAnthropic("k", "", "claude-opus-5-5", "low", nil)
	params := p.params(ChatRequest{System: "S", Context: "C", MaxTokens: 100,
		Messages: []Message{{RoleAssistant, "proactive hi"}, {RoleUser, "hey"}, {RoleAssistant, "yo"}, {RoleUser, "sup"}}})
	if len(params.Messages) != 3 || params.Messages[0].OfUser == nil {
		t.Fatalf("messages = %+v", params.Messages)
	}
	if n := len(params.Messages[2].OfUser.Content); n != 2 {
		t.Fatalf("last user turn should carry context + text, got %d blocks", n)
	}
}

func TestBuildMessagesPutsContextLast(t *testing.T) {
	req := ChatRequest{System: "name: riya", Context: "time: tue 15:23, afternoon",
		Messages: []Message{{Role: RoleUser, Content: "hi"}, {Role: RoleAssistant, Content: "heyy"}, {Role: RoleUser, Content: "lunch?"}}}
	got := buildMessages(req)
	want := []oaMessage{{"system", "name: riya"}, {"user", "hi"}, {"assistant", "heyy"}, {"user", "lunch?"}, {"system", "time: tue 15:23, afternoon"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	// An unprompted message ends with the app note; the context still comes last.
	req.Messages = append(req.Messages, Message{Role: RoleUser, Content: "[App note, not from the user: ...]"})
	if got := buildMessages(req); got[len(got)-1].Content != req.Context || got[len(got)-2].Content != "[App note, not from the user: ...]" {
		t.Fatalf("unprompted order: %v", got)
	}
	// No context: nothing extra.
	req.Context = ""
	if got := buildMessages(req); len(got) != 5 || got[len(got)-1].Role != "user" {
		t.Fatalf("without context: %v", got)
	}
}
