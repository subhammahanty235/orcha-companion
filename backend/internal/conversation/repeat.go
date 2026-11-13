package conversation

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/vault"
)

// Small fine-tunes sometimes get stuck sending the same line ("good night
// babyy. talk tomorrow") turn after turn, alone or after a new first line.
// Bubbles that repeat one of her last few replies are dropped; a reply with
// nothing new left is generated once more.

const (
	repeatLookback  = 6
	repeatThreshold = 0.85
	// A run of this many words shared with an earlier reply is a repeat
	// ("sleep well and eat something proper tomorrow" behind a new first
	// word), which whole-text similarity misses.
	repeatRunWords = 5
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
		if a == b || similarity(a, b) > repeatThreshold || sharesRun(a, b, repeatRunWords) {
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

// bubbles splits a reply into its texts (one per line, as the app shows them).
func bubbles(s string) []string {
	var out []string
	for _, b := range strings.Split(s, "\n") {
		if b = strings.TrimSpace(b); b != "" {
			out = append(out, b)
		}
	}
	return out
}

// trimRepeats drops the bubbles of text that repeat a bubble from her recent
// replies (a model stuck in a loop often varies the first line and repeats
// the rest). Short bubbles ("ok", "haha") are kept. It returns "" when
// nothing new is left, or when what is left still repeats a whole reply.
func trimRepeats(text string, prev []string) string {
	var prevBubbles []string
	for _, p := range prev {
		prevBubbles = append(prevBubbles, bubbles(p)...)
	}
	var keep []string
	for _, b := range bubbles(text) {
		if len([]rune(normalize(b))) >= repeatMinContain && isRepeat(b, prevBubbles) {
			continue
		}
		keep = append(keep, b)
	}
	out := strings.Join(keep, "\n")
	if isRepeat(out, prev) {
		return ""
	}
	return out
}

// distinctReply runs gen and drops bubbles that repeat her recent replies.
// If nothing new is left, it runs gen once more; the second result is kept
// (trimmed if that leaves something) even if it repeats too, and if the
// second try fails, the first is kept. Rejected text is never stored.
func distinctReply(prev []string, gen func(retry bool) (string, error)) (text string, retried bool, err error) {
	text, err = gen(false)
	if err != nil {
		return text, false, err
	}
	if t := trimRepeats(text, prev); t != "" {
		return t, false, nil
	}
	again, err := gen(true)
	if err != nil || again == "" {
		return text, true, nil
	}
	if t := trimRepeats(again, prev); t != "" {
		return t, true, nil
	}
	return again, true, nil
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

// sharesRun reports whether a and b (normalized) share n consecutive words,
// ignoring punctuation.
func sharesRun(a, b string, n int) bool {
	wa, wb := runWords(a), runWords(b)
	if len(wa) < n || len(wb) < n {
		return false
	}
	seen := make(map[string]bool, len(wb))
	for i := 0; i+n <= len(wb); i++ {
		seen[strings.Join(wb[i:i+n], " ")] = true
	}
	for i := 0; i+n <= len(wa); i++ {
		if seen[strings.Join(wa[i:i+n], " ")] {
			return true
		}
	}
	return false
}

func runWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(r == '\'' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 && r != '\u2019')
	})
}

// retryRequest is req for a second try after a repeated reply: llama-server's
// repetition penalty over the recent context and a slightly higher
// temperature push the model off the loop. The first try stays unchanged
// (an always-on penalty made Hinglish less coherent in tests).
func retryRequest(req ai.ChatRequest, retry bool) ai.ChatRequest {
	if !retry {
		return req
	}
	t := 0.7
	if req.Temperature != nil && *req.Temperature > t {
		t = *req.Temperature
	}
	req.Temperature = &t
	req.RepeatPenalty = 1.15
	req.RepeatLastN = 256
	return req
}
