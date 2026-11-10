package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Date is a calendar day without a time zone, "YYYY-MM-DD" in JSON.
type Date struct{ time.Time }

// ParseDate parses "YYYY-MM-DD".
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	return Date{t}, err
}

// DateOf is the calendar day of t in its own location.
func DateOf(t time.Time) Date {
	return Date{time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)}
}

func (d Date) String() string { return d.Format(time.DateOnly) }

// MarshalJSON implements json.Marshaler.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON implements json.Unmarshaler.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := ParseDate(s)
	if err != nil {
		return fmt.Errorf("date must be YYYY-MM-DD")
	}
	*d = v
	return nil
}

// ScanDate lets pgx read a date column.
func (d *Date) ScanDate(v pgtype.Date) error {
	*d = Date{v.Time}
	return nil
}

// DateValue lets pgx write a date column.
func (d Date) DateValue() (pgtype.Date, error) { return pgtype.Date{Time: d.Time, Valid: true}, nil }

// daysBetween counts calendar days from a to b.
func daysBetween(a, b Date) int { return int(b.Sub(a.Time).Hours() / 24) }

// nextYearly is the occurrence of month/day nearest after from-back days
// before today: so a yearly date that was 2 days ago still shows as recent.
// 29 February falls on 28 February in other years.
func nextYearly(month time.Month, day int, today Date, back int) Date {
	at := func(year int) Date {
		d := day
		if month == time.February && day == 29 && !isLeap(year) {
			d = 28
		}
		return Date{time.Date(year, month, d, 0, 0, 0, 0, time.UTC)}
	}
	for y := today.Year() - 1; ; y++ {
		if d := at(y); daysBetween(today, d) >= -back {
			return d
		}
	}
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// Moment is a date worth knowing about: the user's birthday, a milestone
// with the companion, or a dated memory (a plan, an exam, a sister's
// birthday).
type Moment struct {
	Kind     string `json:"kind"` // birthday | anniversary | memory
	MemoryID string `json:"memory_id,omitempty"`
	// Title is written for the user ("Your birthday"); Note for the model
	// ("the user's birthday, turning 31").
	Title    string `json:"title"`
	Note     string `json:"-"`
	Date     Date   `json:"date"`
	DaysAway int    `json:"days_away"` // negative: already happened
	Yearly   bool   `json:"yearly"`
}

// Moments returns the user's dates from back days ago to ahead days from
// now, in the user's time zone, soonest first.
func (s *Store) Moments(ctx context.Context, userID string, now time.Time, back, ahead int) ([]Moment, error) {
	var dob time.Time
	var together *time.Time
	var companionName, tz string
	err := s.DB.QueryRow(ctx, `SELECT u.date_of_birth, c.created_at, COALESCE(c.name, ''), COALESCE(r.timezone, 'UTC')
		FROM users u LEFT JOIN companions c ON c.user_id = u.id LEFT JOIN user_rhythm r ON r.user_id = u.id
		WHERE u.id = $1`, userID).Scan(&dob, &together, &companionName, &tz)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	today := DateOf(now.In(loc))
	var out []Moment
	add := func(m Moment) {
		m.DaysAway = daysBetween(today, m.Date)
		if m.DaysAway >= -back && m.DaysAway <= ahead {
			out = append(out, m)
		}
	}

	bd := nextYearly(dob.Month(), dob.Day(), today, back)
	add(Moment{Kind: "birthday", Title: "Your birthday", Date: bd, Yearly: true,
		Note: fmt.Sprintf("the user's birthday (turning %d)", bd.Year()-dob.Year())})

	if together != nil && companionName != "" {
		start := DateOf(together.In(loc))
		// Monthly for the first year, then yearly.
		for i := 1; i <= 12*5; i++ {
			if i > 12 && i%12 != 0 {
				continue
			}
			d := Date{start.AddDate(0, i, 0)}
			if daysBetween(today, d) > ahead {
				break
			}
			label := fmt.Sprintf("%d months", i)
			switch {
			case i == 1:
				label = "1 month"
			case i == 12:
				label = "1 year"
			case i%12 == 0:
				label = fmt.Sprintf("%d years", i/12)
			}
			add(Moment{Kind: "anniversary", Title: label + " with " + companionName, Date: d,
				Note: label + " since the user and you started talking (" + start.Format("2 January 2006") + ")"})
		}
	}

	rows, err := s.DB.Query(ctx, `SELECT `+cols+` FROM memories
		WHERE user_id = $1 AND event_date IS NOT NULL AND (expires_at IS NULL OR expires_at > now())`, userID)
	if err != nil {
		return nil, err
	}
	dated, err := s.scanAll(ctx, userID, rows)
	if err != nil {
		return nil, err
	}
	for _, m := range dated {
		d := *m.EventDate
		yearly := m.Recurrence == "yearly"
		if yearly {
			d = nextYearly(d.Month(), d.Day(), today, back)
		}
		add(Moment{Kind: "memory", MemoryID: m.ID, Title: m.Content, Note: strings.TrimSuffix(m.Content, "."), Date: d, Yearly: yearly})
	}
	slices.SortStableFunc(out, func(a, b Moment) int { return a.DaysAway - b.DaysAway })
	return out, nil
}

// When describes a moment's day relative to today, for the model.
func (m Moment) When() string {
	day := m.Date.Format("Mon 2 Jan")
	switch d := m.DaysAway; {
	case d == 0:
		return "Today"
	case d == 1:
		return "Tomorrow (" + day + ")"
	case d == -1:
		return "Yesterday (" + day + ")"
	case d < 0:
		return fmt.Sprintf("%d days ago (%s)", -d, day)
	default:
		return fmt.Sprintf("In %d days (%s)", d, day)
	}
}
