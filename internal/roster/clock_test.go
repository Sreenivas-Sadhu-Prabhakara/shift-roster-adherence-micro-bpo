package roster

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    Date
		wantErr bool
	}{
		{"an ordinary day", "2026-01-15", NewDate(2026, time.January, 15), false},
		{"an empty string is no date, not an error", "", Date{}, false},
		{"surrounding whitespace is trimmed", " 2026-01-15 ", NewDate(2026, time.January, 15), false},
		{"29 February in a leap year", "2028-02-29", NewDate(2028, time.February, 29), false},
		{"29 February in a common year is refused", "2027-02-29", Date{}, true},
		{"31 April is refused", "2026-04-31", Date{}, true},
		{"day/month/year order is refused", "15-01-2026", Date{}, true},
		{"a slashed date is refused", "2026/01/15", Date{}, true},
		{"a month of 13 is refused", "2026-13-01", Date{}, true},
		{"words are refused", "next tuesday", Date{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseDate(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ParseDate(%q) = %v, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDate(%q) returned %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseDate(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestDateArithmetic(t *testing.T) {
	cases := []struct {
		name      string
		from, to  string
		wantDays  int
		addToFrom string
	}{
		{"the next day", "2026-01-15", "2026-01-16", 1, "2026-01-16"},
		{"backwards", "2026-01-16", "2026-01-15", -1, "2026-01-15"},
		{"across a month end", "2026-01-31", "2026-02-01", 1, "2026-02-01"},
		{"across a leap February", "2028-02-28", "2028-03-01", 2, "2028-02-29"},
		{"across a common February", "2027-02-28", "2027-03-01", 1, "2027-03-01"},
		{"across a year end", "2026-12-31", "2027-01-01", 1, "2027-01-01"},
		{"a fortnight", "2026-01-01", "2026-01-15", 14, "2026-01-02"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			from, to := MustParseDate(c.from), MustParseDate(c.to)
			if got := from.DaysBetween(to); got != c.wantDays {
				t.Fatalf("%s to %s = %d days, want %d", c.from, c.to, got, c.wantDays)
			}
			step := 1
			if c.wantDays < 0 {
				step = -1
			}
			if got := from.AddDays(step); got.String() != c.addToFrom {
				t.Fatalf("%s plus %d = %s, want %s", c.from, step, got, c.addToFrom)
			}
		})
	}
}

func TestDateWeekday(t *testing.T) {
	// A roster date's weekday must not depend on the machine's own zone,
	// which is the usual way a Sunday rest day lands on a Saturday report.
	if got := MustParseDate("2026-01-15").Weekday(); got != time.Thursday {
		t.Fatalf("2026-01-15 is a %s, want Thursday", got)
	}
	if got := MustParseDate("2026-01-18").Weekday(); got != time.Sunday {
		t.Fatalf("2026-01-18 is a %s, want Sunday", got)
	}
}

func TestParseClock(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    Clock
		wantErr bool
	}{
		{"midnight", "00:00", 0, false},
		{"the start of a graveyard shift", "22:00", 22 * 60, false},
		{"the end of one", "06:00", 6 * 60, false},
		{"one minute to midnight", "23:59", 1439, false},
		{"24:00 means midnight", "24:00", 0, false},
		{"four digits with no colon", "0930", 570, false},
		{"a single-digit hour", "9:30", 570, false},
		{"whitespace is trimmed", " 09:30 ", 570, false},
		{"an hour of 24 with minutes is refused", "24:30", 0, true},
		{"an hour of 25 is refused", "25:00", 0, true},
		{"a minute of 60 is refused", "09:60", 0, true},
		{"one digit of minutes is refused", "9:5", 0, true},
		{"an empty string is refused, because a shift needs a start", "", 0, true},
		{"words are refused", "half nine", 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseClock(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("ParseClock(%q) = %v, wanted an error", c.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseClock(%q) returned %v", c.in, err)
			}
			if got != c.want {
				t.Fatalf("ParseClock(%q) = %d, want %d", c.in, got, c.want)
			}
		})
	}
}

func TestClockRoundTripsThroughJSON(t *testing.T) {
	for _, raw := range []string{"00:00", "06:00", "09:30", "22:00", "23:59"} {
		var back Clock
		encoded, err := json.Marshal(MustParseClock(raw))
		if err != nil {
			t.Fatalf("marshalling %s: %v", raw, err)
		}
		if string(encoded) != `"`+raw+`"` {
			t.Fatalf("%s marshalled as %s", raw, encoded)
		}
		if err := json.Unmarshal(encoded, &back); err != nil {
			t.Fatalf("unmarshalling %s: %v", encoded, err)
		}
		if back.String() != raw {
			t.Fatalf("%s came back as %s", raw, back)
		}
	}
	// A data file written by an older build held the minutes as a number.
	var fromNumber Clock
	if err := json.Unmarshal([]byte("1320"), &fromNumber); err != nil {
		t.Fatalf("a numeric time of day should still be readable: %v", err)
	}
	if fromNumber.String() != "22:00" {
		t.Fatalf("1320 read as %s, want 22:00", fromNumber)
	}
	if err := json.Unmarshal([]byte("1500"), &fromNumber); err == nil {
		t.Fatal("1500 minutes is not a time of day and must be refused")
	}
}

func TestParseMinute(t *testing.T) {
	manila := MustLoadZone("Asia/Manila")
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"a form field, read in the zone given", "2026-01-15 22:00", "2026-01-15 14:00Z"},
		{"the same with a T", "2026-01-15T22:00", "2026-01-15 14:00Z"},
		{"a full timestamp carries its own offset", "2026-01-15T22:00:00+08:00", "2026-01-15 14:00Z"},
		{"a timestamp in UTC", "2026-01-15T14:00:00Z", "2026-01-15 14:00Z"},
		{"seconds are dropped rather than argued over", "2026-01-15T14:00:45Z", "2026-01-15 14:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseMinute(c.in, manila)
			if err != nil {
				t.Fatalf("ParseMinute(%q) returned %v", c.in, err)
			}
			if got.String() != c.want {
				t.Fatalf("ParseMinute(%q) = %s, want %s", c.in, got, c.want)
			}
		})
	}
	for _, bad := range []string{"2026-01-15", "yesterday", "2026-13-01 09:00", "2026-01-15 25:00"} {
		if _, err := ParseMinute(bad, manila); err == nil {
			t.Fatalf("ParseMinute(%q) should have been refused", bad)
		}
	}
}

func TestMinuteInZone(t *testing.T) {
	// The same instant, read in two zones, is two different wall clocks and
	// may be two different calendar dates. This is the whole reason the tool
	// stores instants and not wall clocks.
	at, _ := Resolve(MustParseDate("2026-01-15"), MustParseClock("22:00"), MustLoadZone("Asia/Manila"))
	d, c := at.In(MustLoadZone("Asia/Manila"))
	if d.String() != "2026-01-15" || c.String() != "22:00" {
		t.Fatalf("in Manila it reads %s %s", d, c)
	}
	d, c = at.In(MustLoadZone("America/New_York"))
	if d.String() != "2026-01-15" || c.String() != "09:00" {
		t.Fatalf("in New York it reads %s %s, want 2026-01-15 09:00", d, c)
	}
	d, c = at.In(MustLoadZone("Australia/Sydney"))
	if d.String() != "2026-01-16" || c.String() != "01:00" {
		t.Fatalf("in Sydney it reads %s %s, want 2026-01-16 01:00 — the next day", d, c)
	}
}

func TestShorthand(t *testing.T) {
	cases := []struct {
		minutes int
		want    string
	}{
		{0, "0m"},
		{5, "5m"},
		{60, "1h"},
		{90, "1h 30m"},
		{480, "8h"},
		{540, "9h"},
		{-15, "-15m"},
		{-90, "-1h 30m"},
	}
	for _, c := range cases {
		if got := Shorthand(c.minutes); got != c.want {
			t.Fatalf("Shorthand(%d) = %q, want %q", c.minutes, got, c.want)
		}
	}
}
