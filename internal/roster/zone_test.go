package roster

import "testing"

func TestLoadZone(t *testing.T) {
	if _, err := LoadZone(""); err != nil {
		t.Fatalf("an empty zone should default to %s: %v", HomeZone, err)
	}
	for _, name := range CommonZones {
		if _, err := LoadZone(name); err != nil {
			t.Fatalf("the offered zone %q does not load: %v", name, err)
		}
	}
	for _, bad := range []string{"Manila", "PHT", "GMT+8", "Asia/Atlantis"} {
		if _, err := LoadZone(bad); err == nil {
			t.Fatalf("%q is not an IANA zone name and should be refused", bad)
		}
	}
}

func TestResolveAcrossClockChanges(t *testing.T) {
	// The cases that cost a BPO money, and that a spreadsheet gets silently
	// wrong twice a year. 2026-03-08 is when the United States moves its
	// clocks forward and 2026-11-01 is when it moves them back.
	cases := []struct {
		name        string
		zone        string
		date        string
		clock       string
		wantUTC     string
		wantWarning ClockWarning
	}{
		{"an ordinary winter morning in New York", "America/New_York", "2026-01-15", "09:00", "2026-01-15 14:00Z", ClockExact},
		{"the same shift in summer is an hour earlier in UTC", "America/New_York", "2026-07-15", "09:00", "2026-07-15 13:00Z", ClockExact},
		{"the hour the clocks skip does not exist", "America/New_York", "2026-03-08", "02:30", "2026-03-08 06:30Z", ClockSkipped},
		{"the hour either side of it is fine", "America/New_York", "2026-03-08", "01:30", "2026-03-08 06:30Z", ClockExact},
		{"the hour the clocks repeat happens twice", "America/New_York", "2026-11-01", "01:30", "2026-11-01 05:30Z", ClockRepeated},
		{"Manila never moves its clocks, in January", "Asia/Manila", "2026-01-15", "22:00", "2026-01-15 14:00Z", ClockExact},
		{"nor in July", "Asia/Manila", "2026-07-15", "22:00", "2026-07-15 14:00Z", ClockExact},
		{"Sydney in its own summer", "Australia/Sydney", "2026-01-15", "09:00", "2026-01-14 22:00Z", ClockExact},
		{"Sydney in its own winter", "Australia/Sydney", "2026-07-15", "09:00", "2026-07-14 23:00Z", ClockExact},
		{"India is half an hour off the hour", "Asia/Kolkata", "2026-01-15", "09:00", "2026-01-15 03:30Z", ClockExact},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			at, warning := Resolve(MustParseDate(c.date), MustParseClock(c.clock), MustLoadZone(c.zone))
			if got := at.String(); got != c.wantUTC {
				t.Fatalf("%s %s %s = %s, want %s", c.date, c.clock, c.zone, got, c.wantUTC)
			}
			if warning != c.wantWarning {
				t.Fatalf("%s %s %s warned %q, want %q", c.date, c.clock, c.zone, warning, c.wantWarning)
			}
			if warning != ClockExact && warning.Note(MustParseClock(c.clock), c.zone) == "" {
				t.Fatal("a warning has to carry a sentence the reader can act on")
			}
		})
	}
}

func TestOffsetsAreReportedAtTheInstant(t *testing.T) {
	// The offset is a property of the moment, not of the zone, which is why
	// the tool records instants and reports the offset beside them.
	ny := MustLoadZone("America/New_York")
	winter, _ := Resolve(MustParseDate("2026-01-15"), 0, ny)
	summer, _ := Resolve(MustParseDate("2026-07-15"), 0, ny)
	if got := OffsetLabel(OffsetMinutes(winter, ny)); got != "-05:00" {
		t.Fatalf("New York in January is %s, want -05:00", got)
	}
	if got := OffsetLabel(OffsetMinutes(summer, ny)); got != "-04:00" {
		t.Fatalf("New York in July is %s, want -04:00", got)
	}

	manila := MustLoadZone("Asia/Manila")
	for _, date := range []string{"2026-01-15", "2026-04-15", "2026-07-15", "2026-10-15"} {
		at, _ := Resolve(MustParseDate(date), 0, manila)
		if got := OffsetLabel(OffsetMinutes(at, manila)); got != "+08:00" {
			t.Fatalf("Manila on %s is %s, want +08:00 all year round", date, got)
		}
	}
	if got := OffsetLabel(OffsetMinutes(winter, MustLoadZone("Asia/Kolkata"))); got != "+05:30" {
		t.Fatalf("Kolkata is %s, want +05:30 — half-hour offsets have to survive", got)
	}
}

func TestKnownZonesKeepsTheCommonOnesFirst(t *testing.T) {
	zones := KnownZones("Europe/Lisbon", "Asia/Manila", "", "Europe/Lisbon")
	if zones[0] != HomeZone {
		t.Fatalf("the agents' own zone should be offered first, got %q", zones[0])
	}
	seen := map[string]int{}
	for _, z := range zones {
		seen[z]++
	}
	for z, n := range seen {
		if n > 1 {
			t.Fatalf("%q is offered %d times", z, n)
		}
	}
	if seen["Europe/Lisbon"] != 1 {
		t.Fatal("a zone the register already uses has to be offered")
	}
}
