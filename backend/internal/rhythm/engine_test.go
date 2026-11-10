package rhythm

import (
	"fmt"
	"testing"
	"time"
)

func base() Settings {
	return Settings{Adaptive: true, WakeMinute: 8 * 60, SleepMinute: 23 * 60, NightRoutine: true, Breaks: true,
		BreakFrequency: "balanced", Timezone: "Asia/Kolkata", QuietStart: 23, QuietEnd: 8}
}

func local(s Settings, day string, hhmm string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", day+" "+hhmm, s.Location())
	if err != nil {
		panic(err)
	}
	return t
}

func TestDayCoversWithoutGaps(t *testing.T) {
	for _, freq := range []string{"less", "balanced", "more"} {
		s := base()
		s.BreakFrequency = freq
		plan := Day(s, "user-1", local(s, "2026-11-10", "12:00"))
		if got := plan[0].Start; !got.Equal(local(s, "2026-11-10", "08:00")) {
			t.Fatalf("%s: day starts %v", freq, got)
		}
		if got := plan[len(plan)-1].End; !got.Equal(local(s, "2026-11-11", "08:00")) {
			t.Fatalf("%s: day ends %v", freq, got)
		}
		breaks := 0
		for i, g := range plan {
			if !g.End.After(g.Start) {
				t.Fatalf("%s: empty segment %+v", freq, g)
			}
			if i > 0 && !g.Start.Equal(plan[i-1].End) {
				t.Fatalf("%s: gap before %+v", freq, g)
			}
			if g.Kind == KindBreak {
				breaks++
				if d := g.End.Sub(g.Start); d < 10*time.Minute || d > 40*time.Minute {
					t.Fatalf("%s: break of %v", freq, d)
				}
				if g.Start.Before(local(s, "2026-11-10", "09:30")) || g.End.After(local(s, "2026-11-10", "21:00")) {
					t.Fatalf("%s: break outside the day: %+v", freq, g)
				}
			}
		}
		if breaks != BreakCount(freq) {
			t.Fatalf("%s: %d breaks", freq, breaks)
		}
		wind, sleep := plan[len(plan)-2], plan[len(plan)-1]
		if wind.State != Resting || !wind.Start.Equal(local(s, "2026-11-10", "22:30")) || sleep.State != Sleeping || !sleep.Start.Equal(local(s, "2026-11-10", "23:00")) {
			t.Fatalf("%s: night = %+v %+v", freq, wind, sleep)
		}
	}
}

func TestDayIsDeterministicPerUserAndDay(t *testing.T) {
	s := base()
	a := fmt.Sprint(Day(s, "user-1", local(s, "2026-11-10", "12:00")))
	if b := fmt.Sprint(Day(s, "user-1", local(s, "2026-11-10", "18:00"))); a != b {
		t.Fatal("same user and day gave different plans")
	}
	if c := fmt.Sprint(Day(s, "user-2", local(s, "2026-11-10", "12:00"))); a == c {
		t.Fatal("different users got identical breaks")
	}
	if d := fmt.Sprint(Day(s, "user-1", local(s, "2026-11-11", "12:00"))); a == d {
		t.Fatal("every day is identical")
	}
}

func TestSleepAfterMidnightAndEarlyMorning(t *testing.T) {
	s := base()
	s.SleepMinute = 30 // 00:30
	plan := Day(s, "u", local(s, "2026-11-10", "23:00"))
	sleep := plan[len(plan)-1]
	if !sleep.Start.Equal(local(s, "2026-11-11", "00:30")) {
		t.Fatalf("sleep starts %v", sleep.Start)
	}
	// 3am belongs to the previous waking day, asleep.
	if st := Current(s, "u", local(s, "2026-11-11", "03:00"), nil); st.State != Sleeping {
		t.Fatalf("3am state = %+v", st)
	}
	if st := Current(s, "u", local(s, "2026-11-11", "08:01"), nil); st.State != Available {
		t.Fatalf("8:01 state = %+v", st)
	}
}

func TestCurrent(t *testing.T) {
	s := base()
	s.Breaks = false
	noon := local(s, "2026-11-10", "12:00")
	if st := Current(s, "u", noon, nil); st.State != Available || st.Reason != ReasonRoutine {
		t.Fatalf("noon = %+v", st)
	}
	if st := Current(s, "u", local(s, "2026-11-10", "22:45"), nil); st.State != Resting {
		t.Fatalf("22:45 = %+v", st)
	}
	night := local(s, "2026-11-11", "02:00")
	if st := Current(s, "u", night, nil); st.State != Sleeping || st.Until == nil || !st.Until.Equal(local(s, "2026-11-11", "08:00")) {
		t.Fatalf("2am = %+v", st)
	}
	// The user is chatting: she stays up, winding down.
	recent := night.Add(-5 * time.Minute)
	if st := Current(s, "u", night, &recent); st.State != Resting || st.Reason != ReasonChatting {
		t.Fatalf("2am chatting = %+v", st)
	}
	// Adaptive off: always available.
	off := s
	off.Adaptive = false
	if st := Current(off, "u", night, nil); st.State != Available || st.Reason != ReasonAlways {
		t.Fatalf("off = %+v", st)
	}
	// A hand-set state wins, even with adaptive off, until it ends.
	until := night.Add(time.Hour)
	off.OverrideState, off.OverrideUntil = Sleeping, &until
	if st := Current(off, "u", night, nil); st.State != Sleeping || st.Reason != ReasonOverride {
		t.Fatalf("override = %+v", st)
	}
	if st := Current(off, "u", until.Add(time.Minute), nil); st.State != Available {
		t.Fatalf("after override = %+v", st)
	}
	// Paused: available.
	p := s
	p.PausedUntil = &until
	if st := Current(p, "u", night, nil); st.State != Available || st.Reason != ReasonPaused {
		t.Fatalf("paused = %+v", st)
	}
}

func TestBreaksNeverInterruptAChat(t *testing.T) {
	s := base()
	plan := Day(s, "u", local(s, "2026-11-10", "12:00"))
	for _, g := range plan {
		if g.Kind != KindBreak {
			continue
		}
		mid := g.Start.Add(5 * time.Minute)
		if st := Current(s, "u", mid, nil); st.State != g.State {
			t.Fatalf("break not in effect: %+v", st)
		}
		chat := mid.Add(-2 * time.Minute)
		if st := Current(s, "u", mid, &chat); st.State != Available || st.Reason != ReasonChatting {
			t.Fatalf("break interrupted a chat: %+v", st)
		}
	}
}

func TestBreaksAvoidTheUsersActiveHours(t *testing.T) {
	s := base()
	s.BreakFrequency = "less"
	s.ActivityHours = make([]int32, 24)
	for h := range 24 {
		s.ActivityHours[h] = 50
	}
	s.ActivityHours[15] = 0 // the only quiet hour
	in15 := 0
	for i := range 100 {
		for _, g := range Day(s, fmt.Sprint("user-", i), local(s, "2026-11-10", "12:00")) {
			if g.Kind == KindBreak && g.Start.Hour() == 15 {
				in15++
			}
		}
	}
	// One hour out of ~11 would get ~9% by chance.
	if in15 < 30 {
		t.Fatalf("breaks in the user's quiet hour: %d/100", in15)
	}
}

func TestCanReachOutAndQuietHours(t *testing.T) {
	s := base()
	s.QuietStart, s.QuietEnd = 13, 15
	for hhmm, want := range map[string]bool{"07:30": false, "09:00": true, "13:30": false, "16:00": true, "22:40": false, "23:30": false} {
		if got := CanReachOut(s, local(s, "2026-11-10", hhmm)); got != want {
			t.Errorf("CanReachOut(%s) = %v, want %v", hhmm, got, want)
		}
	}
}

func TestUsualFirstHour(t *testing.T) {
	s := base()
	if UsualFirstHour(s) != -1 {
		t.Fatal("no data should give -1")
	}
	s.ActivityHours = make([]int32, 24)
	s.ActivityHours[10], s.ActivityHours[21] = 8, 40
	if h := UsualFirstHour(s); h != 10 {
		t.Fatalf("first hour = %d", h)
	}
}
