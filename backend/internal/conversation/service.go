package conversation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/companion"
	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/memory"
	"github.com/subhammahanty235/orcha-companion/backend/internal/persona"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
	"github.com/subhammahanty235/orcha-companion/backend/internal/safety"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// MaxMessageChars is the longest accepted user message.
const MaxMessageChars = 4000

// Emit sends one event to the client. Event names:
//
//	user_message   {message}             the saved user message
//	reply_start    {message}             the companion reply placeholder
//	delta          {id, text}            a piece of the reply
//	reply_done     {message}             the finished reply
//	reply_error    {message, error}      the reply failed; it can be retried
//	reply_deferred {id}                  the reply failed for now; the placeholder is
//	                                     deleted and she replies later (late.go)
//	system_message {message, paused}     a code-layer safety response
//	look           {today}               she changed her look after the reply (mood.go)
type Emit func(event string, data any)

// Service runs the conversation.
type Service struct {
	DB          *pgxpool.Pool
	Companions  *companion.Store
	Memories    *memory.Store
	Vault       *vault.Vault
	Provider    ai.Provider // nil when no provider is configured
	AI          config.AI
	PromptStyle string
	Safety      safety.Checker
	Resources   string
	Log         *slog.Logger
	// ExtractMemories queues memory extraction after each reply.
	ExtractMemories bool
	// DeferReplies sends temporarily failed replies later (see late.go).
	DeferReplies bool

	health modelHealth
}

// Errors returned before a reply starts.
var (
	ErrNotConfigured = httpx.Errorf(http.StatusServiceUnavailable, "ai_not_configured",
		"The AI model is not configured on the server yet. Set AI_PROVIDER and related variables (see README), then restart the backend.")
	ErrPaused = httpx.Errorf(http.StatusForbidden, "account_paused",
		"Chat is paused while we review the age on this account. This app is for adults (18+) only.")
	ErrBusy = httpx.Errorf(http.StatusConflict, "reply_in_progress", "Please wait for the current reply to finish.")
)

// AIStatus tells the UI whether chat can work.
func (s *Service) AIStatus() map[string]any {
	if s.Provider == nil {
		return map[string]any{"configured": false}
	}
	return map[string]any{"configured": true, "streaming": s.Provider.Streams(), "online": s.Online()}
}

func validateContent(content string) (string, error) {
	content = strings.TrimSpace(content)
	switch n := utf8.RuneCountInString(content); {
	case n == 0:
		return "", httpx.Errorf(http.StatusUnprocessableEntity, "empty_message", "Message is empty.")
	case n > MaxMessageChars:
		return "", httpx.Errorf(http.StatusUnprocessableEntity, "message_too_long", "Messages can be at most %d characters.", MaxMessageChars)
	}
	return content, nil
}

// failStale marks replies stuck in 'streaming' (the process died mid-reply)
// as failed, so the user can retry.
func failStale(ctx context.Context, db database.DB, convID string) error {
	_, err := db.Exec(ctx, `UPDATE messages SET status = 'failed', error_code = 'interrupted', updated_at = now()
		WHERE conversation_id = $1 AND status = 'streaming' AND updated_at < now() - interval '5 minutes'`, convID)
	return err
}

// Send saves a user message and generates the companion's reply. Errors
// returned happen before anything is emitted; later failures are emitted as
// reply_error and saved on the message.
func (s *Service) Send(ctx context.Context, user *auth.User, content string, emit Emit) error {
	content, err := validateContent(content)
	if err != nil {
		return err
	}
	if user.AgeFlaggedAt != nil {
		return ErrPaused
	}
	conv, err := Get(ctx, s.DB, user.ID)
	if err != nil {
		return err
	}
	if s.Provider == nil {
		return ErrNotConfigured
	}
	verdict := s.Safety.Check(content)
	var sysText string
	switch verdict.Category {
	case safety.Underage:
		sysText = safety.UnderageReply
	case safety.Crisis:
		sysText = safety.CrisisReply(s.Resources)
	}
	// At night she may be asleep: no reply now, or one after she wakes
	// (night.go). Safety responses above always go out at once.
	action, wakeAt := replyNow, time.Time{}
	if verdict.Category == safety.None {
		action, wakeAt = s.planNight(ctx, user.ID, conv.ID, content)
	}
	// Asked to wear something: her reply follows the plan's note (outfit.go).
	var outfit *outfitPlan
	if verdict.Category == safety.None && action == replyNow {
		outfit = s.planOutfit(ctx, user, content)
	}
	// Encrypt before the transaction: creating the user's key on first use
	// must not be rolled back with it.
	contentEnc, err := s.Vault.Seal(ctx, user.ID, vault.Message, content)
	if err != nil {
		return err
	}
	sysEnc, err := s.Vault.Seal(ctx, user.ID, vault.Message, sysText)
	if err != nil {
		return err
	}

	var userMsg, reply *Message
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := failStale(ctx, tx, conv.ID); err != nil {
			return err
		}
		var err error
		userMsg, err = scanMessage(tx.QueryRow(ctx, `INSERT INTO messages (conversation_id, sender_type, kind, content_enc)
			VALUES ($1, 'user', 'chat', $2) RETURNING `+msgCols, conv.ID, contentEnc))
		if err != nil {
			return err
		}
		switch verdict.Category {
		case safety.Underage:
			if _, err := tx.Exec(ctx, `UPDATE users SET age_flagged_at = now() WHERE id = $1`, user.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE proactive_messages SET status = 'skipped', reason = 'account paused'
				WHERE user_id = $1 AND status = 'scheduled'`, user.ID); err != nil {
				return err
			}
			reply, err = insertSystem(ctx, tx, conv.ID, userMsg.ID, sysEnc)
		case safety.Crisis:
			reply, err = insertSystem(ctx, tx, conv.ID, userMsg.ID, sysEnc)
		default:
			if action != replyNow {
				return nil
			}
			reply, err = scanMessage(tx.QueryRow(ctx, `INSERT INTO messages (conversation_id, sender_type, kind, status, reply_to_id)
				VALUES ($1, 'companion', 'chat', 'streaming', $2) RETURNING `+msgCols, conv.ID, userMsg.ID))
		}
		return err
	})
	if database.IsUniqueViolation(err, "messages_one_streaming_idx") {
		return ErrBusy
	}
	if err != nil {
		return err
	}
	userMsg.Content = content
	if reply != nil {
		reply.Content = sysText
	}
	s.touch(ctx, user.ID)
	emit("user_message", map[string]any{"message": userMsg})
	if verdict.Category != safety.None {
		s.Log.Info("safety response", "category", verdict.Category, "user", user.ID)
		emit("system_message", map[string]any{"message": reply, "paused": verdict.Category == safety.Underage})
		return nil
	}
	if action != replyNow {
		if err := s.applyNight(ctx, user.ID, action, wakeAt); err != nil {
			s.Log.Warn("night", "err", err)
		}
		return nil
	}
	emit("reply_start", map[string]any{"message": reply})
	note := ""
	if outfit != nil {
		note = outfit.note
	}
	s.generate(ctx, user, conv, userMsg, reply, emit, note)
	// She only goes to change once she has said so.
	if outfit != nil && outfit.change && reply.Status == "complete" {
		s.startChange(context.WithoutCancel(ctx), user.ID, outfit)
	}
	// She says she is happy, or they want to see her happy: she switches into her mood look (mood.go).
	if outfit == nil && reply.Status == "complete" {
		if l := s.moodLook(context.WithoutCancel(ctx), user, content, reply.Content); l != nil {
			emit("look", map[string]any{"today": l})
		}
	}
	// They said good night and so did she: she goes to sleep now.
	if reply.Status == "complete" {
		s.sleepAfterReply(context.WithoutCancel(ctx), user.ID, content, reply.Content)
	}
	return nil
}

func insertSystem(ctx context.Context, tx pgx.Tx, convID string, replyTo int64, textEnc []byte) (*Message, error) {
	return scanMessage(tx.QueryRow(ctx, `INSERT INTO messages (conversation_id, sender_type, kind, content_enc, reply_to_id)
		VALUES ($1, 'system', 'safety', $2, $3) RETURNING `+msgCols, convID, textEnc, replyTo))
}

// Retry regenerates a failed companion reply.
func (s *Service) Retry(ctx context.Context, user *auth.User, messageID int64, emit Emit) error {
	if user.AgeFlaggedAt != nil {
		return ErrPaused
	}
	conv, err := Get(ctx, s.DB, user.ID)
	if err != nil {
		return err
	}
	if s.Provider == nil {
		return ErrNotConfigured
	}
	if err := failStale(ctx, s.DB, conv.ID); err != nil {
		return err
	}
	// Ownership: the message must be in this user's conversation.
	reply, err := scanMessage(s.DB.QueryRow(ctx, `UPDATE messages SET status = 'streaming', error_code = '', content_enc = NULL, updated_at = now()
		WHERE id = $1 AND conversation_id = $2 AND sender_type = 'companion' AND kind = 'chat' AND status = 'failed'
		  AND reply_to_id IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM messages n WHERE n.conversation_id = $2 AND n.id > $1 AND n.sender_type = 'companion')
		RETURNING `+msgCols, messageID, conv.ID))
	if database.IsUniqueViolation(err, "messages_one_streaming_idx") {
		return ErrBusy
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Errorf(http.StatusConflict, "cannot_retry", "Only the latest failed reply can be retried.")
	}
	if err != nil {
		return err
	}
	userMsg, err := scanMessage(s.DB.QueryRow(ctx, `SELECT `+msgCols+` FROM messages WHERE id = $1 AND conversation_id = $2`, *reply.ReplyToID, conv.ID))
	if err != nil {
		return err
	}
	if err := open(ctx, s.Vault, user.ID, userMsg); err != nil {
		return err
	}
	emit("reply_start", map[string]any{"message": reply})
	s.generate(ctx, user, conv, userMsg, reply, emit, "")
	return nil
}

func (s *Service) touch(ctx context.Context, userID string) {
	if err := rhythm.RecordActivity(ctx, s.DB, userID); err != nil {
		s.Log.Warn("record activity", "err", err)
	}
}

// buildRequest assembles the model request for a reply to upTo.
// unprompted leaves out her simulated state: the note for the unprompted
// message already says what is going on.
func (s *Service) buildRequest(ctx context.Context, user *auth.User, conv *Conversation, query string, upTo int64, unprompted bool) (ai.ChatRequest, int64, error) {
	return s.buildRequestWith(ctx, user, conv, query, upTo, unprompted, "")
}

// buildRequestWith is buildRequest with her simulated state given by the
// caller (presOverride) instead of read from her routine.
func (s *Service) buildRequestWith(ctx context.Context, user *auth.User, conv *Conversation, query string, upTo int64, unprompted bool, presOverride string) (ai.ChatRequest, int64, error) {
	comp, err := s.Companions.Get(ctx, user.ID)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	rc, err := rhythm.Load(ctx, s.DB, user.ID)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	tz := rc.Timezone
	mems, err := s.Memories.Retrieve(ctx, user.ID, query, 6)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	moments, err := s.Memories.Moments(ctx, user.ID, time.Now(), 3, 7)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	var care bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM messages WHERE conversation_id = $1 AND kind = 'safety'
		AND created_at > now() - interval '2 hours')`, conv.ID).Scan(&care); err != nil {
		return ai.ChatRequest{}, 0, err
	}
	summary, err := s.Vault.Open(ctx, user.ID, vault.Summary, conv.SummaryEnc)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	pres := presOverride
	if pres == "" && !unprompted {
		pres = presence(rc, user.ID)
	}
	in := persona.Input{Companion: comp, UserName: user.DisplayName, Memories: mems, Moments: moments, Presence: pres, Summary: summary,
		Now: time.Now(), Timezone: tz, CareMode: care, Wearing: s.wearing(ctx, user.ID, comp, rc)}
	system := persona.System(s.PromptStyle, in)
	pctx := persona.Context(s.PromptStyle, in)

	// History: completed chat turns since the window start. User messages
	// that got a safety response are left out, as are failed replies.
	rows, err := s.DB.Query(ctx, `SELECT id, sender_type, content_enc FROM (
			SELECT m.id, m.sender_type, m.content_enc FROM messages m
			WHERE m.conversation_id = $1 AND m.id >= $2 AND m.id <= $3 AND m.status = 'complete'
			  AND m.sender_type IN ('user', 'companion') AND m.kind IN ('chat', 'proactive', 'activity')
			  AND NOT EXISTS (SELECT 1 FROM messages x WHERE x.reply_to_id = m.id AND x.kind = 'safety')
			ORDER BY m.id DESC LIMIT 400) t ORDER BY id`, conv.ID, conv.ContextStartID, upTo)
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	turns, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (persona.Turn, error) {
		var t persona.Turn
		var sender string
		var enc []byte
		if err := r.Scan(&t.ID, &sender, &enc); err != nil {
			return t, err
		}
		t.Role = ai.RoleUser
		if sender == "companion" {
			t.Role = ai.RoleAssistant
		}
		var err error
		t.Content, err = s.Vault.Open(ctx, user.ID, vault.Message, enc)
		return t, err
	})
	if err != nil {
		return ai.ChatRequest{}, 0, err
	}
	budget := s.AI.ContextTokens - s.AI.MaxOutputTokens - persona.EstimateTokens(system) - persona.EstimateTokens(pctx) - 64
	window, newStart := persona.FitHistory(turns, max(budget, 128), conv.ContextStartID)
	return ai.ChatRequest{System: system, Context: pctx, Messages: window, MaxTokens: s.AI.MaxOutputTokens,
		Temperature: s.AI.Temperature}, newStart, nil
}

// generate streams the reply into the placeholder message. note, when set,
// replaces her simulated state in the prompt (an outfit request).
func (s *Service) generate(ctx context.Context, user *auth.User, conv *Conversation, userMsg, reply *Message, emit Emit, note string) {
	fail := func(kind ai.ErrorKind, err error) {
		s.Log.Warn("reply failed", "kind", kind, "err", err, "provider", s.Provider.Name())
		if kind == ai.KindUnavailable {
			s.noteModel(false)
		}
		if s.DeferReplies && transient(kind) {
			derr := s.deferReply(ctx, user.ID, reply, emit)
			if derr == nil {
				return
			}
			s.Log.Error("defer reply", "err", derr)
		}
		reply.Status, reply.ErrorCode, reply.Content = "failed", string(kind), ""
		if _, dbErr := s.DB.Exec(context.WithoutCancel(ctx), `UPDATE messages SET status = 'failed', error_code = $2, content_enc = NULL, updated_at = now()
			WHERE id = $1`, reply.ID, string(kind)); dbErr != nil {
			s.Log.Error("save failed reply", "err", dbErr)
		}
		emit("reply_error", map[string]any{"message": reply, "error": errorInfo(kind)})
	}

	req, newStart, err := s.buildRequestWith(ctx, user, conv, userMsg.Content, userMsg.ID, false, note)
	if err != nil {
		fail(ai.KindUnavailable, err)
		return
	}
	if newStart != conv.ContextStartID {
		if _, err := s.DB.Exec(ctx, `UPDATE conversations SET context_start_id = $2 WHERE id = $1`, conv.ID, newStart); err != nil {
			s.Log.Warn("save context start", "err", err)
		}
	}
	// A jump from a previous start (not the first window) means messages
	// left the window; fold them into the summary.
	if conv.ContextStartID != 0 && newStart > conv.ContextStartID {
		if err := jobs.Enqueue(ctx, s.DB, jobs.KindSummarize, memory.Payload(user.ID), "summarize:"+user.ID, 0); err != nil {
			s.Log.Warn("enqueue summary", "err", err)
		}
	}

	prev, err := s.recentReplies(ctx, user.ID, conv.ID)
	if err != nil {
		s.Log.Warn("load recent replies", "err", err)
	}
	name := s.namePrefix(ctx, user.ID)
	gctx, cancel := context.WithTimeout(ctx, s.AI.Timeout)
	defer cancel()
	text, retried, err := distinctReply(prev, func(retry bool) (string, error) {
		if retry {
			// Clear the bubble that streamed the rejected reply.
			reply.Content = ""
			emit("reply_start", map[string]any{"message": reply})
		}
		ch, err := s.Provider.GenerateResponse(gctx, retryRequest(req, retry))
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for c := range ch {
			if c.Err != nil {
				return "", c.Err
			}
			b.WriteString(c.Delta)
			emit("delta", map[string]any{"id": reply.ID, "text": c.Delta})
		}
		return cleanReply(b.String(), name), nil
	})
	if retried {
		s.Log.Info("regenerated a repeated reply", "message_id", reply.ID)
	}
	if err != nil {
		fail(ai.KindOf(err), err)
		return
	}
	text = safety.FixHelplines(text, s.Resources)
	if text == "" {
		fail(ai.KindEmpty, errors.New("empty reply"))
		return
	}
	enc, err := s.Vault.Seal(ctx, user.ID, vault.Message, text)
	if err != nil {
		fail(ai.KindUnavailable, err)
		return
	}
	reply.Content, reply.Status = text, "complete"
	if _, err := s.DB.Exec(ctx, `UPDATE messages SET content_enc = $2, status = 'complete', error_code = '', updated_at = now() WHERE id = $1`,
		reply.ID, enc); err != nil {
		fail(ai.KindUnavailable, err)
		return
	}
	s.noteModel(true)
	emit("reply_done", map[string]any{"message": reply})
	s.queueExtraction(ctx, user.ID)
}

// queueExtraction batches memory extraction: one queued job absorbs further
// turns for 30 s.
func (s *Service) queueExtraction(ctx context.Context, userID string) {
	if !s.ExtractMemories {
		return
	}
	if err := jobs.Enqueue(ctx, s.DB, jobs.KindExtractMemories, memory.Payload(userID), "extract:"+userID, 30*time.Second); err != nil {
		s.Log.Warn("enqueue memory extraction", "err", err)
	}
}

func (s *Service) namePrefix(ctx context.Context, userID string) string {
	var name string
	_ = s.DB.QueryRow(ctx, `SELECT name FROM companions WHERE user_id = $1`, userID).Scan(&name)
	return name
}

var invisibleRe = regexp.MustCompile(`[\x{200B}-\x{200F}\x{2060}\x{FEFF}]`)

// cleanReply trims the reply and strips a leading "Name:" that small models
// sometimes add, and invisible characters.
func cleanReply(s, name string) string {
	s = invisibleRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if name != "" {
		for _, p := range []string{name + ":", strings.ToLower(name) + ":"} {
			s = strings.TrimSpace(strings.TrimPrefix(s, p))
		}
	}
	return s
}

func errorInfo(kind ai.ErrorKind) map[string]any {
	msg := "Something went wrong while she was replying. You can try again."
	retry := true
	switch kind {
	case ai.KindRateLimited:
		msg = "The AI service is busy right now. Please try again in a moment."
	case ai.KindTimeout:
		msg = "The reply took too long. Please try again."
	case ai.KindRefused:
		msg = "The model declined to answer this message. Try rephrasing it."
	case ai.KindAuth:
		msg = "The server's AI credentials were rejected. The app owner needs to check the API key."
		retry = false
	case ai.KindBadRequest:
		msg = "The AI service rejected the request. If this keeps happening, the server's model settings need checking."
	case ai.KindEmpty:
		msg = "She didn't manage to reply. Try again."
	}
	return map[string]any{"code": string(kind), "message": msg, "retryable": retry}
}

// Clear deletes every message but keeps the conversation: there is still
// exactly one conversation, now empty. Memories are kept; they have their
// own controls.
func (s *Service) Clear(ctx context.Context, userID string) error {
	conv, err := Get(ctx, s.DB, userID)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE conversation_id = $1`, conv.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE conversations SET summary_enc = NULL, summary_through_id = 0, context_start_id = 0,
			memory_through_id = 0 WHERE id = $1`, conv.ID)
		return err
	})
}

// presence describes her simulated state for the prompt, so a reply at
// night sounds like night. It uses the state the availability worker last
// recorded: the user's own message (already counted as activity) would
// otherwise always read as "chatting".
func presence(c rhythm.Config, userID string) string {
	if !c.Adaptive && c.OverrideState == "" {
		return ""
	}
	now := time.Now()
	st := rhythm.Current(c.Settings, userID, now, nil)
	switch {
	case c.LastState == rhythm.Sleeping || st.State == rhythm.Sleeping:
		return "In your simulated routine you were resting for the night and their message woke you. Be sweet and a little sleepy; never make them feel bad for writing."
	case c.LastState == rhythm.Resting || st.State == rhythm.Resting:
		return "In your simulated routine it is late and you are winding down for the night. Be cosy and relaxed; you can gently mention it is late, but keep talking as long as they want."
	case c.LastState == rhythm.Away || c.LastState == rhythm.Busy:
		return "In your simulated routine you were on a short break and are back now."
	}
	return ""
}

// wearing is what the app shows her in right now, for the prompt: today's
// look, or the bedsheet while she sleeps (surprise looks, drawn by the
// frontend from her sleep state). "" if it cannot be worked out.
func (s *Service) wearing(ctx context.Context, userID string, comp *companion.Companion, rc rhythm.Config) string {
	now := time.Now()
	if comp.Appearance.SurpriseLooks && rhythm.Current(rc.Settings, userID, now, nil).State == rhythm.Sleeping {
		return lookName(companion.OutfitSheet, "")
	}
	l, err := companion.TodayLook(ctx, s.DB, userID, comp.Appearance, now)
	if err != nil {
		s.Log.Warn("prompt: today's look", "err", err)
		return ""
	}
	return lookName(l.Outfit, l.OutfitColor)
}
