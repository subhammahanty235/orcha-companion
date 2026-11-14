package conversation

import (
	"context"
	"errors"
	"math/rand/v2"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Night behaviour: she sleeps like a person instead of answering every
// message the second it arrives.
//
//  1. A mutual good night ends the night. When her last message was a good
//     night and the user answers with a closer ("gn", "bye", "ok", "❤️",
//     "now go sleep"), she goes to sleep and the closer gets no reply.
//  2. Asleep means no instant reply. A message while she sleeps waits; she
//     answers it after her next wake-up, through the late-reply job.
//  3. Several messages in a short time wake her after a few minutes.
//
// Safety responses are decided before any of this and always go out at
// once. With her adaptive routine off (always available) only the mutual
// good night applies: she sleeps until her wake-up time, and a message
// wakes her within a few minutes instead of waiting for the morning.
// Nothing applies when the user has set a state by hand.

type nightAction int

const (
	replyNow   nightAction = iota
	noReply                // she is asleep (or just said good night) and this needs no answer
	replyLater             // she answers at wakeAt
)

const (
	// goodnightWindow: her good night only ends the night if it is this recent.
	goodnightWindow = 90 * time.Minute
	// wakeBurst messages within wakeBurstWindow wake her up.
	wakeBurst       = 3
	wakeBurstWindow = 15 * time.Minute
)

// wakeNote replaces her simulated state when she answers after sleeping.
// It contains "woke you", which the compact prompt turns into
// "state: just woke up, sleepy" (persona.compactPresence).
const wakeNote = "In your simulated routine you were asleep and their messages woke you; you just saw them. " +
	"Reply to what they said, sweet and a little sleepy; never make them feel bad for writing."

// nightInput is everything the decision needs, so it can be tested without
// a database.
type nightInput struct {
	state        rhythm.State // her state before this message
	night        bool         // late evening or night in the user's time zone
	userText     string
	herLast      string // her newest message (chat, proactive or activity), "" if none
	herLastAt    time.Time
	goodnightMsg bool // her newest message was the routine's goodnight message
	recentUser   int  // user messages since her newest message, within wakeBurstWindow (not counting this one)
	// always: her adaptive routine is off, so she only sleeps after a mutual good night and wakes quickly.
	always   bool
	now      time.Time
	nextWake time.Time
}

// decideNight returns what to do with a user message, and when to reply for
// replyLater. rnd returns a number in [0, 1).
func decideNight(in nightInput, rnd func() float64) (nightAction, time.Time) {
	closer := isCloser(in.userText)
	saidGoodnight := (in.goodnightMsg || isGoodnight(in.herLast)) && in.now.Sub(in.herLastAt) <= goodnightWindow
	switch {
	case in.state == rhythm.Sleeping && closer:
		return noReply, time.Time{}
	case in.state == rhythm.Sleeping && in.always:
		// Always available: the message wakes her; she answers in a few minutes, a little sleepy.
		return replyLater, in.now.Add(time.Duration(1+rnd()*2) * time.Minute)
	case in.state == rhythm.Sleeping && in.recentUser+1 >= wakeBurst:
		// They keep writing: it wakes her after a few minutes.
		return replyLater, in.now.Add(time.Duration(3+rnd()*5) * time.Minute)
	case in.state == rhythm.Sleeping:
		// She reads it after waking up, 10-25 minutes into her morning.
		return replyLater, in.nextWake.Add(time.Duration(10+rnd()*15) * time.Minute)
	case saidGoodnight && closer && in.night:
		return noReply, time.Time{}
	}
	return replyNow, time.Time{}
}

var (
	goodnightRe = regexp.MustCompile(`\b(good ?night|gn+|gud ?ni(gh)?te?|night night|sweet dreams|sleep well|sleep tight|` +
		`shubh ratri|so ja(o|na)?|soja|going to (sleep|bed)|off to (sleep|bed)|sone ja rahi|so rahi hoon|so jaungi)\b`)
	closerRe = regexp.MustCompile(`\b(good ?night|gn+|gud ?ni(gh)?te?|night night|sweet dreams|sleep well|sleep tight|` +
		`shubh ratri|so ja(o|na)?|soja|bye+( bye)?|tata|take care|tc|go (and |to )?(sleep|bed)|now sleep|sleep now|` +
		`see (u|you|ya) tomorrow|talk tomorrow|kal baat|ttyl|cya)\b`)
	ackRe = regexp.MustCompile(`^(ok+|okay|k+|hmm+|haan|han|ha|yes|ya|yup|yeah|acha|accha|achha|theek hai|thik hai|` +
		`love (u|you)( too)?|u too|you too|same|sure|done)$`)
	nonWord = regexp.MustCompile(`[^\p{L}\p{N}?]+`)
)

// norm lowercases and keeps letters, digits, question marks and single spaces.
func norm(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

// isGoodnight reports whether her message says good night.
func isGoodnight(s string) bool { return s != "" && goodnightRe.MatchString(norm(s)) }

// isCloser reports whether a user message only closes the conversation:
// emoji only, a short acknowledgement, or a short message saying good night
// / bye / go to sleep, with no question in it.
func isCloser(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	n := norm(s)
	if n == "" {
		return emojiOnly(s)
	}
	if strings.Contains(n, "?") {
		return false
	}
	if len(strings.Fields(n)) > 12 {
		return false
	}
	return closerRe.MatchString(n) || ackRe.MatchString(n)
}

func emojiOnly(s string) bool {
	seen := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return false
		default:
			seen = true
		}
	}
	return seen
}

// nightFacts loads the inputs for decideNight. ok is false when the user
// has set her state by hand while her routine is off: then she just replies.
func (s *Service) nightFacts(ctx context.Context, userID, convID, userText string, now time.Time) (nightInput, rhythm.Config, bool, error) {
	c, err := rhythm.Load(ctx, s.DB, userID)
	if err != nil {
		return nightInput{}, c, false, err
	}
	overridden := c.OverrideState != "" && c.OverrideUntil != nil && now.Before(*c.OverrideUntil)
	// Routine off: only the good-night sleep (or none) is in play; a state set by hand is left alone.
	always := !c.Adaptive && (!overridden || c.OverrideKind == rhythm.KindSleep)
	if !c.Adaptive && !always {
		return nightInput{}, c, false, nil
	}
	in := nightInput{userText: userText, now: now, nextWake: rhythm.NextWake(c.Settings, now), always: always}
	// Her state before this message: c.LastActive is the user's previous
	// message, so an ongoing chat keeps her up (resting) as before.
	in.state = rhythm.Current(c.Settings, userID, now, c.LastActive).State
	in.night = nightTime(c, userID, now)

	var enc []byte
	var kind, occasion string
	err = s.DB.QueryRow(ctx, `SELECT content_enc, kind, COALESCE(occasion, ''), created_at FROM messages
		WHERE conversation_id = $1 AND sender_type = 'companion' AND status = 'complete'
		  AND kind IN ('chat', 'proactive', 'activity')
		ORDER BY id DESC LIMIT 1`, convID).Scan(&enc, &kind, &occasion, &in.herLastAt)
	if err == nil {
		if in.herLast, err = s.Vault.Open(ctx, userID, vault.Message, enc); err != nil {
			return in, c, false, err
		}
		in.goodnightMsg = kind == "activity" && occasion == "goodnight"
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return in, c, false, err
	}
	err = s.DB.QueryRow(ctx, `SELECT count(*) FROM messages
		WHERE conversation_id = $1 AND sender_type = 'user' AND created_at > $2
		  AND id > COALESCE((SELECT max(id) FROM messages WHERE conversation_id = $1 AND sender_type = 'companion'), 0)`,
		convID, now.Add(-wakeBurstWindow)).Scan(&in.recentUser)
	return in, c, true, err
}

// nightTime: late evening or night for the user, or her routine says it is.
func nightTime(c rhythm.Config, userID string, now time.Time) bool {
	routine := rhythm.Current(c.Settings, userID, now, nil).State
	h := now.In(c.Location()).Hour()
	return routine == rhythm.Resting || routine == rhythm.Sleeping || h >= 21 || h < 5
}

// goodnightExchange: the user closed with a good night (or bye) and her
// reply says good night too, so the night is over without another round.
func goodnightExchange(userText, replyText string) bool {
	return isCloser(userText) && isGoodnight(replyText)
}

// sleepAfterReply puts her to sleep when the user said good night and her
// reply said it back (the other order is handled before the reply, in
// decideNight). Not at daytime, and not over a state the user set by hand.
func (s *Service) sleepAfterReply(ctx context.Context, userID, userText, replyText string) {
	if !goodnightExchange(userText, replyText) {
		return
	}
	c, err := rhythm.Load(ctx, s.DB, userID)
	if err != nil {
		s.Log.Warn("good night check", "err", err)
		return
	}
	now := time.Now()
	if c.OverrideState != "" && c.OverrideUntil != nil && now.Before(*c.OverrideUntil) && c.OverrideKind != rhythm.KindSleep {
		return
	}
	if !nightTime(c, userID, now) {
		return
	}
	if err := s.applyNight(ctx, userID, noReply, time.Time{}); err != nil {
		s.Log.Warn("good night", "err", err)
	}
}

// planNight decides how she handles a user message at night. It is called
// before the message is saved.
func (s *Service) planNight(ctx context.Context, userID, convID, userText string) (nightAction, time.Time) {
	now := time.Now()
	in, _, ok, err := s.nightFacts(ctx, userID, convID, userText, now)
	if err != nil {
		s.Log.Warn("night check", "err", err)
		return replyNow, time.Time{}
	}
	if !ok {
		return replyNow, time.Time{}
	}
	return decideNight(in, rand.Float64)
}

// applyNight puts her to sleep (or keeps her asleep until she wakes) and,
// for replyLater, queues the reply.
func (s *Service) applyNight(ctx context.Context, userID string, action nightAction, wakeAt time.Time) error {
	ctx = context.WithoutCancel(ctx)
	c, err := rhythm.Load(ctx, s.DB, userID)
	if err != nil {
		return err
	}
	now := time.Now()
	until := rhythm.NextWake(c.Settings, now)
	if action == replyLater && wakeAt.Before(until) {
		until = wakeAt // woken up early by several messages
	}
	// Marked as the night's sleep (not a state the user set), so the app can
	// say why and an always-available companion still wakes quickly.
	if err := rhythm.SetAppOverride(ctx, s.DB, userID, rhythm.Sleeping, until, rhythm.KindSleep); err != nil {
		return err
	}
	if action != replyLater {
		s.Log.Info("asleep, no reply needed", "user", userID)
		return nil
	}
	key := "wake:" + userID
	payload := []byte(`{"user_id":"` + userID + `","woke":true}`)
	if err := jobs.EnqueueAttempts(ctx, s.DB, jobs.KindLateReply, payload, key, time.Until(wakeAt), lateMaxAttempts); err != nil {
		return err
	}
	// A reply already waiting for the morning comes earlier if she was woken up.
	if _, err := s.DB.Exec(ctx, `UPDATE jobs SET run_at = LEAST(run_at, $3)
		WHERE kind = $1 AND dedupe_key = $2 AND status = 'queued'`, jobs.KindLateReply, key, wakeAt); err != nil {
		return err
	}
	s.Log.Info("asleep, reply after waking", "user", userID, "at", wakeAt)
	return nil
}
