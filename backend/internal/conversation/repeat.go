package conversation

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Small fine-tunes sometimes get stuck sending the same line ("good night
// babyy. talk tomorrow") turn after turn. A reply that is the same as, or
// nearly the same as, one of her last few replies is generated once more.

const (
	repeatLookback  = 3
	repeatThreshold = 0.85
	// Containment only counts when the shorter text is at least this long,
	// so "ok" or "hmm" inside a longer reply is not a repeat.
	repeatMinContain = 10
)

// isRepeat reports whether text is identical or very similar to any of prev,
// ignoring case and whitespace.
func isRepeat(text string, prev []string) bool {
	a := normalize(text)
	if a == "" {
		return false
	}
	for _, p := range prev {
		b := normalize(p)
		if b == "" {
			continue
		}
		if a == b || similarity(a, b) > repeatThreshold {
			return true
		}
		short, long := a, b
		if len([]rune(short)) > len([]rune(long)) {
			short, long = long, short
		}
		if len([]rune(short)) >= repeatMinContain && strings.Contains(long, short) {
			return true
		}
	}
	return false
}

func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// similarity is 1 - edit distance / longer length, over runes.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	n := max(len(ra), len(rb))
	if n == 0 {
		return 1
	}
	row := make([]int, len(rb)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		diag := row[0]
		row[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			next := min(row[j]+1, row[j-1]+1, diag+cost)
			diag, row[j] = row[j], next
		}
	}
	return 1 - float64(row[len(rb)])/float64(n)
}

// distinctReply runs gen and, when the result repeats one of prev, runs it
// once more. The second result is kept even if it repeats too; if the
// second try fails, the first is kept. The rejected text is never stored.
func distinctReply(prev []string, gen func(retry bool) (string, error)) (text string, retried bool, err error) {
	text, err = gen(false)
	if err != nil || !isRepeat(text, prev) {
		return text, false, err
	}
	if again, err := gen(true); err == nil && again != "" {
		return again, true, nil
	}
	return text, true, nil
}

// recentReplies returns her last few completed replies in the conversation,
// decrypted, newest first.
func (s *Service) recentReplies(ctx context.Context, userID, convID string) ([]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT content_enc FROM messages
		WHERE conversation_id = $1 AND sender_type = 'companion' AND status = 'complete'
		  AND kind IN ('chat', 'proactive', 'activity')
		ORDER BY id DESC LIMIT $2`, convID, repeatLookback)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
		var enc []byte
		if err := r.Scan(&enc); err != nil {
			return "", err
		}
		return s.Vault.Open(ctx, userID, vault.Message, enc)
	})
}
