// Package companion stores each user's single companion and validates its
// configuration.
package companion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
	"github.com/subhammahanty235/orcha-companion/backend/internal/rhythm"
	"github.com/subhammahanty235/orcha-companion/backend/internal/safety"
)

// Appearance drives the 3D avatar. The enum values must match the frontend
// avatar component (frontend/components/avatar).
type Appearance struct {
	SkinTone    string `json:"skin_tone"`
	Hairstyle   string `json:"hairstyle"`
	HairColor   string `json:"hair_color"`
	EyeColor    string `json:"eye_color"`
	Face        string `json:"face"`
	Outfit      string `json:"outfit"`
	OutfitColor string `json:"outfit_color"`
	// FixedLook keeps her in this outfit and colour every day. Without it
	// she picks a daily look (DailyLook) and can change when asked in chat.
	FixedLook bool   `json:"fixed_look,omitempty"`
	Style     string `json:"style"`
	// Bangs is the fringe style; empty means the default (side_part).
	Bangs      string `json:"bangs,omitempty"`
	BeautyMark bool   `json:"beauty_mark"`
	// Adult options, for age-verified users only (see Restricted). Empty
	// Bust and Figure mean the default build.
	Bust     string `json:"bust,omitempty"`
	Figure   string `json:"figure,omitempty"`
	FullBody bool   `json:"full_body,omitempty"`
	// SurpriseLooks lets her pick adult looks by herself: lingerie on some
	// days, a towel after her morning shower, a bedsheet while asleep.
	SurpriseLooks bool `json:"surprise_looks,omitempty"`
	// ModelURL is the integration point for a real character asset (GLB).
	// When set, the frontend loads it instead of the procedural avatar.
	ModelURL string `json:"model_url,omitempty"`
}

// Traits are 0-100 sliders. 0 is the first word, 100 the second.
type Traits struct {
	ShyConfident            int `json:"shy_confident"`
	IntrovertedExtroverted  int `json:"introverted_extroverted"`
	SeriousPlayful          int `json:"serious_playful"`
	CalmEnergetic           int `json:"calm_energetic"`
	RomanticCasual          int `json:"romantic_casual"`
	AffectionateIndependent int `json:"affectionate_independent"`
	HumorousReserved        int `json:"humorous_reserved"`
}

// Personality is the structured personality consumed by the prompt builder.
type Personality struct {
	Traits             Traits   `json:"traits"`
	CommunicationStyle string   `json:"communication_style"`
	FavouriteTopics    []string `json:"favourite_topics"`
	Language           string   `json:"language"`
	PetName            string   `json:"pet_name"`
	Boundaries         []string `json:"boundaries"`
	BoundariesNote     string   `json:"boundaries_note"`
	CustomDescription  string   `json:"custom_description"`
}

// Relationship holds the relationship style.
type Relationship struct {
	Mode          string `json:"mode"`
	ChatFrequency string `json:"chat_frequency"`
}

// Companion is a user's companion.
type Companion struct {
	ID           string       `json:"id"`
	UserID       string       `json:"-"`
	Name         string       `json:"name"`
	Age          int          `json:"age"`
	Biography    string       `json:"biography"`
	Nationality  string       `json:"nationality"`
	Occupation   string       `json:"occupation"`
	Interests    []string     `json:"interests"`
	Personality  Personality  `json:"personality"`
	Appearance   Appearance   `json:"appearance"`
	Relationship Relationship `json:"relationship"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// Allowed enum values.
var (
	Hairstyles = []string{"long_straight", "long_wavy", "bob", "ponytail", "bun", "pixie", "curly"}
	Faces      = []string{"soft", "oval", "heart", "angular"}
	Outfits    = []string{"open_shirt", "tee", "hoodie", "dress", "blazer", "sweater", "tank", "coat", "suit", "saree", "nightdress", "bikini", "bralette", "babydoll", "bodysuit"}
	Busts      = []string{"", "small", "medium", "large"}
	Figures    = []string{"", "slim", "curvy"}
	// AdultOutfits need age verification.
	AdultOutfits   = []string{"nightdress", "bikini", "bralette", "babydoll", "bodysuit"}
	Styles         = []string{"natural", "elegant", "sporty", "artsy"}
	BangsStyles    = []string{"", "side_part", "curtain", "blunt"}
	CommStyles     = []string{"texting", "warm", "witty", "poetic"}
	Languages      = []string{"english", "hinglish", "mirror", "spanish", "french", "german", "portuguese", "italian", "hindi", "japanese", "korean", "indonesian", "arabic"}
	BoundaryValues = []string{"no_jealousy", "no_swearing", "avoid_politics", "avoid_religion", "keep_it_light", "no_pet_names"}
	Modes          = []string{"friendly", "romantic", "playful"}
	Frequencies    = []string{"relaxed", "regular", "frequent"}
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// DefaultAppearance is used for fields left empty.
func DefaultAppearance() Appearance {
	return Appearance{SkinTone: "#f6d5c3", Hairstyle: "long_wavy", HairColor: "#1a1416", EyeColor: "#4f6f9a",
		Face: "oval", Outfit: "open_shirt", OutfitColor: "#8fb3e0", Style: "elegant", Bangs: "side_part", BeautyMark: true}
}

func checkText(v httpx.Validation, field, s string, max int, required bool) {
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	switch {
	case required && n == 0:
		v.Add(field, "This field is required.")
	case n > max:
		v.Add(field, "Too long.")
	case safety.MinorCoded(s):
		v.Add(field, "Companions must be adults. Remove anything that describes her as under 18.")
	}
}

func checkList(v httpx.Validation, field string, items []string, maxItems, maxLen int) {
	if len(items) > maxItems {
		v.Add(field, "Too many items.")
		return
	}
	for _, it := range items {
		checkText(v, field, it, maxLen, true)
	}
}

func checkEnum(v httpx.Validation, field, val string, allowed []string) {
	if !slices.Contains(allowed, val) {
		v.Add(field, "Choose one of the options.")
	}
}

// Restricted lists the appearance fields that use an adult option.
func (a Appearance) Restricted() []string {
	var out []string
	if a.Bust != "" {
		out = append(out, "appearance.bust")
	}
	if a.Figure != "" {
		out = append(out, "appearance.figure")
	}
	if slices.Contains(AdultOutfits, a.Outfit) {
		out = append(out, "appearance.outfit")
	}
	if a.FullBody {
		out = append(out, "appearance.full_body")
	}
	if a.SurpriseLooks {
		out = append(out, "appearance.surprise_looks")
	}
	return out
}

// Validate checks the appearance. ageVerified unlocks the adult options.
func (a Appearance) Validate(v httpx.Validation, ageVerified bool) {
	for f, c := range map[string]string{"appearance.skin_tone": a.SkinTone, "appearance.hair_color": a.HairColor,
		"appearance.eye_color": a.EyeColor, "appearance.outfit_color": a.OutfitColor} {
		if !hexColor.MatchString(c) {
			v.Add(f, "Use a #rrggbb colour.")
		}
	}
	checkEnum(v, "appearance.hairstyle", a.Hairstyle, Hairstyles)
	checkEnum(v, "appearance.face", a.Face, Faces)
	checkEnum(v, "appearance.outfit", a.Outfit, Outfits)
	checkEnum(v, "appearance.style", a.Style, Styles)
	checkEnum(v, "appearance.bangs", a.Bangs, BangsStyles)
	checkEnum(v, "appearance.bust", a.Bust, Busts)
	checkEnum(v, "appearance.figure", a.Figure, Figures)
	if !ageVerified {
		for _, f := range a.Restricted() {
			v.Add(f, "Available after 18+ age verification.")
		}
	}
	if a.ModelURL != "" && !strings.HasPrefix(a.ModelURL, "https://") && !strings.HasPrefix(a.ModelURL, "/models/") {
		v.Add("appearance.model_url", "Use an https:// URL or a /models/ path.")
	}
}

// Validate checks the personality.
func (p *Personality) Validate(v httpx.Validation) {
	t := p.Traits
	for f, n := range map[string]int{"shy_confident": t.ShyConfident, "introverted_extroverted": t.IntrovertedExtroverted,
		"serious_playful": t.SeriousPlayful, "calm_energetic": t.CalmEnergetic, "romantic_casual": t.RomanticCasual,
		"affectionate_independent": t.AffectionateIndependent, "humorous_reserved": t.HumorousReserved} {
		if n < 0 || n > 100 {
			v.Add("personality.traits."+f, "Must be between 0 and 100.")
		}
	}
	checkEnum(v, "personality.communication_style", p.CommunicationStyle, CommStyles)
	checkEnum(v, "personality.language", p.Language, Languages)
	checkList(v, "personality.favourite_topics", p.FavouriteTopics, 10, 40)
	for _, b := range p.Boundaries {
		checkEnum(v, "personality.boundaries", b, BoundaryValues)
	}
	checkText(v, "personality.pet_name", p.PetName, 20, false)
	checkText(v, "personality.boundaries_note", p.BoundariesNote, 300, false)
	checkText(v, "personality.custom_description", p.CustomDescription, 600, false)
	if p.FavouriteTopics == nil {
		p.FavouriteTopics = []string{}
	}
	if p.Boundaries == nil {
		p.Boundaries = []string{}
	}
}

// Validate checks the relationship settings.
func (r Relationship) Validate(v httpx.Validation) {
	checkEnum(v, "relationship.mode", r.Mode, Modes)
	checkEnum(v, "relationship.chat_frequency", r.ChatFrequency, Frequencies)
}

// Identity is the editable identity block.
type Identity struct {
	Name        string   `json:"name"`
	Age         int      `json:"age"`
	Biography   string   `json:"biography"`
	Nationality string   `json:"nationality"`
	Occupation  string   `json:"occupation"`
	Interests   []string `json:"interests"`
}

// Validate checks the identity.
func (i *Identity) Validate(v httpx.Validation) {
	i.Name = strings.TrimSpace(i.Name)
	checkText(v, "name", i.Name, 40, true)
	if i.Age < 18 || i.Age > 120 {
		v.Add("age", "Your companion must be at least 18.")
	}
	checkText(v, "biography", i.Biography, 1000, false)
	checkText(v, "nationality", i.Nationality, 60, false)
	checkText(v, "occupation", i.Occupation, 80, false)
	checkList(v, "interests", i.Interests, 12, 40)
	if i.Interests == nil {
		i.Interests = []string{}
	}
}

// Store reads and writes companions.
type Store struct{ DB *pgxpool.Pool }

const selectCols = `id, user_id, name, age, biography, nationality, occupation, interests,
	personality_config, appearance_config, relationship_preferences, created_at, updated_at`

func scan(row pgx.Row) (*Companion, error) {
	var c Companion
	var pers, app, rel []byte
	err := row.Scan(&c.ID, &c.UserID, &c.Name, &c.Age, &c.Biography, &c.Nationality, &c.Occupation, &c.Interests,
		&pers, &app, &rel, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(pers, &c.Personality); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(app, &c.Appearance); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rel, &c.Relationship); err != nil {
		return nil, err
	}
	return &c, nil
}

// ErrNoCompanion is returned when the user has not created a companion.
var ErrNoCompanion = httpx.Errorf(http.StatusNotFound, "no_companion", "You have not created a companion yet.")

// ErrExists is returned on a second create.
var ErrExists = httpx.Errorf(http.StatusConflict, "companion_exists", "You already have a companion. Edit her instead of creating a new one.")

// Get returns the user's companion.
func (s *Store) Get(ctx context.Context, userID string) (*Companion, error) {
	c, err := scan(s.DB.QueryRow(ctx, `SELECT `+selectCols+` FROM companions WHERE user_id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoCompanion
	}
	return c, err
}

// Exists reports whether the user has a companion.
func (s *Store) Exists(ctx context.Context, userID string) (bool, error) {
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM companions WHERE user_id = $1)`, userID).Scan(&ok)
	return ok, err
}

// CreateInput is the full wizard payload.
type CreateInput struct {
	Identity
	Personality  Personality  `json:"personality"`
	Appearance   Appearance   `json:"appearance"`
	Relationship Relationship `json:"relationship"`
	// DailyRhythm is the optional "How should she spend her day?" step.
	DailyRhythm rhythm.Preset `json:"daily_rhythm"`
}

// Create inserts the companion and its one permanent conversation in a
// single transaction. A second call fails with ErrExists because
// companions.user_id is UNIQUE.
func (s *Store) Create(ctx context.Context, userID string, ageVerified bool, in CreateInput) (*Companion, error) {
	v := httpx.Validation{}
	in.Identity.Validate(v)
	in.Personality.Validate(v)
	in.Appearance.Validate(v, ageVerified)
	in.Relationship.Validate(v)
	in.DailyRhythm.Validate(v)
	if err := v.Err(); err != nil {
		return nil, err
	}
	pers, _ := json.Marshal(in.Personality)
	app, _ := json.Marshal(in.Appearance)
	rel, _ := json.Marshal(in.Relationship)
	var c *Companion
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var err error
		c, err = scan(tx.QueryRow(ctx, `INSERT INTO companions (user_id, name, age, biography, nationality, occupation, interests,
			personality_config, appearance_config, relationship_preferences)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING `+selectCols,
			userID, in.Name, in.Age, strings.TrimSpace(in.Biography), strings.TrimSpace(in.Nationality),
			strings.TrimSpace(in.Occupation), in.Interests, pers, app, rel))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conversations (user_id, companion_id) VALUES ($1, $2)`, userID, c.ID); err != nil {
			return err
		}
		return rhythm.ApplyPreset(ctx, tx, userID, in.DailyRhythm)
	})
	if database.IsUniqueViolation(err, "") {
		return nil, ErrExists
	}
	return c, err
}

// UpdateIdentity replaces the identity fields.
func (s *Store) UpdateIdentity(ctx context.Context, userID string, in Identity) (*Companion, error) {
	v := httpx.Validation{}
	in.Validate(v)
	if err := v.Err(); err != nil {
		return nil, err
	}
	c, err := scan(s.DB.QueryRow(ctx, `UPDATE companions SET name = $2, age = $3, biography = $4, nationality = $5,
		occupation = $6, interests = $7, updated_at = now() WHERE user_id = $1 RETURNING `+selectCols,
		userID, in.Name, in.Age, strings.TrimSpace(in.Biography), strings.TrimSpace(in.Nationality),
		strings.TrimSpace(in.Occupation), in.Interests))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoCompanion
	}
	return c, err
}

// updateJSON replaces one jsonb column. column is a fixed identifier from
// this package, never user input.
func (s *Store) updateJSON(ctx context.Context, userID, column string, val any) (*Companion, error) {
	b, err := json.Marshal(val)
	if err != nil {
		return nil, err
	}
	c, err := scan(s.DB.QueryRow(ctx, `UPDATE companions SET `+column+` = $2, updated_at = now()
		WHERE user_id = $1 RETURNING `+selectCols, userID, b))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoCompanion
	}
	return c, err
}

// UpdateAppearance replaces the appearance.
func (s *Store) UpdateAppearance(ctx context.Context, userID string, ageVerified bool, a Appearance) (*Companion, error) {
	v := httpx.Validation{}
	a.Validate(v, ageVerified)
	if err := v.Err(); err != nil {
		return nil, err
	}
	return s.updateJSON(ctx, userID, "appearance_config", a)
}

// UpdatePersonality replaces the personality.
func (s *Store) UpdatePersonality(ctx context.Context, userID string, p Personality) (*Companion, error) {
	v := httpx.Validation{}
	p.Validate(v)
	if err := v.Err(); err != nil {
		return nil, err
	}
	return s.updateJSON(ctx, userID, "personality_config", p)
}

// UpdateRelationship replaces the relationship settings.
func (s *Store) UpdateRelationship(ctx context.Context, userID string, r Relationship) (*Companion, error) {
	v := httpx.Validation{}
	r.Validate(v)
	if err := v.Err(); err != nil {
		return nil, err
	}
	return s.updateJSON(ctx, userID, "relationship_preferences", r)
}
