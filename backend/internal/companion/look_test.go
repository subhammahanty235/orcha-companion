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

func TestDailyLookLingerie(t *testing.T) {
	a := DefaultAppearance()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lingerie := 0
	for i := range 300 {
		day := start.AddDate(0, 0, i)
		off := DailyLook(a, "user-3", day)
		a.SurpriseLooks = true
		on := DailyLook(a, "user-3", day)
		a.SurpriseLooks = false
		if slices.Contains(LingerieOutfits, on.Outfit) {
			lingerie++
			continue
		}
		// Days without lingerie stay as they were with the setting off.
		if on != off {
			t.Fatalf("day %d: %v with surprise looks, %v without", i, on, off)
		}
	}
	if lingerie < 30 || lingerie > 90 {
		t.Errorf("lingerie on %d of 300 days, want about 60", lingerie)
	}
}

func TestShowerWindow(t *testing.T) {
	wake := time.Date(2026, 3, 1, 7, 0, 0, 0, time.UTC)
	showers := 0
	for i := range 300 {
		day := wake.AddDate(0, 0, i)
		start, end, ok := ShowerWindow("user-4", day, day)
		if !ok {
			continue
		}
		showers++
		if d := start.Sub(day); d < 10*time.Minute || d > 40*time.Minute {
			t.Fatalf("day %d: shower starts %v after waking", i, d)
		}
		if d := end.Sub(start); d < 20*time.Minute || d > 30*time.Minute {
			t.Fatalf("day %d: shower lasts %v", i, d)
		}
	}
	if showers < 70 || showers > 140 {
		t.Errorf("showered on %d of 300 days, want about 105", showers)
	}
}
