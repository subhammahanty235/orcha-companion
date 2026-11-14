// Package rhythm simulates the companion's daily rhythm: when she is
// available, on a short break, winding down or asleep. Everything here is
// fictional companion behaviour; it never blocks the user from writing.
//
// The day plan is a pure function of the user's settings, a seed (the user
// id) and the date, so every instance computes the same plan without storing
// it, and a preview shows exactly what the real routine does.
package rhythm

import (
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"
)

// State is her simulated availability.
type State string

// States.
const (
	Available State = "available"
	Busy      State = "busy"
	Away      State = "away"
	Resting   State = "resting"
	Sleeping  State = "sleeping"
)

// Segment kinds.
const (
	KindDay      = "day"
	KindBreak    = "break"
	KindWindDown = "wind_down"
	KindSleep    = "sleep"
)

// Why she is in her current state.
const (
	ReasonAlways   = "always"   // adaptive availability is off
	ReasonOverride = "override" // the user set it by hand
	ReasonPaused   = "paused"   // adaptive behaviour paused by the user
	ReasonRoutine  = "routine"  // her daily routine
	ReasonChatting = "chatting" // routine bent because the user is talking to her
)

// WindDown is how long she winds down before sleeping.
const WindDown = 30 * time.Minute

// ChatWindow: a user who wrote this recently is "in a conversation"; she
// does not start a break, and stays up (resting) instead of sleeping.
const ChatWindow = 15 * time.Minute

// Settings is everything the routine depends on.
type Settings struct {
	Adaptive       bool
	WakeMinute     int // minutes after local midnight
	SleepMinute    int
	NightRoutine   bool
	Breaks         bool
	BreakFrequency string // less | balanced | more
	Timezone       string
	QuietStart     int // hours
	QuietEnd       int
	PausedUntil    *time.Time
	OverrideState  State
	OverrideUntil  *time.Time
	// OverrideKind says why the app set a state ("changing"); empty when the user set it.
	OverrideKind string
	// ActivityHours counts the user's messages per local hour (learned).
	ActivityHours []int32
}

// Location is the user's time zone.
func (s Settings) Location() *time.Location {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// Segment is one stretch of her day.
type Segment struct {
	State State     `json:"state"`
	Kind  string    `json:"kind"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func at(loc *time.Location, y int, m time.Month, d, minute int) time.Time {
	return time.Date(y, m, d, minute/60, minute%60, 0, 0, loc)
}

// dayBounds returns the waking day containing t: from the most recent
// wake-up to the next one, and when she goes to sleep within it.
func dayBounds(s Settings, t time.Time) (start, sleepAt, end time.Time) {
	loc := s.Location()
	lt := t.In(loc)
	y, m, d := lt.Date()
	start = at(loc, y, m, d, s.WakeMinute)
	if lt.Before(start) {
		start = at(loc, y, m, d-1, s.WakeMinute)
	}
	sy, sm, sd := start.Date()
	end = at(loc, sy, sm, sd+1, s.WakeMinute)
	sleepAt = at(loc, sy, sm, sd, s.SleepMinute)
	if !sleepAt.After(start) {
		sleepAt = at(loc, sy, sm, sd+1, s.SleepMinute)
	}
	if sleepAt.After(end) {
		sleepAt = end
	}
	return start, sleepAt, end
}

func seeded(seed string, day time.Time) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(seed + "|" + day.Format(time.DateOnly)))
	return rand.New(rand.NewPCG(h.Sum64(), 0x9e3779b97f4a7c15))
}

// BreakCount is how many breaks a day has at each frequency.
func BreakCount(freq string) int {
	switch freq {
	case "less":
		return 1
	case "more":
		return 3
	}
	return 2
}

// Day returns her plan for the waking day containing t, in order and
// covering it without gaps. Breaks are placed in the hours the user is least
// likely to be chatting, so the routine adapts to them.
func Day(s Settings, seed string, t time.Time) []Segment {
	start, sleepAt, end := dayBounds(s, t)
	awakeEnd := end
	var tail []Segment
	if s.NightRoutine && sleepAt.Before(end) {
		awakeEnd = sleepAt.Add(-WindDown)
		tail = []Segment{
			{State: Resting, Kind: KindWindDown, Start: awakeEnd, End: sleepAt},
			{State: Sleeping, Kind: KindSleep, Start: sleepAt, End: end},
		}
	}

	var breaks []Segment
	if s.Breaks {
		rng := seeded(seed, start)
		from, to := start.Add(90*time.Minute), awakeEnd.Add(-90*time.Minute)
		n := BreakCount(s.BreakFrequency)
		if span := to.Sub(from); span < time.Duration(n)*time.Hour {
			n = int(span / time.Hour)
		}
		if n > 0 {
			slot := to.Sub(from) / time.Duration(n)
			loc := s.Location()
			for i := range n {
				slotStart := from.Add(time.Duration(i) * slot)
				room := slot - 45*time.Minute
				best, bestScore := slotStart, -1.0
				for range 6 {
					c := slotStart.Add(time.Duration(rng.Int64N(int64(room)/int64(time.Minute)+1)) * time.Minute)
					score := rng.Float64() * 0.5
					if h := c.In(loc).Hour(); len(s.ActivityHours) == 24 {
						score += float64(s.ActivityHours[h])
					}
					if bestScore < 0 || score < bestScore {
						best, bestScore = c, score
					}
				}
				seg := Segment{State: Away, Kind: KindBreak, Start: best}
				if rng.Float64() < 0.4 {
					seg.State = Busy
					seg.End = best.Add(time.Duration(10+rng.IntN(11)) * time.Minute)
				} else {
					seg.End = best.Add(time.Duration(15+rng.IntN(26)) * time.Minute)
				}
				breaks = append(breaks, seg)
			}
		}
	}

	var out []Segment
	cur := start
	for _, b := range breaks {
		out = append(out, Segment{State: Available, Kind: KindDay, Start: cur, End: b.Start}, b)
		cur = b.End
	}
	out = append(out, Segment{State: Available, Kind: KindDay, Start: cur, End: awakeEnd})
	return append(out, tail...)
}

// Status is her state at a moment, and why.
type Status struct {
	State  State      `json:"state"`
	Reason string     `json:"reason"`
	Kind   string     `json:"kind,omitempty"`
	Since  *time.Time `json:"since,omitempty"`
	Until  *time.Time `json:"until,omitempty"`
}

func ptr(t time.Time) *time.Time { return &t }

// Current returns her state at now. lastUser is when the user last wrote.
func Current(s Settings, seed string, now time.Time, lastUser *time.Time) Status {
	if s.OverrideState != "" && s.OverrideUntil != nil && now.Before(*s.OverrideUntil) {
		return Status{State: s.OverrideState, Reason: ReasonOverride, Kind: s.OverrideKind, Until: s.OverrideUntil}
	}
	if !s.Adaptive {
		return Status{State: Available, Reason: ReasonAlways}
	}
	if s.PausedUntil != nil && now.Before(*s.PausedUntil) {
		return Status{State: Available, Reason: ReasonPaused, Until: s.PausedUntil}
	}
	plan := Day(s, seed, now)
	i := slices.IndexFunc(plan, func(g Segment) bool { return !now.Before(g.Start) && now.Before(g.End) })
	if i < 0 {
		return Status{State: Available, Reason: ReasonRoutine}
	}
	g := plan[i]
	st := Status{State: g.State, Reason: ReasonRoutine, Kind: g.Kind, Since: ptr(g.Start), Until: ptr(g.End)}
	// Never interrupt an active conversation with a break, and stay up
	// (winding down) rather than fall asleep while the user is talking.
	if lastUser != nil && now.Sub(*lastUser) < ChatWindow {
		switch g.Kind {
		case KindBreak:
			return Status{State: Available, Reason: ReasonChatting, Kind: KindDay}
		case KindSleep:
			return Status{State: Resting, Reason: ReasonChatting, Kind: KindWindDown}
		}
	}
	return st
}

// KindChanging: she is away for a few minutes, changing into an outfit the user asked for.
const KindChanging = "changing"

// DayStart is the wake-up that starts the waking day containing t. Things
// that last "for the day" (her look) end at the next one.
func DayStart(s Settings, t time.Time) time.Time {
	start, _, _ := dayBounds(s, t)
	return start
}

// NextWake is the next time she wakes up after t.
func NextWake(s Settings, t time.Time) time.Time {
	_, _, end := dayBounds(s, t)
	return end
}

// QuietAt reports whether t falls in the user's quiet hours.
func QuietAt(s Settings, t time.Time) bool {
	h := t.In(s.Location()).Hour()
	if s.QuietStart == s.QuietEnd {
		return false
	}
	if s.QuietStart < s.QuietEnd {
		return h >= s.QuietStart && h < s.QuietEnd
	}
	return h >= s.QuietStart || h < s.QuietEnd
}

// CanReachOut reports whether she may start a conversation at t: during her
// waking day (before winding down) and outside quiet hours. It does not
// depend on adaptive availability, because wake and sleep times also
// describe when the user wants to hear from her.
func CanReachOut(s Settings, t time.Time) bool {
	start, sleepAt, _ := dayBounds(s, t)
	return !t.Before(start) && t.Before(sleepAt.Add(-WindDown)) && !QuietAt(s, t)
}

// WakeToday is the start of the waking day containing t.
func WakeToday(s Settings, t time.Time) time.Time {
	start, _, _ := dayBounds(s, t)
	return start
}

// UsualFirstHour is the hour the user usually starts chatting after she
// wakes, from the learned activity (-1 when there is not enough data).
func UsualFirstHour(s Settings) int {
	if len(s.ActivityHours) != 24 {
		return -1
	}
	var peak int32
	var total int32
	for _, n := range s.ActivityHours {
		peak = max(peak, n)
		total += n
	}
	if total < 20 {
		return -1
	}
	wake := s.WakeMinute / 60
	for i := range 12 {
		h := (wake + i) % 24
		if s.ActivityHours[h]*5 >= peak {
			return h
		}
	}
	return -1
}

// AwakeMinutes is how long her waking day is for a wake and sleep time.
func AwakeMinutes(wake, sleep int) int {
	return ((sleep-wake)%1440 + 1440) % 1440
}
