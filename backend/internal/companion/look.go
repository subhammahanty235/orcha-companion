package companion

import (
	"context"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
)

// Her look for the day. The saved appearance is what the user chose in
// settings; on top of it she wears a daily look (a different everyday outfit
// and colour each waking day), or the outfit the user asked for in chat,
// which lasts until her next wake-up. FixedLook turns the daily look off
// (she wears her saved look); an outfit asked for in chat still applies.

// EverydayOutfits are the outfits she may pick for a day by herself. Adult
// outfits are never picked automatically; she only wears those when asked
// by an age-verified user.
var EverydayOutfits = []string{"open_shirt", "tee", "hoodie", "dress", "blazer", "sweater", "tank", "coat", "suit", "saree"}

// OutfitColors is the palette she picks daily colours from. Must match
// OUTFIT_COLORS in frontend/lib/options.ts.
var OutfitColors = []string{"#8fb3e0", "#c9a7eb", "#f2b8c6", "#e8e2d6", "#1f1f24", "#3d4a6b", "#7d2c3b", "#5f7f6a", "#d9a35b"}

// Look sources.
const (
	LookSaved = "saved" // her saved appearance (FixedLook)
	LookDaily = "daily" // picked for the day
	LookAsked = "asked" // the user asked for it in chat
)

// Look is what she wears today.
type Look struct {
	Outfit      string `json:"outfit"`
	OutfitColor string `json:"outfit_color"`
	Source      string `json:"source"`
}

// DailyLook picks the outfit and colour for one waking day, from a seed: the
// same all day, different the next. Her saved outfit comes up more often
// than the others, as a favourite; an adult saved outfit counts as none.
func DailyLook(a Appearance, seed string, day time.Time) Look {
	h := fnv.New64a()
	h.Write([]byte(seed + "|look|" + day.Format(time.DateOnly)))
	r := rand.New(rand.NewPCG(h.Sum64(), 0x5851f42d4c957f2d))
	outfit := EverydayOutfits[r.IntN(len(EverydayOutfits))]
	if slices.Contains(EverydayOutfits, a.Outfit) && r.Float64() < 0.25 {
		outfit = a.Outfit
	}
	return Look{Outfit: outfit, OutfitColor: OutfitColors[r.IntN(len(OutfitColors))], Source: LookDaily}
}

// LookDay is the waking day (its wake-up date) that t belongs to.
func LookDay(cfg rhythm.Config, t time.Time) time.Time {
	s := rhythm.DayStart(cfg.Settings, t)
	y, m, d := s.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// TodayLook is what she wears now: the outfit the user asked for today, else
// her saved look (FixedLook) or her daily look.
func TodayLook(ctx context.Context, db database.DB, userID string, a Appearance, now time.Time) (Look, error) {
	cfg, err := rhythm.Load(ctx, db, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Look{}, err
	}
	day := LookDay(cfg, now)
	var l Look
	err = db.QueryRow(ctx, `SELECT outfit, outfit_color FROM companion_looks WHERE user_id = $1 AND day = $2`, userID, day).
		Scan(&l.Outfit, &l.OutfitColor)
	switch {
	case err == nil:
		l.Source = LookAsked
		return l, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return Look{}, err
	}
	if a.FixedLook {
		return Look{Outfit: a.Outfit, OutfitColor: a.OutfitColor, Source: LookSaved}, nil
	}
	return DailyLook(a, userID, day), nil
}

// SetTodayLook saves an outfit the user asked for, for the rest of her day.
func SetTodayLook(ctx context.Context, db database.DB, userID string, outfit, color string, now time.Time) error {
	cfg, err := rhythm.Load(ctx, db, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO companion_looks (user_id, day, outfit, outfit_color) VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id) DO UPDATE SET day = EXCLUDED.day, outfit = EXCLUDED.outfit,
			outfit_color = EXCLUDED.outfit_color, updated_at = now()`, userID, LookDay(cfg, now), outfit, color)
	return err
}
