package roster

import "testing"

func graveyard() Shift {
	return Shift{
		ID:       "s00001",
		AgentID:  "mika",
		ClientID: "acme",
		Date:     MustParseDate("2026-01-15"),
		Start:    MustParseClock("22:00"),
		Minutes:  9 * 60,
		Zone:     "Asia/Manila",
		Breaks: []Break{
			{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60, Paid: false},
			{Label: "Coffee", AfterMinutes: 7 * 60, Minutes: 15, Paid: true},
		},
	}
}

func TestShiftCrossingMidnight(t *testing.T) {
	cases := []struct {
		name          string
		start         string
		minutes       int
		wantEnd       string
		wantEndDate   string
		wantCrossing  bool
		wantScheduled int
	}{
		{"a graveyard shift", "22:00", 9 * 60, "07:00", "2026-01-16", true, 9*60 - 60},
		{"a day shift", "09:00", 9 * 60, "18:00", "2026-01-15", false, 9*60 - 60},
		{"an evening shift ending exactly at midnight", "15:00", 9 * 60, "00:00", "2026-01-16", false, 9*60 - 60},
		{"a shift starting at midnight", "00:00", 9 * 60, "09:00", "2026-01-15", false, 9*60 - 60},
		{"a split shift ending at 23:59", "14:59", 9 * 60, "23:59", "2026-01-15", false, 9*60 - 60},
		{"a full twenty-four hours", "06:00", 24 * 60, "06:00", "2026-01-16", true, 24*60 - 60},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := graveyard()
			s.Start = MustParseClock(c.start)
			s.Minutes = c.minutes
			if got := s.EndClock().String(); got != c.wantEnd {
				t.Fatalf("a %s shift from %s ends at %s, want %s", Shorthand(c.minutes), c.start, got, c.wantEnd)
			}
			if got := s.EndDate().String(); got != c.wantEndDate {
				t.Fatalf("it ends on %s, want %s", got, c.wantEndDate)
			}
			if got := s.CrossesMidnight(); got != c.wantCrossing {
				t.Fatalf("crosses midnight = %v, want %v", got, c.wantCrossing)
			}
			if got := s.ScheduledMinutes(); got != c.wantScheduled {
				t.Fatalf("scheduled minutes = %d, want %d — the unpaid break comes out, the paid one does not", got, c.wantScheduled)
			}
		})
	}
}

func TestShiftResolveGraveyard(t *testing.T) {
	manila := MustLoadZone("Asia/Manila")
	w, err := graveyard().Resolve(manila)
	if err != nil {
		t.Fatalf("resolving the shift: %v", err)
	}
	if got := w.Window.Span(); got != 9*60 {
		t.Fatalf("the window is %d minutes, want 540", got)
	}
	if got := w.Window.From.Format(manila); got != "2026-01-15 22:00" {
		t.Fatalf("it starts at %s", got)
	}
	if got := w.Window.To.Format(manila); got != "2026-01-16 07:00" {
		t.Fatalf("it ends at %s, want the next morning", got)
	}
	if got := w.ScheduledMinutes(); got != 8*60 {
		t.Fatalf("the paid minutes are %d, want 480", got)
	}
	if got := w.Breaks.Total(); got != 75 {
		t.Fatalf("the breaks total %d minutes, want 75", got)
	}
	if got := w.Unpaid.Total(); got != 60 {
		t.Fatalf("the unpaid breaks total %d minutes, want 60", got)
	}
	if len(w.Paid) != 2 {
		t.Fatalf("an unpaid break in the middle leaves two paid stretches, got %v", w.Paid)
	}
	if w.Warning != ClockExact {
		t.Fatalf("Manila never moves its clocks, so no warning was expected: %q", w.Warning)
	}
}

func TestShiftResolveInAClientZone(t *testing.T) {
	// The case this tool exists for: hours sold in the client's time, worked
	// in Manila. The same roster row is a different Manila night in January
	// than it is in July, and the tool has to say so without anybody editing
	// the roster.
	manila := MustLoadZone("Asia/Manila")
	cases := []struct {
		name          string
		date          string
		wantHomeStart string
		wantHomeEnd   string
		wantOffset    int
	}{
		{"a New York day shift in January", "2026-01-15", "22:00", "07:00", -300},
		{"the same row in July", "2026-07-15", "21:00", "06:00", -240},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Shift{
				AgentID: "mika",
				Date:    MustParseDate(c.date),
				Start:   MustParseClock("09:00"),
				Minutes: 9 * 60,
				Zone:    "America/New_York",
			}
			w, err := s.Resolve(manila)
			if err != nil {
				t.Fatalf("resolving: %v", err)
			}
			if got := w.HomeStart.String(); got != c.wantHomeStart {
				t.Fatalf("in Manila it starts at %s, want %s", got, c.wantHomeStart)
			}
			if got := w.HomeEnd.String(); got != c.wantHomeEnd {
				t.Fatalf("in Manila it ends at %s, want %s", got, c.wantHomeEnd)
			}
			if w.Offset != c.wantOffset {
				t.Fatalf("the client's offset is %d minutes, want %d", w.Offset, c.wantOffset)
			}
			if got := w.Window.Span(); got != 9*60 {
				t.Fatalf("the shift is %d minutes either way, want 540", got)
			}
		})
	}
}

func TestShiftKeepsItsLengthThroughAClockChange(t *testing.T) {
	// A shift is a length of work, not a pair of wall clocks. On the night the
	// clocks go forward in the client's zone, an eight-hour shift is still
	// eight hours; by the wall clock it appears to end an hour later.
	manila := MustLoadZone("Asia/Manila")
	s := Shift{
		AgentID: "mika",
		Date:    MustParseDate("2026-03-07"),
		Start:   MustParseClock("22:00"),
		Minutes: 8 * 60,
		Zone:    "America/New_York",
	}
	w, err := s.Resolve(manila)
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	if got := w.Window.Span(); got != 8*60 {
		t.Fatalf("the shift is %d minutes, want 480 whatever the clocks did", got)
	}
	ny := MustLoadZone("America/New_York")
	if got := w.Window.To.Format(ny); got != "2026-03-08 07:00" {
		t.Fatalf("by the New York wall clock it ends at %s, want 07:00 — the hour that went missing", got)
	}
}

func TestShiftStartingInASkippedHourIsFlagged(t *testing.T) {
	w, err := Shift{
		AgentID: "mika",
		Date:    MustParseDate("2026-03-08"),
		Start:   MustParseClock("02:30"),
		Minutes: 8 * 60,
		Zone:    "America/New_York",
	}.Resolve(MustLoadZone("Asia/Manila"))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	if w.Warning != ClockSkipped {
		t.Fatalf("a shift starting in the hour the clocks skip must be flagged, got %q", w.Warning)
	}
	if w.WarnNote == "" {
		t.Fatal("the flag has to carry an explanation")
	}
}

func TestShiftValidate(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*Shift)
		wantErr bool
	}{
		{"the shift as rostered", func(*Shift) {}, false},
		{"no agent", func(s *Shift) { s.AgentID = "" }, true},
		{"no date", func(s *Shift) { s.Date = Date{} }, true},
		{"no length", func(s *Shift) { s.Minutes = 0 }, true},
		{"a negative length", func(s *Shift) { s.Minutes = -60 }, true},
		{"longer than a day", func(s *Shift) { s.Minutes = 25 * 60 }, true},
		{"exactly a day", func(s *Shift) { s.Minutes = 24 * 60 }, false},
		{"a zone that does not exist", func(s *Shift) { s.Zone = "Asia/Atlantis" }, true},
		{"an empty zone falls back to Manila", func(s *Shift) { s.Zone = "" }, false},
		{"a holiday kind nobody recognises", func(s *Shift) { s.Holiday = "bank" }, true},
		{"a break running past the end", func(s *Shift) {
			s.Breaks = []Break{{AfterMinutes: 8 * 60, Minutes: 120}}
		}, true},
		{"a break with no length", func(s *Shift) { s.Breaks = []Break{{AfterMinutes: 60}} }, true},
		{"a break before the shift starts", func(s *Shift) {
			s.Breaks = []Break{{AfterMinutes: -30, Minutes: 30}}
		}, true},
		{"two breaks on top of each other", func(s *Shift) {
			s.Breaks = []Break{{AfterMinutes: 120, Minutes: 60}, {AfterMinutes: 150, Minutes: 30}}
		}, true},
		{"two breaks that merely touch", func(s *Shift) {
			s.Breaks = []Break{{AfterMinutes: 120, Minutes: 30}, {AfterMinutes: 150, Minutes: 30}}
		}, false},
		{"breaks given out of order are still checked", func(s *Shift) {
			s.Breaks = []Break{{AfterMinutes: 300, Minutes: 60}, {AfterMinutes: 120, Minutes: 240}}
		}, true},
		{"unpaid breaks that eat the whole shift", func(s *Shift) {
			s.Minutes = 120
			s.Breaks = []Break{{AfterMinutes: 0, Minutes: 120}}
		}, true},
		{"too many breaks", func(s *Shift) {
			s.Breaks = nil
			for i := 0; i < MaxBreaksPerShift+1; i++ {
				s.Breaks = append(s.Breaks, Break{AfterMinutes: i * 20, Minutes: 10})
			}
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := graveyard()
			c.change(&s)
			err := s.Validate()
			if c.wantErr && err == nil {
				t.Fatalf("%s should have been refused", c.name)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("%s should have been accepted: %v", c.name, err)
			}
		})
	}
}
