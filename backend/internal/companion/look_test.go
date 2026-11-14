package companion

import (
	"slices"
	"testing"
	"time"
)

func TestDailyLook(t *testing.T) {
	a := DefaultAppearance()
	day := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	first := DailyLook(a, "user-1", day)
	if again := DailyLook(a, "user-1", day); again != first {
		t.Fatalf("same day gave %v then %v", first, again)
	}
	seen := map[string]bool{}
	for i := range 60 {
		l := DailyLook(a, "user-1", day.AddDate(0, 0, i))
		if !slices.Contains(EverydayOutfits, l.Outfit) {
			t.Fatalf("day %d: %q is not an everyday outfit", i, l.Outfit)
		}
		if !slices.Contains(OutfitColors, l.OutfitColor) {
			t.Fatalf("day %d: %q is not a palette colour", i, l.OutfitColor)
		}
		seen[l.Outfit+l.OutfitColor] = true
	}
	if len(seen) < 20 {
		t.Errorf("only %d different looks in 60 days", len(seen))
	}
}

func TestDailyLookNeverAdult(t *testing.T) {
	a := DefaultAppearance()
	a.Outfit = "bikini"
	for i := range 200 {
		l := DailyLook(a, "user-2", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i))
		if slices.Contains(AdultOutfits, l.Outfit) {
			t.Fatalf("day %d picked adult outfit %q", i, l.Outfit)
		}
	}
}
