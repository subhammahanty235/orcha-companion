package migrations

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Steps returns Go code that runs right after a migration's SQL, in the
// same transaction.
func Steps(v *vault.Vault) map[string]database.Step {
	return map[string]database.Step{
		"0003_encryption": func(ctx context.Context, tx pgx.Tx) error { return encryptExisting(ctx, tx, v.WithDB(tx)) },
	}
}

type plainRow struct {
	id, userID, text string
}

// encryptExisting encrypts content stored before encryption was added.
// Each UPDATE also blanks the plaintext, so the new row versions carry none.
func encryptExisting(ctx context.Context, tx pgx.Tx, v *vault.Vault) error {
	tables := []struct {
		query, update, purpose string
	}{
		{`SELECT m.id::text, c.user_id::text, m.content FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.content <> ''`,
			`UPDATE messages SET content_enc = $2, content = '' WHERE id = $1::bigint`, vault.Message},
		{`SELECT id::text, user_id::text, content FROM memories`,
			`UPDATE memories SET content_enc = $2, content = '-' WHERE id = $1::uuid`, vault.Memory},
		{`SELECT id::text, user_id::text, summary FROM conversations WHERE summary <> ''`,
			`UPDATE conversations SET summary_enc = $2, summary = '' WHERE id = $1::uuid`, vault.Summary},
	}
	for _, t := range tables {
		rows, err := tx.Query(ctx, t.query)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (plainRow, error) {
			var p plainRow
			err := r.Scan(&p.id, &p.userID, &p.text)
			return p, err
		})
		if err != nil {
			return err
		}
		for _, p := range list {
			ct, err := v.Seal(ctx, p.userID, t.purpose, p.text)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, t.update, p.id, ct); err != nil {
				return err
			}
		}
	}
	return encryptEmbeddings(ctx, tx, v)
}

// encryptEmbeddings moves pgvector embeddings, if that column exists, into
// embedding_enc.
func encryptEmbeddings(ctx context.Context, tx pgx.Tx, v *vault.Vault) error {
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name = 'memories' AND column_name = 'embedding')`).Scan(&has); err != nil || !has {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT id::text, user_id::text, embedding::text FROM memories WHERE embedding IS NOT NULL`)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (plainRow, error) {
		var p plainRow
		err := r.Scan(&p.id, &p.userID, &p.text)
		return p, err
	})
	if err != nil {
		return err
	}
	for _, p := range list {
		parts := strings.Split(strings.Trim(p.text, "[]"), ",")
		vec := make([]float32, len(parts))
		for i, s := range parts {
			f, err := strconv.ParseFloat(strings.TrimSpace(s), 32)
			if err != nil {
				return fmt.Errorf("parse embedding of memory %s: %w", p.id, err)
			}
			vec[i] = float32(f)
		}
		ct, err := v.SealVector(ctx, p.userID, vec)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE memories SET embedding_enc = $2, embedding = NULL WHERE id = $1::uuid`, p.id, ct); err != nil {
			return err
		}
	}
	return nil
}
