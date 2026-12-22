package roster

import "testing"

func seeded(t *testing.T) *Register {
	t.Helper()
	r := New()
	for _, a := range []Agent{
		{ID: "mika", Name: "Mika R.", Team: "Night", Rate: Rate{Basis: Daily, Amount: 80000}, Active: true},
		{ID: "ben", Name: "Ben S.", Team: "Night", Rate: Rate{Basis: Daily, Amount: 80000}, Active: true},
	} {
		if _, err := r.PutAgent(a); err != nil {
			t.Fatalf("seeding %s: %v", a.ID, err)
		}
	}
	if _, err := r.PutClient(Client{
		ID: "acme", Name: "Acme Support", Zone: "America/New_York",
		Cover: DailyWindow{Start: MustParseClock("09:00"), End: MustParseClock("17:00")}, MinAgents: 2,
	}); err != nil {
		t.Fatalf("seeding the client: %v", err)
	}
	return r
}

func TestPutAgent(t *testing.T) {
	r := New()
	if _, err := r.PutAgent(Agent{Name: "Mika R."}); err != nil {
		t.Fatalf("an agent with a name should get a handle from it: %v", err)
	}
	if got, ok := r.FindAgent("mika-r"); !ok || got.Name != "Mika R." {
		t.Fatalf("the handle came out as something else: %+v", r.Agents)
	}
	if _, err := r.PutAgent(Agent{ID: "ben"}); err == nil {
		t.Fatal("an agent with no name must be refused")
	}
	if _, err := r.PutAgent(Agent{ID: "ben", Name: "Ben", Rate: Rate{Basis: Daily, Amount: MaxRateCentavos + 1}}); err == nil {
		t.Fatal("an implausible wage rate must be refused")
	}
	if _, err := r.PutAgent(Agent{ID: "ben", Name: "Ben", Rate: Rate{Basis: "weekly", Amount: 100}}); err == nil {
		t.Fatal("a wage basis the tool cannot price must be refused")
	}
}

func TestRemoveAgentKeepsTheRecord(t *testing.T) {
	r := seeded(t)
	now := at("2026-01-15 22:00")
	if _, err := r.Record(Event{Kind: Login, AgentID: "mika", At: now}, now); err != nil {
		t.Fatalf("recording: %v", err)
	}
	if err := r.RemoveAgent("mika"); err != nil {
		t.Fatalf("removing an agent with no shifts: %v", err)
	}
	if len(r.Log.Events) != 1 {
		t.Fatal("an agent leaving does not erase their attendance; the log is append-only")
	}
	if err := r.RemoveAgent("nobody"); err == nil {
		t.Fatal("removing an agent who was never here should fail")
	}
}

func TestPutShiftChecksTheRestOfTheRegister(t *testing.T) {
	r := seeded(t)
	base := Shift{
		AgentID: "mika", ClientID: "acme", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
	}
	first, err := r.PutShift(base)
	if err != nil {
		t.Fatalf("the first shift: %v", err)
	}
	if first.ID == "" {
		t.Fatal("a new shift should be given an id")
	}

	if _, err := r.PutShift(Shift{AgentID: "nobody", Date: base.Date, Start: base.Start, Minutes: 60}); err == nil {
		t.Fatal("a shift for an agent who is not on the register must be refused")
	}
	if _, err := r.PutShift(Shift{AgentID: "mika", ClientID: "ghost", Date: MustParseDate("2026-02-01"), Start: base.Start, Minutes: 60}); err == nil {
		t.Fatal("a shift for a client who is not on the register must be refused")
	}

	// The overnight overlap a calendar view hides: a 22:00 shift on the 15th
	// runs into the 16th, so an 06:00 shift on the 16th collides with it even
	// though the two dates look different in a spreadsheet.
	clash := base
	clash.ID = ""
	clash.Date = MustParseDate("2026-01-16")
	clash.Start = MustParseClock("06:00")
	if _, err := r.PutShift(clash); err == nil {
		t.Fatal("an overlapping shift the next morning must be refused")
	}

	// The same hours for a different agent are fine.
	other := clash
	other.AgentID = "ben"
	if _, err := r.PutShift(other); err != nil {
		t.Fatalf("a second agent on the same hours: %v", err)
	}

	// And a shift that merely touches the end of the first is fine.
	touching := base
	touching.ID = ""
	touching.Date = MustParseDate("2026-01-16")
	touching.Start = MustParseClock("07:00")
	touching.Minutes = 4 * 60
	if _, err := r.PutShift(touching); err != nil {
		t.Fatalf("a shift starting the minute the last one ended: %v", err)
	}

	// Editing a shift in place must not collide with itself.
	first.Note = "swapped with Ben"
	if _, err := r.PutShift(first); err != nil {
		t.Fatalf("editing a shift: %v", err)
	}
}

func TestShiftZoneDefaultsToTheClients(t *testing.T) {
	r := seeded(t)
	got, err := r.PutShift(Shift{
		AgentID: "mika", ClientID: "acme", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("09:00"), Minutes: 9 * 60,
	})
	if err != nil {
		t.Fatalf("putting the shift: %v", err)
	}
	if got.Zone != "America/New_York" {
		t.Fatalf("the shift landed in %q; hours sold to a client are written in the client's zone", got.Zone)
	}
}

func TestMeasureAcrossTheRegister(t *testing.T) {
	r := seeded(t)
	if _, err := r.PutShift(Shift{
		ID: "s00001", AgentID: "mika", ClientID: "acme", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
		Breaks: []Break{{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60}},
	}); err != nil {
		t.Fatalf("rostering: %v", err)
	}
	for _, e := range []struct {
		kind EventKind
		at   string
	}{
		{Login, "2026-01-15 22:10"},
		{BreakStart, "2026-01-16 02:00"},
		{BreakEnd, "2026-01-16 03:00"},
		{Logout, "2026-01-16 07:00"},
	} {
		if _, err := r.Record(Event{Kind: e.kind, AgentID: "mika", At: at(e.at)}, at(e.at)); err != nil {
			t.Fatalf("recording %s: %v", e.kind, err)
		}
	}

	rows := r.Measure(Filter{From: MustParseDate("2026-01-15"), To: MustParseDate("2026-01-15")}, 0)
	if len(rows) != 1 {
		t.Fatalf("expected one measured shift, got %d", len(rows))
	}
	if rows[0].LateBy != 10 || rows[0].AdheredMinutes != 470 {
		t.Fatalf("ten minutes late should cost ten minutes of cover: %+v", rows[0])
	}

	// The date filter has to catch a shift by the day it starts, and a shift
	// that runs into the next day must not vanish from either day's report.
	if got := r.Measure(Filter{From: MustParseDate("2026-01-16"), To: MustParseDate("2026-01-16")}, 0); len(got) != 1 {
		t.Fatalf("a shift that ends on the 16th should still appear in the 16th's report, got %d rows", len(got))
	}
	if got := r.Measure(Filter{From: MustParseDate("2026-01-17"), To: MustParseDate("2026-01-17")}, 0); len(got) != 0 {
		t.Fatalf("nothing is rostered on the 17th, got %d rows", len(got))
	}

	lines, err := r.ByAgent(Filter{}, 0)
	if err != nil {
		t.Fatalf("rolling up by agent: %v", err)
	}
	if len(lines) != 1 || lines[0].AgentID != "mika" {
		t.Fatalf("the per-agent roll-up came out as %+v", lines)
	}
	if lines[0].Pay.NightMinutes != 410 {
		t.Fatalf("night minutes = %d, want 410 — 22:10 to 02:00 and 03:00 to 06:00", lines[0].Pay.NightMinutes)
	}
}

func TestCoverageFindsTheGap(t *testing.T) {
	r := seeded(t)
	// Acme needs two heads 09:00–17:00 New York. Only one agent is rostered,
	// and only for part of it.
	if _, err := r.PutShift(Shift{
		AgentID: "mika", ClientID: "acme", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("09:00"), Minutes: 4 * 60, Zone: "America/New_York",
	}); err != nil {
		t.Fatalf("rostering: %v", err)
	}

	rows, err := r.Coverage("acme", MustParseDate("2026-01-15"), MustParseDate("2026-01-15"), 0)
	if err != nil {
		t.Fatalf("checking coverage: %v", err)
	}
	if len(rows) != 16 {
		t.Fatalf("an eight-hour window in half hours is 16 rows, got %d", len(rows))
	}
	short, uncovered := 0, 0
	for _, row := range rows {
		if row.Short > 0 {
			short++
		}
		if row.Uncovered {
			uncovered++
		}
	}
	if short != 16 {
		t.Fatalf("every interval is short of the two heads sold, got %d", short)
	}
	if uncovered != 8 {
		t.Fatalf("the last four hours have nobody rostered at all, want 8 intervals, got %d", uncovered)
	}

	if _, err := r.Coverage("ghost", MustParseDate("2026-01-15"), MustParseDate("2026-01-15"), 0); err == nil {
		t.Fatal("a client who is not on the register has no cover to check")
	}
	if _, err := r.Coverage("acme", MustParseDate("2026-01-15"), MustParseDate("2026-01-14"), 0); err == nil {
		t.Fatal("a backwards date range must be refused")
	}
	if _, err := r.Coverage("acme", MustParseDate("2026-01-15"), MustParseDate("2026-06-15"), 0); err == nil {
		t.Fatal("a range of months at half-hour resolution must be refused rather than attempted")
	}
}

func TestRestWarningsCountTheClockNotTheCalendar(t *testing.T) {
	r := seeded(t)
	// Seven consecutive nights, each 22:00 to 07:00 — six dates on a calendar
	// look clear, but there is never a whole day off.
	for i := 0; i < 7; i++ {
		if _, err := r.PutShift(Shift{
			AgentID: "mika", ClientID: "acme",
			Date:  MustParseDate("2026-01-15").AddDays(i),
			Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
		}); err != nil {
			t.Fatalf("rostering night %d: %v", i, err)
		}
	}
	warnings := r.RestWarnings(Filter{})
	if len(warnings) != 1 {
		t.Fatalf("seven nights in a row should raise one warning, got %d: %+v", len(warnings), warnings)
	}
	if warnings[0].Days != 7 || warnings[0].AgentID != "mika" {
		t.Fatalf("the warning reads %+v", warnings[0])
	}

	// Ben works six nights, has a clear day, then works again: no warning.
	for _, i := range []int{0, 1, 2, 3, 4, 5, 7, 8} {
		if _, err := r.PutShift(Shift{
			AgentID: "ben", ClientID: "acme",
			Date:  MustParseDate("2026-02-01").AddDays(i),
			Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
		}); err != nil {
			t.Fatalf("rostering Ben's night %d: %v", i, err)
		}
	}
	for _, w := range r.RestWarnings(Filter{AgentID: "ben"}) {
		t.Fatalf("a clear day in the middle is the rest Article 91 asks for: %+v", w)
	}
}

func TestPolicyValidate(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*Policy)
		wantErr bool
	}{
		{"the statutory defaults", func(*Policy) {}, false},
		{"a shop that pays above the floor", func(p *Policy) { p.NightDiffBP = 1500; p.OvertimeBP = 3000 }, false},
		{"a night differential below the statutory ten per cent", func(p *Policy) { p.NightDiffBP = 500 }, true},
		{"an overtime premium below twenty-five per cent", func(p *Policy) { p.OvertimeBP = 2000 }, true},
		{"a rest-day premium below thirty per cent", func(p *Policy) { p.RestDayPremiumBP = 1000 }, true},
		{"a holiday premium below a hundred per cent", func(p *Policy) { p.RegularHolidayBP = 5000 }, true},
		{"a special day on a rest day below fifty per cent", func(p *Policy) { p.SpecialRestDayBP = 3000 }, true},
		{"a holiday on a rest day below thirty per cent", func(p *Policy) { p.HolidayRestDayBP = 1000 }, true},
		{"a file that predates both of those", func(p *Policy) { p.SpecialRestDayBP, p.HolidayRestDayBP = 0, 0 }, false},
		{"a rate typed as a hundredfold", func(p *Policy) { p.NightDiffBP = 1000000 }, true},
		{"a working day longer than the eight hours the Code allows", func(p *Policy) { p.NormalDayMinutes = 600 }, true},
		{"a shorter normal day, which an employer may set", func(p *Policy) { p.NormalDayMinutes = 420 }, false},
		{"a reporting interval nobody reports on", func(p *Policy) { p.IntervalMinutes = 7 }, true},
		{"an adherence target above a hundred per cent", func(p *Policy) { p.AdherenceTargetBP = 12000 }, true},
		{"a grace window of four hours", func(p *Policy) { p.LateGraceMinutes = 300 }, true},
		{"a home zone that does not exist", func(p *Policy) { p.HomeZone = "Asia/Atlantis" }, true},
		{"a night window with nothing in it", func(p *Policy) {
			p.NightWindow = DailyWindow{Start: 100, End: 100}
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := DefaultPolicy()
			c.change(&p)
			err := p.Validate()
			if c.wantErr && err == nil {
				t.Fatalf("%s should have been refused", c.name)
			}
			if !c.wantErr && err != nil {
				t.Fatalf("%s should have been accepted: %v", c.name, err)
			}
		})
	}
}

func TestSlug(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Mika R.", "mika-r"},
		{"  ACME Support ", "acme-support"},
		{"night_team", "night-team"},
		{"a--b", "a-b"},
		{"!!!", ""},
		{"Agent 007", "agent-007"},
	} {
		if got := slug(c.in); got != c.want {
			t.Fatalf("slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNormaliseRepairsAnOlderFile(t *testing.T) {
	r := &Register{
		Shifts: []Shift{{ID: "s00007", AgentID: "mika", Date: MustParseDate("2026-01-15"), Start: 0, Minutes: 480}},
		Log:    &Log{Events: []Event{{Kind: Login, AgentID: "mika", At: at("2026-01-15 22:00")}}},
	}
	r.Normalise()
	if r.Policy.NightDiffBP != NightDiffFloorBP {
		t.Fatal("a file with no settings has to come back at the statutory floors, not at zero")
	}
	if r.Shifts[0].Zone == "" {
		t.Fatal("a shift with no zone has to be read in the agents' own zone")
	}
	if r.NextShiftSeq != 8 {
		t.Fatalf("the next shift id is %d; it must never reuse s00007", r.NextShiftSeq)
	}
	if r.Log.Events[0].Seq != 1 || r.Log.NextSeq != 2 {
		t.Fatalf("the log's sequence numbers were not repaired: %+v", r.Log)
	}
}

// put rosters one of mika's shifts in Manila time.
func put(t *testing.T, r *Register, client, start string, minutes int, change func(*Shift)) {
	t.Helper()
	s := Shift{AgentID: "mika", ClientID: client, Date: MustParseDate(start[:10]), Start: MustParseClock(start[11:]), Minutes: minutes, Zone: "Asia/Manila"}
	if change != nil {
		change(&s)
	}
	if _, err := r.PutShift(s); err != nil {
		t.Fatalf("rostering %s: %v", start, err)
	}
}

func clock(t *testing.T, r *Register, entries ...[2]string) {
	t.Helper()
	for _, e := range entries {
		if _, err := r.Record(Event{Kind: EventKind(e[0]), AgentID: "mika", At: at(e[1])}, at(e[1])); err != nil {
			t.Fatalf("recording %v: %v", e, err)
		}
	}
}

// Every worked minute counts for one shift. The published version counted each
// night again on the nights either side of it, which nearly doubled a week.
func TestHoursOnConsecutiveNightsAreCountedOnce(t *testing.T) {
	r := seeded(t)
	for _, day := range []string{"12", "13", "14", "15"} {
		put(t, r, "", "2026-01-"+day+" 22:00", 480, nil)
	}
	clock(t, r,
		[2]string{"login", "2026-01-12 22:20"}, [2]string{"logout", "2026-01-13 06:00"},
		// Nobody on the 13th.
		[2]string{"login", "2026-01-14 21:50"}, // never logged out
		[2]string{"login", "2026-01-15 22:00"}, [2]string{"logout", "2026-01-16 08:00"})

	rows := r.Measure(Filter{}, 0)
	want := []struct {
		payable, late int
		absent, open  bool
	}{{460, 20, false, false}, {0, 0, true, false}, {490, 0, false, true}, {600, 0, false, false}}
	for i, w := range want {
		got := rows[i]
		if got.PayableMinutes != w.payable || got.LateBy != w.late || got.Absent != w.absent || got.OpenSession != w.open {
			t.Errorf("night %d: payable %d late %d absent %t open %t, want %+v", i+1, got.PayableMinutes, got.LateBy, got.Absent, got.OpenSession, w)
		}
	}
}

func TestOneLoginAcrossTwoClientsIsSplitAndOvertimeIsTheDays(t *testing.T) {
	r := seeded(t)
	put(t, r, "acme", "2026-01-15 08:00", 300, nil)
	put(t, r, "", "2026-01-15 13:00", 300, nil)
	clock(t, r, [2]string{"login", "2026-01-15 08:00"},
		[2]string{"break-start", "2026-01-15 12:45"}, [2]string{"break-end", "2026-01-15 13:15"},
		[2]string{"logout", "2026-01-15 18:30"})

	check := func(f Filter, want [][2]int) {
		t.Helper()
		pay, err := r.Pay(f, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(pay) != len(want) {
			t.Fatalf("%d rows, want %d", len(pay), len(want))
		}
		for i, w := range want {
			if pay[i].OrdinaryMinutes != w[0] || pay[i].OvertimeMinutes != w[1] {
				t.Errorf("row %d: %d ordinary and %d overtime, want %v", i, pay[i].OrdinaryMinutes, pay[i].OvertimeMinutes, w)
			}
		}
	}
	// Ten hours less the break: 285 minutes, then 315, and 120 past eight hours.
	check(Filter{}, [][2]int{{285, 0}, {195, 120}})
	// One client's report still knows about the hours for the other.
	check(Filter{ClientID: "acme"}, [][2]int{{285, 0}})

	r.Shifts = r.Shifts[:1]
	check(Filter{}, [][2]int{{480, 120}})
}

// A night that runs into a holiday is two rows that meet at midnight, and it is
// still one working day for the eight hours.
func TestANightIntoAHolidayIsPricedByTheDayEachHourFallsOn(t *testing.T) {
	r := seeded(t)
	put(t, r, "", "2025-12-24 21:00", 180, nil)
	put(t, r, "", "2025-12-25 00:00", 420, func(s *Shift) { s.Holiday = RegularHoliday })
	clock(t, r, [2]string{"login", "2025-12-24 21:00"}, [2]string{"logout", "2025-12-25 07:00"})
	pay, err := r.Pay(Filter{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 3 h at 100% + 2 night hours; 5 h at 200%, 2 h at 260%, night until 06:00.
	if len(pay) != 2 || pay[0].Total != 32000 || pay[1].Total != 100000+52000+10000+2600 {
		t.Errorf("got %+v", pay)
	}
}

// Semi-monthly periods: the night of the 15th ends on the 16th and is paid once.
func TestANightAtThePeriodEndIsPaidOnce(t *testing.T) {
	r := seeded(t)
	put(t, r, "", "2026-01-15 22:00", 480, nil)
	clock(t, r, [2]string{"login", "2026-01-15 22:00"}, [2]string{"logout", "2026-01-16 06:00"})
	for _, c := range []struct {
		from, to string
		rows     int
	}{{"2026-01-01", "2026-01-15", 1}, {"2026-01-16", "2026-01-31", 0}} {
		pay, err := r.Pay(Filter{From: MustParseDate(c.from), To: MustParseDate(c.to)}, 0)
		if err != nil || len(pay) != c.rows {
			t.Errorf("%s to %s: %d rows, %v; want %d", c.from, c.to, len(pay), err, c.rows)
		}
	}
}
