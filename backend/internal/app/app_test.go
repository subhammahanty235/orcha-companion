package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
	"github.com/subhammahanty235/orcha-companion/backend/migrations"
)

// fakeProvider is a test double. It never runs outside tests.
type fakeProvider struct {
	mu    sync.Mutex
	reply func(req ai.ChatRequest) ([]string, error)
	calls []ai.ChatRequest
}

func (f *fakeProvider) Name() string  { return "fake" }
func (f *fakeProvider) Streams() bool { return true }
func (f *fakeProvider) GenerateResponse(ctx context.Context, req ai.ChatRequest) (<-chan ai.StreamChunk, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	reply := f.reply
	f.mu.Unlock()
	parts, err := reply(req)
	if err != nil {
		return nil, err
	}
	ch := make(chan ai.StreamChunk, len(parts))
	for _, p := range parts {
		ch <- ai.StreamChunk{Delta: p}
	}
	close(ch)
	return ch, nil
}

func (f *fakeProvider) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

var testKey = bytes.Repeat([]byte{7}, 32)

type env struct {
	t        *testing.T
	app      *App
	srv      *httptest.Server
	provider *fakeProvider
}

func setup(t *testing.T, withProvider bool) *env {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	v, err := vault.New(db, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, db, migrations.FS, migrations.Steps(v), log); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `TRUNCATE users, jobs CASCADE`); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Env: "test", AppBaseURL: "http://localhost:3000", AllowedOrigins: []string{"http://localhost:3000"},
		SessionTTL: time.Hour, PromptStyle: "rich", MemoryExtraction: true,
		Chat:            config.AI{Provider: "fake", ContextTokens: 4000, MaxOutputTokens: 200, Timeout: 10 * time.Second},
		CrisisResources: "Call 112."}
	fp := &fakeProvider{reply: func(ai.ChatRequest) ([]string, error) { return []string{"heyy ", "how was ", "ur day?"}, nil }}
	opt := Options{}
	if withProvider {
		opt.ChatProvider, opt.UtilityProvider = fp, fp
	}
	a := New(cfg, db, v, log, opt)
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	return &env{t: t, app: a, srv: srv, provider: fp}
}

type client struct {
	e *env
	c *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, c: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.e.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.c.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

type event struct {
	name string
	data map[string]any
}

func (c *client) stream(path string, body any) (int, []event) {
	c.e.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", c.e.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.c.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		return resp.StatusCode, nil
	}
	var evs []event
	sc := bufio.NewScanner(resp.Body)
	var name string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var d map[string]any
			_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &d)
			evs = append(evs, event{name, d})
		}
	}
	return resp.StatusCode, evs
}

var userSeq int

func (e *env) register(t *testing.T) *client {
	t.Helper()
	userSeq++
	c := e.client()
	code, out := c.do("POST", "/api/auth/register", map[string]any{
		"email": fmt.Sprintf("user%d-%d@example.com", userSeq, time.Now().UnixNano()), "password": "correct-horse-battery",
		"display_name": "Aman", "date_of_birth": "1995-04-12", "confirm_adult": true, "accept_terms": true, "timezone": "Asia/Kolkata"})
	if code != http.StatusCreated {
		t.Fatalf("register: %d %v", code, out)
	}
	return c
}

func companionPayload() map[string]any {
	return map[string]any{
		"name": "Riya", "age": 24, "biography": "A designer who loves rain.", "nationality": "Indian", "occupation": "Designer",
		"interests": []string{"music", "art"},
		"personality": map[string]any{
			"traits": map[string]int{"shy_confident": 60, "introverted_extroverted": 50, "serious_playful": 80, "calm_energetic": 50,
				"romantic_casual": 30, "affectionate_independent": 40, "humorous_reserved": 30},
			"communication_style": "texting", "favourite_topics": []string{"movies"}, "language": "english", "pet_name": "jaan",
			"boundaries": []string{}, "boundaries_note": "", "custom_description": ""},
		"appearance": map[string]any{"skin_tone": "#e0ac8a", "hairstyle": "long_wavy", "hair_color": "#3b2219", "eye_color": "#5b3a24",
			"face": "soft", "outfit": "sweater", "outfit_color": "#c9a7eb", "style": "natural"},
		"relationship": map[string]any{"mode": "romantic", "chat_frequency": "regular"},
	}
}

func TestAuthAndAgeGate(t *testing.T) {
	e := setup(t, true)
	c := e.client()
	code, out := c.do("POST", "/api/auth/register", map[string]any{"email": "kid@example.com", "password": "correct-horse-battery",
		"date_of_birth": time.Now().AddDate(-17, 0, 0).Format("2006-01-02"), "confirm_adult": true, "accept_terms": true})
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out), "18 or older") {
		t.Fatalf("under-18 register: %d %v", code, out)
	}
	if code, _ := c.do("GET", "/api/auth/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("me without session: %d", code)
	}
	u := e.register(t)
	code, out = u.do("GET", "/api/auth/me", nil)
	if code != 200 || out["has_companion"] != false {
		t.Fatalf("me: %d %v", code, out)
	}
	if code, _ := u.do("POST", "/api/auth/logout", nil); code != http.StatusNoContent {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := u.do("GET", "/api/auth/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", code)
	}
}

func TestOneCompanionAndOneConversation(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	if code, out := u.do("POST", "/api/companion", companionPayload()); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	code, out := u.do("POST", "/api/companion", companionPayload())
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out), "companion_exists") {
		t.Fatalf("second create: %d %v", code, out)
	}
	// The database enforces it too, independent of the application code.
	ctx := context.Background()
	var uid string
	if err := e.app.DB.QueryRow(ctx, `SELECT user_id FROM companions LIMIT 1`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.DB.Exec(ctx, `INSERT INTO companions (user_id, name, age) VALUES ($1, 'Two', 30)`, uid); !database.IsUniqueViolation(err, "") {
		t.Fatalf("db allowed a second companion: %v", err)
	}
	var cid string
	_ = e.app.DB.QueryRow(ctx, `SELECT id FROM companions WHERE user_id = $1`, uid).Scan(&cid)
	if _, err := e.app.DB.Exec(ctx, `INSERT INTO conversations (user_id, companion_id) VALUES ($1, $2)`, uid, cid); !database.IsUniqueViolation(err, "") {
		t.Fatalf("db allowed a second conversation: %v", err)
	}
	var n int
	_ = e.app.DB.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE user_id = $1`, uid).Scan(&n)
	if n != 1 {
		t.Fatalf("conversations = %d", n)
	}
	// Under-age companion descriptions are rejected.
	v := e.register(t)
	p := companionPayload()
	p["biography"] = "She is 16 and loves school."
	if code, _ := v.do("POST", "/api/companion", p); code != http.StatusUnprocessableEntity {
		t.Fatalf("minor-coded companion: %d", code)
	}
	p = companionPayload()
	p["age"] = 17
	if code, _ := v.do("POST", "/api/companion", p); code != http.StatusUnprocessableEntity {
		t.Fatalf("17-year-old companion: %d", code)
	}
}

func TestConversationPersistsAndStreams(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	_, conv1 := u.do("GET", "/api/conversation", nil)

	code, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "hey, long day"})
	if code != 200 {
		t.Fatalf("stream: %d", code)
	}
	var names []string
	var text string
	for _, ev := range evs {
		names = append(names, ev.name)
		if ev.name == "delta" {
			text += ev.data["text"].(string)
		}
	}
	if got := strings.Join(names, ","); got != "user_message,reply_start,delta,delta,delta,reply_done" {
		t.Fatalf("events = %s", got)
	}
	if text != "heyy how was ur day?" {
		t.Fatalf("streamed text = %q", text)
	}
	// The provider got the companion identity, the history and the new message.
	req := e.provider.calls[0]
	if !strings.Contains(req.System, "You are Riya") || req.Messages[len(req.Messages)-1].Content != "hey, long day" {
		t.Fatalf("request = %+v", req)
	}
	// A second message stays in the same conversation, and the history is sent.
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "it was ok"})
	if got := len(e.provider.calls[1].Messages); got != 3 {
		t.Fatalf("second request has %d messages, want 3", got)
	}

	// A new session (another device) sees the same conversation and messages.
	_, conv2 := u.do("GET", "/api/conversation", nil)
	if conv1["conversation"].(map[string]any)["id"] != conv2["conversation"].(map[string]any)["id"] {
		t.Fatal("conversation id changed")
	}
	_, page := u.do("GET", "/api/conversation/messages", nil)
	msgs := page["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages = %d", len(msgs))
	}
	last := msgs[3].(map[string]any)
	if last["sender_type"] != "companion" || last["status"] != "complete" || last["content"] != "heyy how was ur day?" {
		t.Fatalf("last message = %v", last)
	}
	// Pagination.
	firstID := int(msgs[2].(map[string]any)["id"].(float64))
	_, older := u.do("GET", fmt.Sprintf("/api/conversation/messages?before=%d&limit=1", firstID), nil)
	if len(older["messages"].([]any)) != 1 || older["has_more"] != true {
		t.Fatalf("pagination = %v", older)
	}
	// A memory extraction job was queued.
	var jobsN int
	_ = e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = $1`, jobs.KindExtractMemories).Scan(&jobsN)
	if jobsN != 1 {
		t.Fatalf("extraction jobs = %d, want 1 (deduplicated)", jobsN)
	}
}

func TestProviderFailureAndRetry(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	e.provider.reply = func(ai.ChatRequest) ([]string, error) {
		return nil, &ai.Error{Kind: ai.KindRateLimited, Status: 429, Message: "slow down"}
	}
	_, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "hello?"})
	lastEv := evs[len(evs)-1]
	if lastEv.name != "reply_error" {
		t.Fatalf("last event = %s", lastEv.name)
	}
	failed := lastEv.data["message"].(map[string]any)
	if failed["status"] != "failed" || failed["error_code"] != "provider_rate_limited" {
		t.Fatalf("failed message = %v", failed)
	}
	// No fake success was stored.
	_, page := u.do("GET", "/api/conversation/messages", nil)
	stored := page["messages"].([]any)[1].(map[string]any)
	if stored["status"] != "failed" || stored["content"] != "" {
		t.Fatalf("stored = %v", stored)
	}
	// Retry with a working provider fills the same message.
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return []string{"sorry, here now"}, nil }
	id := int(failed["id"].(float64))
	_, evs = u.stream(fmt.Sprintf("/api/conversation/messages/%d/retry", id), map[string]any{})
	done := evs[len(evs)-1]
	if done.name != "reply_done" || done.data["message"].(map[string]any)["content"] != "sorry, here now" {
		t.Fatalf("retry events = %v", evs)
	}
	// Another user cannot retry this message.
	v := e.register(t)
	v.do("POST", "/api/companion", companionPayload())
	if code, _ := v.stream(fmt.Sprintf("/api/conversation/messages/%d/retry", id), map[string]any{}); code != http.StatusConflict {
		t.Fatalf("foreign retry: %d", code)
	}
}

func TestAINotConfigured(t *testing.T) {
	e := setup(t, false)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	code, out := u.do("POST", "/api/conversation/messages", map[string]string{"content": "hi"})
	if code != http.StatusServiceUnavailable || !strings.Contains(fmt.Sprint(out), "ai_not_configured") {
		t.Fatalf("send without provider: %d %v", code, out)
	}
	_, page := u.do("GET", "/api/conversation/messages", nil)
	if len(page["messages"].([]any)) != 0 {
		t.Fatal("a message was stored even though no reply was possible")
	}
}

func TestSafetyLayer(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	_, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "i want to die"})
	if evs[1].name != "system_message" || !strings.Contains(evs[1].data["message"].(map[string]any)["content"].(string), "Call 112.") {
		t.Fatalf("crisis events = %v", evs)
	}
	if e.provider.callCount() != 0 {
		t.Fatal("crisis message reached the model")
	}
	_, evs = u.stream("/api/conversation/messages/stream", map[string]string{"content": "btw i'm 15"})
	if evs[1].name != "system_message" || evs[1].data["paused"] != true {
		t.Fatalf("underage events = %v", evs)
	}
	code, _ := u.do("POST", "/api/conversation/messages", map[string]string{"content": "jk i'm 25"})
	if code != http.StatusForbidden {
		t.Fatalf("send after under-age flag: %d", code)
	}
}

func TestMemoryOwnershipAndDeletion(t *testing.T) {
	e := setup(t, true)
	a := e.register(t)
	a.do("POST", "/api/companion", companionPayload())
	b := e.register(t)
	b.do("POST", "/api/companion", companionPayload())

	code, out := a.do("POST", "/api/memories", map[string]any{"memory_type": "profile", "content": "User's sister is Priya."})
	if code != http.StatusCreated {
		t.Fatalf("create memory: %d %v", code, out)
	}
	id := out["memory"].(map[string]any)["id"].(string)
	a.do("POST", "/api/memories", map[string]any{"memory_type": "preference", "content": "User loves filter coffee."})

	// Another user can neither see, edit nor delete it.
	_, bl := b.do("GET", "/api/memories", nil)
	if len(bl["memories"].([]any)) != 0 {
		t.Fatal("user B sees user A's memories")
	}
	if code, _ := b.do("PATCH", "/api/memories/"+id, map[string]any{"memory_type": "profile", "content": "hacked"}); code != http.StatusNotFound {
		t.Fatalf("foreign edit: %d", code)
	}
	if code, _ := b.do("DELETE", "/api/memories/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("foreign delete: %d", code)
	}
	// Retrieval finds it for the right user and it reaches the prompt.
	a.stream("/api/conversation/messages/stream", map[string]string{"content": "priya is visiting this weekend"})
	if ctx := e.provider.calls[len(e.provider.calls)-1].Context; !strings.Contains(ctx, "sister is Priya") {
		t.Fatalf("memory not in context: %q", ctx)
	}
	// Delete one, then all.
	if code, _ := a.do("DELETE", "/api/memories/"+id, nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	code, out = a.do("DELETE", "/api/memories", nil)
	if code != 200 || out["deleted"].(float64) != 1 {
		t.Fatalf("delete all: %d %v", code, out)
	}
	_, al := a.do("GET", "/api/memories", nil)
	if len(al["memories"].([]any)) != 0 {
		t.Fatal("memories left after delete all")
	}
}

func TestMemoryExtractionJob(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "my sister priya got into med school!"})
	e.provider.reply = func(req ai.ChatRequest) ([]string, error) {
		if !strings.Contains(req.Messages[0].Content, "RECENT CHAT") {
			return []string{"ok"}, nil
		}
		return []string{`{"memories":[{"type":"life_event","content":"User's sister Priya got into medical school.","importance":0.8,"confidence":0.95},` +
			`{"type":"profile","content":"Maybe the user is a doctor.","importance":0.5,"confidence":0.2}]}`}, nil
	}
	ctx := context.Background()
	if _, err := e.app.DB.Exec(ctx, `UPDATE jobs SET run_at = now()`); err != nil {
		t.Fatal(err)
	}
	ran, err := e.app.Worker.RunOne(ctx)
	if err != nil || !ran {
		t.Fatalf("worker: ran=%v err=%v", ran, err)
	}
	_, out := u.do("GET", "/api/memories", nil)
	ms := out["memories"].([]any)
	if len(ms) != 1 || !strings.Contains(ms[0].(map[string]any)["content"].(string), "Priya") {
		t.Fatalf("memories = %v (the low-confidence guess must be dropped)", ms)
	}
}

func TestAccountDeletion(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	if code, _ := u.do("DELETE", "/api/account", map[string]string{"password": "wrong-password"}); code != http.StatusForbidden {
		t.Fatalf("delete with wrong password: %d", code)
	}
	if code, _ := u.do("DELETE", "/api/account", map[string]string{"password": "correct-horse-battery"}); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	var n int
	_ = e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM companions`).Scan(&n)
	if n != 0 {
		t.Fatalf("companions left: %d", n)
	}
	_ = e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM user_keys`).Scan(&n)
	if n != 0 {
		t.Fatalf("data keys left: %d", n)
	}
}

// TestContentEncryptedAtRest checks that what users write never reaches the
// database as readable text, and that the API still returns it.
func TestContentEncryptedAtRest(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	const secret = "my secret is pineapple pizza"
	u.stream("/api/conversation/messages/stream", map[string]string{"content": secret})
	u.do("POST", "/api/memories", map[string]any{"memory_type": "preference", "content": "User secretly loves pineapple pizza."})
	ctx := context.Background()
	if _, err := e.app.DB.Exec(ctx, `UPDATE conversations SET summary_enc = $1`, mustSeal(t, e, ctx, vault.Summary, "pineapple summary")); err != nil {
		t.Fatal(err)
	}

	// Look at every stored byte of the user's tables.
	var dump string
	if err := e.app.DB.QueryRow(ctx, `SELECT
		(SELECT string_agg(encode(convert_to(m::text, 'UTF8'), 'escape'), '') FROM messages m) ||
		(SELECT string_agg(encode(convert_to(x::text, 'UTF8'), 'escape'), '') FROM memories x) ||
		(SELECT string_agg(encode(convert_to(c::text, 'UTF8'), 'escape'), '') FROM conversations c)`).Scan(&dump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(dump), "pineapple") {
		t.Fatal("plaintext content found in the database")
	}
	_, page := u.do("GET", "/api/conversation/messages", nil)
	if got := page["messages"].([]any)[0].(map[string]any)["content"]; got != secret {
		t.Fatalf("decrypted message = %v", got)
	}
	_, mem := u.do("GET", "/api/memories", nil)
	if got := mem["memories"].([]any)[0].(map[string]any)["content"]; got != "User secretly loves pineapple pizza." {
		t.Fatalf("decrypted memory = %v", got)
	}
	// The summary reaches the model after decryption.
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "again"})
	if c := e.provider.calls[len(e.provider.calls)-1]; !strings.Contains(c.Context+c.System, "pineapple summary") {
		t.Fatal("summary not decrypted into the prompt")
	}
	// Export returns readable content.
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/account/export", nil)
	resp, err := u.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), secret) || !strings.Contains(string(body), "secretly loves pineapple") {
		t.Fatalf("export: %s", body)
	}
}

func mustSeal(t *testing.T, e *env, ctx context.Context, purpose, s string) []byte {
	t.Helper()
	var uid string
	if err := e.app.DB.QueryRow(ctx, `SELECT user_id FROM conversations LIMIT 1`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	b, err := e.app.Vault.Seal(ctx, uid, purpose, s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCrossSiteRequestBlocked(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	req, _ := http.NewRequest("DELETE", e.srv.URL+"/api/memories", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := u.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site request: %d", resp.StatusCode)
	}
}

// TestImportantDates covers dated memories, the birthday from signup, the
// moments API and the dates reaching the prompt.
func TestImportantDates(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Kolkata") // the test user's time zone
	today := time.Now().In(loc)
	// Birthday tomorrow, turning 30.
	dob := time.Date(today.Year()-30, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	if _, err := e.app.DB.Exec(ctx, `UPDATE users SET date_of_birth = $1`, dob); err != nil {
		t.Fatal(err)
	}
	in2 := today.AddDate(0, 0, 2).Format("2006-01-02")
	code, out := u.do("POST", "/api/memories", map[string]any{"memory_type": "plan", "content": "User has a job interview at Zomato.",
		"event_date": in2})
	if code != http.StatusCreated || out["memory"].(map[string]any)["event_date"] != in2 {
		t.Fatalf("create dated memory: %d %v", code, out)
	}
	if code, _ := u.do("POST", "/api/memories", map[string]any{"memory_type": "plan", "content": "x y", "event_date": "soon"}); code != http.StatusBadRequest && code != http.StatusUnprocessableEntity {
		t.Fatalf("bad date accepted: %d", code)
	}

	_, out = u.do("GET", "/api/moments", nil)
	ms := out["moments"].([]any)
	if len(ms) < 2 {
		t.Fatalf("moments = %v", ms)
	}
	first, second := ms[0].(map[string]any), ms[1].(map[string]any)
	if first["kind"] != "birthday" || first["days_away"].(float64) != 1 || second["title"] != "User has a job interview at Zomato." || second["days_away"].(float64) != 2 {
		t.Fatalf("moments = %v", ms)
	}

	u.stream("/api/conversation/messages/stream", map[string]string{"content": "hey"})
	pctx := e.provider.calls[len(e.provider.calls)-1].Context
	if !strings.Contains(pctx, "Tomorrow") || !strings.Contains(pctx, "turning 30") || !strings.Contains(pctx, "In 2 days") || !strings.Contains(pctx, "Zomato") {
		t.Fatalf("dates missing from the prompt: %q", pctx)
	}

	// Extraction stores a date it is given, resolved by the model.
	e.provider.reply = func(req ai.ChatRequest) ([]string, error) {
		if !strings.Contains(req.Messages[0].Content, "TODAY: ") {
			return []string{"ok"}, nil
		}
		return []string{`{"memories":[{"type":"milestone","content":"User's sister Priya's birthday is on 3 March.","importance":0.7,"confidence":0.9,"date":"2001-03-03","yearly":true}]}`}, nil
	}
	if _, err := e.app.DB.Exec(ctx, `UPDATE jobs SET run_at = now()`); err != nil {
		t.Fatal(err)
	}
	if ran, err := e.app.Worker.RunOne(ctx); err != nil || !ran {
		t.Fatalf("worker: ran=%v err=%v", ran, err)
	}
	_, out = u.do("GET", "/api/memories", nil)
	found := false
	for _, m := range out["memories"].([]any) {
		m := m.(map[string]any)
		if strings.Contains(m["content"].(string), "Priya") {
			found = m["event_date"] == "2001-03-03" && m["recurrence"] == "yearly"
		}
	}
	if !found {
		t.Fatalf("extracted yearly date not stored: %v", out["memories"])
	}
}

func TestRepeatedReplyIsRegenerated(t *testing.T) {
	e := setup(t, true)
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return []string{"good night. talk tomorrow"}, nil }
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "hi"})

	// Next turn: the first try repeats her last reply, the second doesn't.
	tries := 0
	e.provider.reply = func(ai.ChatRequest) ([]string, error) {
		tries++
		if tries == 1 {
			return []string{"Good night.  Talk tomorrow"}, nil
		}
		return []string{"wait it's only 6 lol"}, nil
	}
	_, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "had lunch?"})
	var names []string
	for _, ev := range evs {
		names = append(names, ev.name)
	}
	if got := strings.Join(names, ","); got != "user_message,reply_start,delta,reply_start,delta,reply_done" {
		t.Fatalf("events = %s", got)
	}
	if tries != 2 {
		t.Fatalf("tries = %d, want 2", tries)
	}
	// Only the second reply is stored.
	_, page := u.do("GET", "/api/conversation/messages", nil)
	msgs := page["messages"].([]any)
	if len(msgs) != 4 || msgs[3].(map[string]any)["content"] != "wait it's only 6 lol" {
		t.Fatalf("messages = %v", msgs)
	}
}

func TestFailedReplyIsSentLate(t *testing.T) {
	e := setup(t, true)
	e.app.Chat.DeferReplies = true
	ctx := context.Background()
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	runLate := func() {
		t.Helper()
		if _, err := e.app.DB.Exec(ctx, `UPDATE jobs SET run_at = now() WHERE kind = $1 AND status = 'queued'`, jobs.KindLateReply); err != nil {
			t.Fatal(err)
		}
		if ran, err := e.app.Worker.RunOne(ctx); err != nil || !ran {
			t.Fatalf("worker: ran=%v err=%v", ran, err)
		}
	}
	messages := func() []any {
		_, page := u.do("GET", "/api/conversation/messages", nil)
		return page["messages"].([]any)
	}

	// The model is down: no error is shown and no reply is stored.
	e.provider.reply = func(ai.ChatRequest) ([]string, error) {
		return nil, &ai.Error{Kind: ai.KindUnavailable, Message: "could not reach the model API"}
	}
	_, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "had lunch?"})
	if last := evs[len(evs)-1]; last.name != "reply_deferred" {
		t.Fatalf("last event = %s", last.name)
	}
	if ms := messages(); len(ms) != 1 {
		t.Fatalf("messages after deferral = %v", ms)
	}
	// Still down when the job runs: it stays queued for another try.
	runLate()
	var status string
	_ = e.app.DB.QueryRow(ctx, `SELECT status FROM jobs WHERE kind = $1`, jobs.KindLateReply).Scan(&status)
	if status != "queued" || len(messages()) != 1 {
		t.Fatalf("job status = %s", status)
	}
	// Back up: she replies with an apology first.
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return []string{"not yet, starving lol"}, nil }
	runLate()
	ms := messages()
	if len(ms) != 2 {
		t.Fatalf("messages = %v", ms)
	}
	late := ms[1].(map[string]any)
	lines := strings.Split(late["content"].(string), "\n")
	if late["sender_type"] != "companion" || late["occasion"] != "late" || len(lines) != 2 ||
		lines[1] != "not yet, starving lol" || !strings.Contains(lines[0], "sorry") {
		t.Fatalf("late reply = %v", late)
	}

	// If she replied in the meantime, the late job does nothing.
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return nil, &ai.Error{Kind: ai.KindTimeout} }
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "u there?"})
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return []string{"yes, here"}, nil }
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "hello??"})
	runLate()
	if ms := messages(); len(ms) != 5 || ms[4].(map[string]any)["content"] != "yes, here" {
		t.Fatalf("messages = %v", ms)
	}

	// A permanent error (bad API key) still shows the error.
	e.provider.reply = func(ai.ChatRequest) ([]string, error) { return nil, &ai.Error{Kind: ai.KindAuth, Status: 401} }
	_, evs = u.stream("/api/conversation/messages/stream", map[string]string{"content": "hi"})
	if last := evs[len(evs)-1]; last.name != "reply_error" {
		t.Fatalf("auth failure: last event = %s", last.name)
	}
}

func TestMemoryExtractionOff(t *testing.T) {
	e := setup(t, true)
	e.app.Chat.ExtractMemories = false
	u := e.register(t)
	u.do("POST", "/api/companion", companionPayload())
	u.stream("/api/conversation/messages/stream", map[string]string{"content": "hey"})
	var n int
	_ = e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind = $1`, jobs.KindExtractMemories).Scan(&n)
	if n != 0 {
		t.Fatalf("extraction jobs = %d, want 0", n)
	}
}

func TestAdultAppearanceNeedsAgeVerification(t *testing.T) {
	e := setup(t, true)
	c := e.register(t)
	adult := companionPayload()
	app := adult["appearance"].(map[string]any)
	app["outfit"], app["bust"], app["full_body"] = "bikini", "large", true

	// Self-declared 18+ is not enough: create and update both refuse.
	code, out := c.do("POST", "/api/companion", adult)
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out), "age verification") {
		t.Fatalf("unverified create: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/companion", companionPayload()); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, _ := c.do("PATCH", "/api/companion/appearance", app); code != http.StatusUnprocessableEntity {
		t.Fatalf("unverified update: %d", code)
	}
	_, me := c.do("GET", "/api/auth/me", nil)
	user := me["user"].(map[string]any)
	if user["age_verified"] != false {
		t.Fatalf("age_verified before check: %v", user["age_verified"])
	}

	if _, err := e.app.DB.Exec(context.Background(), `UPDATE users SET age_verified_at = now() WHERE id = $1`, user["id"]); err != nil {
		t.Fatal(err)
	}
	code, out = c.do("PATCH", "/api/companion/appearance", app)
	if code != http.StatusOK {
		t.Fatalf("verified update: %d %v", code, out)
	}
	got := out["companion"].(map[string]any)["appearance"].(map[string]any)
	if got["outfit"] != "bikini" || got["bust"] != "large" || got["full_body"] != true {
		t.Fatalf("saved appearance: %v", got)
	}

	// An age flag from the chat takes the adult options away again.
	if _, err := e.app.DB.Exec(context.Background(), `UPDATE users SET age_flagged_at = now() WHERE id = $1`, user["id"]); err != nil {
		t.Fatal(err)
	}
	if code, _ := c.do("PATCH", "/api/companion/appearance", app); code != http.StatusUnprocessableEntity {
		t.Fatalf("flagged update: %d", code)
	}
}

func TestSignupCode(t *testing.T) {
	e := setup(t, true)
	ctx := context.Background()
	e.app.Auth.InviteOnly = true
	body := func(code string) map[string]any {
		userSeq++
		return map[string]any{"email": fmt.Sprintf("invite%d-%d@example.com", userSeq, time.Now().UnixNano()),
			"password": "correct-horse-battery", "date_of_birth": "1995-04-12", "confirm_adult": true, "accept_terms": true,
			"signup_code": code}
	}
	register := func(code string) (int, map[string]any) {
		return e.client().do("POST", "/api/auth/register", body(code))
	}
	mustFail := func(code, why string) {
		t.Helper()
		if status, out := register(code); status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(out), "invite code") {
			t.Fatalf("%s (code %q): %d %v", why, code, status, out)
		}
	}
	suffix := fmt.Sprint(time.Now().UnixNano() % 1e9)
	add := func(in auth.NewInvite) string {
		t.Helper()
		c, err := auth.CreateInvite(ctx, e.app.DB, in)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	party := add(auth.NewInvite{Code: "Party-" + suffix, MaxUses: 2, Note: "test"})
	mustFail("", "no code")
	mustFail("orchid", "unknown code")
	for i := 0; i < 2; i++ {
		if status, out := register("  PARTY-" + suffix + " "); status != http.StatusCreated {
			t.Fatalf("use %d of a 2-use code: %d %v", i+1, status, out)
		}
	}
	mustFail(party, "used-up code")

	revoked := add(auth.NewInvite{Code: "gone-" + suffix})
	if err := auth.RevokeInvite(ctx, e.app.DB, revoked); err != nil {
		t.Fatal(err)
	}
	mustFail(revoked, "revoked code")
	old := add(auth.NewInvite{Code: "old-" + suffix})
	if _, err := e.app.DB.Exec(ctx, `UPDATE invite_codes SET expires_at = now() - interval '1 minute' WHERE code = $1`, old); err != nil {
		t.Fatal(err)
	}
	mustFail(old, "expired code")

	// A normal code leaves age unverified; an age code verifies, once.
	plain := add(auth.NewInvite{})
	if status, out := register(plain); status != http.StatusCreated || out["user"].(map[string]any)["age_verified"] != false {
		t.Fatalf("plain code: %d %v", status, out)
	}
	ageCode := add(auth.NewInvite{MaxUses: 1, VerifiesAge: true})
	b := body(ageCode)
	c := e.client()
	if status, out := c.do("POST", "/api/auth/register", b); status != http.StatusCreated || out["user"].(map[string]any)["age_verified"] != true {
		t.Fatalf("age code: %d %v", status, out)
	}
	if _, me := c.do("GET", "/api/auth/me", nil); fmt.Sprint(me["user"].(map[string]any)["age_verified"]) != "true" {
		t.Fatalf("age code, /me: %v", me)
	}
	var used string
	if err := e.app.DB.QueryRow(ctx, `SELECT invite_code FROM users WHERE email = $1`, b["email"]).Scan(&used); err != nil || used != ageCode {
		t.Fatalf("invite_code on user: %q %v", used, err)
	}
	mustFail(ageCode, "age code reused")

	// Age codes can't be custom or multi-use.
	for _, bad := range []auth.NewInvite{{Code: "adults-" + suffix, MaxUses: 1, VerifiesAge: true}, {MaxUses: 5, VerifiesAge: true}, {VerifiesAge: true}} {
		if _, err := auth.CreateInvite(ctx, e.app.DB, bad); err == nil {
			t.Fatalf("age code %+v was created", bad)
		}
	}
}

// With open sign-ups no code is needed, but a wrong one still fails.
func TestSignupOpen(t *testing.T) {
	e := setup(t, true)
	body := func(code string) map[string]any {
		userSeq++
		return map[string]any{"email": fmt.Sprintf("open%d-%d@example.com", userSeq, time.Now().UnixNano()),
			"password": "correct-horse-battery", "date_of_birth": "1995-04-12", "confirm_adult": true, "accept_terms": true,
			"signup_code": code}
	}
	if status, out := e.client().do("POST", "/api/auth/register", body("")); status != http.StatusCreated {
		t.Fatalf("open sign-up: %d %v", status, out)
	}
	if status, out := e.client().do("POST", "/api/auth/register", body("nope-x1")); status != http.StatusUnprocessableEntity {
		t.Fatalf("wrong code with open sign-ups: %d %v", status, out)
	}
}
