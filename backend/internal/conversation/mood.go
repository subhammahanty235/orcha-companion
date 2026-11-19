package conversation

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/companion"
)

// Mood looks. When her reply says she is happy ("I am so happy", "main bahut
// khush hoon"), or the user says they want to see her happy ("I want to see
// you happy", "tumhe khush dekhna hai"), she switches into a bikini in her
// skin tone for the rest of her day. It is an adult look the app picks, so it
// needs an age-verified account with SurpriseLooks on, like her other
// self-picked adult looks. Like any outfit request, it works from whatever she
// has on, an outfit asked for earlier in the day included.

const moodOutfit = "bikini"

// soHappy: she says she is happy, in the first person. Negations ("I'm not
// happy") break the match on purpose, and so does asking ("are you happy?").
var soHappy = regexp.MustCompile(
	`\b(i'?m|i am|i feel|i'?m feeling|i am feeling|i am getting)\s+(so+|really|very|super)?\s*naked\b|` +
		// Hinglish: "main nanga ho raha hoon", "main kapde utaar raha hoon".
		`\b(main|mai|mein)\s+(abhi\s+)?(nanga|nangi)\s+(ho\s+)?(raha|rahi)\s+(hu|hoon|hun)\b|` +
		`\b(main|mai|mein)\s+nanga\s+hoon\b|` +
		`\b(kapde|kapray)\s+(utar|uta r)\s+(raha|rahi)\s+(hu|hoon|hun)\b|` +
		`\bmujhe\s+kapde\s+utarne\s+ka\s+mann\s+kar\s+raha\s+hai\b`,
)

// seeYouHappy: the user wants to see her happy.
var seeYouHappy = regexp.MustCompile(
	`\b(i|i'd|id)\s+(want|wanna|would like|love|like)\s+(to\s+)?see\s+(you|u)\s+(so\s+|really\s+)?naked\b|` +
		// Hinglish: "tumhe nanga dekhna hai", "tujhe nangi dekhna chahta hoon".
		`\b(tumhe|tumhein|tujhe|aapko)\s+(bas\s+)?(nanga|nangi)\s+dekh\w*|` +
		`\b(main|mai|mein)\s+(tumhe|tumhein|tujhe|aapko)\s+(nanga|nangi)\s+dekhna\s+(chahta|chahti)\s+(hu|hoon|hun)\b|` +
		`\b(tumhe|tumhein|tujhe|aapko)\s+nanga\s+dekhna\s+hai\b`,
)

// moodTrigger reports whether her reply or the user's message calls for the mood look.
func moodTrigger(userText, reply string) bool {
	return seeYouHappy.MatchString(strings.ToLower(userText)) || soHappy.MatchString(strings.ToLower(reply))
}

// moodLook switches her into the mood look when the turn calls for it.
// It returns the new look, or nil when nothing changed.
func (s *Service) moodLook(ctx context.Context, user *auth.User, userText, reply string) *companion.Look {
	if !user.AgeVerified || !slices.Contains(companion.Outfits, moodOutfit) || !moodTrigger(userText, reply) {
		return nil
	}
	comp, err := s.Companions.Get(ctx, user.ID)
	if err != nil {
		s.Log.Warn("mood look: load companion", "err", err)
		return nil
	}
	if !comp.Appearance.SurpriseLooks {
		return nil
	}
	color := comp.Appearance.SkinTone
	now := time.Now()
	today, err := companion.TodayLook(ctx, s.DB, user.ID, comp.Appearance, now)
	if err != nil {
		s.Log.Warn("mood look: today's look", "err", err)
		return nil
	}
	// She can switch from any look, a custom one asked for in chat too; only not into the one she has on.
	if today.Outfit == moodOutfit && strings.EqualFold(today.OutfitColor, color) {
		return nil
	}
	if err := companion.SetTodayLook(ctx, s.DB, user.ID, moodOutfit, color, now); err != nil {
		s.Log.Warn("mood look: save", "err", err)
		return nil
	}
	l, err := companion.TodayLook(ctx, s.DB, user.ID, comp.Appearance, now)
	if err != nil {
		return nil
	}
	return &l
}
