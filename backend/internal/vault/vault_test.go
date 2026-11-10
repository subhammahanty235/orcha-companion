package vault

import (
	"bytes"
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// memDB is an in-memory user_keys table.
type memDB struct{ keys map[string][2]any }

type row struct{ vals []any }

func (r row) Scan(dst ...any) error {
	if r.vals == nil {
		return pgx.ErrNoRows
	}
	*dst[0].(*[]byte) = r.vals[0].([]byte)
	*dst[1].(*string) = r.vals[1].(string)
	return nil
}

func (m *memDB) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	k, ok := m.keys[args[0].(string)]
	if !ok {
		return row{}
	}
	return row{[]any{k[0], k[1]}}
}

func (m *memDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	uid := args[0].(string)
	if _, ok := m.keys[uid]; ok && sql[:6] == "INSERT" {
		return pgconn.CommandTag{}, nil
	}
	m.keys[uid] = [2]any{args[1], args[2]}
	return pgconn.CommandTag{}, nil
}

func (m *memDB) Query(context.Context, string, ...any) (pgx.Rows, error) { panic("unused") }

var (
	k1 = bytes.Repeat([]byte{1}, 32)
	k2 = bytes.Repeat([]byte{2}, 32)
)

func TestRoundTripAndBinding(t *testing.T) {
	ctx := context.Background()
	db := &memDB{keys: map[string][2]any{}}
	v, err := New(db, k1)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := v.Seal(ctx, "alice", Message, "hello there")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("hello")) {
		t.Fatal("ciphertext contains plaintext")
	}
	if got, err := v.Open(ctx, "alice", Message, ct); err != nil || got != "hello there" {
		t.Fatalf("open = %q, %v", got, err)
	}
	// Same text twice gives different ciphertexts (random nonce).
	ct2, _ := v.Seal(ctx, "alice", Message, "hello there")
	if bytes.Equal(ct, ct2) {
		t.Fatal("ciphertexts repeat")
	}
	// Bound to purpose and user.
	if _, err := v.Open(ctx, "alice", Memory, ct); err == nil {
		t.Fatal("opened a message as a memory")
	}
	if _, err := v.Seal(ctx, "bob", Message, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Open(ctx, "bob", Message, ct); err == nil {
		t.Fatal("bob opened alice's message")
	}
	// Empty values are stored as NULL.
	if ct, _ := v.Seal(ctx, "alice", Message, ""); ct != nil {
		t.Fatal("empty string sealed to non-nil")
	}
	// Embeddings.
	vec := []float32{0.25, -1, 3.5}
	enc, _ := v.SealVector(ctx, "alice", vec)
	if got, err := v.OpenVector(ctx, "alice", enc); err != nil || len(got) != 3 || got[2] != 3.5 {
		t.Fatalf("vector = %v, %v", got, err)
	}
}

func TestMissingKeyAndWrongMaster(t *testing.T) {
	ctx := context.Background()
	db := &memDB{keys: map[string][2]any{}}
	v, _ := New(db, k1)
	ct, _ := v.Seal(ctx, "alice", Message, "hi")

	// Key deleted (account deletion): content is unreadable.
	fresh, _ := New(&memDB{keys: map[string][2]any{}}, k1)
	if _, err := fresh.Open(ctx, "alice", Message, ct); err != ErrNoKey {
		t.Fatalf("err = %v, want ErrNoKey", err)
	}
	// Different master key without the old one: refused.
	other, _ := New(db, k2)
	if _, err := other.Open(ctx, "alice", Message, ct); err == nil {
		t.Fatal("opened with the wrong master key")
	}
}

func TestRotation(t *testing.T) {
	ctx := context.Background()
	db := &memDB{keys: map[string][2]any{}}
	old, _ := New(db, k1)
	ct, _ := old.Seal(ctx, "alice", Message, "remember me")

	rotated, _ := New(db, k2, k1)
	if got, err := rotated.Open(ctx, "alice", Message, ct); err != nil || got != "remember me" {
		t.Fatalf("open after rotation = %q, %v", got, err)
	}
	if db.keys["alice"][1] != KeyID(k2) {
		t.Fatal("key was not re-wrapped with the new master key")
	}
	// The old master key is no longer needed.
	only2, _ := New(db, k2)
	if got, err := only2.Open(ctx, "alice", Message, ct); err != nil || got != "remember me" {
		t.Fatalf("open with new key only = %q, %v", got, err)
	}
}
