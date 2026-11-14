package companion

import (
	"context"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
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

// LingerieOutfits are the sets she may pick for a day by herself, with
// SurpriseLooks on (see DailyLook).
var LingerieOutfits = []string{"bikini", "bralette", "babydoll", "bodysuit"}

// Looks only the app puts her in, never chosen in settings or asked for in
// chat, and only with SurpriseLooks on: a towel just after her morning
// shower (TodayLook) and a bedsheet while she sleeps (the frontend draws it
// from her sleep state).
const (
	OutfitTowel = "towel"
	OutfitSheet = "sheet"
)

// Look sources.
const (
	LookSaved  = "saved"  // her saved appearance (FixedLook)
	LookDaily  = "daily"  // picked for the day
	LookAsked  = "asked"  // the user asked for it in chat
	LookShower = "shower" // in a towel, just out of her morning shower
)

// Look is what she wears today.
type Look struct {
	Outfit      string `json:"outfit"`
	OutfitColor string `json:"outfit_color"`
	Source      string `json:"source"`
	// Until is when this look changes during the day (her shower starts or
	// ends), so the app can fetch the next one; nil when it lasts all day.
	Until *time.Time `json:"until,omitempty"`
}

// Surprise looks: how often she picks lingerie for a day, how often she
// showers into a towel in the morning, and when.
const (
	lingerieChance = 0.2
	showerChance   = 0.35
)

func dayRand(seed, kind string, day time.Time) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(seed + "|" + kind + "|" + day.Format(time.DateOnly)))
	return rand.New(rand.NewPCG(h.Sum64(), 0x5851f42d4c957f2d))
}

// ShowerWindow is when she is in a towel on a waking day that starts at
// wake, if she showers that morning: 10 to 40 minutes after waking up, for
// 20 to 30 minutes.
func ShowerWindow(seed string, day, wake time.Time) (start, end time.Time, ok bool) {
	r := dayRand(seed, "shower", day)
	if r.Float64() >= showerChance {
		return time.Time{}, time.Time{}, false
	}
	start = wake.Add(time.Duration(10+r.IntN(31)) * time.Minute)
	return start, start.Add(time.Duration(20+r.IntN(11)) * time.Minute), true
}

// DailyLook picks the outfit and colour for one waking day, from a seed: the
// same all day, different the next. Her saved outfit comes up more often
// than the others, as a favourite; an adult saved outfit counts as none.
// With SurpriseLooks on, some days she picks a lingerie set instead.
func DailyLook(a Appearance, seed string, day time.Time) Look {
	r := dayRand(seed, "look", day)
	outfit := EverydayOutfits[r.IntN(len(EverydayOutfits))]
	if slices.Contains(EverydayOutfits, a.Outfit) && r.Float64() < 0.25 {
		outfit = a.Outfit
	}
	color := OutfitColors[r.IntN(len(OutfitColors))]
	if a.SurpriseLooks {
		// A separate stream, so turning the setting on keeps her other days.
		lr := dayRand(seed, "lingerie", day)
		if lr.Float64() < lingerieChance {
			outfit = LingerieOutfits[lr.IntN(len(LingerieOutfits))]
		}
	}
	return Look{Outfit: outfit, OutfitColor: color, Source: LookDaily}
}

// LookDay is the waking day (its wake-up date) that t belongs to.
func LookDay(cfg rhythm.Config, t time.Time) time.Time {
	s := rhythm.DayStart(cfg.Settings, t)
	y, m, d := s.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// TodayLook is what she wears now: the outfit the user asked for today, else
// a towel if she is just out of her morning shower (SurpriseLooks), else her
// saved look (FixedLook) or her daily look. An outfit asked for that is her
// saved look (she changed back) counts as her saved look.
func TodayLook(ctx context.Context, db database.DB, userID string, a Appearance, now time.Time) (Look, error) {
	return todayLook(ctx, db, userID, a, now, true)
}

func todayLook(ctx context.Context, db database.DB, userID string, a Appearance, now time.Time, asked bool) (Look, error) {
	cfg, err := rhythm.Load(ctx, db, userID)
	hasRhythm := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Look{}, err
	}
	day := LookDay(cfg, now)
	if asked {
		var l Look
		err = db.QueryRow(ctx, `SELECT outfit, outfit_color FROM companion_looks WHERE user_id = $1 AND day = $2`, userID, day).
			Scan(&l.Outfit, &l.OutfitColor)
		switch {
		case err == nil:
			l.Source = LookAsked
			if l.IsSaved(a) {
				l.Source = LookSaved
			}
			return l, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return Look{}, err
		}
	}
	var base Look
	if a.FixedLook {
		base = Look{Outfit: a.Outfit, OutfitColor: a.OutfitColor, Source: LookSaved}
	} else {
		base = DailyLook(a, userID, day)
	}
	// Without a rhythm row there is no wake-up time to shower after.
	if a.SurpriseLooks && hasRhythm {
		if start, end, ok := ShowerWindow(userID, day, rhythm.DayStart(cfg.Settings, now)); ok {
			switch {
			case now.Before(start):
				base.Until = &start
			case now.Before(end):
				return Look{Outfit: OutfitTowel, OutfitColor: "#f4f1ec", Source: LookShower, Until: &end}, nil
			}
		}
	}
	return base, nil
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

// IsSaved reports whether the look is her saved outfit and colour.
func (l Look) IsSaved(a Appearance) bool {
	return l.Outfit == a.Outfit && strings.EqualFold(l.OutfitColor, a.OutfitColor)
}

// WearSaved puts her in her saved outfit and colour for the rest of her day
// ("change back"), whatever her daily look is.
func WearSaved(ctx context.Context, db database.DB, userID string, a Appearance, now time.Time) error {
	return SetTodayLook(ctx, db, userID, a.Outfit, a.OutfitColor, now)
}
