// Package vault encrypts user content at rest (messages, memories, the
// conversation summary, memory embeddings).
//
// Envelope encryption: every user has a random 256-bit data key (DEK). Rows
// are sealed with AES-256-GCM under that key. The DEK itself is stored in
// user_keys wrapped (encrypted) by the master key, which lives outside the
// database (ENCRYPTION_KEY). A copy of the database or a backup on its own
// is unreadable, and deleting a user's key row makes their content
// unreadable even where ciphertext survives.
package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
)

// Purposes are bound into each ciphertext as associated data, so a value
// cannot be copied into another column or another user's row and still
// decrypt.
const (
	Message   = "message"
	Memory    = "memory"
	Summary   = "summary"
	Embedding = "embedding"
)

const (
	version  = 1
	keySize  = 32
	maxCache = 50_000
)

// ErrNoKey means ciphertext exists for a user whose data key is gone.
var ErrNoKey = errors.New("vault: user has no data key")

// Vault seals and opens per-user content.
type Vault struct {
	db      database.DB
	current string
	masters map[string]cipher.AEAD

	mu    *sync.RWMutex
	cache map[string]cipher.AEAD // user id -> data key
}

// KeyID names a master key without revealing it: the first 4 bytes of its
// SHA-256, hex encoded.
func KeyID(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:4])
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, fmt.Errorf("vault: key must be %d bytes, got %d", keySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// New builds a vault. master wraps new data keys; previous master keys are
// still accepted for unwrapping, and keys found under them are re-wrapped
// with master (key rotation).
func New(db database.DB, master []byte, previous ...[]byte) (*Vault, error) {
	v := &Vault{db: db, current: KeyID(master), masters: map[string]cipher.AEAD{}, mu: &sync.RWMutex{}, cache: map[string]cipher.AEAD{}}
	for _, k := range append([][]byte{master}, previous...) {
		a, err := newAEAD(k)
		if err != nil {
			return nil, err
		}
		v.masters[KeyID(k)] = a
	}
	return v, nil
}

// WithDB returns a vault that reads and creates keys through db (for use
// inside a transaction). It has its own cache, so a key created in a
// transaction that rolls back is never reused.
func (v *Vault) WithDB(db database.DB) *Vault {
	return &Vault{db: db, current: v.current, masters: v.masters, mu: &sync.RWMutex{}, cache: map[string]cipher.AEAD{}}
}

// Forget drops a user's cached key (after account deletion).
func (v *Vault) Forget(userID string) {
	v.mu.Lock()
	delete(v.cache, userID)
	v.mu.Unlock()
}

func wrapAAD(userID string) []byte { return []byte("user-key\x00" + userID) }

func dataAAD(userID, purpose string) []byte { return []byte(purpose + "\x00" + userID) }

// key returns the user's data key, creating it if create is set.
func (v *Vault) key(ctx context.Context, userID string, create bool) (cipher.AEAD, error) {
	v.mu.RLock()
	a := v.cache[userID]
	v.mu.RUnlock()
	if a != nil {
		return a, nil
	}
	var wrapped []byte
	var kid string
	load := func() error {
		return v.db.QueryRow(ctx, `SELECT wrapped_key, kek_id FROM user_keys WHERE user_id = $1`, userID).Scan(&wrapped, &kid)
	}
	err := load()
	if errors.Is(err, pgx.ErrNoRows) && create {
		if err := v.create(ctx, userID); err != nil {
			return nil, err
		}
		err = load()
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoKey
	}
	if err != nil {
		return nil, fmt.Errorf("vault: load key: %w", err)
	}
	master, ok := v.masters[kid]
	if !ok {
		return nil, fmt.Errorf("vault: user key is wrapped with master key %s, which is not configured (ENCRYPTION_KEY / ENCRYPTION_PREVIOUS_KEYS)", kid)
	}
	dek, err := openRaw(master, wrapped, wrapAAD(userID))
	if err != nil {
		return nil, fmt.Errorf("vault: unwrap key: %w", err)
	}
	if kid != v.current {
		if w, err := v.wrap(userID, dek); err == nil {
			// Best effort: if this fails the old master key keeps working.
			_, _ = v.db.Exec(ctx, `UPDATE user_keys SET wrapped_key = $2, kek_id = $3 WHERE user_id = $1 AND kek_id = $4`,
				userID, w, v.current, kid)
		}
	}
	if a, err = newAEAD(dek); err != nil {
		return nil, err
	}
	v.mu.Lock()
	if len(v.cache) >= maxCache {
		v.cache = map[string]cipher.AEAD{}
	}
	v.cache[userID] = a
	v.mu.Unlock()
	return a, nil
}

// create stores a new random data key for the user. Another request may
// create one at the same moment; the first insert wins and both read it back.
func (v *Vault) create(ctx context.Context, userID string) error {
	dek := make([]byte, keySize)
	if _, err := rand.Read(dek); err != nil {
		return err
	}
	w, err := v.wrap(userID, dek)
	if err != nil {
		return err
	}
	if _, err := v.db.Exec(ctx, `INSERT INTO user_keys (user_id, wrapped_key, kek_id) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO NOTHING`, userID, w, v.current); err != nil {
		return fmt.Errorf("vault: create key: %w", err)
	}
	return nil
}

func (v *Vault) wrap(userID string, dek []byte) ([]byte, error) {
	return sealRaw(v.masters[v.current], dek, wrapAAD(userID))
}

// Format: version byte, 12-byte random nonce, ciphertext with GCM tag.
func sealRaw(a cipher.AEAD, plain, aad []byte) ([]byte, error) {
	out := make([]byte, 1+a.NonceSize(), 1+a.NonceSize()+len(plain)+a.Overhead())
	out[0] = version
	if _, err := rand.Read(out[1:]); err != nil {
		return nil, err
	}
	return a.Seal(out, out[1:], plain, aad), nil
}

func openRaw(a cipher.AEAD, ct, aad []byte) ([]byte, error) {
	if len(ct) < 1+a.NonceSize() || ct[0] != version {
		return nil, errors.New("vault: malformed ciphertext")
	}
	n := 1 + a.NonceSize()
	return a.Open(nil, ct[1:n], ct[n:], aad)
}

// SealBytes encrypts b for the user. Empty input gives nil (stored as NULL).
func (v *Vault) SealBytes(ctx context.Context, userID, purpose string, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	a, err := v.key(ctx, userID, true)
	if err != nil {
		return nil, err
	}
	return sealRaw(a, b, dataAAD(userID, purpose))
}

// OpenBytes decrypts a value sealed with SealBytes. nil gives nil.
func (v *Vault) OpenBytes(ctx context.Context, userID, purpose string, ct []byte) ([]byte, error) {
	if len(ct) == 0 {
		return nil, nil
	}
	a, err := v.key(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	b, err := openRaw(a, ct, dataAAD(userID, purpose))
	if err != nil {
		return nil, fmt.Errorf("vault: decrypt %s: %w", purpose, err)
	}
	return b, nil
}

// Seal encrypts a string. "" gives nil.
func (v *Vault) Seal(ctx context.Context, userID, purpose, s string) ([]byte, error) {
	return v.SealBytes(ctx, userID, purpose, []byte(s))
}

// Open decrypts a string sealed with Seal.
func (v *Vault) Open(ctx context.Context, userID, purpose string, ct []byte) (string, error) {
	b, err := v.OpenBytes(ctx, userID, purpose, ct)
	return string(b), err
}

// SealVector encrypts an embedding (little-endian float32s).
func (v *Vault) SealVector(ctx context.Context, userID string, vec []float32) ([]byte, error) {
	b := make([]byte, 4*len(vec))
	for i, f := range vec {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return v.SealBytes(ctx, userID, Embedding, b)
}

// OpenVector decrypts an embedding sealed with SealVector.
func (v *Vault) OpenVector(ctx context.Context, userID string, ct []byte) ([]float32, error) {
	b, err := v.OpenBytes(ctx, userID, Embedding, ct)
	if err != nil || b == nil {
		return nil, err
	}
	if len(b)%4 != 0 {
		return nil, errors.New("vault: malformed embedding")
	}
	vec := make([]float32, len(b)/4)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return vec, nil
}
