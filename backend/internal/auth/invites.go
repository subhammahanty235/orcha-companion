package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
)

// Invite is a row of invite_codes.
type Invite struct {
	Code        string
	Note        string
	MaxUses     *int // nil = unlimited
	Uses        int
	VerifiesAge bool
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

// NewInvite is what `server invites add` creates.
type NewInvite struct {
	Code        string // empty = random
	Note        string
	MaxUses     int // 0 = unlimited
	ValidFor    time.Duration
	VerifiesAge bool
}

var inviteCodeRE = regexp.MustCompile(`^[a-z0-9-]{4,40}$`)

// NormalizeInviteCode trims and lowercases a code as typed by a user.
func NormalizeInviteCode(c string) string { return strings.ToLower(strings.TrimSpace(c)) }

// CreateInvite stores a new code and returns it.
func CreateInvite(ctx context.Context, db database.DB, in NewInvite) (string, error) {
	code := NormalizeInviteCode(in.Code)
	if in.VerifiesAge {
		// Vouching for someone's age must not be guessable or shareable.
		if code != "" {
			return "", errors.New("age-verifying codes are always random; drop the custom code")
		}
		if in.MaxUses != 1 {
			return "", errors.New("age-verifying codes are single-use")
		}
	}
	if code == "" {
		b := make([]byte, 5)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		code = hex.EncodeToString(b)
	}
	if !inviteCodeRE.MatchString(code) {
		return "", errors.New("a code is 4-40 characters: letters, digits and dashes")
	}
	var maxUses *int
	if in.MaxUses > 0 {
		maxUses = &in.MaxUses
	}
	var expires *time.Time
	if in.ValidFor > 0 {
		t := time.Now().Add(in.ValidFor)
		expires = &t
	}
	_, err := db.Exec(ctx, `INSERT INTO invite_codes (code, note, max_uses, verifies_age, expires_at) VALUES ($1, $2, $3, $4, $5)`,
		code, strings.TrimSpace(in.Note), maxUses, in.VerifiesAge, expires)
	if database.IsUniqueViolation(err, "invite_codes_pkey") {
		return "", fmt.Errorf("code %q already exists", code)
	}
	return code, err
}

// ListInvites returns every code, newest first.
func ListInvites(ctx context.Context, db database.DB) ([]Invite, error) {
	rows, err := db.Query(ctx, `SELECT code, note, max_uses, uses, verifies_age, expires_at, revoked_at, created_at
		FROM invite_codes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invite, error) {
		var i Invite
		err := r.Scan(&i.Code, &i.Note, &i.MaxUses, &i.Uses, &i.VerifiesAge, &i.ExpiresAt, &i.RevokedAt, &i.CreatedAt)
		return i, err
	})
}

// RevokeInvite stops a code from working. Users who already signed up with
// it keep their accounts.
func RevokeInvite(ctx context.Context, db database.DB, code string) error {
	tag, err := db.Exec(ctx, `UPDATE invite_codes SET revoked_at = now() WHERE code = $1 AND revoked_at IS NULL`, NormalizeInviteCode(code))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("no active code %q", code)
	}
	return nil
}
