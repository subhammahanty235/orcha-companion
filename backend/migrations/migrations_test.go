package migrations

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// TestEncryptExistingData migrates a database that holds plaintext content
// from before encryption, and checks it is encrypted and still readable.
func TestEncryptExistingData(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	const name = "orcha_companion_migrate_test"
	_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create a scratch database: %v", err)
	}
	defer admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") //nolint:errcheck

	u, _ := url.Parse(base)
	u.Path = "/" + name
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Schema as it was before encryption.
	old := fstest.MapFS{}
	for _, f := range []string{"0001_init.sql", "0002_pgvector.sql"} {
		b, _ := fs.ReadFile(FS, f)
		old[f] = &fstest.MapFile{Data: b}
	}
	if err := database.Migrate(ctx, db, old, nil, log); err != nil {
		t.Fatal(err)
	}
	var uid, cid, conv string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.QueryRow(ctx, `INSERT INTO users (email, password_hash, date_of_birth, age_confirmed_at)
		VALUES ('a@example.com', 'x', '1990-01-01', now()) RETURNING id`).Scan(&uid))
	must(db.QueryRow(ctx, `INSERT INTO companions (user_id, name, age) VALUES ($1, 'Riya', 24) RETURNING id`, uid).Scan(&cid))
	must(db.QueryRow(ctx, `INSERT INTO conversations (user_id, companion_id, summary) VALUES ($1, $2, 'They talked about mangoes.')
		RETURNING id`, uid, cid).Scan(&conv))
	_, err = db.Exec(ctx, `INSERT INTO messages (conversation_id, sender_type, content) VALUES ($1, 'user', 'I love mangoes'),
		($1, 'companion', 'me too!'), ($1, 'companion', '')`, conv)
	must(err)
	_, err = db.Exec(ctx, `INSERT INTO memories (user_id, companion_id, memory_type, content) VALUES ($1, $2, 'preference', 'User loves mangoes.')`, uid, cid)
	must(err)

	v, err := vault.New(db, bytes.Repeat([]byte{9}, 32))
	must(err)
	must(database.Migrate(ctx, db, FS, Steps(v), log))

	var dump string
	must(db.QueryRow(ctx, `SELECT (SELECT string_agg(m::text, '') FROM messages m) || (SELECT string_agg(x::text, '') FROM memories x)
		|| (SELECT string_agg(c::text, '') FROM conversations c)`).Scan(&dump))
	if strings.Contains(strings.ToLower(dump), "mango") {
		t.Fatal("plaintext left after migration")
	}
	rows, err := db.Query(ctx, `SELECT content_enc FROM messages ORDER BY id`)
	must(err)
	encs, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	must(err)
	var got []string
	for _, e := range encs {
		s, err := v.Open(ctx, uid, vault.Message, e)
		must(err)
		got = append(got, s)
	}
	if strings.Join(got, "|") != "I love mangoes|me too!|" {
		t.Fatalf("messages after migration = %q", got)
	}
	var enc []byte
	must(db.QueryRow(ctx, `SELECT content_enc FROM memories`).Scan(&enc))
	if s, _ := v.Open(ctx, uid, vault.Memory, enc); s != "User loves mangoes." {
		t.Fatalf("memory after migration = %q", s)
	}
	must(db.QueryRow(ctx, `SELECT summary_enc FROM conversations`).Scan(&enc))
	if s, _ := v.Open(ctx, uid, vault.Summary, enc); s != "They talked about mangoes." {
		t.Fatalf("summary after migration = %q", s)
	}
}
