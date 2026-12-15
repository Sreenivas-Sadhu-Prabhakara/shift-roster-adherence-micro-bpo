// Package roster holds every piece of logic in this tool that is worth testing:
// the shift calendar, the attendance log, the adherence arithmetic and the
// night-differential and overtime minute counting that feeds payroll.
//
// It knows nothing about HTTP, about files or about the interface. Everything
// here is a pure function of its arguments, which is the only reason the time
// arithmetic can be trusted — a shift that crosses midnight, a client whose
// clocks go forward, and a payroll night window that straddles two calendar
// days are all things you want to be able to write a test for.
package roster

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	// The zone database is compiled in. A micro-BPO sells hours in its
	// clients' time, so this tool has to know when New York or London moves
	// its clocks; depending on whatever zone files happen to be installed on
	// the machine would make the answer differ between the ops lead's laptop
	// and the owner's.
	_ "time/tzdata"
)

// Minute is a point in time counted in whole minutes from the Unix epoch, UTC.
//
// This is the only representation this tool compares, sorts or subtracts.
// Every wall-clock time — "the shift starts at 22:00 Manila", "he logged in at
// 09:04 New York" — is converted to a Minute the moment it is understood, and
// converted back to a wall clock only to be printed. Comparing two wall clocks
// from different zones, or two time.Time values parsed in different zones, is
// the way payroll disputes are made; a Minute cannot be a day or an hour out
// because it carries no zone to be wrong about.
type Minute int64

// Time is the instant, in UTC. Used for formatting and for zone conversion.
func (m Minute) Time() time.Time { return time.Unix(int64(m)*60, 0).UTC() }

// In renders the instant as a wall clock in a zone: the calendar date there and
// the time of day there.
func (m Minute) In(loc *time.Location) (Date, Clock) {
	t := m.Time().In(loc)
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}, Clock(t.Hour()*60 + t.Minute())
}

// Format renders "2026-01-15 22:00" in the given zone, for a CSV or a label.
func (m Minute) Format(loc *time.Location) string {
	d, c := m.In(loc)
	return d.String() + " " + c.String()
}

// String renders the instant in UTC with its offset spelled out, so a value
// that leaks into a log or an error message is never ambiguous.
func (m Minute) String() string { return m.Time().Format("2006-01-02 15:04Z") }

// ParseMinute reads an instant. Two forms are accepted: a full RFC 3339
// timestamp, which carries its own offset and is therefore unambiguous, and the
// "YYYY-MM-DD HH:MM" form that a form field sends, which has to be read in a
// named zone. Seconds are discarded: a timeclock that argues about seconds is
// a timeclock nobody trusts.
func ParseMinute(raw string, loc *time.Location) (Minute, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return Minute(t.Unix() / 60), nil
	}
	normalised := strings.Replace(raw, "T", " ", 1)
	parts := strings.Fields(normalised)
	if len(parts) != 2 {
		return 0, fmt.Errorf("%q is not a time: write it as 2026-01-15 22:00", raw)
	}
	d, err := ParseDate(parts[0])
	if err != nil {
		return 0, err
	}
	c, err := ParseClock(parts[1])
	if err != nil {
		return 0, err
	}
	at, _ := Resolve(d, c, loc)
	return at, nil
}

// Date is a calendar day with no time and no zone: the day a shift is rostered
// for. A roster date is a label on a column of a spreadsheet, not an instant,
// and pinning it to midnight in some zone is how a night shift ends up counted
// against the wrong day.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// ISO is the only date format read or written.
const ISO = "2006-01-02"

// NewDate normalises as it builds: NewDate(2026, 13, 1) is January 2027.
func NewDate(year int, month time.Month, day int) Date {
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Zero reports a date that was never set.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC).Format(ISO)
}

// Before, After and Equal compare calendar days.
func (d Date) Before(o Date) bool {
	if d.Year != o.Year {
		return d.Year < o.Year
	}
	if d.Month != o.Month {
		return d.Month < o.Month
	}
	return d.Day < o.Day
}
func (d Date) After(o Date) bool { return o.Before(d) }

// AddDays moves a roster date by whole days.
func (d Date) AddDays(days int) Date {
	if d.Zero() {
		return d
	}
	return NewDate(d.Year, d.Month, d.Day+days)
}

// DaysBetween counts whole days from d to o, negative when o is earlier. It is
// exact across a leap February and across any clock change, because roster
// dates are counted in UTC where every day is the same length.
func (d Date) DaysBetween(o Date) int {
	if d.Zero() || o.Zero() {
		return 0
	}
	a := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
	b := time.Date(o.Year, o.Month, o.Day, 0, 0, 0, 0, time.UTC)
	return int(b.Sub(a).Hours() / 24)
}

// Weekday is the day of the week the roster date falls on, used for rest-day
// and weekly-rest checks.
func (d Date) Weekday() time.Weekday {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC).Weekday()
}

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist in its
// month, so 2027-02-29 is an error rather than quietly becoming 1 March.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	// time.Parse normalises an impossible day instead of refusing it, so the
	// only reliable check is to format it back and compare.
	if t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date", raw)
	}
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}, nil
}

// MustParseDate is for tests and shipped literals, where a bad date is a bug.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Clock is a time of day as whole minutes from midnight, 0 to 1439.
//
// It is deliberately not a duration and deliberately not a time: "22:00" on a
// roster is a position in a day, and the day it belongs to is carried
// separately. A shift that runs 22:00 to 07:00 is a start of 1320 and a length
// of 540 minutes — there is no second clock to compare against the first and
// get the wrong way round.
type Clock int

// MinutesPerDay is 1440. Every clock-crossing-midnight question in this file is
// settled by it.
const MinutesPerDay = 24 * 60

// ParseClock reads HH:MM, and also the H:MM and HHMM that people type. 24:00 is
// accepted as a synonym for midnight at the end of a day, because rosters are
// written that way; it normalises to 0 with a day carried by the caller.
func ParseClock(raw string) (Clock, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("a time of day is needed, written as HH:MM")
	}
	var hh, mm int
	switch {
	case strings.Contains(raw, ":"):
		parts := strings.SplitN(raw, ":", 2)
		if _, err := fmt.Sscanf(parts[0], "%d", &hh); err != nil {
			return 0, fmt.Errorf("%q is not a time of day in HH:MM form", raw)
		}
		if _, err := fmt.Sscanf(parts[1], "%d", &mm); err != nil {
			return 0, fmt.Errorf("%q is not a time of day in HH:MM form", raw)
		}
		if len(strings.TrimSpace(parts[1])) != 2 {
			return 0, fmt.Errorf("%q needs two digits of minutes, as in 09:05", raw)
		}
	case len(raw) == 4:
		if _, err := fmt.Sscanf(raw, "%2d%2d", &hh, &mm); err != nil {
			return 0, fmt.Errorf("%q is not a time of day in HH:MM form", raw)
		}
	default:
		return 0, fmt.Errorf("%q is not a time of day in HH:MM form", raw)
	}
	if hh == 24 && mm == 0 {
		return 0, nil
	}
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("%q is not a time of day: hours run 00 to 23 and minutes 00 to 59", raw)
	}
	return Clock(hh*60 + mm), nil
}

// MustParseClock is for tests and shipped literals.
func MustParseClock(raw string) Clock {
	c, err := ParseClock(raw)
	if err != nil {
		panic(err)
	}
	return c
}

func (c Clock) String() string { return fmt.Sprintf("%02d:%02d", int(c)/60, int(c)%60) }

// Valid reports whether the clock is inside one day.
func (c Clock) Valid() bool { return c >= 0 && c < MinutesPerDay }

func (c Clock) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

func (c *Clock) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseClock(s)
		if err != nil {
			return err
		}
		*c = parsed
		return nil
	}
	// A data file written by an older build may hold a plain number.
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("could not read a time of day from %s", string(raw))
	}
	if n < 0 || n >= MinutesPerDay {
		return fmt.Errorf("%d is not a time of day in minutes from midnight", n)
	}
	*c = Clock(n)
	return nil
}

// Shorthand renders a span of minutes as "8h 30m", which is how a roster reads.
func Shorthand(minutes int) string {
	sign := ""
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("%s%dm", sign, m)
	case m == 0:
		return fmt.Sprintf("%s%dh", sign, h)
	default:
		return fmt.Sprintf("%s%dh %dm", sign, h, m)
	}
}
