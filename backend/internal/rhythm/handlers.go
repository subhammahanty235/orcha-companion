package rhythm

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/subhammahanty235/orcha-companion/backend/internal/auth"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Handlers exposes /api/companion/availability and /api/companion/daily-rhythm.
type Handlers struct {
	DB *pgxpool.Pool
	// AI reports the chat model's status (configured, online), sent with
	// her availability so the app can show her offline when it is down.
	AI func() map[string]any
}

func (h *Handlers) load(w http.ResponseWriter, r *http.Request) (Config, string, bool) {
	uid := auth.UserFrom(r.Context()).ID
	c, err := Load(r.Context(), h.DB, uid)
	if err != nil {
		httpx.WriteErr(w, r, err)
		return c, uid, false
	}
	return c, uid, true
}

// AvailabilityView is GET /api/companion/availability.
type AvailabilityView struct {
	Status
	Adaptive    bool       `json:"adaptive"`
	PausedUntil *time.Time `json:"paused_until"`
	// QuietNow and SuppressNotifications let the browser decide whether to
	// show a notification for a message; they never change her state.
	QuietNow              bool `json:"quiet_now"`
	SuppressNotifications bool `json:"suppress_notifications"`
}

func availabilityOf(c Config, uid string, now time.Time) AvailabilityView {
	st := Current(c.Settings, uid, now, c.LastActive)
	v := AvailabilityView{Status: st, Adaptive: c.Adaptive, QuietNow: QuietAt(c.Settings, now),
		SuppressNotifications: c.SuppressNotifications}
	if c.PausedUntil != nil && now.Before(*c.PausedUntil) {
		v.PausedUntil = c.PausedUntil
	}
	return v
}

// Availability handles GET /api/companion/availability.
func (h *Handlers) Availability(w http.ResponseWriter, r *http.Request) {
	c, uid, ok := h.load(w, r)
	if !ok {
		return
	}
	out := map[string]any{"availability": availabilityOf(c, uid, time.Now())}
	if h.AI != nil {
		out["ai"] = h.AI()
	}
	httpx.JSON(w, http.StatusOK, out)
}

// UpdateAvailability handles PATCH /api/companion/availability/preferences:
//
//	{"state": "available"} bring her back now (until her next routine change)
//	{"state": "sleeping"}  let her rest until her wake-up time
//	{"state": "away"}      let her take a short break
//	{"state": ""}          clear a hand-set state
//	{"paused": true}       pause adaptive behaviour until tomorrow morning
//	{"paused": false}      resume it
func (h *Handlers) UpdateAvailability(w http.ResponseWriter, r *http.Request) {
	var in struct {
		State  *string `json:"state"`
		Paused *bool   `json:"paused"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	c, uid, ok := h.load(w, r)
	if !ok {
		return
	}
	ctx, now := r.Context(), time.Now()
	if in.State != nil {
		var until *time.Time
		var state State
		switch State(*in.State) {
		case "":
		case Available:
			state = Available
			// Until her routine would next change, at most 12 hours.
			c.OverrideState = ""
			t := now.Add(2 * time.Hour)
			if st := Current(c.Settings, uid, now, c.LastActive); st.Until != nil {
				t = *st.Until
			}
			if limit := now.Add(12 * time.Hour); t.After(limit) {
				t = limit
			}
			until = &t
		case Away:
			state = Away
			t := now.Add(30 * time.Minute)
			until = &t
		case Sleeping:
			state = Sleeping
			t := NextWake(c.Settings, now)
			until = &t
		default:
			httpx.WriteErr(w, r, httpx.Errorf(http.StatusUnprocessableEntity, "invalid_state", "Choose available, away or sleeping."))
			return
		}
		if err := SetOverride(ctx, h.DB, uid, state, until); err != nil {
			httpx.WriteErr(w, r, err)
			return
		}
	}
	if in.Paused != nil {
		var until *time.Time
		if *in.Paused {
			t := NextWake(c.Settings, now)
			until = &t
		}
		if err := SetPaused(ctx, h.DB, uid, until); err != nil {
			httpx.WriteErr(w, r, err)
			return
		}
	}
	h.Availability(w, r)
}

// Get handles GET /api/companion/daily-rhythm.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	c, _, ok := h.load(w, r)
	if !ok {
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"daily_rhythm": ViewOf(c)})
}

// Update handles PATCH /api/companion/daily-rhythm.
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	var p Patch
	if err := httpx.Decode(r, &p); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	c, uid, ok := h.load(w, r)
	if !ok {
		return
	}
	if err := p.Apply(&c); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	if err := Save(r.Context(), h.DB, uid, c); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"daily_rhythm": ViewOf(c)})
}

// ResetLearning handles POST /api/companion/daily-rhythm/reset-learning.
func (h *Handlers) ResetLearning(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserFrom(r.Context()).ID
	if err := ResetLearning(r.Context(), h.DB, uid); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Get(w, r)
}

// ClearActivity handles DELETE /api/companion/daily-rhythm/activity.
func (h *Handlers) ClearActivity(w http.ResponseWriter, r *http.Request) {
	uid := auth.UserFrom(r.Context()).ID
	if err := ClearActivity(r.Context(), h.DB, uid); err != nil {
		httpx.WriteErr(w, r, err)
		return
	}
	h.Get(w, r)
}

// PreviewItem is one moment of the preview timeline.
type PreviewItem struct {
	Time    string `json:"time"` // "HH:MM" in the user's time zone
	State   State  `json:"state"`
	Kind    string `json:"kind"` // day, break, back, wind_down, sleep
	Example string `json:"example"`
}

// Examples of how she might sound at each moment, by language. They are
// illustrations for the preview only; real messages are written by the
// model in her own voice and context.
var examples = map[string]map[string][]string{
	"english": {
		"day":       {"Good morning! Did you sleep okay? ☀️"},
		"break":     {"Taking a quick break, talk in a bit? ❤️", "Give me a few minutes, I'll be right back."},
		"back":      {"I'm back! Where were we? 😄", "Okay, I'm here again. Tell me everything."},
		"wind_down": {"It's getting late… want to slow down a little?"},
		"sleep":     {"Goodnight ❤️ Talk tomorrow."},
	},
	"hinglish": {
		"day":       {"Good morning! Uth gaye ya abhi bhi sleepy ho? 😄"},
		"break":     {"Yaar, thodi der ke liye break leti hoon. Phir aake baat karti hoon ❤️", "Bas 10 min, abhi aayi!"},
		"back":      {"I'm back! Kahan the hum? 😄", "Aa gayi! Batao kya chal raha hai?"},
		"wind_down": {"Aaj kaafi late ho gaya. Chalo thoda relax karte hain?"},
		"sleep":     {"Goodnight ❤️ Kal phir baatein karenge."},
	},
}

// Preview handles GET /api/companion/daily-rhythm/preview: an example day
// with her current settings. It uses a different seed than the real
// routine, so it shows the shape of her day, not tomorrow's actual times.
func (h *Handlers) Preview(w http.ResponseWriter, r *http.Request) {
	c, uid, ok := h.load(w, r)
	if !ok {
		return
	}
	var lang string
	_ = h.DB.QueryRow(r.Context(), `SELECT COALESCE(personality_config->>'language', 'english') FROM companions WHERE user_id = $1`, uid).Scan(&lang)
	ex := examples["english"]
	if lang == "hinglish" || lang == "mirror" {
		ex = examples["hinglish"]
	}
	s := c.Settings
	s.Adaptive = true
	loc := s.Location()
	now := time.Now().In(loc)
	day := Day(s, uid+"|preview", time.Date(now.Year(), now.Month(), now.Day()+1, 12, 0, 0, 0, loc))
	used := map[string]int{}
	example := func(kind string) string {
		list := ex[kind]
		e := list[used[kind]%len(list)]
		used[kind]++
		return e
	}
	var items []PreviewItem
	for i, g := range day {
		item := PreviewItem{Time: g.Start.In(loc).Format("15:04"), State: g.State, Kind: g.Kind}
		switch {
		case g.Kind == KindDay && i == 0:
			item.Example = example("day")
		case g.Kind == KindDay:
			item.Kind, item.Example = "back", example("back")
		case g.Kind == KindBreak:
			item.Example = example("break")
		default:
			item.Example = example(g.Kind)
		}
		items = append(items, item)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"preview": map[string]any{"adaptive": c.Adaptive, "items": items}})
}
