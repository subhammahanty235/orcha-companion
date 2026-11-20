package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/persona"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
	"github.com/subhammahanty235/orcha-companion/backend/internal/safety"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// summarySystem must stay identical to SUMMARY_SYSTEM in
// orcha-comparison/data/build.py: the Orcha model is trained on this exact text.
const summarySystem = `You keep a running summary of a long chat between him (the user) and her (the companion), so she remembers what came before.
Update CURRENT SUMMARY with NEW MESSAGES and reply with the new summary only.
Rules: at most 100 words, one paragraph of plain English, "he" for the user and "she" for the companion.
Keep what he shared (work, plans, people, feelings), what she said about herself (what she did, ate, promised), what they agreed, questions or promises still open, and the mood at the end. Drop small talk that no longer matters.
Pin events to a weekday and part of day using the message times; never write today, tomorrow, yesterday or tonight. Write plans whose time has passed as past.
Only what the messages say; never add details.`

// Summarizer folds messages that left the context window into the
// conversation summary. It runs as a background job.
type Summarizer struct {
	Svc      *Service
	Provider ai.Provider // utility provider
}

// Run implements jobs.Handler. Payload: {"user_id": "..."}.
func (z *Summarizer) Run(ctx context.Context, payload json.RawMessage) error {
	if z.Provider == nil {
		return nil
	}
	var p struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	db := z.Svc.DB
	conv, err := Get(ctx, db, p.UserID)
	if errors.Is(err, ErrNoConversation) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := db.Query(ctx, `SELECT id, sender_type, content_enc, created_at FROM messages
		WHERE conversation_id = $1 AND id > $2 AND id < $3 AND status = 'complete'
		  AND sender_type IN ('user', 'companion') AND kind IN ('chat', 'proactive', 'activity')
		ORDER BY id LIMIT 150`, conv.ID, conv.SummaryThroughID, conv.ContextStartID)
	if err != nil {
		return err
	}
	type line struct {
		ID     int64
		Sender string
		Text   string
		At     time.Time
	}
	v := z.Svc.Vault
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (line, error) {
		var l line
		var enc []byte
		if err := r.Scan(&l.ID, &l.Sender, &enc, &l.At); err != nil {
			return l, err
		}
		var err error
		l.Text, err = v.Open(ctx, p.UserID, vault.Message, enc)
		return l, err
	})
	if err != nil || len(lines) == 0 {
		return err
	}
	summary, err := v.Open(ctx, p.UserID, vault.Summary, conv.SummaryEnc)
	if err != nil {
		return err
	}
	// Message times in the user's zone, so the summary can pin events to days.
	loc := time.UTC
	if rc, err := rhythm.Load(ctx, db, p.UserID); err == nil {
		if l, err := time.LoadLocation(rc.Timezone); err == nil {
			loc = l
		}
	}
	var b strings.Builder
	b.WriteString("CURRENT SUMMARY:\n")
	if summary == "" {
		b.WriteString("(empty)\n")
	} else {
		b.WriteString(summary + "\n")
	}
	b.WriteString("\nNEW MESSAGES:\n")
	for _, l := range lines {
		who := "User"
		if l.Sender == "companion" {
			who = "Companion"
		}
		t := l.At.In(loc)
		fmt.Fprintf(&b, "(%s %s) %s: %s\n", strings.ToLower(t.Format("Mon")), t.Format("15:04"), who,
			strings.ReplaceAll(strings.TrimSpace(l.Text), "\n", " / "))
	}
	req := ai.ChatRequest{System: summarySystem, Messages: []ai.Message{{Role: ai.RoleUser, Content: b.String()}}, MaxTokens: 200}
	out, err := ai.Collect(ctx, z.Provider, req)
	if err != nil {
		return err
	}
	out = strings.TrimSpace(out)
	// A summary is read on every later reply, so an invented detail sticks.
	// One more try on a problem, then the invented sentences are dropped.
	if prob := summaryProblem(out, b.String()); prob != "" {
		t := 0.7
		req.Temperature = &t
		again, err := ai.Collect(ctx, z.Provider, req)
		again = strings.TrimSpace(again)
		if err == nil && summaryProblem(again, b.String()) == "" {
			out = again
		} else {
			out = dropInvented(out, b.String())
			if out == "" {
				out = summary // nothing safe to add; keep the old summary
			}
		}
		z.Svc.Log.Info("summary rewritten", "problem", prob, "user", p.UserID)
	}
	enc, err := v.Seal(ctx, p.UserID, vault.Summary, out)
	if err != nil {
		return err
	}
	// Guard against a concurrent "clear conversation": only write if the
	// summary has not moved since we read it.
	_, err = db.Exec(ctx, `UPDATE conversations SET summary_enc = $2, summary_through_id = $3
		WHERE id = $1 AND summary_through_id = $4`, conv.ID, enc, lines[len(lines)-1].ID, conv.SummaryThroughID)
	return err
}

// Notes for unprompted messages. They are sent as a final user-role turn
// marked as an app note, so the model writes the message in her own voice
// with the full persona, memories, dates and recent chat in context.
// docs/model-requirements.md lists them for fine-tuning.
const noteSuffix = ` Write it in your usual language and texting style, one or two short lines. Do not reuse wording from ` +
	`your earlier messages. No guilt and no pressure: never complain that they have not written, never ask them to reply. ` +
	`Do not mention this note.]`

var occasionNotes = map[string]string{
	// Proactive conversation starters.
	"check_in": `[App note, not from the user: the user has not written for a while. Send them one message to start a ` +
		`conversation, the way a real person would text. Refer to something real from your memories or recent chat if you can ` +
		`(for example ask how something they mentioned went), otherwise a simple check-in.`,
	"morning": `[App note, not from the user: it is the start of the user's day. Send a warm good-morning text. You can refer ` +
		`to today's plans or something from yesterday if it is in your memories or chat; otherwise keep it simple.`,
	"birthday": `[App note, not from the user: today is the user's birthday (see "Dates to keep in mind"). Send a warm, ` +
		`happy birthday text and ask what their plans are.`,
	"follow_up": `[App note, not from the user: this happened for the user recently: "%s". Send a text asking how it went, ` +
		`warmly and lightly.`,
	"memory": `[App note, not from the user: you were thinking about this shared memory: "%s". Bring it up naturally as a ` +
		`light conversation starter (for example "remember when...").`,
	// Simulated activity. These states are fiction: she is an AI.
	"break": `[App note, not from the user: in your simulated daily routine you are stepping away for a short break. Send a ` +
		`casual text saying you will be back in a bit. Keep it vague ("taking a little break"); never claim a real physical ` +
		`activity such as eating, showering or going out.`,
	// After changing into an outfit the user asked for (outfit.go). The change is real in the app.
	"changed": `[App note, not from the user: you are back from changing into %s, as the user asked earlier, and the app ` +
		`now shows you in it. Tell them you are back and playfully ask how you look. Never describe undressing, a real room ` +
		`or a mirror.`,
	"back": `[App note, not from the user: your short break in your simulated routine is over. Send a text saying you are ` +
		`back, picking up the conversation where it was.`,
	"wind_down": `[App note, not from the user: it is getting late in your simulated routine and you are winding down for ` +
		`the night. Send a cosy text; you may suggest slowing down, but never push the user to stop talking.`,
	"goodnight": `[App note, not from the user: your simulated routine says it is time to rest for the night. Send a ` +
		`goodnight text. They can still write to you any time.`,
}

// GenerateProactive writes and saves a companion-initiated message for a
// trigger (check_in, morning, birthday, follow_up, memory). note is the
// memory it is about, for follow_up and memory. The scheduler decides
// whether one should be sent at all.
func (s *Service) GenerateProactive(ctx context.Context, userID, trigger, note string) (*Message, error) {
	return s.generateUnprompted(ctx, userID, "proactive", trigger, note)
}

// GenerateActivity writes and saves a simulated activity message (break,
// back, wind_down, goodnight). The availability worker decides whether one
// should be sent at all.
func (s *Service) GenerateActivity(ctx context.Context, userID, occasion string) (*Message, error) {
	return s.generateUnprompted(ctx, userID, "activity", occasion, "")
}

func (s *Service) generateUnprompted(ctx context.Context, userID, kind, occasion, note string) (*Message, error) {
	if s.Provider == nil {
		return nil, ErrNotConfigured
	}
	tmpl, ok := occasionNotes[occasion]
	if !ok {
		return nil, fmt.Errorf("unknown occasion %q", occasion)
	}
	if strings.Contains(tmpl, "%s") {
		tmpl = fmt.Sprintf(tmpl, strings.TrimSuffix(note, "."))
	}
	var u auth.User
	if err := s.DB.QueryRow(ctx, `SELECT id, display_name, age_flagged_at FROM users WHERE id = $1`, userID).
		Scan(&u.ID, &u.DisplayName, &u.AgeFlaggedAt); err != nil {
		return nil, err
	}
	if u.AgeFlaggedAt != nil {
		return nil, ErrPaused
	}
	conv, err := Get(ctx, s.DB, userID)
	if err != nil {
		return nil, err
	}
	var lastEnc []byte
	_ = s.DB.QueryRow(ctx, `SELECT content_enc FROM messages WHERE conversation_id = $1 AND sender_type = 'user'
		ORDER BY id DESC LIMIT 1`, conv.ID).Scan(&lastEnc)
	lastUser, err := s.Vault.Open(ctx, userID, vault.Message, lastEnc)
	if err != nil {
		return nil, err
	}
	query := lastUser
	if note != "" {
		query = note
	}
	req, _, err := s.buildRequest(ctx, &u, conv, query, 1<<62, true)
	if err != nil {
		return nil, err
	}
	req.Messages = append(req.Messages, ai.Message{Role: ai.RoleUser, Content: tmpl + noteSuffix})
	prev, err := s.recentReplies(ctx, userID, conv.ID)
	if err != nil {
		return nil, err
	}
	name := s.namePrefix(ctx, userID)
	text, retried, err := distinctReply(prev, func(retry bool) (string, error) {
		t, err := ai.Collect(ctx, s.Provider, retryRequest(req, retry))
		return cleanReply(t, name), err
	})
	if err != nil {
		return nil, err
	}
	if retried {
		s.Log.Info("regenerated a repeated unprompted message", "occasion", occasion)
	}
	text = safety.FixHelplines(text, s.Resources)
	if text == "" || persona.EstimateTokens(text) > 200 {
		return nil, &ai.Error{Kind: ai.KindEmpty, Message: "unprompted message empty or too long"}
	}
	enc, err := s.Vault.Seal(ctx, userID, vault.Message, text)
	if err != nil {
		return nil, err
	}
	m, err := scanMessage(s.DB.QueryRow(ctx, `INSERT INTO messages (conversation_id, sender_type, kind, content_enc, occasion)
		VALUES ($1, 'companion', $2, $3, $4) RETURNING `+msgCols, conv.ID, kind, enc, occasion))
	if err != nil {
		return nil, err
	}
	m.Content = text
	return m, nil
}
