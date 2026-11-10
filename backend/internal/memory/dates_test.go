package memory

import (
	"testing"
	"time"
)

func d(s string) Date {
	v, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return v
}

func TestNextYearly(t *testing.T) {
	cases := []struct {
		month time.Month
		day   int
		today string
		back  int
		want  string
	}{
		{time.March, 12, "2026-11-10", 3, "2027-03-12"},    // later next year
		{time.November, 12, "2026-11-10", 3, "2026-11-12"}, // this year, ahead
		{time.November, 8, "2026-11-10", 3, "2026-11-08"},  // 2 days ago, still recent
		{time.November, 6, "2026-11-10", 3, "2027-11-06"},  // too long ago: next year
		{time.February, 29, "2026-11-10", 3, "2027-02-28"}, // leap day in a common year
		{time.February, 29, "2027-11-10", 3, "2028-02-29"}, // leap year
		{time.January, 1, "2026-12-31", 3, "2027-01-01"},   // across the new year
	}
	for _, c := range cases {
		if got := nextYearly(c.month, c.day, d(c.today), c.back).String(); got != c.want {
			t.Errorf("nextYearly(%v %d, today %s) = %s, want %s", c.month, c.day, c.today, got, c.want)
		}
	}
}

func TestMomentWhen(t *testing.T) {
	cases := map[int]string{0: "Today", 1: "Tomorrow (Wed 11 Nov)", -1: "Yesterday (Wed 11 Nov)", 3: "In 3 days (Wed 11 Nov)", -2: "2 days ago (Wed 11 Nov)"}
	for away, want := range cases {
		if got := (Moment{Date: d("2026-11-11"), DaysAway: away}).When(); got != want {
			t.Errorf("When(%d) = %q, want %q", away, got, want)
		}
	}
}

func TestValidDates(t *testing.T) {
	e := &Extractor{MinConfidence: 0.5}
	today := d("2026-11-10")
	c := candidate{Type: "plan", Content: "User has a job interview on Friday.", Importance: 0.8, Confidence: 0.9, Date: "2026-11-13"}
	if !e.valid(&c, today) || c.date == nil || c.recurrence() != "none" {
		t.Fatalf("plan date not kept: %+v", c)
	}
	c = candidate{Type: "milestone", Content: "User's sister Priya's birthday is 3 March.", Importance: 0.7, Confidence: 0.9, Date: "1999-03-03", Yearly: true}
	if !e.valid(&c, today) || c.recurrence() != "yearly" {
		t.Fatalf("yearly date not kept: %+v", c)
	}
	c = candidate{Type: "plan", Content: "User wants to visit Japan someday.", Importance: 0.5, Confidence: 0.9, Date: "2035-01-01"}
	if !e.valid(&c, today) || c.date != nil {
		t.Fatalf("far-future one-off date kept: %+v", c)
	}
	c = candidate{Type: "plan", Content: "User has an exam soon.", Importance: 0.5, Confidence: 0.9, Date: "next week"}
	if !e.valid(&c, today) || c.date != nil {
		t.Fatalf("unparseable date kept: %+v", c)
	}
}
