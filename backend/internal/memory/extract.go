package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

type candidate struct {
	Type       string  `json:"type"`
	Content    string  `json:"content"`
	Importance float32 `json:"importance"`
	Confidence float32 `json:"confidence"`
	Date       string  `json:"date"`
	Yearly     bool    `json:"yearly"`

	date *Date // parsed and checked Date
}

func (c candidate) recurrence() string {
	if c.date != nil && c.Yearly {
		return "yearly"
	}
	return "none"
}

const extractSystem = `You maintain the long-term memory of an AI companion app.
Read the recent chat between the USER and their AI companion and list facts worth remembering about the USER.

Rules:
- Only facts the USER clearly stated or confirmed. Never guess, infer or invent. If unsure, leave it out.
- Nothing the companion said about herself, unless the user and companion agreed on a shared plan or experience.
- Do not store health conditions, crises, self-harm, sexual details, religion, politics, ethnicity, sexuality or
  finances unless the user explicitly asked to be remembered for it.
- Do not repeat facts already in KNOWN MEMORIES. Do include an updated version if a known fact changed.
- Write each fact as one short third-person sentence about the user, e.g. "User's sister is called Priya."
- type is one of: profile, life_event, preference, shared_experience, ongoing_topic, milestone, plan.
  plan = something the user has planned or scheduled (an exam, interview, trip, date, deadline).
- date: when a fact is tied to a specific day, give that day as YYYY-MM-DD, working out words like "tomorrow",
  "on Friday" or "the 14th" from TODAY. Leave it out when no specific day was said. Do not guess a day.
- yearly: true when the day repeats every year (someone's birthday, an anniversary). Then the year in date does
  not matter. Do not store the user's own birthday; the app already knows it.
- importance 0-1 (name, job, family, big life events are high; passing details low).
- confidence 0-1 (how clearly the user said it).

Reply with JSON only, no prose:
{"memories":[{"type":"...","content":"...","importance":0.0,"confidence":0.0,"date":"YYYY-MM-DD (optional)","yearly":false}]}
Reply {"memories":[]} if there is nothing worth remembering.`

// Extractor runs memory extraction as a background job.
type Extractor struct {
	Store    *Store
	Provider ai.Provider // the utility provider; nil disables extraction
	// MinConfidence drops uncertain facts.
	MinConfidence float32
}

// Job payload.
type extractPayload struct {
	UserID string `json:"user_id"`
}

// Payload builds the job payload for a user.
func Payload(userID string) json.RawMessage {
	b, _ := json.Marshal(extractPayload{UserID: userID})
	return b
}

type transcriptLine struct {
	id     int64
	sender string
	text   string
}

// Run processes new messages for the user in the payload.
func (e *Extractor) Run(ctx context.Context, payload json.RawMessage) error {
	if e.Provider == nil {
		return nil
	}
	var p extractPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	db := e.Store.DB
	var convID, companionID, companionName, tz string
	var through int64
	err := db.QueryRow(ctx, `SELECT c.id, c.companion_id, c.memory_through_id, co.name, COALESCE(r.timezone, 'UTC')
		FROM conversations c JOIN companions co ON co.id = c.companion_id
		LEFT JOIN user_rhythm r ON r.user_id = c.user_id WHERE c.user_id = $1`, p.UserID).
		Scan(&convID, &companionID, &through, &companionName, &tz)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Skip user messages that triggered a safety response: crisis details are
	// not something to keep as a memory.
	rows, err := db.Query(ctx, `SELECT m.id, m.sender_type, m.content_enc FROM messages m
		WHERE m.conversation_id = $1 AND m.id > $2 AND m.status = 'complete'
		  AND m.sender_type IN ('user', 'companion') AND m.kind IN ('chat', 'proactive', 'activity')
		  AND NOT EXISTS (SELECT 1 FROM messages s WHERE s.reply_to_id = m.id AND s.kind = 'safety')
		ORDER BY m.id LIMIT 40`, convID, through)
	if err != nil {
		return err
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (transcriptLine, error) {
		var l transcriptLine
		var enc []byte
		if err := r.Scan(&l.id, &l.sender, &enc); err != nil {
			return l, err
		}
		var err error
		l.text, err = e.Store.Vault.Open(ctx, p.UserID, vault.Message, enc)
		return l, err
	})
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		return nil
	}
	last := lines[len(lines)-1].id
	if !slices.ContainsFunc(lines, func(l transcriptLine) bool { return l.sender == "user" }) {
		return e.advance(ctx, convID, last)
	}
	known, err := e.Store.List(ctx, p.UserID, "")
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	today := DateOf(time.Now().In(loc))
	var b strings.Builder
	b.WriteString("TODAY: " + today.Format("Monday 2006-01-02") + "\n\n")
	b.WriteString("KNOWN MEMORIES:\n")
	if len(known) == 0 {
		b.WriteString("(none)\n")
	}
	for i, m := range known {
		if i == 40 {
			break
		}
		b.WriteString("- " + m.Content)
		if m.EventDate != nil {
			b.WriteString(" [date " + m.EventDate.String() + "]")
		}
		b.WriteString("\n")
	}
	b.WriteString("\nRECENT CHAT:\n")
	for _, l := range lines {
		who := "USER"
		if l.sender == "companion" {
			who = "COMPANION (" + companionName + ")"
		}
		text := l.text
		if utf8.RuneCountInString(text) > 800 {
			text = string([]rune(text)[:800]) + "..."
		}
		b.WriteString(who + ": " + text + "\n")
	}
	out, err := ai.Collect(ctx, e.Provider, ai.ChatRequest{
		System:    extractSystem,
		Messages:  []ai.Message{{Role: ai.RoleUser, Content: b.String()}},
		MaxTokens: 700,
	})
	if err != nil {
		return err
	}
	cands, err := parseCandidates(out)
	if err != nil {
		// A model that cannot produce JSON should not block the queue
		// forever; skip this batch.
		e.Store.Log.Warn("memory extraction returned invalid JSON; skipping batch", "err", err)
		return e.advance(ctx, convID, last)
	}
	for _, c := range cands {
		if !e.valid(&c, today) {
			continue
		}
		if err := e.Store.upsertExtracted(ctx, p.UserID, companionID, c, last); err != nil {
			return err
		}
	}
	return e.advance(ctx, convID, last)
}

func (e *Extractor) advance(ctx context.Context, convID string, through int64) error {
	_, err := e.Store.DB.Exec(ctx, `UPDATE conversations SET memory_through_id = GREATEST(memory_through_id, $2) WHERE id = $1`, convID, through)
	return err
}

func (e *Extractor) valid(c *candidate, today Date) bool {
	c.Content = strings.TrimSpace(c.Content)
	n := utf8.RuneCountInString(c.Content)
	if n < 5 || n > 300 || c.Type == "summary" || !slices.Contains(Types, c.Type) {
		return false
	}
	c.Importance = min(max(c.Importance, 0), 1)
	c.Confidence = min(max(c.Confidence, 0), 1)
	c.date = nil
	if d, err := ParseDate(strings.TrimSpace(c.Date)); err == nil {
		// One-off dates must be recent or ahead, within two years: anything
		// else is more likely a model mistake than a plan.
		if away := daysBetween(today, d); c.Yearly || (away >= -30 && away <= 730) {
			c.date = &d
		}
	}
	return c.Confidence >= e.MinConfidence
}

// parseCandidates extracts the JSON object from a model reply, tolerating
// code fences or text around it.
func parseCandidates(s string) ([]candidate, error) {
	start, end := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("no JSON object in reply")
	}
	var out struct {
		Memories []candidate `json:"memories"`
	}
	if err := json.Unmarshal([]byte(s[start:end+1]), &out); err != nil {
		return nil, err
	}
	if len(out.Memories) > 10 {
		out.Memories = out.Memories[:10]
	}
	return out.Memories, nil
}
