// Command chatdump prints conversations decrypted, for reviewing model
// output locally. It reads the same environment as the server
// (DATABASE_URL, ENCRYPTION_KEY).
//
//	go run ./cmd/chatdump                       # every user, readable transcript
//	go run ./cmd/chatdump -email you@x.com      # one user
//	go run ./cmd/chatdump -since 2h             # only recent messages
//	go run ./cmd/chatdump -jsonl > chats.jsonl  # one {"messages":[...]} line per user, for datasets
//	go run ./cmd/chatdump -summary              # each user's running summary instead of messages
//
// It prints private conversations: run it only on your own development data.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/config"
	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

func main() {
	email := flag.String("email", "", "only this user")
	since := flag.Duration("since", 0, "only messages newer than this (e.g. 2h, 30m)")
	jsonl := flag.Bool("jsonl", false, "print JSONL in chat format instead of a transcript")
	summary := flag.Bool("summary", false, "print the running summary of each conversation instead of messages")
	flag.Parse()
	if err := run(*email, *since, *jsonl, *summary); err != nil {
		fmt.Fprintln(os.Stderr, "chatdump:", err)
		os.Exit(1)
	}
}

type msg struct {
	id                    int64
	sender, kind, status  string
	occasion, userID      string
	email, companion, txt string
	at                    time.Time
}

func run(email string, since time.Duration, jsonl, summary bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	v, err := vault.New(db, cfg.EncryptionKey, cfg.PreviousEncryptionKeys...)
	if err != nil {
		return err
	}
	if summary {
		return printSummaries(ctx, db, v, email)
	}
	from := time.Time{}
	if since > 0 {
		from = time.Now().Add(-since)
	}
	rows, err := db.Query(ctx, `SELECT m.id, m.sender_type, m.kind, m.status, m.occasion, m.content_enc, m.created_at,
			c.user_id, u.email, co.name
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		JOIN users u ON u.id = c.user_id
		JOIN companions co ON co.id = c.companion_id
		WHERE ($1 = '' OR lower(u.email) = lower($1)) AND m.created_at >= $2
		ORDER BY u.email, m.id`, email, from)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (msg, error) {
		var m msg
		var enc []byte
		if err := r.Scan(&m.id, &m.sender, &m.kind, &m.status, &m.occasion, &enc, &m.at, &m.userID, &m.email, &m.companion); err != nil {
			return m, err
		}
		var err error
		m.txt, err = v.Open(ctx, m.userID, vault.Message, enc)
		return m, err
	})
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "no messages")
		return nil
	}
	if jsonl {
		return printJSONL(list)
	}
	user := ""
	for _, m := range list {
		if m.email != user {
			user = m.email
			fmt.Printf("\n===== %s (companion: %s) =====\n", m.email, m.companion)
		}
		who := "USER"
		switch m.sender {
		case "companion":
			who = m.companion
		case "system":
			who = "APP"
		}
		tag := ""
		if m.kind != "chat" {
			tag = " [" + m.kind
			if m.occasion != "" {
				tag += ":" + m.occasion
			}
			tag += "]"
		}
		if m.status != "complete" {
			tag += " (" + m.status + ")"
		}
		fmt.Printf("#%d %s %s%s: %s\n", m.id, m.at.Format("Jan 2 15:04"), who, tag, m.txt)
	}
	return nil
}

// printJSONL writes one conversation per user, user/assistant turns only
// (safety notices and failed replies left out).
func printJSONL(list []msg) error {
	type turn struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	enc := json.NewEncoder(os.Stdout)
	var cur []turn
	user := ""
	flush := func() error {
		if len(cur) == 0 {
			return nil
		}
		err := enc.Encode(map[string]any{"user": user, "messages": cur})
		cur = nil
		return err
	}
	for _, m := range list {
		if m.email != user {
			if err := flush(); err != nil {
				return err
			}
			user = m.email
		}
		if m.status != "complete" || m.txt == "" || m.sender == "system" {
			continue
		}
		role := "user"
		if m.sender == "companion" {
			role = "assistant"
		}
		cur = append(cur, turn{Role: role, Content: m.txt})
	}
	return flush()
}

// printSummaries prints each conversation's running summary and the message
// ids it covers (summary through id; the history window starts at context
// start id).
func printSummaries(ctx context.Context, db *pgxpool.Pool, v *vault.Vault, email string) error {
	rows, err := db.Query(ctx, `SELECT c.user_id, u.email, co.name, c.summary_enc, c.summary_through_id, c.context_start_id
		FROM conversations c
		JOIN users u ON u.id = c.user_id
		JOIN companions co ON co.id = c.companion_id
		WHERE ($1 = '' OR lower(u.email) = lower($1))
		ORDER BY u.email`, email)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var userID, mail, name string
		var enc []byte
		var through, start int64
		if err := rows.Scan(&userID, &mail, &name, &enc, &through, &start); err != nil {
			return err
		}
		text, err := v.Open(ctx, userID, vault.Summary, enc)
		if err != nil {
			return err
		}
		if text == "" {
			text = "(empty)"
		}
		fmt.Printf("\n===== %s (companion: %s) =====\nsummary through #%d, window starts at #%d\n%s\n", mail, name, through, start, text)
	}
	return rows.Err()
}
