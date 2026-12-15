package roster

import "testing"

// A graveyard shift on the Manila clock: 22:00 to 07:00 with an unpaid hour
// off at 02:00. Eight paid hours, which is what adherence is measured against.
func nightShift() Shift {
	return Shift{
		ID:       "s00001",
		AgentID:  "mika",
		ClientID: "acme",
		Date:     MustParseDate("2026-01-15"),
		Start:    MustParseClock("22:00"),
		Minutes:  9 * 60,
		Zone:     "Asia/Manila",
		Breaks:   []Break{{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60}},
	}
}

func clockings(pairs ...[2]string) []Event {
	out := []Event{}
	for i, pair := range pairs {
		kind, err := ParseEventKind(pair[0])
		if err != nil {
			panic(err)
		}
		out = append(out, Event{Seq: i + 1, Kind: kind, AgentID: "mika", At: at(pair[1])})
	}
	return out
}

func TestMeasure(t *testing.T) {
	cases := []struct {
		name string
		in   []Event

		wantScheduled int
		wantInSeat    int
		wantAdhered   int
		wantShrinkage int
		wantLate      int
		wantEarlyOut  int
		wantAway      int
		wantAbsent    int
		wantExtra     int
		wantAdherence int
		wantOnTime    bool
		wantIsAbsent  bool
	}{
		{
			name: "a shift worked exactly as rostered",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantInSeat: 480, wantAdhered: 480,
			wantAdherence: 10000, wantOnTime: true,
		},
		{
			name: "three minutes late is inside the grace window and costs three minutes of cover",
			in: clockings([2]string{"login", "2026-01-15 22:03"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantInSeat: 477, wantAdhered: 477, wantShrinkage: 3, wantLate: 3,
			wantAdherence: 9938, wantOnTime: true,
		},
		{
			name: "twenty minutes late is past it",
			in: clockings([2]string{"login", "2026-01-15 22:20"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantInSeat: 460, wantAdhered: 460, wantShrinkage: 20, wantLate: 20,
			wantAdherence: 9583,
		},
		{
			name: "logging out an hour early",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 06:00"}),
			wantScheduled: 480, wantInSeat: 420, wantAdhered: 420, wantShrinkage: 60, wantEarlyOut: 60,
			wantAdherence: 8750, wantOnTime: true,
		},
		{
			name: "away in the middle of the shift",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"logout", "2026-01-15 23:00"},
				[2]string{"login", "2026-01-16 00:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantInSeat: 420, wantAdhered: 420, wantShrinkage: 60, wantAway: 60,
			wantAdherence: 8750, wantOnTime: true,
		},
		{
			name:          "never turned up",
			in:            nil,
			wantScheduled: 480, wantShrinkage: 480, wantAbsent: 480, wantIsAbsent: true,
			wantAdherence: 0,
		},
		{
			name: "the break taken an hour late costs an hour of adherence and earns nothing back",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 03:00"},
				[2]string{"break-end", "2026-01-16 04:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			// 02:00-03:00 was rostered off and worked; 03:00-04:00 was rostered
			// on and taken off. Conformance is still 100%; adherence is not.
			wantScheduled: 480, wantInSeat: 480, wantAdhered: 420, wantShrinkage: 60, wantAway: 60,
			wantExtra: 60, wantAdherence: 8750, wantOnTime: true,
		},
		{
			name: "staying two hours past the end",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 09:00"}),
			wantScheduled: 480, wantInSeat: 600, wantAdhered: 480, wantExtra: 120,
			wantAdherence: 10000, wantOnTime: true,
		},
		{
			name: "coming in an hour early and leaving on time",
			in: clockings([2]string{"login", "2026-01-15 21:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantInSeat: 540, wantAdhered: 480, wantExtra: 60,
			wantAdherence: 10000, wantOnTime: true,
		},
		{
			name: "half the shift worked, the other half missing from the middle",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"logout", "2026-01-16 00:00"},
				[2]string{"login", "2026-01-16 05:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			// The rostered break at 02:00 falls inside the stretch the agent
			// was away, so it is not double counted as shrinkage.
			wantScheduled: 480, wantInSeat: 240, wantAdhered: 240, wantShrinkage: 240, wantAway: 240,
			wantAdherence: 5000, wantOnTime: true,
		},
	}

	policy := DefaultPolicy()
	home := MustLoadZone(policy.HomeZone)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, err := nightShift().Resolve(home)
			if err != nil {
				t.Fatalf("resolving: %v", err)
			}
			got := Measure(w, c.in, w.Window.To, policy)

			for _, check := range []struct {
				what string
				got  int
				want int
			}{
				{"scheduled minutes", got.ScheduledMinutes, c.wantScheduled},
				{"in-seat minutes", got.InSeatMinutes, c.wantInSeat},
				{"adhered minutes", got.AdheredMinutes, c.wantAdhered},
				{"shrinkage minutes", got.ShrinkageMinutes, c.wantShrinkage},
				{"late minutes", got.LateMinutes, c.wantLate},
				{"early-out minutes", got.EarlyOutMinutes, c.wantEarlyOut},
				{"away minutes", got.AwayMinutes, c.wantAway},
				{"absent minutes", got.AbsentMinutes, c.wantAbsent},
				{"extra minutes", got.ExtraMinutes, c.wantExtra},
				{"adherence", got.AdherenceBP, c.wantAdherence},
			} {
				if check.got != check.want {
					t.Errorf("%s = %d, want %d", check.what, check.got, check.want)
				}
			}
			if got.OnTime != c.wantOnTime {
				t.Errorf("on time = %v, want %v", got.OnTime, c.wantOnTime)
			}
			if got.Absent != c.wantIsAbsent {
				t.Errorf("absent = %v, want %v", got.Absent, c.wantIsAbsent)
			}
			// The four shapes of shrinkage must account for all of it, or a
			// report shows a gap it cannot explain.
			if sum := got.LateMinutes + got.EarlyOutMinutes + got.AwayMinutes + got.AbsentMinutes; sum != got.ShrinkageMinutes {
				t.Errorf("the shrinkage breakdown adds to %d but the total is %d", sum, got.ShrinkageMinutes)
			}
			// Adhered plus shrinkage is the whole rostered time, always.
			if sum := got.AdheredMinutes + got.ShrinkageMinutes; sum != got.ScheduledMinutes {
				t.Errorf("adhered plus shrinkage is %d, but %d minutes were rostered", sum, got.ScheduledMinutes)
			}
		})
	}
}

func TestConformanceAndAdherenceDiffer(t *testing.T) {
	// The whole shift worked, two hours late. The hours add up; the cover does
	// not. A shop that reports only one of these manages the wrong thing.
	policy := DefaultPolicy()
	w, err := nightShift().Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	got := Measure(w, clockings(
		[2]string{"login", "2026-01-16 00:00"},
		[2]string{"break-start", "2026-01-16 04:00"},
		[2]string{"break-end", "2026-01-16 05:00"},
		[2]string{"logout", "2026-01-16 09:00"},
	), at("2026-01-16 09:00"), policy)

	if got.ConformanceBP != 10000 {
		t.Fatalf("conformance = %s, want 100%% — the full eight hours were worked", Percent(got.ConformanceBP))
	}
	// Two rostered hours had nobody in them at the front, and the break was
	// taken an hour after the one that was rostered, costing another.
	if got.AdherenceBP != 6250 {
		t.Fatalf("adherence = %s, want 62.5%% — three of the eight rostered hours had nobody in them", Percent(got.AdherenceBP))
	}
	if got.LateBy != 120 {
		t.Fatalf("late by %d minutes, want 120", got.LateBy)
	}
	if got.StayedLateBy != 120 {
		t.Fatalf("stayed late by %d minutes, want 120", got.StayedLateBy)
	}
}

func TestMeasureCarriesTheClockWarningThrough(t *testing.T) {
	// An agent cannot be late for a shift whose start time does not exist. The
	// warning has to reach the report, not stop at the roster.
	s := nightShift()
	s.Date = MustParseDate("2026-03-08")
	s.Start = MustParseClock("02:30")
	s.Zone = "America/New_York"
	w, err := s.Resolve(MustLoadZone(HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	got := Measure(w, nil, w.Window.To, DefaultPolicy())
	if got.ClockWarning != ClockSkipped || got.WarnNote == "" {
		t.Fatalf("the report must carry the clock warning, got %q", got.ClockWarning)
	}
}

func TestOpenSessionIsCountedOnlyToTheCutOff(t *testing.T) {
	policy := DefaultPolicy()
	w, err := nightShift().Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	// Half way through the shift, logged in, nothing else recorded yet.
	now := at("2026-01-16 02:00")
	got := Measure(w, clockings([2]string{"login", "2026-01-15 22:00"}), now, policy)
	if !got.OpenSession {
		t.Fatal("a login with no logout is an open session and has to be flagged")
	}
	if got.InSeatMinutes != 240 {
		t.Fatalf("in seat for %d minutes, want the 240 up to the cut-off and not a minute invented past it", got.InSeatMinutes)
	}
}

func TestBasisPoints(t *testing.T) {
	cases := []struct {
		part, whole, want int
	}{
		{480, 480, 10000},
		{0, 480, 0},
		{240, 480, 5000},
		{477, 480, 9938},
		{460, 480, 9583},
		{1, 3, 3333},
		{2, 3, 6667},
		{5, 480, 104},
		{0, 0, 0},
	}
	for _, c := range cases {
		if got := BasisPoints(c.part, c.whole); got != c.want {
			t.Fatalf("BasisPoints(%d, %d) = %d, want %d", c.part, c.whole, got, c.want)
		}
	}
}

func TestPercent(t *testing.T) {
	for _, c := range []struct {
		bp   int
		want string
	}{
		{10000, "100%"}, {9000, "90%"}, {9938, "99.38%"}, {1000, "10%"}, {2500, "25%"}, {9950, "99.5%"},
	} {
		if got := Percent(c.bp); got != c.want {
			t.Fatalf("Percent(%d) = %q, want %q", c.bp, got, c.want)
		}
	}
}

func TestBucketGridIsAlignedToTheClock(t *testing.T) {
	policy := DefaultPolicy()
	home := MustLoadZone(policy.HomeZone)
	// A shift starting at 22:07 still reports on the half hour, or two days'
	// reports cannot be laid side by side.
	s := nightShift()
	s.Start = MustParseClock("22:07")
	w, err := s.Resolve(home)
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	grid := BucketGrid(w.Window, policy.IntervalMinutes)
	if len(grid) == 0 {
		t.Fatal("the grid is empty")
	}
	for _, slot := range grid {
		_, c := slot.From.In(home)
		if int(c)%policy.IntervalMinutes != 0 {
			t.Fatalf("an interval starts at %s, which is not on the half hour", c)
		}
	}
	if grid[0].From > w.Window.From || grid[len(grid)-1].To < w.Window.To {
		t.Fatal("the grid has to cover the whole shift")
	}
}

func TestIntervalsReportShowsWhereTheGapWas(t *testing.T) {
	policy := DefaultPolicy()
	home := MustLoadZone(policy.HomeZone)
	w, err := nightShift().Resolve(home)
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	// Logged in on time, away from 03:00 to 04:00, back until the end.
	events := clockings(
		[2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
		[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 03:00"},
		[2]string{"login", "2026-01-16 04:00"}, [2]string{"logout", "2026-01-16 07:00"},
	)
	measured := Measure(w, events, w.Window.To, policy)
	sessions := BuildSessions(events, w.Window.To)
	inSeat := sessions.LoggedIn.Subtract(sessions.Breaks)
	buckets := measured.Intervals(w.Paid, inSeat, policy)

	byLabel := map[string]Bucket{}
	for _, b := range buckets {
		byLabel[b.Label(policy.HomeZone)] = b
	}
	if got := byLabel["23:00"]; got.AdherenceBP != 10000 {
		t.Fatalf("the 23:00 interval reads %s, want 100%%", Percent(got.AdherenceBP))
	}
	if got := byLabel["02:00"]; got.ScheduledMinutes != 0 {
		t.Fatalf("the 02:00 interval is rostered off, got %d scheduled minutes", got.ScheduledMinutes)
	}
	if got := byLabel["03:00"]; got.AdherenceBP != 0 || got.ScheduledMinutes != 30 {
		t.Fatalf("the 03:00 interval should be rostered and empty, got %d scheduled and %s", got.ScheduledMinutes, Percent(got.AdherenceBP))
	}
	if got := byLabel["04:00"]; got.AdherenceBP != 10000 {
		t.Fatalf("the 04:00 interval reads %s, want 100%%", Percent(got.AdherenceBP))
	}
	// And the grid has to agree with the shift total it was built from.
	total := 0
	for _, b := range buckets {
		total += b.AdheredMinutes
	}
	if total != measured.AdheredMinutes {
		t.Fatalf("the intervals add to %d adhered minutes but the shift measured %d", total, measured.AdheredMinutes)
	}
}

func TestSummariseWeightsByMinutesNotByShift(t *testing.T) {
	// A four-hour shift at 50% and a twelve-hour shift at 100% is not 75%.
	rows := []Adherence{
		{ScheduledMinutes: 240, AdheredMinutes: 120, ShrinkageMinutes: 120, AwayMinutes: 120, InSeatMinutes: 120},
		{ScheduledMinutes: 720, AdheredMinutes: 720, ShrinkageMinutes: 0, InSeatMinutes: 720},
	}
	got := Summarise(rows, DefaultPolicy())
	if got.AdherenceBP != 8750 {
		t.Fatalf("adherence = %s, want 87.5%% — 840 adhered minutes out of 960", Percent(got.AdherenceBP))
	}
	if got.Shifts != 2 || got.ShrinkageMinutes != 120 {
		t.Fatalf("the summary lost a row: %+v", got)
	}
}

func TestGradeAgainst(t *testing.T) {
	target := DefaultPolicy().AdherenceTargetBP
	for _, c := range []struct {
		bp       int
		measured bool
		want     Grade
	}{
		{10000, true, GradeGood},
		{9000, true, GradeGood},
		{8600, true, GradeNear},
		{8499, true, GradeBad},
		{0, true, GradeBad},
		{0, false, GradeNone},
	} {
		if got := GradeAgainst(c.bp, target, c.measured); got != c.want {
			t.Fatalf("GradeAgainst(%d) = %q, want %q", c.bp, got, c.want)
		}
	}
}

func TestOnlyTheElapsedPartOfAShiftIsMeasured(t *testing.T) {
	// An agent cannot be late for a shift that has not started, and a roster
	// published for next week is not a week of absences. This is the bug that
	// makes a live board read 50% adherence at the start of the evening.
	policy := DefaultPolicy()
	w, err := nightShift().Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}

	cases := []struct {
		name           string
		cutOff         string
		in             []Event
		wantNotStarted bool
		wantScheduled  int
		wantAdhered    int
		wantAbsent     bool
		wantGrade      Grade
	}{
		{
			name: "hours before it starts", cutOff: "2026-01-15 18:00",
			wantNotStarted: true, wantGrade: GradeNone,
		},
		{
			name: "the minute it starts", cutOff: "2026-01-15 22:00",
			wantNotStarted: true, wantGrade: GradeNone,
		},
		{
			name: "an hour in, logged in on time", cutOff: "2026-01-15 23:00",
			in:            clockings([2]string{"login", "2026-01-15 22:00"}),
			wantScheduled: 60, wantAdhered: 60, wantGrade: GradeGood,
		},
		{
			name: "an hour in, nobody has logged in", cutOff: "2026-01-15 23:00",
			wantScheduled: 60, wantAbsent: true, wantGrade: GradeBad,
		},
		{
			name: "after it is over", cutOff: "2026-01-16 07:00",
			in: clockings([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			wantScheduled: 480, wantAdhered: 480, wantGrade: GradeGood,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Measure(w, c.in, at(c.cutOff), policy)
			if got.NotStarted != c.wantNotStarted {
				t.Fatalf("not started = %v, want %v", got.NotStarted, c.wantNotStarted)
			}
			if got.ScheduledMinutes != c.wantScheduled {
				t.Fatalf("scheduled minutes = %d, want %d", got.ScheduledMinutes, c.wantScheduled)
			}
			if got.AdheredMinutes != c.wantAdhered {
				t.Fatalf("adhered minutes = %d, want %d", got.AdheredMinutes, c.wantAdhered)
			}
			if got.Absent != c.wantAbsent {
				t.Fatalf("absent = %v, want %v", got.Absent, c.wantAbsent)
			}
			if got.Grade != c.wantGrade {
				t.Fatalf("grade = %q, want %q", got.Grade, c.wantGrade)
			}
		})
	}
}

func TestASummaryOfNextWeekIsNotAWeekOfNoShows(t *testing.T) {
	policy := DefaultPolicy()
	w, err := nightShift().Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	worked := Measure(w, clockings(
		[2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
		[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"},
	), w.Window.To, policy)
	future := Measure(w, nil, at("2026-01-15 12:00"), policy)

	got := Summarise([]Adherence{worked, future}, policy)
	if got.Shifts != 2 {
		t.Fatalf("both shifts belong in the count, got %d", got.Shifts)
	}
	if got.AdherenceBP != 10000 {
		t.Fatalf("adherence = %s, want 100%% — the unstarted shift must not drag it down", Percent(got.AdherenceBP))
	}
	if got.Absences != 0 {
		t.Fatalf("%d absences counted; nobody has failed to turn up for a shift that has not started", got.Absences)
	}
}
