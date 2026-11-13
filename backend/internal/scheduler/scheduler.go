// Package scheduler runs the companion's unprompted behaviour: her simulated
// state transitions (with the occasional activity message) and proactive
// conversation starters, within the limits the user set.
//
// Proactive rules, all enforced here (docs/specs/daily-rhythm.md):
//   - only users who turned proactive messages on (off by default), and only
//     the kinds they enabled (morning, birthday, follow_up, check_in, memory);
//   - only during her waking day and never in quiet hours, in the user's
//     time zone, and never while her simulated routine has her away/asleep;
//   - at most the daily maximum for the chosen frequency, 3+ hours apart;
//   - at most one pending message per user (unique index), so no duplicates,
//     and each dated memory is followed up once;
//   - never a second message while the last proactive one is unanswered
//     (a birthday wish is the only exception);
//   - check-ins only after the user has been away a while, with enough real
//     conversation to refer to.
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/conversation"
	"github.com/subhammahanty235/orcha-companion/backend/internal/memory"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
)

// Generator writes unprompted messages. *conversation.Service implements it.
type Generator interface {
	GenerateProactive(ctx context.Context, userID, trigger, note string) (*conversation.Message, error)
	GenerateActivity(ctx context.Context, userID, occasion string) (*conversation.Message, error)
}

// Proactive is the PostgreSQL-backed scheduler.
type Proactive struct {
	DB       *pgxpool.Pool
	Gen      Generator
	Memories *memory.Store
	Log      *slog.Logger
	// MinInactive is how long the user must have been away for a check-in.
	MinInactive time.Duration
	// MinUserMessages is the minimum history needed for context.
	MinUserMessages int
	// MinGap is the least time between two proactive messages.
	MinGap time.Duration
	// Delay returns how far ahead to schedule a trigger (randomised by
	// default; tests replace it).
	Delay func(trigger string) time.Duration
}

func (p *Proactive) delay(trigger string) time.Duration {
	if p.Delay != nil {
		return p.Delay(trigger)
	}
	switch trigger {
	case "birthday", "morning":
		return time.Duration(2+rand.IntN(15)) * time.Minute
	case "follow_up":
		return time.Duration(10+rand.IntN(50)) * time.Minute
	}
	return time.Duration(20+rand.IntN(100)) * time.Minute
}

// Run handles transitions, planning and dispatch every minute until ctx ends.
func (p *Proactive) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		now := time.Now()
		if err := p.Transitions(ctx, now); err != nil && ctx.Err() == nil {
			p.Log.Error("availability transitions", "err", err)
		}
		if err := p.Plan(ctx, now); err != nil && ctx.Err() == nil {
			p.Log.Error("proactive plan", "err", err)
		}
		if err := p.Dispatch(ctx, now); err != nil && ctx.Err() == nil {
			p.Log.Error("proactive dispatch", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type candidate struct {
	UserID, CompanionID, ConversationID string
}

// facts are what the rules look at, read in one query.
type facts struct {
	sentToday    int
	lastSentAt   *time.Time
	userMsgs     int
	lastKind     string
	lastSender   string
	sentTriggers []string
}

func localDate(c rhythm.Config, t time.Time) time.Time {
	lt := t.In(c.Location())
	return time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, time.UTC)
}

func (p *Proactive) facts(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, c candidate, day time.Time) (facts, error) {
	var f facts
	err := db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM proactive_messages WHERE user_id = $1 AND local_date = $2 AND status = 'sent'),
			(SELECT max(sent_at) FROM proactive_messages WHERE user_id = $1 AND status = 'sent'),
			(SELECT count(*) FROM messages WHERE conversation_id = $3 AND sender_type = 'user'),
			COALESCE((SELECT kind FROM messages WHERE conversation_id = $3 ORDER BY id DESC LIMIT 1), ''),
			COALESCE((SELECT sender_type FROM messages WHERE conversation_id = $3 ORDER BY id DESC LIMIT 1), ''),
			COALESCE((SELECT array_agg(trigger) FROM proactive_messages WHERE user_id = $1 AND local_date = $2 AND status = 'sent'), '{}')`,
		c.UserID, day, c.ConversationID).Scan(&f.sentToday, &f.lastSentAt, &f.userMsgs, &f.lastKind, &f.lastSender, &f.sentTriggers)
	return f, err
}

// unanswered: her last message was a proactive one and the user has not
// replied since.
func (f facts) unanswered() bool { return f.lastSender == "companion" && f.lastKind == "proactive" }

// common checks the rules every trigger shares.
func (p *Proactive) common(c rhythm.Config, f facts, now time.Time) (bool, string) {
	switch {
	case f.sentToday >= rhythm.DailyMax(c.ProactiveFrequency):
		return false, "daily limit reached"
	case f.lastKind == "safety":
		return false, "recent safety event"
	case f.lastSentAt != nil && now.Sub(*f.lastSentAt) < p.MinGap:
		return false, "too soon after the last one"
	}
	return true, ""
}

// plan is a decided proactive message.
type plan struct {
	trigger  string
	at       time.Time
	memoryID *string
}

// decide picks the most fitting trigger for now, if any.
func (p *Proactive) decide(ctx context.Context, c candidate, cfg rhythm.Config, f facts, now time.Time) (*plan, error) {
	if ok, _ := p.common(cfg, f, now); !ok {
		return nil, nil
	}
	moments, err := p.Memories.Moments(ctx, c.UserID, now, 1, 0)
	if err != nil {
		return nil, err
	}
	wake := rhythm.WakeToday(cfg.Settings, now)
	sent := func(t string) bool { return slices.Contains(f.sentTriggers, t) }

	// 1. Birthday: the one message allowed even after an unanswered one.
	if cfg.KindOn("birthday") && !sent("birthday") &&
		slices.ContainsFunc(moments, func(m memory.Moment) bool { return m.Kind == "birthday" && m.DaysAway == 0 }) {
		at := now.Add(p.delay("birthday"))
		if earliest := wake.Add(20 * time.Minute); at.Before(earliest) {
			at = earliest
		}
		return &plan{trigger: "birthday", at: at}, nil
	}
	if f.unanswered() {
		return nil, nil
	}
	// The user's last message still waits for her reply (she was asleep, or
	// a late reply is queued): that reply comes first, not a new opener.
	if f.lastSender == "user" {
		return nil, nil
	}
	// 2. Follow up yesterday's plan or event, once.
	if cfg.KindOn("follow_up") {
		for _, m := range moments {
			if m.Kind != "memory" || m.Yearly || m.DaysAway != -1 {
				continue
			}
			var done bool
			if err := p.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM proactive_messages WHERE user_id = $1 AND memory_id = $2
				AND status IN ('scheduled', 'sent'))`, c.UserID, m.MemoryID).Scan(&done); err != nil {
				return nil, err
			}
			if !done {
				id := m.MemoryID
				return &plan{trigger: "follow_up", at: now.Add(p.delay("follow_up")), memoryID: &id}, nil
			}
		}
	}
	// 3. Good morning, early in her day, if the user has not been around yet.
	if cfg.KindOn("morning") && !sent("morning") && now.Before(wake.Add(3*time.Hour)) &&
		(cfg.LastActive == nil || cfg.LastActive.Before(wake)) {
		at := wake.Add(p.delay("morning") + 15*time.Minute)
		// Adapt to the user: aim for when they usually start chatting.
		if h := rhythm.UsualFirstHour(cfg.Settings); h >= 0 {
			lw := wake.In(cfg.Location())
			usual := time.Date(lw.Year(), lw.Month(), lw.Day(), h, 10, 0, 0, cfg.Location())
			if usual.After(at) && usual.Before(wake.Add(3*time.Hour)) {
				at = usual
			}
		}
		if at.Before(now) {
			at = now.Add(2 * time.Minute)
		}
		return &plan{trigger: "morning", at: at}, nil
	}
	// 4. A check-in or a shared memory, after the user has been away a while.
	if f.userMsgs < p.MinUserMessages || (cfg.LastActive != nil && now.Sub(*cfg.LastActive) < p.MinInactive) {
		return nil, nil
	}
	if cfg.KindOn("memory") && rand.Float64() < 0.35 {
		var id string
		err := p.DB.QueryRow(ctx, `SELECT m.id FROM memories m WHERE m.user_id = $1
				AND m.memory_type IN ('shared_experience', 'milestone', 'life_event') AND m.importance >= 0.5
				AND NOT EXISTS (SELECT 1 FROM proactive_messages pm WHERE pm.memory_id = m.id AND pm.created_at > now() - interval '30 days')
			ORDER BY random() LIMIT 1`, c.UserID).Scan(&id)
		if err == nil {
			return &plan{trigger: "memory", at: now.Add(p.delay("memory")), memoryID: &id}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if cfg.KindOn("check_in") {
		return &plan{trigger: "check_in", at: now.Add(p.delay("check_in"))}, nil
	}
	return nil, nil
}

const candidateSQL = `SELECT r.user_id, co.id, cv.id
	FROM user_rhythm r
	JOIN users u ON u.id = r.user_id
	JOIN companions co ON co.user_id = r.user_id
	JOIN conversations cv ON cv.user_id = r.user_id
	WHERE r.proactive_enabled AND u.age_flagged_at IS NULL`

func scanCandidate(row pgx.Row) (candidate, error) {
	var c candidate
	err := row.Scan(&c.UserID, &c.CompanionID, &c.ConversationID)
	return c, err
}

// Plan schedules at most one future message per eligible user.
func (p *Proactive) Plan(ctx context.Context, now time.Time) error {
	rows, err := p.DB.Query(ctx, candidateSQL+` AND NOT EXISTS (
		SELECT 1 FROM proactive_messages pm WHERE pm.user_id = r.user_id AND pm.status = 'scheduled') LIMIT 500`)
	if err != nil {
		return err
	}
	cands, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (candidate, error) { return scanCandidate(r) })
	if err != nil {
		return err
	}
	for _, c := range cands {
		cfg, err := rhythm.Load(ctx, p.DB, c.UserID)
		if err != nil {
			return err
		}
		day := localDate(cfg, now)
		f, err := p.facts(ctx, p.DB, c, day)
		if err != nil {
			return err
		}
		pl, err := p.decide(ctx, c, cfg, f, now)
		if err != nil {
			return err
		}
		// Only today, and only when she may reach out; otherwise a later
		// tick tries again.
		if pl == nil || localDate(cfg, pl.at) != day || !rhythm.CanReachOut(cfg.Settings, pl.at) {
			continue
		}
		if _, err := p.DB.Exec(ctx, `INSERT INTO proactive_messages (user_id, companion_id, scheduled_at, local_date, reason, trigger, memory_id)
			VALUES ($1, $2, $3, $4, 'planned', $5, $6)
			ON CONFLICT (user_id) WHERE status = 'scheduled' DO NOTHING`,
			c.UserID, c.CompanionID, pl.at, day, pl.trigger, pl.memoryID); err != nil {
			return err
		}
	}
	return nil
}

// Dispatch sends messages that are due. Each due row is locked while it is
// sent, so two instances never send the same message.
func (p *Proactive) Dispatch(ctx context.Context, now time.Time) error {
	for range 20 {
		sent, err := p.dispatchOne(ctx, now)
		if err != nil || !sent {
			return err
		}
	}
	return nil
}

func (p *Proactive) dispatchOne(ctx context.Context, now time.Time) (bool, error) {
	tx, err := p.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	var id, trigger string
	var memoryID *string
	var c candidate
	err = tx.QueryRow(ctx, `SELECT id, user_id, trigger, memory_id FROM proactive_messages
		WHERE status = 'scheduled' AND scheduled_at <= $1 ORDER BY scheduled_at
		FOR UPDATE SKIP LOCKED LIMIT 1`, now).Scan(&id, &c.UserID, &trigger, &memoryID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	skip := func(reason string) (bool, error) {
		if _, err := tx.Exec(ctx, `UPDATE proactive_messages SET status = 'skipped', reason = $2 WHERE id = $1`, id, reason); err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}
	c, err = scanCandidate(tx.QueryRow(ctx, candidateSQL+` AND r.user_id = $1`, c.UserID))
	if errors.Is(err, pgx.ErrNoRows) {
		return skip("disabled or account paused")
	}
	if err != nil {
		return false, err
	}
	cfg, err := rhythm.Load(ctx, tx, c.UserID)
	if err != nil {
		return false, err
	}
	if !cfg.KindOn(trigger) {
		return skip("message type turned off")
	}
	if !rhythm.CanReachOut(cfg.Settings, now) {
		return skip("outside her waking hours or in quiet hours")
	}
	if st := rhythm.Current(cfg.Settings, c.UserID, now, cfg.LastActive); st.State != rhythm.Available {
		return skip("she is " + string(st.State) + " in her routine")
	}
	day := localDate(cfg, now)
	f, err := p.facts(ctx, tx, c, day)
	if err != nil {
		return false, err
	}
	if ok, reason := p.common(cfg, f, now); !ok {
		return skip(reason)
	}
	if trigger != "birthday" && f.unanswered() {
		return skip("previous proactive message unanswered")
	}
	switch trigger {
	case "morning":
		if cfg.LastActive != nil && !cfg.LastActive.Before(rhythm.WakeToday(cfg.Settings, now)) {
			return skip("user already came by this morning")
		}
	case "check_in", "memory":
		if cfg.LastActive != nil && now.Sub(*cfg.LastActive) < p.MinInactive {
			return skip("user came back before it was sent")
		}
	}
	var note string
	if memoryID != nil {
		m, err := p.Memories.Get(ctx, c.UserID, *memoryID)
		if err != nil {
			return skip("memory no longer available")
		}
		note = m.Content
	} else if trigger == "follow_up" || trigger == "memory" {
		return skip("memory no longer available")
	}
	msg, err := p.Gen.GenerateProactive(ctx, c.UserID, trigger, note)
	if err != nil {
		p.Log.Warn("proactive generation failed", "trigger", trigger, "err", err)
		if _, err := tx.Exec(ctx, `UPDATE proactive_messages SET status = 'failed', reason = 'generation failed' WHERE id = $1`, id); err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, `UPDATE proactive_messages SET status = 'sent', sent_at = now(), message_id = $2, local_date = $3 WHERE id = $1`,
		id, msg.ID, day); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
