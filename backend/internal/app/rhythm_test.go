package app

import (
	"context"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/scheduler"
)

// rhythmUser registers a user whose companion uses a daily-rhythm preset,
// in UTC with quiet hours 23-8, and sends a few messages for context.
func rhythmUser(t *testing.T, e *env, style string, proactive bool, msgs int) *client {
	t.Helper()
	u := e.register(t)
	p := companionPayload()
	p["daily_rhythm"] = map[string]any{"style": style, "proactive_enabled": proactive}
	if code, out := u.do("POST", "/api/companion", p); code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	if code, out := u.do("PATCH", "/api/companion/daily-rhythm", map[string]any{
		"routine":     map[string]any{"wake_time": "08:00", "sleep_time": "23:00", "night_routine": true, "breaks": false, "break_frequency": "balanced"},
		"quiet_hours": map[string]any{"start_hour": 23, "end_hour": 8, "timezone": "UTC", "suppress_notifications": true},
	}); code != http.StatusOK {
		t.Fatalf("rhythm: %d %v", code, out)
	}
	for _, m := range []string{"hey", "my exam is on friday", "wish me luck", "ok going to study now"}[:msgs] {
		u.stream("/api/conversation/messages/stream", map[string]string{"content": m})
	}
	return u
}

// tomorrow returns a UTC time on tomorrow's date, so simulated times are
// never in the past relative to rows the test just wrote.
func tomorrow(hhmm string) time.Time {
	d := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	t, _ := time.Parse("2006-01-02 15:04", d+" "+hhmm)
	return t
}

func (e *env) uid(t *testing.T, u *client) string {
	t.Helper()
	_, out := u.do("GET", "/api/auth/me", nil)
	return out["user"].(map[string]any)["id"].(string)
}

func TestDailyRhythmSettings(t *testing.T) {
	e := setup(t, true)
	u := rhythmUser(t, e, "natural", true, 1)
	ctx := context.Background()

	_, out := u.do("GET", "/api/companion/daily-rhythm", nil)
	dr := out["daily_rhythm"].(map[string]any)
	pr := dr["proactive"].(map[string]any)
	if dr["adaptive"] != true || pr["enabled"] != true || pr["daily_max"].(float64) != 1 || dr["routine"].(map[string]any)["wake_time"] != "08:00" {
		t.Fatalf("preset not applied: %v", dr)
	}
	// Too little sleep or waking time is rejected.
	code, out := u.do("PATCH", "/api/companion/daily-rhythm", map[string]any{
		"routine": map[string]any{"wake_time": "08:00", "sleep_time": "09:00", "night_routine": true, "breaks": true, "break_frequency": "balanced"}})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("1h day accepted: %d %v", code, out)
	}
	code, out = u.do("PATCH", "/api/companion/daily-rhythm", map[string]any{
		"routine":   map[string]any{"wake_time": "07:30", "sleep_time": "00:30", "night_routine": true, "breaks": true, "break_frequency": "more"},
		"proactive": map[string]any{"enabled": true, "frequency": "frequent", "kinds": map[string]bool{"morning": false, "birthday": true, "follow_up": true, "check_in": true, "memory": false}}})
	dr = out["daily_rhythm"].(map[string]any)
	pr = dr["proactive"].(map[string]any)
	if code != 200 || pr["daily_max"].(float64) != 3 || pr["kinds"].(map[string]any)["morning"] != false || dr["routine"].(map[string]any)["sleep_time"] != "00:30" {
		t.Fatalf("update: %d %v", code, out)
	}
	// Turning proactive messages off cancels a scheduled one.
	uid := e.uid(t, u)
	if _, err := e.app.DB.Exec(ctx, `INSERT INTO proactive_messages (user_id, companion_id, scheduled_at, local_date)
		SELECT $1, id, now() + interval '1 hour', current_date FROM companions WHERE user_id = $1`, uid); err != nil {
		t.Fatal(err)
	}
	u.do("PATCH", "/api/companion/daily-rhythm", map[string]any{"proactive": map[string]any{"enabled": false, "frequency": "minimal", "kinds": map[string]bool{}}})
	var status string
	_ = e.app.DB.QueryRow(ctx, `SELECT status FROM proactive_messages WHERE user_id = $1`, uid).Scan(&status)
	if status != "skipped" {
		t.Fatalf("scheduled message not cancelled: %s", status)
	}

	// Preview: an example day with sample lines.
	_, out = u.do("GET", "/api/companion/daily-rhythm/preview", nil)
	items := out["preview"].(map[string]any)["items"].([]any)
	kinds := []string{}
	for _, it := range items {
		m := it.(map[string]any)
		kinds = append(kinds, m["kind"].(string))
		if m["example"] == "" || m["time"] == "" {
			t.Fatalf("preview item = %v", m)
		}
	}
	if got := strings.Join(kinds, ","); !strings.HasPrefix(got, "day,break,back") || !strings.HasSuffix(got, "wind_down,sleep") {
		t.Fatalf("preview kinds = %s", got)
	}

	// Learned routine and behavioural data can be reset and cleared.
	var sum int
	_ = e.app.DB.QueryRow(ctx, `SELECT sum(x) FROM user_rhythm, unnest(activity_hours) x WHERE user_id = $1`, uid).Scan(&sum)
	if sum != 1 {
		t.Fatalf("activity not learned: %d", sum)
	}
	if code, _ := u.do("POST", "/api/companion/daily-rhythm/reset-learning", nil); code != 200 {
		t.Fatalf("reset: %d", code)
	}
	_ = e.app.DB.QueryRow(ctx, `SELECT sum(x) FROM user_rhythm, unnest(activity_hours) x WHERE user_id = $1`, uid).Scan(&sum)
	if sum != 0 {
		t.Fatalf("learning not reset: %d", sum)
	}
	if _, err := e.app.DB.Exec(ctx, `INSERT INTO availability_events (user_id, from_state, to_state) VALUES ($1, 'available', 'away')`, uid); err != nil {
		t.Fatal(err)
	}
	if code, _ := u.do("DELETE", "/api/companion/daily-rhythm/activity", nil); code != 200 {
		t.Fatalf("clear: %d", code)
	}
	var n int
	_ = e.app.DB.QueryRow(ctx, `SELECT count(*) FROM availability_events WHERE user_id = $1`, uid).Scan(&n)
	if n != 0 {
		t.Fatalf("events left: %d", n)
	}
}

func TestAvailabilityControlsNeverBlockChat(t *testing.T) {
	e := setup(t, true)
	u := rhythmUser(t, e, "natural", false, 0)
	avail := func(body map[string]any) (int, map[string]any) {
		code, out := u.do("PATCH", "/api/companion/availability/preferences", body)
		a, _ := out["availability"].(map[string]any)
		return code, a
	}
	if _, a := avail(map[string]any{"state": "sleeping"}); a["state"] != "sleeping" || a["reason"] != "override" || a["until"] == nil {
		t.Fatalf("let her rest: %v", a)
	}
	// She is asleep, and the user can still write and get a reply.
	_, evs := u.stream("/api/conversation/messages/stream", map[string]string{"content": "you up?"})
	if evs[len(evs)-1].name != "reply_done" {
		t.Fatalf("chat blocked while sleeping: %v", evs)
	}
	if _, a := avail(map[string]any{"state": "available"}); a["state"] != "available" || a["reason"] != "override" {
		t.Fatalf("bring her back: %v", a)
	}
	if _, a := avail(map[string]any{"state": ""}); a["reason"] == "override" {
		t.Fatalf("override not cleared: %v", a)
	}
	if _, a := avail(map[string]any{"paused": true}); a["paused_until"] == nil || a["state"] != "available" || a["reason"] != "paused" {
		t.Fatalf("pause: %v", a)
	}
	if _, a := avail(map[string]any{"paused": false}); a["paused_until"] != nil {
		t.Fatalf("resume: %v", a)
	}
	if code, _ := avail(map[string]any{"state": "dancing"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid state: %d", code)
	}
	_, out := u.do("GET", "/api/companion/availability", nil)
	if _, ok := out["availability"].(map[string]any)["quiet_now"]; !ok {
		t.Fatalf("availability = %v", out)
	}
}

func TestActivityMessagesOnTransitions(t *testing.T) {
	e := setup(t, true)
	u := rhythmUser(t, e, "natural", false, 4)
	ctx := context.Background()
	uid := e.uid(t, u)
	saved := maps.Clone(scheduler.AnnounceChance)
	t.Cleanup(func() { maps.Copy(scheduler.AnnounceChance, saved) })
	scheduler.AnnounceChance["wind_down"], scheduler.AnnounceChance["goodnight"] = 0, 1

	s := e.app.Scheduler
	setActive := func(at time.Time) {
		if _, err := e.app.DB.Exec(ctx, `UPDATE user_rhythm SET last_active_at = $2 WHERE user_id = $1`, uid, at); err != nil {
			t.Fatal(err)
		}
	}
	state := func() (st string, events, activity int) {
		_ = e.app.DB.QueryRow(ctx, `SELECT last_state,
			(SELECT count(*) FROM availability_events WHERE user_id = $1),
			(SELECT count(*) FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE c.user_id = $1 AND m.kind = 'activity')
			FROM user_rhythm WHERE user_id = $1`, uid).Scan(&st, &events, &activity)
		return
	}
	setActive(tomorrow("22:20"))
	if err := s.Transitions(ctx, tomorrow("12:00")); err != nil {
		t.Fatal(err)
	}
	if st, ev, _ := state(); st != "available" || ev != 0 {
		t.Fatalf("noon: %s, %d events", st, ev)
	}
	// Winding down: recorded, silent this time.
	if err := s.Transitions(ctx, tomorrow("22:35")); err != nil {
		t.Fatal(err)
	}
	if st, ev, act := state(); st != "resting" || ev != 1 || act != 0 {
		t.Fatalf("wind down: %s, %d events, %d activity", st, ev, act)
	}
	// Asleep after a recent chat: she says goodnight, in the same conversation.
	setActive(tomorrow("22:40"))
	if err := s.Transitions(ctx, tomorrow("23:05")); err != nil {
		t.Fatal(err)
	}
	if st, ev, act := state(); st != "sleeping" || ev != 2 || act != 1 {
		t.Fatalf("goodnight: %s, %d events, %d activity", st, ev, act)
	}
	last := e.provider.calls[len(e.provider.calls)-1]
	if note := last.Messages[len(last.Messages)-1].Content; !strings.Contains(note, "goodnight") || !strings.Contains(note, "simulated routine") {
		t.Fatalf("goodnight note = %q", note)
	}
	_, page := u.do("GET", "/api/conversation/messages", nil)
	msgs := page["messages"].([]any)
	gn := msgs[len(msgs)-1].(map[string]any)
	if gn["kind"] != "activity" || gn["occasion"] != "goodnight" || gn["sender_type"] != "companion" {
		t.Fatalf("goodnight message = %v", gn)
	}
	// The user writes at night: she stays up for them, silently.
	setActive(tomorrow("23:30"))
	if err := s.Transitions(ctx, tomorrow("23:35")); err != nil {
		t.Fatal(err)
	}
	var reason string
	_ = e.app.DB.QueryRow(ctx, `SELECT reason FROM availability_events WHERE user_id = $1 ORDER BY id DESC LIMIT 1`, uid).Scan(&reason)
	if st, _, act := state(); st != "resting" || act != 1 || reason != "chatting" {
		t.Fatalf("chatting at night: %s, %d activity, reason %s", st, act, reason)
	}
	// Someone who has not chatted in hours gets no goodnight.
	setActive(tomorrow("12:00").AddDate(0, 0, 1))
	if err := s.Transitions(ctx, tomorrow("08:30").AddDate(0, 0, 1)); err != nil { // wakes up (silent)
		t.Fatal(err)
	}
	setActive(tomorrow("12:00").AddDate(0, 0, 1))
	if err := s.Transitions(ctx, tomorrow("23:10").AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	if st, _, act := state(); st != "sleeping" || act != 1 {
		t.Fatalf("goodnight to an idle user: %s, %d activity", st, act)
	}
}

func proactiveCount(t *testing.T, e *env, status string) int {
	t.Helper()
	var n int
	_ = e.app.DB.QueryRow(context.Background(), `SELECT count(*) FROM proactive_messages WHERE status = $1`, status).Scan(&n)
	return n
}

func lastOccasion(t *testing.T, e *env) (kind, occasion string) {
	t.Helper()
	_ = e.app.DB.QueryRow(context.Background(), `SELECT kind, occasion FROM messages ORDER BY id DESC LIMIT 1`).Scan(&kind, &occasion)
	return
}

func TestProactiveCheckInRules(t *testing.T) {
	e := setup(t, true)
	rhythmUser(t, e, "always", true, 4)
	s := e.app.Scheduler
	s.Delay = func(string) time.Duration { return time.Minute }
	ctx := context.Background()

	// Asleep / quiet hours: nothing is planned at 2am.
	if err := s.Plan(ctx, tomorrow("02:00")); err != nil {
		t.Fatal(err)
	}
	if proactiveCount(t, e, "scheduled") != 0 {
		t.Fatal("planned a message at night")
	}
	// Midday: exactly one, even if planning runs twice.
	_ = s.Plan(ctx, tomorrow("12:00"))
	_ = s.Plan(ctx, tomorrow("12:00"))
	if proactiveCount(t, e, "scheduled") != 1 {
		t.Fatalf("scheduled = %d", proactiveCount(t, e, "scheduled"))
	}
	if err := s.Dispatch(ctx, tomorrow("12:02")); err != nil {
		t.Fatal(err)
	}
	if kind, occ := lastOccasion(t, e); proactiveCount(t, e, "sent") != 1 || kind != "proactive" || occ != "check_in" {
		t.Fatalf("sent = %d, last = %s/%s", proactiveCount(t, e, "sent"), kind, occ)
	}
	// Daily maximum (minimal = 1), then no double texting the next day.
	_ = s.Plan(ctx, tomorrow("17:00"))
	_ = s.Plan(ctx, tomorrow("12:00").AddDate(0, 0, 1))
	if proactiveCount(t, e, "scheduled") != 0 {
		t.Fatal("planned again despite the daily limit or an unanswered message")
	}
}

func TestProactiveQuietHoursOverride(t *testing.T) {
	e := setup(t, true)
	u := rhythmUser(t, e, "always", true, 4)
	u.do("PATCH", "/api/companion/daily-rhythm", map[string]any{
		"quiet_hours": map[string]any{"start_hour": 10, "end_hour": 16, "timezone": "UTC", "suppress_notifications": true}})
	e.app.Scheduler.Delay = func(string) time.Duration { return time.Minute }
	_ = e.app.Scheduler.Plan(context.Background(), tomorrow("12:00"))
	if proactiveCount(t, e, "scheduled") != 0 {
		t.Fatal("planned a message inside quiet hours")
	}
}

func TestProactiveBirthdayMorningAndFollowUp(t *testing.T) {
	e := setup(t, true)
	s := e.app.Scheduler
	s.Delay = func(string) time.Duration { return time.Minute }
	ctx := context.Background()

	// Birthday tomorrow: a wish after she wakes, even before any check-in rule.
	b := rhythmUser(t, e, "always", true, 4)
	day := tomorrow("00:00")
	if _, err := e.app.DB.Exec(ctx, `UPDATE users SET date_of_birth = $2 WHERE id = $1`, e.uid(t, b), day.AddDate(-30, 0, 0)); err != nil {
		t.Fatal(err)
	}
	_ = s.Plan(ctx, tomorrow("09:00"))
	_ = s.Dispatch(ctx, tomorrow("09:30"))
	if kind, occ := lastOccasion(t, e); kind != "proactive" || occ != "birthday" {
		t.Fatalf("birthday: %s/%s", kind, occ)
	}
	if note := e.provider.calls[len(e.provider.calls)-1]; !strings.Contains(note.Messages[len(note.Messages)-1].Content, "birthday") ||
		!strings.Contains(note.Context, "turning 30") {
		t.Fatalf("birthday request = %+v", note.Messages[len(note.Messages)-1])
	}

	// A plan dated today is followed up tomorrow, once.
	f := rhythmUser(t, e, "always", true, 4)
	today := time.Now().UTC().Format(time.DateOnly)
	if code, out := f.do("POST", "/api/memories", map[string]any{"memory_type": "plan", "content": "User has a job interview at Zomato.", "event_date": today}); code != 201 {
		t.Fatalf("memory: %d %v", code, out)
	}
	_ = s.Plan(ctx, tomorrow("11:00"))
	_ = s.Dispatch(ctx, tomorrow("11:30"))
	if kind, occ := lastOccasion(t, e); kind != "proactive" || occ != "follow_up" {
		t.Fatalf("follow up: %s/%s", kind, occ)
	}
	if note := e.provider.calls[len(e.provider.calls)-1].Messages; !strings.Contains(note[len(note)-1].Content, "Zomato") {
		t.Fatalf("follow-up note = %q", note[len(note)-1].Content)
	}

	// Good morning, when the user has not been around yet today.
	m := rhythmUser(t, e, "always", true, 4)
	_, _ = m, ctx
	sentBefore := proactiveCount(t, e, "sent")
	_ = s.Plan(ctx, tomorrow("08:30"))
	_ = s.Dispatch(ctx, tomorrow("08:45"))
	if kind, occ := lastOccasion(t, e); proactiveCount(t, e, "sent") != sentBefore+1 || kind != "proactive" || occ != "morning" {
		t.Fatalf("morning: %s/%s", kind, occ)
	}
}
