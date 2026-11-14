package rhythm

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/subhammahanty235/orcha-companion/backend/internal/database"
	"github.com/subhammahanty235/orcha-companion/backend/internal/httpx"
)

// Proactive message kinds the user can turn on and off.
var ProactiveKinds = []string{"morning", "birthday", "follow_up", "check_in", "memory"}

// DailyMax is the most proactive messages per day at a frequency.
func DailyMax(freq string) int {
	switch freq {
	case "frequent":
		return 3
	case "balanced":
		return 2
	}
	return 1
}

// Config is a user's stored rhythm and proactive settings.
type Config struct {
	Settings
	ProactiveEnabled      bool
	ProactiveFrequency    string
	ProactiveKindsOn      []string
	SuppressNotifications bool
	LastActive            *time.Time
	LastState             State
}

// KindOn reports whether a proactive kind is enabled.
func (c Config) KindOn(kind string) bool { return slices.Contains(c.ProactiveKindsOn, kind) }

const configCols = `adaptive_enabled, wake_minute, sleep_minute, night_routine, breaks_enabled, break_frequency, timezone,
	quiet_start_hour, quiet_end_hour, paused_until, COALESCE(override_state, ''), override_until, COALESCE(override_kind, ''), activity_hours,
	proactive_enabled, proactive_frequency, proactive_kinds, quiet_suppress_notifications, last_active_at, last_state`

// Load reads a user's config.
func Load(ctx context.Context, db database.DB, userID string) (Config, error) {
	var c Config
	var override string
	var wake, sleep int16
	var last string
	err := db.QueryRow(ctx, `SELECT `+configCols+` FROM user_rhythm WHERE user_id = $1`, userID).Scan(
		&c.Adaptive, &wake, &sleep, &c.NightRoutine, &c.Breaks, &c.BreakFrequency, &c.Timezone,
		&c.QuietStart, &c.QuietEnd, &c.PausedUntil, &override, &c.OverrideUntil, &c.OverrideKind, &c.ActivityHours,
		&c.ProactiveEnabled, &c.ProactiveFrequency, &c.ProactiveKindsOn, &c.SuppressNotifications, &c.LastActive, &last)
	c.WakeMinute, c.SleepMinute = int(wake), int(sleep)
	c.OverrideState, c.LastState = State(override), State(last)
	return c, err
}

// ---------------------------------------------------------------- API shape

// Routine is the "Daily routine" section.
type Routine struct {
	WakeTime       string `json:"wake_time"` // "HH:MM"
	SleepTime      string `json:"sleep_time"`
	NightRoutine   bool   `json:"night_routine"`
	Breaks         bool   `json:"breaks"`
	BreakFrequency string `json:"break_frequency"`
}

// Proactive is the "Proactive messages" section.
type Proactive struct {
	Enabled   bool            `json:"enabled"`
	Frequency string          `json:"frequency"`
	DailyMax  int             `json:"daily_max"` // read-only, follows frequency
	Kinds     map[string]bool `json:"kinds"`
}

// Quiet is the "Quiet hours" section.
type Quiet struct {
	StartHour             int    `json:"start_hour"`
	EndHour               int    `json:"end_hour"`
	Timezone              string `json:"timezone"`
	SuppressNotifications bool   `json:"suppress_notifications"`
}

// Learned summarises the learned routine (read-only).
type Learned struct {
	HasData bool `json:"has_data"`
	// UsualHours are the local hours the user chats most, busiest first.
	UsualHours []int `json:"usual_hours"`
}

// View is GET /api/companion/daily-rhythm.
type View struct {
	Adaptive    bool       `json:"adaptive"`
	Routine     Routine    `json:"routine"`
	Proactive   Proactive  `json:"proactive"`
	QuietHours  Quiet      `json:"quiet_hours"`
	PausedUntil *time.Time `json:"paused_until"`
	Learned     Learned    `json:"learned"`
}

// Patch is PATCH /api/companion/daily-rhythm. Sections left out are kept.
type Patch struct {
	Adaptive   *bool      `json:"adaptive"`
	Routine    *Routine   `json:"routine"`
	Proactive  *Proactive `json:"proactive"`
	QuietHours *Quiet     `json:"quiet_hours"`
}

func clock(min int) string { return fmt.Sprintf("%02d:%02d", min/60, min%60) }

func parseClock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// ViewOf turns a config into the API shape.
func ViewOf(c Config) View {
	kinds := map[string]bool{}
	for _, k := range ProactiveKinds {
		kinds[k] = c.KindOn(k)
	}
	var learned Learned
	var total int32
	for _, n := range c.ActivityHours {
		total += n
	}
	if total >= 20 {
		learned.HasData = true
		hours := make([]int, 24)
		for i := range hours {
			hours[i] = i
		}
		slices.SortStableFunc(hours, func(a, b int) int { return int(c.ActivityHours[b] - c.ActivityHours[a]) })
		for _, h := range hours[:3] {
			if c.ActivityHours[h] > 0 {
				learned.UsualHours = append(learned.UsualHours, h)
			}
		}
	}
	return View{
		Adaptive: c.Adaptive,
		Routine: Routine{WakeTime: clock(c.WakeMinute), SleepTime: clock(c.SleepMinute), NightRoutine: c.NightRoutine,
			Breaks: c.Breaks, BreakFrequency: c.BreakFrequency},
		Proactive: Proactive{Enabled: c.ProactiveEnabled, Frequency: c.ProactiveFrequency,
			DailyMax: DailyMax(c.ProactiveFrequency), Kinds: kinds},
		QuietHours: Quiet{StartHour: c.QuietStart, EndHour: c.QuietEnd, Timezone: c.Timezone,
			SuppressNotifications: c.SuppressNotifications},
		PausedUntil: c.PausedUntil,
		Learned:     learned,
	}
}

// Apply validates p and writes it onto c.
func (p Patch) Apply(c *Config) error {
	v := httpx.Validation{}
	if p.Adaptive != nil {
		c.Adaptive = *p.Adaptive
	}
	if r := p.Routine; r != nil {
		wake, ok1 := parseClock(r.WakeTime)
		sleep, ok2 := parseClock(r.SleepTime)
		switch {
		case !ok1:
			v.Add("routine.wake_time", "Choose a wake-up time.")
		case !ok2:
			v.Add("routine.sleep_time", "Choose a sleep time.")
		case AwakeMinutes(wake, sleep) < 6*60 || AwakeMinutes(wake, sleep) > 20*60:
			v.Add("routine.sleep_time", "Leave at least 6 hours awake and 4 hours of sleep.")
		}
		if !slices.Contains([]string{"less", "balanced", "more"}, r.BreakFrequency) {
			v.Add("routine.break_frequency", "Choose how often she takes breaks.")
		}
		c.WakeMinute, c.SleepMinute = wake, sleep
		c.NightRoutine, c.Breaks, c.BreakFrequency = r.NightRoutine, r.Breaks, r.BreakFrequency
	}
	if pr := p.Proactive; pr != nil {
		if !slices.Contains([]string{"minimal", "balanced", "frequent"}, pr.Frequency) {
			v.Add("proactive.frequency", "Choose how often she may message first.")
		}
		var on []string
		for k, enabled := range pr.Kinds {
			if !slices.Contains(ProactiveKinds, k) {
				v.Add("proactive.kinds", "Unknown message type "+k+".")
			} else if enabled {
				on = append(on, k)
			}
		}
		slices.Sort(on)
		c.ProactiveEnabled, c.ProactiveFrequency, c.ProactiveKindsOn = pr.Enabled, pr.Frequency, on
		if on == nil {
			c.ProactiveKindsOn = []string{}
		}
	}
	if q := p.QuietHours; q != nil {
		if q.StartHour < 0 || q.StartHour > 23 || q.EndHour < 0 || q.EndHour > 23 {
			v.Add("quiet_hours.start_hour", "Choose hours between 0 and 23.")
		}
		if _, err := time.LoadLocation(q.Timezone); err != nil || q.Timezone == "" {
			v.Add("quiet_hours.timezone", "Choose a valid time zone.")
		}
		c.QuietStart, c.QuietEnd, c.Timezone, c.SuppressNotifications = q.StartHour, q.EndHour, q.Timezone, q.SuppressNotifications
	}
	return v.Err()
}

// Save writes the editable settings.
func Save(ctx context.Context, db database.DB, userID string, c Config) error {
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET adaptive_enabled = $2, wake_minute = $3, sleep_minute = $4,
			night_routine = $5, breaks_enabled = $6, break_frequency = $7, timezone = $8, quiet_start_hour = $9,
			quiet_end_hour = $10, proactive_enabled = $11, proactive_frequency = $12, proactive_kinds = $13,
			quiet_suppress_notifications = $14, updated_at = now()
		WHERE user_id = $1`,
		userID, c.Adaptive, c.WakeMinute, c.SleepMinute, c.NightRoutine, c.Breaks, c.BreakFrequency, c.Timezone,
		c.QuietStart, c.QuietEnd, c.ProactiveEnabled, c.ProactiveFrequency, c.ProactiveKindsOn, c.SuppressNotifications)
	if err == nil && !c.ProactiveEnabled {
		// Turning proactive messages off cancels anything already scheduled.
		_, err = db.Exec(ctx, `UPDATE proactive_messages SET status = 'skipped', reason = 'disabled by user'
			WHERE user_id = $1 AND status = 'scheduled'`, userID)
	}
	return err
}

// Preset is the onboarding choice.
type Preset struct {
	// Style is natural, balanced or always ("Always around"). Empty keeps
	// the defaults (always around).
	Style            string `json:"style"`
	ProactiveEnabled bool   `json:"proactive_enabled"`
}

// Validate checks the preset.
func (p Preset) Validate(v httpx.Validation) {
	if !slices.Contains([]string{"", "natural", "balanced", "always"}, p.Style) {
		v.Add("daily_rhythm.style", "Choose how she spends her day.")
	}
}

// ApplyPreset stores an onboarding preset.
func ApplyPreset(ctx context.Context, db database.DB, userID string, p Preset) error {
	adaptive, breaks, freq := false, true, "balanced"
	switch p.Style {
	case "natural":
		adaptive = true
	case "balanced":
		// A gentle routine that rarely interrupts: one short break a day.
		adaptive, freq = true, "less"
	}
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET adaptive_enabled = $2, breaks_enabled = $3, break_frequency = $4,
		proactive_enabled = $5, updated_at = now() WHERE user_id = $1`, userID, adaptive, breaks, freq, p.ProactiveEnabled)
	return err
}

// RecordActivity notes that the user wrote now: it updates last_active_at
// and the learned activity per local hour.
func RecordActivity(ctx context.Context, db database.DB, userID string) error {
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET last_active_at = now(),
			activity_hours[extract(hour FROM now() AT TIME ZONE timezone)::int + 1] =
				activity_hours[extract(hour FROM now() AT TIME ZONE timezone)::int + 1] + 1
		WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	// Halve now and then, so the routine follows recent habits.
	_, err = db.Exec(ctx, `UPDATE user_rhythm SET activity_hours =
			(SELECT array_agg(x / 2 ORDER BY i) FROM unnest(activity_hours) WITH ORDINALITY u(x, i))
		WHERE user_id = $1 AND (SELECT sum(x) FROM unnest(activity_hours) x) > 600`, userID)
	return err
}

// ResetLearning forgets the learned routine.
func ResetLearning(ctx context.Context, db database.DB, userID string) error {
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET activity_hours = array_fill(0, ARRAY[24]) WHERE user_id = $1`, userID)
	return err
}

// ClearActivity deletes behavioural data: the learned routine, the history
// of her state changes and when the user was last active.
func ClearActivity(ctx context.Context, db database.DB, userID string) error {
	if _, err := db.Exec(ctx, `UPDATE user_rhythm SET activity_hours = array_fill(0, ARRAY[24]), last_active_at = NULL
		WHERE user_id = $1`, userID); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM availability_events WHERE user_id = $1`, userID)
	return err
}

// SetOverride sets or clears a hand-set state.
func SetOverride(ctx context.Context, db database.DB, userID string, state State, until *time.Time) error {
	var st *string
	if state != "" {
		s := string(state)
		st = &s
	}
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET override_state = $2, override_until = $3, override_kind = NULL WHERE user_id = $1`, userID, st, until)
	return err
}

// SetAppOverride sets a state the app chose, with the reason shown as her
// status kind (e.g. KindChanging).
func SetAppOverride(ctx context.Context, db database.DB, userID string, state State, until time.Time, kind string) error {
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET override_state = $2, override_until = $3, override_kind = $4 WHERE user_id = $1`,
		userID, string(state), until, kind)
	return err
}

// EndAppOverride ends an app-set state of this kind (if it is still the one
// in place) and records her resulting state as already announced, so the
// availability worker does not also send a "back" message.
func EndAppOverride(ctx context.Context, db database.DB, userID, kind string, now time.Time) error {
	c, err := Load(ctx, db, userID)
	if err != nil {
		return err
	}
	if c.OverrideKind != kind {
		return nil
	}
	c.OverrideState, c.OverrideUntil, c.OverrideKind = "", nil, ""
	st := Current(c.Settings, userID, now, c.LastActive)
	_, err = db.Exec(ctx, `UPDATE user_rhythm SET override_state = NULL, override_until = NULL, override_kind = NULL,
		last_state = $3, last_state_at = $4 WHERE user_id = $1 AND override_kind = $2`, userID, kind, st.State, now)
	return err
}

// SetPaused pauses adaptive behaviour until a time, or resumes it (nil).
func SetPaused(ctx context.Context, db database.DB, userID string, until *time.Time) error {
	_, err := db.Exec(ctx, `UPDATE user_rhythm SET paused_until = $2 WHERE user_id = $1`, userID, until)
	return err
}
