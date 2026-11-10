// Package conversation is the single permanent conversation between a user
// and their companion.
package conversation

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Message is one entry in the timeline.
type Message struct {
	ID         int64  `json:"id"`
	SenderType string `json:"sender_type"`
	Kind       string `json:"kind"`
	Content    string `json:"content"`
	Status     string `json:"status"`
	ErrorCode  string `json:"error_code,omitempty"`
	ReplyToID  *int64 `json:"reply_to_id,omitempty"`
	// Occasion says why she wrote unprompted: check_in, morning, birthday,
	// follow_up, memory (proactive) or break, back, wind_down, goodnight
	// (activity).
	Occasion  string    `json:"occasion,omitempty"`
	CreatedAt time.Time `json:"created_at"`

	enc []byte // encrypted content as stored
}

// Conversation is the user's one conversation.
type Conversation struct {
	ID               string    `json:"id"`
	UserID           string    `json:"-"`
	CompanionID      string    `json:"companion_id"`
	SummaryEnc       []byte    `json:"-"`
	SummaryThroughID int64     `json:"-"`
	ContextStartID   int64     `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
}

// ErrNoConversation means the user has no companion yet. Conversations are
// created only together with the companion.
var ErrNoConversation = httpx.Errorf(http.StatusNotFound, "no_companion", "Create your companion first.")

// Get returns the user's conversation.
func Get(ctx context.Context, db database.DB, userID string) (*Conversation, error) {
	var c Conversation
	err := db.QueryRow(ctx, `SELECT id, user_id, companion_id, summary_enc, summary_through_id, context_start_id, created_at
		FROM conversations WHERE user_id = $1`, userID).
		Scan(&c.ID, &c.UserID, &c.CompanionID, &c.SummaryEnc, &c.SummaryThroughID, &c.ContextStartID, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoConversation
	}
	return &c, err
}

const msgCols = `id, sender_type, kind, content_enc, status, error_code, reply_to_id, occasion, created_at`

// scanMessage reads a row; Content stays empty until open is called.
func scanMessage(row pgx.Row) (*Message, error) {
	var m Message
	err := row.Scan(&m.ID, &m.SenderType, &m.Kind, &m.enc, &m.Status, &m.ErrorCode, &m.ReplyToID, &m.Occasion, &m.CreatedAt)
	return &m, err
}

// open decrypts the content of messages in the user's conversation.
func open(ctx context.Context, v *vault.Vault, userID string, ms ...*Message) error {
	for _, m := range ms {
		var err error
		if m.Content, err = v.Open(ctx, userID, vault.Message, m.enc); err != nil {
			return err
		}
	}
	return nil
}

func collect(rows pgx.Rows) ([]Message, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Message, error) {
		m, err := scanMessage(r)
		if err != nil {
			return Message{}, err
		}
		return *m, nil
	})
}

// Page lists messages in ascending order. With before > 0 it returns the
// limit messages older than before; with after > 0 the messages newer than
// after; otherwise the newest limit messages.
func Page(ctx context.Context, db database.DB, v *vault.Vault, conv *Conversation, before, after int64, limit int) ([]Message, bool, error) {
	convID := conv.ID
	var rows pgx.Rows
	var err error
	switch {
	case after > 0:
		rows, err = db.Query(ctx, `SELECT `+msgCols+` FROM messages WHERE conversation_id = $1 AND id > $2
			ORDER BY id LIMIT $3`, convID, after, limit+1)
	case before > 0:
		rows, err = db.Query(ctx, `SELECT `+msgCols+` FROM messages WHERE conversation_id = $1 AND id < $2
			ORDER BY id DESC LIMIT $3`, convID, before, limit+1)
	default:
		rows, err = db.Query(ctx, `SELECT `+msgCols+` FROM messages WHERE conversation_id = $1
			ORDER BY id DESC LIMIT $2`, convID, limit+1)
	}
	if err != nil {
		return nil, false, err
	}
	ms, err := collect(rows)
	if err != nil {
		return nil, false, err
	}
	more := len(ms) > limit
	if more {
		ms = ms[:limit]
	}
	for i := range ms {
		if err := open(ctx, v, conv.UserID, &ms[i]); err != nil {
			return nil, false, err
		}
	}
	if after == 0 {
		for i, j := 0, len(ms)-1; i < j; i, j = i+1, j-1 {
			ms[i], ms[j] = ms[j], ms[i]
		}
	}
	return ms, more, nil
}

// Count returns the number of messages.
func Count(ctx context.Context, db database.DB, convID string) (int64, error) {
	var n int64
	err := db.QueryRow(ctx, `SELECT count(*) FROM messages WHERE conversation_id = $1`, convID).Scan(&n)
	return n, err
}
