package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/memory"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Late replies. When a reply fails for a temporary reason (the model is
// unreachable, too slow, busy or returns nothing), the user sees no error:
// the placeholder is deleted and a late_reply job answers later, starting
// with a short apology, the way a person replies after being busy. If the
// model stays down for about two hours (8 attempts) she doesn't reply; the
// user's next message tries again.

const lateMaxAttempts = 8

// lateLines open a late reply. They stay vague on purpose: the routine is
// fiction, so she never claims a real-world activity (docs/model-requirements.md 2.2).
var lateLines = map[string][]string{
	"english": {
		"sorry, got caught up with something 🙈",
		"sorry sorry, got pulled away for a bit",
		"heyy sorry for the late reply",
		"sorry, was a little busy",
	},
	"hinglish": {
		"sorry yaar, thoda busy ho gayi thi 🙈",
		"sorry sorry, kuch kaam aa gaya tha",
		"arre sorry, late reply ke liye",
		"sorry, thodi der ke liye phas gayi thi",
	},
}

func transient(k ai.ErrorKind) bool {
	switch k {
	case ai.KindUnavailable, ai.KindTimeout, ai.KindRateLimited, ai.KindEmpty:
		return true
	}
	return false
}

// lateLine picks an apology for the companion's language; none for
// languages without lines (the reply goes out alone).
func lateLine(language string, seed int64) string {
	key := "english"
	switch language {
	case "hinglish", "hindi":
		key = "hinglish"
	case "english", "mirror", "":
	default:
		return ""
	}
	lines := lateLines[key]
	return lines[int(seed%int64(len(lines)))]
}

// deferReply deletes the failed placeholder and queues a late reply. A late
// reply already waiting out a long backoff is pulled forward.
func (s *Service) deferReply(ctx context.Context, userID string, reply *Message, emit Emit) error {
	ctx = context.WithoutCancel(ctx)
	if _, err := s.DB.Exec(ctx, `DELETE FROM messages WHERE id = $1 AND status = 'streaming'`, reply.ID); err != nil {
		return err
	}
	key := "late:" + userID
	if err := jobs.EnqueueAttempts(ctx, s.DB, jobs.KindLateReply, memory.Payload(userID), key, time.Minute, lateMaxAttempts); err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `UPDATE jobs SET run_at = LEAST(run_at, now() + interval '1 minute')
		WHERE kind = $1 AND dedupe_key = $2 AND status = 'queued'`, jobs.KindLateReply, key); err != nil {
		return err
	}
	s.Log.Info("reply deferred", "user", userID)
	emit("reply_deferred", map[string]any{"id": reply.ID})
	return nil
}

// LateReply is the late_reply job: if the newest message is still the
// user's, unanswered, she replies to it now. Otherwise (she replied in the
// meantime, or a reply is streaming) there is nothing to do.
func (s *Service) LateReply(ctx context.Context, payload json.RawMessage) error {
	var p struct {
		UserID string `json:"user_id"`
		// Woke: she was asleep (night.go) and answers after waking up,
		// without the "sorry, was busy" line.
		Woke bool `json:"woke"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	if s.Provider == nil {
		return nil
	}
	var u auth.User
	if err := s.DB.QueryRow(ctx, `SELECT id, display_name, age_flagged_at, age_verified_at FROM users WHERE id = $1`, p.UserID).
		Scan(&u.ID, &u.DisplayName, &u.AgeFlaggedAt, &u.AgeVerifiedAt); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if u.AgeFlaggedAt != nil {
		return nil
	}
	u.AgeVerified = u.AgeVerifiedAt != nil
	conv, err := Get(ctx, s.DB, u.ID)
	if err != nil {
		return err
	}
	var lastID int64
	var sender, kind string
	var enc []byte
	err = s.DB.QueryRow(ctx, `SELECT id, sender_type, kind, content_enc FROM messages WHERE conversation_id = $1
		ORDER BY id DESC LIMIT 1`, conv.ID).Scan(&lastID, &sender, &kind, &enc)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (sender != "user" || kind != "chat")) {
		return nil
	}
	if err != nil {
		return err
	}
	content, err := s.Vault.Open(ctx, u.ID, vault.Message, enc)
	if err != nil {
		return err
	}
	pres := ""
	if p.Woke {
		pres = wakeNote
	}
	// An outfit request answered late still gets its change (outfit.go).
	outfit := s.planOutfit(ctx, &u, content)
	if outfit != nil {
		pres = outfit.note
	}
	req, _, err := s.buildRequestWith(ctx, &u, conv, content, lastID, false, pres)
	if err != nil {
		return err
	}
	prev, err := s.recentReplies(ctx, u.ID, conv.ID)
	if err != nil {
		return err
	}
	name := s.namePrefix(ctx, u.ID)
	text, _, err := distinctReply(prev, func(retry bool) (string, error) {
		t, err := ai.Collect(ctx, s.Provider, retryRequest(req, retry))
		return cleanReply(t, name), err
	})
	if ai.KindOf(err) == ai.KindUnavailable {
		s.noteModel(false)
	}
	if err != nil {
		return err
	}
	s.noteModel(true)
	if text == "" {
		return &ai.Error{Kind: ai.KindEmpty, Message: "empty late reply"}
	}
	comp, err := s.Companions.Get(ctx, u.ID)
	if err != nil {
		return err
	}
	if line := lateLine(comp.Personality.Language, lastID); line != "" && !p.Woke {
		text = line + "\n" + text
	}
	sealed, err := s.Vault.Seal(ctx, u.ID, vault.Message, text)
	if err != nil {
		return err
	}
	// Only if nothing was added since: the user may have sent another
	// message, which gets its own reply.
	tag, err := s.DB.Exec(ctx, `INSERT INTO messages (conversation_id, sender_type, kind, content_enc, reply_to_id, occasion)
		SELECT $1, 'companion', 'chat', $2, $3, 'late'
		WHERE NOT EXISTS (SELECT 1 FROM messages WHERE conversation_id = $1 AND id > $3)`, conv.ID, sealed, lastID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		s.Log.Info("late reply sent", "user", u.ID, "woke", p.Woke)
		s.queueExtraction(ctx, u.ID)
		if outfit != nil && outfit.change {
			s.startChange(ctx, u.ID, outfit)
		}
		s.sleepAfterReply(ctx, u.ID, content, text)
	}
	return nil
}
