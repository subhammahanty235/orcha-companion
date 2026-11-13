package conversation

import (
	"context"
	"errors"
	"testing"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
)

// fakeProvider returns its replies in order, one per call.
type fakeProvider struct {
	replies []string
	errs    []error
	calls   int
}

func (f *fakeProvider) Name() string  { return "fake" }
func (f *fakeProvider) Streams() bool { return false }
func (f *fakeProvider) GenerateResponse(ctx context.Context, req ai.ChatRequest) (<-chan ai.StreamChunk, error) {
	i := f.calls
	f.calls++
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	ch := make(chan ai.StreamChunk, 1)
	ch <- ai.StreamChunk{Delta: f.replies[i]}
	close(ch)
	return ch, nil
}

func TestIsRepeat(t *testing.T) {
	prev := []string{"good night babyy. talk tomorrow", "nothing much. just sitting and thinking about u", "ok"}
	cases := []struct {
		text string
		want bool
	}{
		{"good night babyy. talk tomorrow", true},
		{"  Good Night   babyy.\ntalk tomorrow ", true},       // case and whitespace
		{"good night babyy, talk tomorrow!", true},            // near-identical
		{"good night babyy. talk tomorrow\nsleep well", true}, // contains an earlier reply
		{"nothing much", true},                                // contained in an earlier reply
		{"ok so what did u eat for lunch", false},             // "ok" is too short to count
		{"lunch? not yet, i'm starving lol", false},           // different
		{"good morning babyy. how did u sleep", false},        // similar shape, different words
		{"", false},
	}
	for _, c := range cases {
		if got := isRepeat(c.text, prev); got != c.want {
			t.Errorf("isRepeat(%q) = %v, want %v (similarity to first %.2f)", c.text, got, c.want, similarity(normalize(c.text), normalize(prev[0])))
		}
	}
}

func TestDistinctReplyWithFakeProvider(t *testing.T) {
	prev := []string{"good night babyy. talk tomorrow"}
	run := func(p *fakeProvider) (string, bool, error) {
		return distinctReply(prev, func(bool) (string, error) {
			text, err := ai.Collect(context.Background(), p, ai.ChatRequest{})
			return cleanReply(text, "Molly"), err
		})
	}

	// Fresh reply: one call.
	p := &fakeProvider{replies: []string{"lunch? not yet lol"}}
	if text, retried, err := run(p); err != nil || retried || text != "lunch? not yet lol" || p.calls != 1 {
		t.Fatalf("fresh: %q %v %v calls=%d", text, retried, err, p.calls)
	}
	// Repeat, then a fresh one: the second is used.
	p = &fakeProvider{replies: []string{"Molly: Good night babyy. Talk tomorrow", "wait it's only 6 lol"}}
	if text, retried, err := run(p); err != nil || !retried || text != "wait it's only 6 lol" || p.calls != 2 {
		t.Fatalf("regenerated: %q %v %v calls=%d", text, retried, err, p.calls)
	}
	// A new first line with a repeated tail: the tail is dropped, no retry.
	loop := "i'm going to eat well tonight, sleep well tonight, and then tell u where the kiss is"
	p = &fakeProvider{replies: []string{"i'm just so nervous lol\n" + loop}}
	if text, retried, err := distinctReplyWith([]string{"i know it's annoying\n" + loop}, p); err != nil || retried || text != "i'm just so nervous lol" || p.calls != 1 {
		t.Fatalf("repeated tail: %q %v %v calls=%d", text, retried, err, p.calls)
	}
	// Every bubble repeats: regenerated.
	p = &fakeProvider{replies: []string{loop, "ok ok, no more food talk"}}
	if text, retried, _ := distinctReplyWith([]string{"i know it's annoying\n" + loop}, p); !retried || text != "ok ok, no more food talk" {
		t.Fatalf("all bubbles repeat: %q %v", text, retried)
	}
	// Short bubbles are never dropped.
	p = &fakeProvider{replies: []string{"haha\nwait what did u eat"}}
	if text, _, _ := distinctReplyWith([]string{"haha\nstop it"}, p); text != "haha\nwait what did u eat" {
		t.Fatalf("short bubble: %q", text)
	}
	// Both repeat: only one retry, and the second is kept.
	p = &fakeProvider{replies: []string{"good night babyy. talk tomorrow", "good night babyy, talk tomorrow"}}
	if text, _, err := run(p); err != nil || text != "good night babyy, talk tomorrow" || p.calls != 2 {
		t.Fatalf("both repeat: %q %v calls=%d", text, err, p.calls)
	}
	// The retry fails: the first reply is kept rather than failing the turn.
	p = &fakeProvider{replies: []string{"good night babyy. talk tomorrow", ""}, errs: []error{nil, errors.New("down")}}
	if text, _, err := run(p); err != nil || text != "good night babyy. talk tomorrow" {
		t.Fatalf("retry failed: %q %v", text, err)
	}
	// The first try fails: the error is returned, no retry.
	p = &fakeProvider{errs: []error{&ai.Error{Kind: ai.KindRateLimited}}}
	if _, _, err := run(p); ai.KindOf(err) != ai.KindRateLimited || p.calls != 1 {
		t.Fatalf("first failed: %v calls=%d", err, p.calls)
	}
}

func distinctReplyWith(prev []string, p *fakeProvider) (string, bool, error) {
	return distinctReply(prev, func(bool) (string, error) {
		text, err := ai.Collect(context.Background(), p, ai.ChatRequest{})
		return cleanReply(text, ""), err
	})
}

func TestSharedRunIsRepeat(t *testing.T) {
	// A real loop (Lilly, 2026-11-13): new first words, same tail.
	prev := []string{"good night jaan, sleep well. and eat something proper tomorrow"}
	if !isRepeat("bye Jaan, sleep well. and eat something proper tomorrow", prev) {
		t.Error("5-word shared run not detected")
	}
	if isRepeat("good night, see u tomorrow", prev) {
		t.Error("short overlap flagged as a repeat")
	}
	if got := trimRepeats("going. good night, sleep well. and eat something proper tomorrow", prev); got != "" {
		t.Errorf("trimRepeats kept a looping reply: %q", got)
	}
}

func TestRetryRequest(t *testing.T) {
	base := ai.ChatRequest{MaxTokens: 120}
	if r := retryRequest(base, false); r.RepeatPenalty != 0 || r.Temperature != nil {
		t.Error("first try must be unchanged")
	}
	r := retryRequest(base, true)
	if r.RepeatPenalty != 1.15 || r.RepeatLastN != 256 || r.Temperature == nil || *r.Temperature != 0.7 {
		t.Errorf("retry request = %+v", r)
	}
}
