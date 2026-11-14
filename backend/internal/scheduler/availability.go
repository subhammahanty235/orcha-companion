package scheduler

import (
	"context"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
)

// Activity message limits.
const (
	maxActivityPerDay = 3
	// recentChat: activity messages only go to someone who was chatting
	// this recently, so they read as part of the conversation, not as a
	// notification out of nowhere.
	recentChat = 60 * time.Minute
)

// AnnounceChance is how often each transition gets a message, so some are
// silent. It is decided per user, occasion and day, so every instance
// agrees.
var AnnounceChance = map[string]float64{"break": 0.6, "wind_down": 0.5, "goodnight": 0.85, "back": 1}

func chance(userID, occasion string, day time.Time) float64 {
	h := fnv.New64a()
	h.Write([]byte(userID + "|" + occasion + "|" + day.Format(time.DateOnly)))
	return float64(h.Sum64()%10000) / 10000
}

// occasionFor names the activity message a routine transition may get.
// Changes the user caused (pausing, a hand-set state, chatting) are silent.
func occasionFor(from rhythm.State, to rhythm.Status) string {
	if to.Reason != rhythm.ReasonRoutine {
		return ""
	}
	switch {
	case from == rhythm.Available && (to.State == rhythm.Busy || to.State == rhythm.Away):
		return "break"
	case (from == rhythm.Busy || from == rhythm.Away) && to.State == rhythm.Available:
		return "back"
	case from == rhythm.Available && to.State == rhythm.Resting:
		return "wind_down"
	case (from == rhythm.Resting || from == rhythm.Available) && to.State == rhythm.Sleeping:
		return "goodnight"
	}
	return ""
}

// Transitions moves each user's companion to her current simulated state,
// records the change and sometimes lets her say so in the conversation.
func (p *Proactive) Transitions(ctx context.Context, now time.Time) error {
	// Hand-set states and pauses end on their own.
	if _, err := p.DB.Exec(ctx, `UPDATE user_rhythm SET override_state = NULL, override_until = NULL, override_kind = NULL WHERE override_until <= $1`, now); err != nil {
		return err
	}
	if _, err := p.DB.Exec(ctx, `UPDATE user_rhythm SET paused_until = NULL WHERE paused_until <= $1`, now); err != nil {
		return err
	}
	rows, err := p.DB.Query(ctx, `SELECT r.user_id, cv.id FROM user_rhythm r
		JOIN users u ON u.id = r.user_id
		JOIN conversations cv ON cv.user_id = r.user_id
		WHERE u.age_flagged_at IS NULL AND (r.adaptive_enabled OR r.override_state IS NOT NULL OR r.last_state <> 'available')
		LIMIT 2000`)
	if err != nil {
		return err
	}
	type row struct{ userID, convID string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.userID, &x.convID)
		return x, err
	})
	if err != nil {
		return err
	}
	for _, u := range list {
		if err := p.transition(ctx, u.userID, u.convID, now); err != nil {
			return err
		}
	}
	return nil
}

func (p *Proactive) transition(ctx context.Context, userID, convID string, now time.Time) error {
	cfg, err := rhythm.Load(ctx, p.DB, userID)
	if err != nil {
		return err
	}
	st := rhythm.Current(cfg.Settings, userID, now, cfg.LastActive)
	if st.State == cfg.LastState {
		return nil
	}
	// Claim the change: only one instance acts on it.
	tag, err := p.DB.Exec(ctx, `UPDATE user_rhythm SET last_state = $2, last_state_at = $4 WHERE user_id = $1 AND last_state = $3`,
		userID, st.State, cfg.LastState, now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	var messageID *int64
	if occ := occasionFor(cfg.LastState, st); occ != "" {
		ok, err := p.mayAnnounce(ctx, userID, convID, cfg, occ, now)
		if err != nil {
			return err
		}
		if ok {
			if m, err := p.Gen.GenerateActivity(ctx, userID, occ); err != nil {
				p.Log.Warn("activity message failed", "occasion", occ, "err", err)
			} else {
				messageID = &m.ID
			}
		}
	}
	_, err = p.DB.Exec(ctx, `INSERT INTO availability_events (user_id, from_state, to_state, reason, message_id)
		VALUES ($1, $2, $3, $4, $5)`, userID, cfg.LastState, st.State, st.Reason, messageID)
	return err
}

// mayAnnounce decides whether a transition gets a message.
func (p *Proactive) mayAnnounce(ctx context.Context, userID, convID string, cfg rhythm.Config, occasion string, now time.Time) (bool, error) {
	if p.Gen == nil {
		return false, nil
	}
	loc := cfg.Location()
	lt := now.In(loc)
	midnight := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc)
	var userMsgs, today int
	var lastKind, lastSender, lastOccasion string
	var lastAt *time.Time
	err := p.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM messages WHERE conversation_id = $1 AND sender_type = 'user'),
			(SELECT count(*) FROM messages WHERE conversation_id = $1 AND kind = 'activity' AND created_at >= $2),
			COALESCE(l.kind, ''), COALESCE(l.sender_type, ''), COALESCE(l.occasion, ''), l.created_at
		FROM (SELECT 1) one LEFT JOIN LATERAL (
			SELECT kind, sender_type, occasion, created_at FROM messages WHERE conversation_id = $1 ORDER BY id DESC LIMIT 1) l ON true`,
		convID, midnight).Scan(&userMsgs, &today, &lastKind, &lastSender, &lastOccasion, &lastAt)
	if err != nil {
		return false, err
	}
	if userMsgs < p.MinUserMessages || today >= maxActivityPerDay {
		return false, nil
	}
	quiet := rhythm.QuietAt(cfg.Settings, now)
	if occasion == "back" {
		// Only to keep her word: she said she was taking a break, and the
		// user has not written since.
		return !quiet && lastSender == "companion" && lastKind == "activity" && lastOccasion == "break" &&
			lastAt != nil && now.Sub(*lastAt) < 2*time.Hour, nil
	}
	if cfg.LastActive == nil || now.Sub(*cfg.LastActive) > recentChat {
		return false, nil
	}
	if lastSender == "companion" && (lastKind == "proactive" || lastKind == "activity") {
		return false, nil // no double texting
	}
	// A break is optional chatter: never in quiet hours. Winding down and
	// goodnight only reach someone who was chatting within the hour, so
	// they are part of that conversation and allowed late at night.
	if quiet && occasion == "break" {
		return false, nil
	}
	want := AnnounceChance[occasion]
	if occasion == "break" && cfg.BreakFrequency == "less" {
		want = 0.3 // the "balanced" preset rarely interrupts
	}
	return chance(userID, occasion, midnight) < want, nil
}
