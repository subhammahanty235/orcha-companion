// Package auth handles registration, login, sessions and password resets.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// CookieName is the session cookie.
const CookieName = "oc_session"

// MinAge is the minimum user age.
const MinAge = 18

// User is the authenticated user.
type User struct {
	ID            string     `json:"id"`
	Email         string     `json:"email"`
	DisplayName   string     `json:"display_name"`
	DateOfBirth   time.Time  `json:"-"`
	AgeFlaggedAt  *time.Time `json:"age_flagged_at,omitempty"`
	AgeVerifiedAt *time.Time `json:"-"`
	// AgeVerified unlocks the adult appearance options. A later age flag
	// (the chat suggested a minor) takes it away again.
	AgeVerified     bool      `json:"age_verified"`
	TrainingConsent bool      `json:"training_consent"`
	CreatedAt       time.Time `json:"created_at"`
}

// Service implements authentication.
type Service struct {
	DB           *pgxpool.Pool
	Mailer       Mailer
	AppBaseURL   string
	CookieSecure bool
	SessionTTL   time.Duration
	// InviteOnly requires a valid code from invite_codes to register.
	// A code given when sign-ups are open is still checked and applied.
	InviteOnly bool
	Now        func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// RegisterInput is the signup form.
type RegisterInput struct {
	Email        string `json:"email"`
	Password     string `json:"password"`
	DisplayName  string `json:"display_name"`
	DateOfBirth  string `json:"date_of_birth"` // YYYY-MM-DD
	ConfirmAdult bool   `json:"confirm_adult"`
	AcceptTerms  bool   `json:"accept_terms"`
	Timezone     string `json:"timezone"`
	SignupCode   string `json:"signup_code"`
}

// AgeOn returns the age in whole years on day now.
func AgeOn(dob, now time.Time) int {
	y := now.Year() - dob.Year()
	if now.Month() < dob.Month() || (now.Month() == dob.Month() && now.Day() < dob.Day()) {
		y--
	}
	return y
}

func validatePassword(v httpx.Validation, field, pw string) {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < 10:
		v.Add(field, "Use at least 10 characters.")
	case len(pw) > 128:
		v.Add(field, "Use at most 128 characters.")
	}
}

func normalizeEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// Register creates a user and a session.
func (s *Service) Register(ctx context.Context, in RegisterInput, userAgent string) (*User, string, error) {
	v := httpx.Validation{}
	email := normalizeEmail(in.Email)
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 {
		v.Add("email", "Enter a valid email address.")
	}
	validatePassword(v, "password", in.Password)
	name := strings.TrimSpace(in.DisplayName)
	if utf8.RuneCountInString(name) > 40 {
		v.Add("display_name", "Use at most 40 characters.")
	}
	dob, err := time.Parse("2006-01-02", in.DateOfBirth)
	now := s.now().UTC()
	switch {
	case err != nil:
		v.Add("date_of_birth", "Enter your date of birth.")
	case AgeOn(dob, now) < MinAge:
		v.Add("date_of_birth", "You must be 18 or older to use this app.")
	case AgeOn(dob, now) > 120:
		v.Add("date_of_birth", "Enter a valid date of birth.")
	}
	if !in.ConfirmAdult {
		v.Add("confirm_adult", "Please confirm you are 18 or older.")
	}
	if !in.AcceptTerms {
		v.Add("accept_terms", "Please accept the terms to continue.")
	}
	code := NormalizeInviteCode(in.SignupCode)
	if s.InviteOnly && code == "" {
		v.Add("signup_code", "Enter a valid invite code.")
	}
	tz := in.Timezone
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		tz = "UTC"
	}
	if err := v.Err(); err != nil {
		return nil, "", err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, "", err
	}
	var u User
	var token string
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		verifiesAge := false
		if code != "" {
			// Uses the code up in the same transaction as the new user, so
			// two sign-ups can't both take a code's last use.
			err := tx.QueryRow(ctx, `UPDATE invite_codes SET uses = uses + 1
				WHERE code = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
					AND (max_uses IS NULL OR uses < max_uses)
				RETURNING verifies_age`, code).Scan(&verifiesAge)
			if errors.Is(err, pgx.ErrNoRows) {
				bad := httpx.Validation{}
				bad.Add("signup_code", "Enter a valid invite code.")
				return bad.Err()
			}
			if err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `INSERT INTO users (email, password_hash, display_name, date_of_birth, age_confirmed_at)
			VALUES ($1, $2, $3, $4, now()) RETURNING id, email, display_name, date_of_birth, training_consent, created_at`,
			email, hash, name, dob).Scan(&u.ID, &u.Email, &u.DisplayName, &u.DateOfBirth, &u.TrainingConsent, &u.CreatedAt)
		if err != nil {
			return err
		}
		if code != "" {
			if err := tx.QueryRow(ctx, `UPDATE users SET invite_code = $2,
					age_verified_at = CASE WHEN $3 THEN now() END
				WHERE id = $1 RETURNING age_verified_at`, u.ID, code, verifiesAge).Scan(&u.AgeVerifiedAt); err != nil {
				return err
			}
			u.AgeVerified = u.AgeVerifiedAt != nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_rhythm (user_id, timezone) VALUES ($1, $2)`, u.ID, tz); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO subscriptions (user_id) VALUES ($1)`, u.ID); err != nil {
			return err
		}
		token, err = s.createSession(ctx, tx, u.ID, userAgent)
		return err
	})
	if database.IsUniqueViolation(err, "users_email_lower_key") {
		return nil, "", httpx.Errorf(http.StatusConflict, "email_taken", "An account with this email already exists.")
	}
	if err != nil {
		return nil, "", err
	}
	return &u, token, nil
}

func (s *Service) createSession(ctx context.Context, db database.DB, userID, userAgent string) (string, error) {
	tok, hash, err := newToken()
	if err != nil {
		return "", err
	}
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	_, err = db.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, user_agent, expires_at) VALUES ($1, $2, $3, $4)`,
		userID, hash, userAgent, s.now().Add(s.SessionTTL))
	return tok, err
}

// dummyHash is checked when the email does not exist, so login takes about
// the same time either way and does not reveal which emails are registered.
var dummyHash, _ = HashPassword("not-a-real-password-0000")

var errBadLogin = httpx.Errorf(http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")

// Login checks credentials and creates a session.
func (s *Service) Login(ctx context.Context, email, password, userAgent string) (*User, string, error) {
	email = normalizeEmail(email)
	var id, hash string
	err := s.DB.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE lower(email) = $1`, email).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		_, _ = CheckPassword(dummyHash, password)
		return nil, "", errBadLogin
	}
	if err != nil {
		return nil, "", err
	}
	ok, err := CheckPassword(hash, password)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errBadLogin
	}
	tok, err := s.createSession(ctx, s.DB, id, userAgent)
	if err != nil {
		return nil, "", err
	}
	u, err := s.userByID(ctx, id)
	return u, tok, err
}

func (s *Service) userByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := s.DB.QueryRow(ctx, `SELECT id, email, display_name, date_of_birth, age_flagged_at, age_verified_at, training_consent, created_at
		FROM users WHERE id = $1`, id).Scan(&u.ID, &u.Email, &u.DisplayName, &u.DateOfBirth, &u.AgeFlaggedAt, &u.AgeVerifiedAt, &u.TrainingConsent, &u.CreatedAt)
	u.AgeVerified = u.AgeVerifiedAt != nil && u.AgeFlaggedAt == nil
	return &u, err
}

// Authenticate resolves a session token to a user.
func (s *Service) Authenticate(ctx context.Context, token string) (*User, error) {
	if token == "" {
		return nil, httpx.ErrUnauthorized
	}
	var u User
	err := s.DB.QueryRow(ctx, `SELECT u.id, u.email, u.display_name, u.date_of_birth, u.age_flagged_at, u.age_verified_at, u.training_consent, u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, hashToken(token)).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.DateOfBirth, &u.AgeFlaggedAt, &u.AgeVerifiedAt, &u.TrainingConsent, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrUnauthorized
	}
	u.AgeVerified = u.AgeVerifiedAt != nil && u.AgeFlaggedAt == nil
	return &u, err
}

// Logout deletes the session.
func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.DB.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
	return err
}

// RequestPasswordReset emails a reset link if the account exists. It never
// reveals whether the email is registered.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	var id string
	err := s.DB.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = $1`, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tok, hash, err := newToken()
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(ctx, `INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		hash, id, s.now().Add(time.Hour)); err != nil {
		return err
	}
	return s.Mailer.SendPasswordReset(ctx, email, s.AppBaseURL+"/reset-password?token="+tok)
}

// ResetPassword sets a new password with a reset token and signs the user
// out everywhere.
func (s *Service) ResetPassword(ctx context.Context, token, password string) error {
	v := httpx.Validation{}
	validatePassword(v, "password", password)
	if err := v.Err(); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `UPDATE password_resets SET used_at = now()
			WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now() RETURNING user_id`, hashToken(token)).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Errorf(http.StatusBadRequest, "invalid_token", "This reset link is invalid or has expired.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2`, hash, userID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
		return err
	})
}

// VerifyPassword checks the password of a signed-in user, for sensitive
// actions such as account deletion.
func (s *Service) VerifyPassword(ctx context.Context, userID, password string) error {
	var hash string
	if err := s.DB.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, userID).Scan(&hash); err != nil {
		return err
	}
	ok, err := CheckPassword(hash, password)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.Errorf(http.StatusForbidden, "invalid_password", "Password is incorrect.")
	}
	return nil
}

// CleanupExpired removes expired sessions and reset tokens.
func (s *Service) CleanupExpired(ctx context.Context) error {
	if _, err := s.DB.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := s.DB.Exec(ctx, `DELETE FROM password_resets WHERE expires_at < now() - interval '1 day'`)
	return err
}

type ctxKey struct{}

// WithUser stores u in ctx.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// UserFrom returns the authenticated user. Handlers behind Require can rely
// on it being non-nil.
func UserFrom(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

// Require rejects requests without a valid session.
func (s *Service) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			httpx.WriteError(w, r, httpx.ErrUnauthorized)
			return
		}
		u, err := s.Authenticate(r.Context(), c.Value)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

// SetCookie writes the session cookie.
func (s *Service) SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(s.SessionTTL.Seconds())})
}

// ClearCookie removes the session cookie.
func (s *Service) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true,
		Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}
