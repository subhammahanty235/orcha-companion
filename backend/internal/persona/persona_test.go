package persona

import (
	"strings"
	"testing"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/ai"
	"github.com/subhammahanty235/orcha-companion/backend/internal/companion"
	"github.com/subhammahanty235/orcha-companion/backend/internal/memory"
)

func testCompanion() *companion.Companion {
	return &companion.Companion{Name: "Riya", Age: 23, Biography: "A designer from Pune.",
		Personality: companion.Personality{
			Traits:             companion.Traits{ShyConfident: 80, SeriousPlayful: 90, CalmEnergetic: 50, RomanticCasual: 10, AffectionateIndependent: 50, HumorousReserved: 50, IntrovertedExtroverted: 50},
			CommunicationStyle: "texting", Language: "mirror", PetName: "jaan"},
		Relationship: companion.Relationship{Mode: "romantic", ChatFrequency: "regular"}}
}

func TestCompactMatchesFineTuneFormat(t *testing.T) {
	got := System(StyleCompact, Input{Companion: testCompanion(), UserName: "Aman"})
	want := "name: riya | age: 23 | nature: playful, romantic, confident | language: both | pet_name: jaan | user_name: aman" +
		" | about: a designer from pune."
	if got != want {
		t.Fatalf("compact system =\n%s\nwant\n%s", got, want)
	}
	c := testCompanion()
	c.Relationship.Mode = "friendly"
	if got := System(StyleCompact, Input{Companion: c, UserName: "Aman"}); !strings.Contains(got, "pet_name: none") ||
		!strings.Contains(got, "relationship: friends only") {
		t.Fatalf("friendly compact system = %s", got)
	}
}

func TestRichSystemIsStableAndHonest(t *testing.T) {
	in := Input{Companion: testCompanion(), UserName: "Aman",
		Memories: []memory.Memory{{Content: "User's sister is Priya."}}}
	sys := System(StyleRich, in)
	for _, want := range []string{"You are Riya", "AI companion, not a human", "never invent", "\"jaan\"", "non-explicit"} {
		if !strings.Contains(sys, want) {
			t.Errorf("rich system prompt missing %q", want)
		}
	}
	// Memories belong in the per-turn context, not the cached system prompt.
	if strings.Contains(sys, "Priya") {
		t.Error("memories leaked into the stable system prompt")
	}
	if !strings.Contains(Context(StyleRich, in), "Priya") {
		t.Error("memories missing from context")
	}
}

func turns(n, size int) []Turn {
	out := make([]Turn, n)
	for i := range out {
		role := ai.RoleUser
		if i%2 == 1 {
			role = ai.RoleAssistant
		}
		out[i] = Turn{ID: int64(i + 1), Message: ai.Message{Role: role, Content: strings.Repeat("x", size)}}
	}
	return out
}

func TestFitHistoryKeepsStartUntilOverflow(t *testing.T) {
	// Each message is ~34 tokens; budget fits ~29 messages.
	budget := 1000
	all := turns(60, 90)

	w, start := FitHistory(all[:10], budget, 0)
	if len(w) != 10 || start != 1 {
		t.Fatalf("short history: got %d messages, start %d", len(w), start)
	}
	// Grows without moving the start while it fits.
	w, start2 := FitHistory(all[:25], budget, start)
	if start2 != start || len(w) != 25 {
		t.Fatalf("start moved before overflow: %d -> %d (%d msgs)", start, start2, len(w))
	}
	// Overflow: jumps forward to ~60% of the budget, not by one message.
	w, start3 := FitHistory(all[:40], budget, start2)
	if start3 <= start2 || tokens(all[start3-1:40]) > budget*6/10+40 {
		t.Fatalf("overflow jump wrong: start %d, %d msgs", start3, len(w))
	}
	// The next few turns keep the new start (stable prefix for caching).
	_, start4 := FitHistory(all[:44], budget, start3)
	if start4 != start3 {
		t.Fatalf("start not stable after jump: %d -> %d", start3, start4)
	}
	// The newest message is always kept, even if it alone is too big.
	huge := []Turn{{ID: 1, Message: ai.Message{Role: ai.RoleUser, Content: strings.Repeat("y", 10000)}}}
	if w, _ := FitHistory(huge, 100, 0); len(w) != 1 {
		t.Fatal("dropped the newest message")
	}
}

func TestCompactTimeLine(t *testing.T) {
	at := func(hhmm string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", "2026-11-10 "+hhmm, time.UTC) // a Tuesday
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := map[string]string{
		"00:00": "time: tue 00:00, late night",
		"04:59": "time: tue 04:59, late night",
		"05:00": "time: tue 05:00, early morning",
		"07:59": "time: tue 07:59, early morning",
		"08:00": "time: tue 08:00, morning",
		"11:59": "time: tue 11:59, morning",
		"12:00": "time: tue 12:00, afternoon",
		"16:59": "time: tue 16:59, afternoon",
		"17:00": "time: tue 17:00, evening",
		"20:59": "time: tue 20:59, evening",
		"21:00": "time: tue 21:00, night",
		"23:59": "time: tue 23:59, night",
	}
	for hhmm, want := range cases {
		if got := Context(StyleCompact, Input{Now: at(hhmm), Timezone: "UTC"}); got != want {
			t.Errorf("%s: got %q, want %q", hhmm, got, want)
		}
	}
	// The user's time zone, crossing midnight: 20:00 UTC Tuesday is 01:30
	// Wednesday in Kolkata.
	if got := Context(StyleCompact, Input{Now: at("20:00"), Timezone: "Asia/Kolkata"}); got != "time: wed 01:30, late night" {
		t.Errorf("Kolkata: %q", got)
	}
	// An unknown time zone falls back to UTC.
	if got := Context(StyleCompact, Input{Now: at("15:23"), Timezone: "Mars/Olympus"}); got != "time: tue 15:23, afternoon" {
		t.Errorf("fallback: %q", got)
	}
	// No time, no line.
	if got := Context(StyleCompact, Input{}); got != "" {
		t.Errorf("zero Now: %q", got)
	}
}

func TestCompactContextOrderAndNoEmptyState(t *testing.T) {
	now := time.Date(2026, 11, 10, 15, 23, 0, 0, time.UTC)
	in := Input{Now: now, Timezone: "UTC", CareMode: true, Wearing: "a wine red saree",
		Presence: "In your simulated routine you were on a short break and are back now.",
		Memories: []memory.Memory{{Content: "User's sister is Priya."}}}
	want := "time: tue 15:23, afternoon\nstate: back from a short break\nwearing: a wine red saree\nfacts: User's sister is Priya\nmood: soft and caring, he shared something serious"
	if got := Context(StyleCompact, in); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	in.Presence = "Some presence note the compact style has no short form for."
	if got := Context(StyleCompact, in); strings.Contains(got, "state:") {
		t.Errorf("empty state line sent: %q", got)
	}
}

func TestCompactContextSummaryIsLastOneLine(t *testing.T) {
	in := Input{Now: time.Date(2026, 11, 10, 15, 23, 0, 0, time.UTC), Timezone: "UTC",
		Summary: "he had an interview on sat morning;\n it went well.  "}
	want := "time: tue 15:23, afternoon\nearlier: he had an interview on sat morning; it went well."
	if got := Context(StyleCompact, in); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestCompactProfileKeys(t *testing.T) {
	c := testCompanion()
	c.Nationality, c.Occupation = "India", "Fashion Designer"
	c.Interests = []string{"Art", "Photography"}
	c.Biography = "Lives in Mumbai |  loves\nchai."
	c.Personality.CustomDescription = "Talks the whole night. " + strings.Repeat("word ", 80)
	got := System(StyleCompact, Input{Companion: c, UserName: "Aman"})
	for _, want := range []string{" | from: india | job: fashion designer | likes: art, photography | about: lives in mumbai / loves chai. talks the whole night. word"} {
		if !strings.Contains(got, want) {
			t.Fatalf("compact system =\n%s\nmissing %q", got, want)
		}
	}
	about := got[strings.Index(got, "about: ")+len("about: "):]
	if len(about) > 300 || strings.HasSuffix(about, " ") || strings.Contains(about, "\n") {
		t.Fatalf("about not trimmed to one short line: %q (%d bytes)", about, len(about))
	}
}
