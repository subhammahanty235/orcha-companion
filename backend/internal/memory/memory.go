// Package memory stores what the companion remembers about the user,
// retrieves relevant memories for each reply, and extracts new ones in the
// background.
package memory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Types of memory.
var Types = []string{"profile", "life_event", "preference", "summary", "shared_experience", "ongoing_topic", "milestone", "plan"}

// Memory is one remembered fact.
type Memory struct {
	ID             string     `json:"id"`
	Type           string     `json:"memory_type"`
	Content        string     `json:"content"`
	Importance     float32    `json:"importance"`
	Confidence     float32    `json:"confidence"`
	Source         string     `json:"source"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	LastAccessedAt *time.Time `json:"last_accessed_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	// EventDate (YYYY-MM-DD) ties the memory to a day; with Recurrence
	// "yearly" only the month and day matter.
	EventDate  *Date  `json:"event_date"`
	Recurrence string `json:"recurrence"`
}

// Store reads and writes memories. Every query filters by user_id, so one
// user can never read or change another user's memories. Content and
// embeddings are encrypted with the user's key; search runs here, after
// decryption, so the database holds no readable text or index of it.
type Store struct {
	DB    *pgxpool.Pool
	Vault *vault.Vault
	// Embedder is optional. With it, retrieval is semantic.
	Embedder *ai.Embedder
	Log      *slog.Logger
}

func (s *Store) semantic() bool { return s.Embedder != nil }

const cols = `id, memory_type, content_enc, importance, confidence, source, created_at, updated_at, last_accessed_at, expires_at,
	event_date, recurrence`

// stored is a memory with its encrypted embedding.
type stored struct {
	Memory
	embedding []byte
	model     string
}

func (s *Store) scanAll(ctx context.Context, userID string, rows pgx.Rows) ([]Memory, error) {
	ms, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Memory, error) {
		var m Memory
		var enc []byte
		if err := r.Scan(&m.ID, &m.Type, &enc, &m.Importance, &m.Confidence, &m.Source, &m.CreatedAt, &m.UpdatedAt, &m.LastAccessedAt, &m.ExpiresAt,
			&m.EventDate, &m.Recurrence); err != nil {
			return m, err
		}
		var err error
		m.Content, err = s.Vault.Open(ctx, userID, vault.Memory, enc)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	return ms, nil
}

// List returns the user's memories, most important first.
func (s *Store) List(ctx context.Context, userID, typ string) ([]Memory, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+cols+` FROM memories
		WHERE user_id = $1 AND ($2 = '' OR memory_type = $2) AND (expires_at IS NULL OR expires_at > now())
		ORDER BY importance DESC, updated_at DESC LIMIT 500`, userID, typ)
	if err != nil {
		return nil, err
	}
	return s.scanAll(ctx, userID, rows)
}

// active loads every current memory with its embedding, most important
// first. Per-user counts are small (extraction dedupes), so ranking them in
// memory is cheap.
func (s *Store) active(ctx context.Context, userID string) ([]stored, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+cols+`, embedding_enc, embedding_model FROM memories
		WHERE user_id = $1 AND (expires_at IS NULL OR expires_at > now())
		ORDER BY importance DESC, updated_at DESC LIMIT 1000`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (stored, error) {
		var m stored
		var enc []byte
		if err := r.Scan(&m.ID, &m.Type, &enc, &m.Importance, &m.Confidence, &m.Source, &m.CreatedAt, &m.UpdatedAt,
			&m.LastAccessedAt, &m.ExpiresAt, &m.EventDate, &m.Recurrence, &m.embedding, &m.model); err != nil {
			return m, err
		}
		var err error
		m.Content, err = s.Vault.Open(ctx, userID, vault.Memory, enc)
		return m, err
	})
}

// Get returns one of the user's memories.
func (s *Store) Get(ctx context.Context, userID, id string) (*Memory, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+cols+` FROM memories WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return nil, err
	}
	ms, err := s.scanAll(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	return &ms[0], nil
}

// Input is a create or edit request.
type Input struct {
	Type       string   `json:"memory_type"`
	Content    string   `json:"content"`
	Importance *float32 `json:"importance"`
	// EventDate is optional; null or omitted means no date.
	EventDate  *Date  `json:"event_date"`
	Recurrence string `json:"recurrence"`
}

func (in *Input) validate() error {
	v := httpx.Validation{}
	in.Content = strings.TrimSpace(in.Content)
	if n := utf8.RuneCountInString(in.Content); n < 2 || n > 500 {
		v.Add("content", "Use between 2 and 500 characters.")
	}
	if !slices.Contains(Types, in.Type) {
		v.Add("memory_type", "Choose a memory type.")
	}
	if in.Importance != nil && (*in.Importance < 0 || *in.Importance > 1) {
		v.Add("importance", "Must be between 0 and 1.")
	}
	switch in.Recurrence {
	case "":
		in.Recurrence = "none"
	case "none", "yearly":
	default:
		v.Add("recurrence", "Choose once or every year.")
	}
	if in.EventDate == nil {
		in.Recurrence = "none"
	} else if y := in.EventDate.Year(); y < 1900 || y > time.Now().Year()+10 {
		v.Add("event_date", "Choose a date between 1900 and ten years from now.")
	}
	return v.Err()
}

// ErrNotFound is returned for missing or foreign memories.
var ErrNotFound = httpx.Errorf(http.StatusNotFound, "memory_not_found", "Memory not found.")

// Create adds a memory written by the user.
func (s *Store) Create(ctx context.Context, userID, companionID string, in Input) (*Memory, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	imp := float32(0.7)
	if in.Importance != nil {
		imp = *in.Importance
	}
	enc, err := s.Vault.Seal(ctx, userID, vault.Memory, in.Content)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `INSERT INTO memories (user_id, companion_id, memory_type, content_enc, importance, confidence, source,
			event_date, recurrence)
		VALUES ($1, $2, $3, $4, $5, 1, 'user', $6, $7) RETURNING `+cols, userID, companionID, in.Type, enc, imp, in.EventDate, in.Recurrence)
	if err != nil {
		return nil, err
	}
	ms, err := s.scanAll(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	s.embedAsync(userID, ms[0].ID, ms[0].Content)
	return &ms[0], nil
}

// Update edits a memory the user owns. An edited memory counts as confirmed
// by the user, so confidence becomes 1.
func (s *Store) Update(ctx context.Context, userID, id string, in Input) (*Memory, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	enc, err := s.Vault.Seal(ctx, userID, vault.Memory, in.Content)
	if err != nil {
		return nil, err
	}
	// The old embedding no longer matches the text; embedAsync replaces it.
	rows, err := s.DB.Query(ctx, `UPDATE memories SET memory_type = $3, content_enc = $4, embedding_enc = NULL, embedding_model = '',
			importance = COALESCE($5, importance), confidence = 1, event_date = $6, recurrence = $7, updated_at = now()
		WHERE id = $1 AND user_id = $2 RETURNING `+cols, id, userID, in.Type, enc, in.Importance, in.EventDate, in.Recurrence)
	if err != nil {
		return nil, err
	}
	ms, err := s.scanAll(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	s.embedAsync(userID, id, in.Content)
	return &ms[0], nil
}

// Delete removes one memory the user owns.
func (s *Store) Delete(ctx context.Context, userID, id string) error {
	tag, err := s.DB.Exec(ctx, `DELETE FROM memories WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAll removes all the user's memories and the conversation summary,
// which is derived from the same content.
func (s *Store) DeleteAll(ctx context.Context, userID string) (int64, error) {
	var n int64
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM memories WHERE user_id = $1`, userID)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		_, err = tx.Exec(ctx, `UPDATE conversations SET summary_enc = NULL WHERE user_id = $1`, userID)
		return err
	})
	return n, err
}

// Retrieve returns up to k memories relevant to query: the best matches
// plus the few most important facts (name, job...), which are almost always
// useful. It marks them as accessed.
func (s *Store) Retrieve(ctx context.Context, userID, query string, k int) ([]Memory, error) {
	all, err := s.active(ctx, userID)
	if err != nil || len(all) == 0 {
		return []Memory{}, err
	}
	var matches []Memory
	if s.semantic() && strings.TrimSpace(query) != "" {
		matches, err = s.rankVector(ctx, userID, all, query, k)
		if err != nil {
			s.Log.Warn("semantic memory search failed, using keyword search", "err", err)
			matches = nil
		}
	}
	if matches == nil {
		matches = rankText(all, query, k)
	}
	out := matches
	top := 0
	for _, m := range all { // sorted by importance
		if top == 4 || len(out) >= k+2 || m.Importance < 0.75 {
			break
		}
		top++
		if !slices.ContainsFunc(out, func(o Memory) bool { return o.ID == m.ID }) {
			out = append(out, m.Memory)
		}
	}
	if len(out) > 0 {
		ids := make([]string, len(out))
		for i, m := range out {
			ids[i] = m.ID
		}
		if _, err := s.DB.Exec(ctx, `UPDATE memories SET last_accessed_at = now() WHERE user_id = $1 AND id = ANY($2)`, userID, ids); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]{3,}`)

type scored struct {
	m     Memory
	score float64
}

func best(list []scored, k int) []Memory {
	slices.SortStableFunc(list, func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	out := make([]Memory, 0, min(k, len(list)))
	for _, x := range list[:min(k, len(list))] {
		out = append(out, x.m)
	}
	return out
}

// rankText ranks memories by how many query words they contain, weighted by
// importance.
func rankText(all []stored, query string, k int) []Memory {
	words := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(query), 24) {
		words[w] = true
	}
	if len(words) == 0 {
		return []Memory{}
	}
	var list []scored
	for _, m := range all {
		hits := 0
		seen := map[string]bool{}
		for _, w := range wordRe.FindAllString(strings.ToLower(m.Content), -1) {
			if words[w] && !seen[w] {
				seen[w] = true
				hits++
			}
		}
		if hits > 0 {
			list = append(list, scored{m.Memory, float64(hits) * (0.5 + float64(m.Importance))})
		}
	}
	return best(list, k)
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// rankVector ranks memories by embedding similarity. Cosine distance below
// 0.6 counts as related; importance breaks ties.
func (s *Store) rankVector(ctx context.Context, userID string, all []stored, query string, k int) ([]Memory, error) {
	vecs, err := s.Embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	var list []scored
	for _, m := range all {
		if m.embedding == nil || m.model != s.Embedder.Model {
			continue
		}
		v, err := s.Vault.OpenVector(ctx, userID, m.embedding)
		if err != nil {
			return nil, err
		}
		if dist := 1 - cosine(vecs[0], v); dist < 0.6 {
			list = append(list, scored{m.Memory, -(dist - 0.1*float64(m.Importance))})
		}
	}
	return best(list, k), nil
}

// embedAsync stores an embedding for a memory without blocking the request.
func (s *Store) embedAsync(userID, id, content string) {
	if !s.semantic() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := s.embed(ctx, userID, id, content); err != nil {
			s.Log.Warn("embedding memory failed", "err", err)
		}
	}()
}

func (s *Store) embed(ctx context.Context, userID, id, content string) error {
	vecs, err := s.Embedder.Embed(ctx, []string{content})
	if err != nil {
		return err
	}
	enc, err := s.Vault.SealVector(ctx, userID, vecs[0])
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `UPDATE memories SET embedding_enc = $3, embedding_model = $4 WHERE id = $1 AND user_id = $2`,
		id, userID, enc, s.Embedder.Model)
	return err
}

// normalize is used to detect duplicate memories.
func normalize(s string) string {
	return strings.Join(wordRe.FindAllString(strings.ToLower(s), -1), " ")
}

// upsertExtracted inserts a memory, or reinforces an existing one with the
// same normalised content.
func (s *Store) upsertExtracted(ctx context.Context, userID, companionID string, c candidate, sourceMsg int64) error {
	norm := normalize(c.Content)
	if norm == "" {
		return nil
	}
	rows, err := s.DB.Query(ctx, `SELECT id, content_enc FROM memories WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	type idc struct {
		id  string
		enc []byte
	}
	existing, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (idc, error) {
		var x idc
		err := r.Scan(&x.id, &x.enc)
		return x, err
	})
	if err != nil {
		return err
	}
	for _, e := range existing {
		content, err := s.Vault.Open(ctx, userID, vault.Memory, e.enc)
		if err != nil {
			return err
		}
		if normalize(content) == norm {
			// A repeated fact can bring the date it was missing.
			_, err := s.DB.Exec(ctx, `UPDATE memories SET importance = GREATEST(importance, $3),
				confidence = GREATEST(confidence, $4), updated_at = now(),
				recurrence = CASE WHEN event_date IS NULL AND $5::date IS NOT NULL THEN $6 ELSE recurrence END,
				event_date = COALESCE(event_date, $5::date)
				WHERE id = $1 AND user_id = $2`,
				e.id, userID, c.Importance, c.Confidence, c.date, c.recurrence())
			return err
		}
	}
	var expires *time.Time
	if c.Type == "ongoing_topic" {
		t := time.Now().Add(30 * 24 * time.Hour)
		expires = &t
	}
	enc, err := s.Vault.Seal(ctx, userID, vault.Memory, c.Content)
	if err != nil {
		return err
	}
	var id string
	err = s.DB.QueryRow(ctx, `INSERT INTO memories (user_id, companion_id, memory_type, content_enc, importance, confidence,
			source, source_message_id, expires_at, event_date, recurrence)
		VALUES ($1, $2, $3, $4, $5, $6, 'extracted', $7, $8, $9, $10) RETURNING id`,
		userID, companionID, c.Type, enc, c.Importance, c.Confidence, sourceMsg, expires, c.date, c.recurrence()).Scan(&id)
	if err != nil {
		return fmt.Errorf("insert memory: %w", err)
	}
	if s.semantic() {
		if err := s.embed(ctx, userID, id, c.Content); err != nil {
			s.Log.Warn("embedding memory failed", "err", err)
		}
	}
	return nil
}

// ErrNoConversation is returned when extraction runs for a user without a
// conversation (for example after account deletion).
var ErrNoConversation = errors.New("no conversation")
