// Package account handles user settings, data export and account deletion.
package account

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Handlers exposes /api/settings and /api/account.
type Handlers struct {
	DB    *pgxpool.Pool
	Auth  *auth.Service
	Vault *vault.Vault
}

// Settings are the editable account settings.
type Settings struct {
	Email           string    `json:"email"`
	DisplayName     string    `json:"display_name"`
	Timezone        string    `json:"timezone"`
	TrainingConsent bool      `json:"training_consent"`
	CreatedAt       time.Time `json:"created_at"`
}

func (h *Handlers) load(r *http.Request) (*Settings, error) {
	var s Settings
	err := h.DB.QueryRow(r.Context(), `SELECT u.email, u.display_name, COALESCE(r.timezone, 'UTC'), u.training_consent, u.created_at
		FROM users u LEFT JOIN user_rhythm r ON r.user_id = u.id WHERE u.id = $1`, auth.UserFrom(r.Context()).ID).
		Scan(&s.Email, &s.DisplayName, &s.Timezone, &s.TrainingConsent, &s.CreatedAt)
	return &s, err
}

// Get handles GET /api/settings.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	s, err := h.load(r)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"settings": s})
}

// Update handles PATCH /api/settings. Omitted fields are unchanged.
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DisplayName     *string `json:"display_name"`
		Timezone        *string `json:"timezone"`
		TrainingConsent *bool   `json:"training_consent"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	v := httpx.Validation{}
	if in.DisplayName != nil {
		*in.DisplayName = strings.TrimSpace(*in.DisplayName)
		if utf8.RuneCountInString(*in.DisplayName) > 40 {
			v.Add("display_name", "Use at most 40 characters.")
		}
	}
	if in.Timezone != nil {
		if _, err := time.LoadLocation(*in.Timezone); err != nil || *in.Timezone == "" {
			v.Add("timezone", "Choose a valid time zone.")
		}
	}
	if err := v.Err(); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	uid := auth.UserFrom(r.Context()).ID
	err := pgx.BeginFunc(r.Context(), h.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE users SET display_name = COALESCE($2, display_name),
			training_consent = COALESCE($3, training_consent), updated_at = now() WHERE id = $1`,
			uid, in.DisplayName, in.TrainingConsent); err != nil {
			return err
		}
		if in.Timezone != nil {
			_, err := tx.Exec(r.Context(), `UPDATE user_rhythm SET timezone = $2, updated_at = now() WHERE user_id = $1`, uid, *in.Timezone)
			return err
		}
		return nil
	})
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Get(w, r)
}

// Delete handles DELETE /api/account. It requires the password and removes
// the user and, by cascade, the companion, conversation, messages, memories
// and sessions.
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	uid := auth.UserFrom(r.Context()).ID
	if err := h.Auth.VerifyPassword(r.Context(), uid, in.Password); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	// The cascade also deletes the user's data key (user_keys), so any copy
	// of their encrypted content that survives elsewhere stays unreadable
	// once backups of user_keys expire.
	if _, err := h.DB.Exec(r.Context(), `DELETE FROM users WHERE id = $1`, uid); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Vault.Forget(uid)
	h.Auth.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Export handles GET /api/account/export: everything stored about the user
// as one JSON document, with encrypted content decrypted.
func (h *Handlers) Export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := auth.UserFrom(ctx).ID
	var base []byte
	err := h.DB.QueryRow(ctx, `SELECT json_build_object(
		'exported_at', now(),
		'account', (SELECT json_build_object('email', email, 'display_name', display_name, 'date_of_birth', date_of_birth,
			'training_consent', training_consent, 'created_at', created_at) FROM users WHERE id = $1),
		'companion', (SELECT to_json(c) FROM (SELECT name, age, biography, nationality, occupation, interests, personality_config,
			appearance_config, relationship_preferences, created_at FROM companions WHERE user_id = $1) c),
		'daily_rhythm', (SELECT to_json(p) FROM (SELECT timezone, adaptive_enabled, wake_minute, sleep_minute, night_routine,
			breaks_enabled, break_frequency, paused_until, override_state, override_until, proactive_enabled, proactive_frequency,
			proactive_kinds, quiet_start_hour, quiet_end_hour, quiet_suppress_notifications,
			activity_hours AS learned_activity_by_hour, last_active_at FROM user_rhythm WHERE user_id = $1) p),
		'availability_history', COALESCE((SELECT json_agg(a ORDER BY a.created_at) FROM (SELECT from_state, to_state, reason, created_at
			FROM availability_events WHERE user_id = $1) a), '[]'::json)
	)`, uid).Scan(&base)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	doc := map[string]any{}
	if err := json.Unmarshal(base, &doc); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if doc["memories"], err = h.exportMemories(ctx, uid); err == nil {
		doc["messages"], err = h.exportMessages(ctx, uid)
	}
	if err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="companion-export.json"`)
	_ = json.NewEncoder(w).Encode(doc)
}

func (h *Handlers) exportMemories(ctx context.Context, uid string) ([]map[string]any, error) {
	rows, err := h.DB.Query(ctx, `SELECT memory_type, content_enc, importance, confidence, source, created_at, updated_at
		FROM memories WHERE user_id = $1 ORDER BY created_at`, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var typ, source string
		var enc []byte
		var imp, conf float32
		var created, updated time.Time
		if err := r.Scan(&typ, &enc, &imp, &conf, &source, &created, &updated); err != nil {
			return nil, err
		}
		content, err := h.Vault.Open(ctx, uid, vault.Memory, enc)
		return map[string]any{"memory_type": typ, "content": content, "importance": imp, "confidence": conf,
			"source": source, "created_at": created, "updated_at": updated}, err
	})
}

func (h *Handlers) exportMessages(ctx context.Context, uid string) ([]map[string]any, error) {
	rows, err := h.DB.Query(ctx, `SELECT m.id, m.sender_type, m.kind, m.content_enc, m.status, m.created_at
		FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE c.user_id = $1 ORDER BY m.id`, uid)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var id int64
		var sender, kind, status string
		var enc []byte
		var created time.Time
		if err := r.Scan(&id, &sender, &kind, &enc, &status, &created); err != nil {
			return nil, err
		}
		content, err := h.Vault.Open(ctx, uid, vault.Message, enc)
		return map[string]any{"id": id, "sender_type": sender, "kind": kind, "content": content, "status": status,
			"created_at": created}, err
	})
}
