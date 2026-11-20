package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/companion"
	"github.com/subhammahanty235/orcha-companion/backend/internal/jobs"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
)

// Outfit changes on request. When the user asks to see her in an outfit
// ("wear a saree for me", "coat pehen ke dikhao"), she says she will go and
// change, her status shows "Getting changed" for a few minutes, and then the
// app puts her in that outfit for the rest of her day and she says she is
// back (the outfit_change job). Adult outfits need an age-verified account;
// otherwise she declines kindly. The change is an app action, so she can
// honestly say it happened; the notes still keep her from describing a real
// room, mirror or undressing.

// outfitNames is how she refers to each outfit in her notes.
var outfitNames = map[string]string{
	"open_shirt": "shirt and jeans", "tee": "t-shirt", "hoodie": "hoodie", "dress": "dress", "blazer": "blazer",
	"sweater": "sweater", "tank": "tank top", "coat": "coat", "suit": "suit", "saree": "saree",
	"nightdress": "night dress", "bikini": "bikini", "bralette": "lace bralette set", "babydoll": "babydoll",
	"bodysuit": "bodysuit", "towel": "towel", "sheet": "bedsheet",
}

// outfitWords: words for each outfit, English and Hinglish. Checked in this
// order, so "night dress" wins over "dress" and "t-shirt" over "shirt".
var outfitWords = []struct{ outfit, words string }{
	{"nightdress", `night ?dress|nighty|nightie|night ?gown|slip dress`},
	{"babydoll", `baby ?doll`},
	{"bodysuit", `body ?suit`},
	{"bralette", `bralette|lace (set|lingerie)`},
	{"bikini", `bikini|swim ?suit|swimwear|lingerie|bra`},
	{"saree", `saree|sari|saari|sadi`},
	{"suit", `pant ?suit|suit|formals`},
	{"coat", `over ?coat|trench ?coat|long coat|coat`},
	{"hoodie", `hoodie|hoody|sweat ?shirt`},
	{"sweater", `sweater|jumper|cardigan|pullover`},
	{"blazer", `blazer|jacket`},
	{"tank", `tank ?top|crop ?top|camisole|cami`},
	{"tee", `t-? ?shirt|tee`},
	{"dress", `dress|frock|gown`},
	{"open_shirt", `shirt|jeans`},
}

// A request is an asking phrase with the outfit close to it, in the same
// clause (a few words apart, no comma or full stop between them), so mentions
// elsewhere in the message ("see you in person, I bought a shirt") and
// "see you tomorrow" do not count.
const (
	// English: the verb comes first ("wear a red saree", "see you in the coat").
	askBefore = `\b(wear|put on|change into|change in|switch to|try on|dress (up )?in|see you in|show me( you)? in|want you in|like you in)\b`
	// Hinglish: the outfit comes first ("saree pehno", "coat pehen ke dikhao", "saree mein dekhna hai").
	askAfter = `\b(pehen\w*|pahen\w*|pehn\w*|pahan\w*|dikha\w*|(mein|me|main) dekh\w*)\b`
	// Up to n words between them, within the clause.
	gapWords = `(?:\s+[\w'-]+){0,%d}?\s+`
)

var outfitAsk = func() []struct {
	outfit string
	re     *regexp.Regexp
} {
	out := make([]struct {
		outfit string
		re     *regexp.Regexp
	}, len(outfitWords))
	for i, w := range outfitWords {
		word := `\b(` + w.words + `)\b`
		out[i].outfit = w.outfit
		out[i].re = regexp.MustCompile(askBefore + fmt.Sprintf(gapWords, 4) + word + `|` + word + fmt.Sprintf(gapWords, 2) + askAfter)
	}
	return out
}()

// notAsk: the user says what they (or nobody) will wear: "don't wear", "I'll
// wear my suit", "mat pehenna", "main pehnunga".
var notAsk = regexp.MustCompile(`\b(don'?t|do not|never|mat|na) (wear|pehen\w*|put on)\b|` +
	// Up to two words between ("i am going to wear"); "i want you to wear" (three) is still a request.
	`\b(i|i'll|ill|i will|i'm|im|i am|i'd|we|we'll|we will)\s+([\w'-]+\s+){0,2}(wear|put on|change into|try on|switch to)\b|` +
	`\b(pehen|pehn|pahen|pahan)\w*(unga|ungi|enge)\b|` +
	// A question about what she did or usually does, not a request: "did u change into the grey sweater?",
	// "have you put on the coat", "do you wear sarees?", "why did u wear that dress".
	`\b(did|do|does|have|has|had|were|are)\s+(you|u)\s+(already\s+|ever\s+|really\s+|just\s+)?(wear|wore|worn|wearing|put on|change into|changed into|try on|tried on|switch to|switched to)\b`)

// revertAsk: the user asks her to change back into her usual look ("change
// back", "wear your usual outfit", "purane kapde pehen lo").
var revertAsk = regexp.MustCompile(`\b(change|switch) back\b|` +
	`\b(wear|put on|back in|back into|back to)\s+(your|ur|the)?\s*(usual|normal|old|regular|previous|original|own)\s+(look|outfit|clothes|dress|style)\b|` +
	`\b(wapas|vapas)\s+(change|badal\w*)|` +
	`\b(purane|pehle wale|pehle wala|normal|usual)\s+(kapde|kapdo|outfit|look|dress)\s+([\w'-]+\s+)?(pehen|pehn|pahen|pahan)\w*`)

// notRevert: the user (or "we") will change back, not her.
var notRevert = regexp.MustCompile(`\b(i|i'll|ill|i will|i'm|im|i am|we|we'll|we will)\s+([\w'-]+\s+){0,2}(change|switch) back\b`)

// isRevertRequest reports whether the user asks her to change back.
func isRevertRequest(text string) bool {
	t := strings.ToLower(text)
	return !notAsk.MatchString(t) && !notRevert.MatchString(t) && revertAsk.MatchString(t)
}

// outfitColorWords maps colour words (English and Hinglish) to the palette
// (companion.OutfitColors). Checked in order: "navy" before "blue".
var outfitColorWords = []struct {
	color string
	re    *regexp.Regexp
}{
	{"#3d4a6b", regexp.MustCompile(`\b(navy|dark blue)\b`)},
	{"#7d2c3b", regexp.MustCompile(`\b(red|maroon|wine|burgundy|laal|lal)\b`)},
	{"#1f1f24", regexp.MustCompile(`\b(black|kaala|kala|kaali|kali)\b`)},
	{"#e8e2d6", regexp.MustCompile(`\b(white|cream|beige|ivory|off-white|safed)\b`)},
	{"#f2b8c6", regexp.MustCompile(`\b(pink|baby pink|gulabi)\b`)},
	{"#c9a7eb", regexp.MustCompile(`\b(purple|lavender|lilac|violet|baingani)\b`)},
	{"#8fb3e0", regexp.MustCompile(`\b(blue|sky blue|light blue|neela|nila|neeli|nili)\b`)},
	{"#5f7f6a", regexp.MustCompile(`\b(green|olive|sage|hara|hari)\b`)},
	{"#d9a35b", regexp.MustCompile(`\b(yellow|gold|golden|mustard|orange|peela|peeli)\b`)},
}

// outfitRequest finds an outfit the user asks her to wear, with a colour if
// they name one in the request ("" otherwise).
func outfitRequest(text string) (outfit, color string, ok bool) {
	t := strings.ToLower(text)
	if notAsk.MatchString(t) {
		return "", "", false
	}
	phrase := ""
	for _, w := range outfitAsk {
		if m := w.re.FindString(t); m != "" {
			outfit, phrase = w.outfit, m
			break
		}
	}
	if outfit == "" {
		return "", "", false
	}
	// The colour must be in the request itself ("wear the red saree"), or
	// just before a Hinglish one ("laal saree pehno").
	for _, c := range outfitColorWords {
		if c.re.MatchString(phrase) || c.re.MatchString(precedingWords(t, phrase, 2)) {
			color = c.color
			break
		}
	}
	return outfit, color, true
}

// precedingWords returns up to n words right before phrase in t (same clause).
func precedingWords(t, phrase string, n int) string {
	i := strings.Index(t, phrase)
	if i <= 0 {
		return ""
	}
	before := t[:i]
	if j := strings.LastIndexAny(before, ",.!?;"); j >= 0 {
		before = before[j+1:]
	}
	f := strings.Fields(before)
	if len(f) > n {
		f = f[len(f)-n:]
	}
	return strings.Join(f, " ")
}

// outfitPlan is what happens with an outfit request.
type outfitPlan struct {
	outfit, color string
	// change: she goes to change (otherwise she only answers, per note).
	change bool
	// revert: she changes back into her usual look (the asked outfit is dropped).
	revert bool
	// note replaces her simulated state in the reply prompt.
	note string
}

// Presence notes for the reply. compactPresence (persona) maps them to
// "state:" lines by the phrases "go and change", "not available in the app"
// and "already wearing", and reads the outfit from "see you in ...".
const (
	outfitGoNote = "They want to see you in %s. Happily say you will go and change and be right back in a few minutes; " +
		"the app will show you in it when you are back. Keep it short and playful; never describe undressing, a real room or a mirror."
	outfitDeclineNote = "They want to see you in %s, but that outfit is not available in the app for them. Say so kindly in your own " +
		"words (no lecture, no mention of age checks) and suggest something else you could wear instead."
	outfitAlreadyNote = "They want to see you in %s, and you are already wearing it today. Tell them playfully."
)

func withArticle(name string) string {
	if strings.HasSuffix(name, "s") || name == "shirt and jeans" {
		return name
	}
	if strings.ContainsRune("aeiou", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}

// lookName is how a look reads in a note: "a red saree".
func lookName(outfit, color string) string {
	name := outfitNames[outfit]
	if c := colorName(color); c != "" {
		name = c + " " + name
	}
	return withArticle(name)
}

// colorName is the plain name of a palette colour.
func colorName(hex string) string {
	return map[string]string{"#8fb3e0": "light blue", "#c9a7eb": "lavender", "#f2b8c6": "pink", "#e8e2d6": "cream",
		"#1f1f24": "black", "#3d4a6b": "navy", "#7d2c3b": "wine red", "#5f7f6a": "sage green", "#d9a35b": "mustard"}[strings.ToLower(hex)]
}

// planOutfit decides what to do with a message that asks for an outfit.
// nil: not an outfit request, or she is already changing.
func (s *Service) planOutfit(ctx context.Context, user *auth.User, content string) *outfitPlan {
	revert := isRevertRequest(content)
	outfit, color, ok := outfitRequest(content)
	if !ok && !revert {
		return nil
	}
	now := time.Now()
	rc, err := rhythm.Load(ctx, s.DB, user.ID)
	if err == nil && rc.OverrideKind == rhythm.KindChanging && rc.OverrideUntil != nil && now.Before(*rc.OverrideUntil) {
		return nil
	}
	comp, err := s.Companions.Get(ctx, user.ID)
	if err != nil {
		s.Log.Warn("outfit request: load companion", "err", err)
		return nil
	}
	today, err := companion.TodayLook(ctx, s.DB, user.ID, comp.Appearance, now)
	if err != nil {
		s.Log.Warn("outfit request: today's look", "err", err)
		return nil
	}
	// Changing back means her saved outfit (the one set in Personalise), not
	// her daily look.
	if revert {
		a := comp.Appearance
		name := lookName(a.Outfit, a.OutfitColor)
		if today.IsSaved(a) {
			return &outfitPlan{outfit: a.Outfit, color: a.OutfitColor, note: fmt.Sprintf(outfitAlreadyNote, "your usual look ("+name+")")}
		}
		return &outfitPlan{outfit: a.Outfit, color: a.OutfitColor, change: true, revert: true,
			note: fmt.Sprintf(outfitGoNote, "your usual look again ("+name+")")}
	}
	if slices.Contains(companion.AdultOutfits, outfit) && !user.AgeVerified {
		return &outfitPlan{outfit: outfit, note: fmt.Sprintf(outfitDeclineNote, withArticle(outfitNames[outfit]))}
	}
	if color == "" {
		color = today.OutfitColor
	}
	if outfit == today.Outfit && strings.EqualFold(color, today.OutfitColor) {
		return &outfitPlan{outfit: outfit, color: color, note: fmt.Sprintf(outfitAlreadyNote, lookName(outfit, color))}
	}
	return &outfitPlan{outfit: outfit, color: color, change: true, note: fmt.Sprintf(outfitGoNote, lookName(outfit, color))}
}

// changeDelay: how long she is away changing.
func changeDelay() time.Duration {
	return time.Duration(120+rand.IntN(120)) * time.Second
}

type outfitPayload struct {
	UserID string `json:"user_id"`
	Outfit string `json:"outfit"`
	Color  string `json:"color"`
	// Revert: back in her saved look (Outfit and Color are it); only changes her message.
	Revert bool `json:"revert,omitempty"`
}

// startChange puts her in "Getting changed" and queues the change. The
// hand-set state outlasts the job a little, so it is the job that ends it
// (without the availability worker also announcing a "back").
func (s *Service) startChange(ctx context.Context, userID string, p *outfitPlan) {
	delay := changeDelay()
	if err := rhythm.SetAppOverride(ctx, s.DB, userID, rhythm.Away, time.Now().Add(delay+3*time.Minute), rhythm.KindChanging); err != nil {
		s.Log.Warn("outfit change: set state", "err", err)
		return
	}
	payload, _ := json.Marshal(outfitPayload{UserID: userID, Outfit: p.outfit, Color: p.color, Revert: p.revert})
	if err := jobs.Enqueue(ctx, s.DB, jobs.KindOutfitChange, payload, "outfit:"+userID, delay); err != nil {
		s.Log.Warn("outfit change: enqueue", "err", err)
		if err := rhythm.EndAppOverride(ctx, s.DB, userID, rhythm.KindChanging, time.Now()); err != nil {
			s.Log.Warn("outfit change: end state", "err", err)
		}
	}
}

// OutfitChange is the outfit_change job: she is now in the outfit, back,
// and says so.
func (s *Service) OutfitChange(ctx context.Context, payload json.RawMessage) error {
	var p outfitPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	now := time.Now()
	if !slices.Contains(companion.Outfits, p.Outfit) {
		return fmt.Errorf("unknown outfit %q", p.Outfit)
	}
	if err := companion.SetTodayLook(ctx, s.DB, p.UserID, p.Outfit, p.Color, now); err != nil {
		return err
	}
	if err := rhythm.EndAppOverride(ctx, s.DB, p.UserID, rhythm.KindChanging, now); err != nil {
		return err
	}
	// Saying so is a nice extra: the change itself is done.
	look := lookName(p.Outfit, p.Color)
	if p.Revert {
		look = "your usual look (" + look + ")"
	}
	if _, err := s.generateUnprompted(ctx, p.UserID, "activity", "changed", look); err != nil {
		s.Log.Warn("outfit change: message", "err", err)
	}
	return nil
}
