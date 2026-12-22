package roster

import "testing"

func TestParseCentavos(t *testing.T) {
	cases := []struct {
		in      string
		want    Centavos
		wantErr bool
	}{
		{"750", 75000, false},
		{"750.00", 75000, false},
		{"750.5", 75050, false},
		{"750.55", 75055, false},
		{"1,250.75", 125075, false},
		{"₱ 645.00", 64500, false},
		{"0", 0, false},
		{"", 0, false},
		{".50", 50, false},
		{"750.555", 0, true},
		{"seven fifty", 0, true},
		{"750.5x", 0, true},
	}
	for _, c := range cases {
		got, err := ParseCentavos(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("ParseCentavos(%q) = %v, wanted an error", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseCentavos(%q) returned %v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("ParseCentavos(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestCentavosString(t *testing.T) {
	for _, c := range []struct {
		in   Centavos
		want string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{75000, "750.00"},
		{75055, "750.55"},
		{125075, "1,250.75"},
		{100000000, "1,000,000.00"},
		{-75000, "-750.00"},
	} {
		if got := c.in.String(); got != c.want {
			t.Fatalf("%d renders as %q, want %q", int64(c.in), got, c.want)
		}
	}
}

func TestRatePayDividesOnceAtTheEnd(t *testing.T) {
	// 645 pesos a day over eight hours is 80.625 pesos an hour, which is not a
	// whole number of centavos. Pricing an hour of it must not be rounded
	// twice: the figures below are the exact arithmetic, rounded only once.
	daily := Rate{Basis: Daily, Amount: 64500}
	cases := []struct {
		name    string
		minutes int
		bp      int
		want    Centavos
	}{
		{"a whole day at the plain rate", 480, 10000, 64500},
		{"an hour at the plain rate", 60, 10000, 8063},
		{"a minute at the plain rate", 1, 10000, 134},
		{"an hour of night differential at ten per cent", 60, 1000, 806},
		{"an hour of overtime at a hundred and twenty-five per cent", 60, 12500, 10078},
		{"no minutes at all", 0, 12500, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := daily.Pay(c.minutes, c.bp, 480); got != c.want {
				t.Fatalf("%d minutes at %s = %s, want %s", c.minutes, Percent(c.bp), got, c.want)
			}
		})
	}

	// Eight hours priced an hour at a time must come to the same as the day,
	// give or take the single centavo that the rate itself cannot express.
	var piecewise Centavos
	for i := 0; i < 8; i++ {
		piecewise += daily.Pay(60, 10000, 480)
	}
	if diff := piecewise - daily.Pay(480, 10000, 480); diff > 4 || diff < -4 {
		t.Fatalf("eight hourly slices come to %s against %s for the day", piecewise, daily.Pay(480, 10000, 480))
	}

	hourly := Rate{Basis: Hourly, Amount: 8063}
	if got := hourly.Pay(60, 10000, 480); got != 8063 {
		t.Fatalf("an hourly rate priced for an hour = %s, want 80.63", got)
	}
	if got := hourly.Pay(90, 10000, 480); got != 12095 {
		t.Fatalf("an hour and a half = %s, want 120.95 — half-up on the half centavo", got)
	}
}

func TestCompound(t *testing.T) {
	for _, c := range []struct {
		a, b, want int
	}{
		{10000, 10000, 10000},
		{10000, 12500, 12500},
		{13000, 13000, 16900},
		{20000, 13000, 26000},
		{13000, 1000, 1300},
		{10000, 1000, 1000},
	} {
		if got := compound(c.a, c.b); got != c.want {
			t.Fatalf("compound(%d, %d) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestLastMinutes(t *testing.T) {
	cases := []struct {
		name string
		in   Intervals
		n    int
		want Intervals
	}{
		{"none", Intervals{iv(0, 480)}, 0, Intervals{}},
		{"part of one stretch", Intervals{iv(0, 480)}, 60, Intervals{iv(420, 480)}},
		{"the whole stretch", Intervals{iv(0, 480)}, 480, Intervals{iv(0, 480)}},
		{"more than there is", Intervals{iv(0, 480)}, 600, Intervals{iv(0, 480)}},
		{"across a break, taken from the end", Intervals{iv(0, 240), iv(300, 540)}, 300,
			Intervals{iv(180, 240), iv(300, 540)}},
		{"exactly the last stretch", Intervals{iv(0, 240), iv(300, 540)}, 240, Intervals{iv(300, 540)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertShape(t, "lastMinutes", lastMinutes(c.in, c.n), c.want)
		})
	}
}

// priced measures a shift against a run of clockings and prices it.
func priced(t *testing.T, s Shift, rate Rate, policy Policy, events []Event) ShiftPay {
	t.Helper()
	w, err := s.Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	measured := Measure(w, events, w.Window.To, policy)
	out, err := PriceShift(measured, s, rate, policy)
	if err != nil {
		t.Fatalf("pricing: %v", err)
	}
	return out
}

func TestNightDifferentialMinutes(t *testing.T) {
	policy := DefaultPolicy()
	rate := Rate{Basis: Daily, Amount: 64500}

	cases := []struct {
		name         string
		start        string
		minutes      int
		breakAfter   int
		breakMinutes int
		loginAt      string
		logoutAt     string
		wantPayable  int
		wantNight    int
		wantOrdinary int
		wantOvertime int
		wantNightOT  int
	}{
		{
			name:  "a graveyard shift worked as rostered: eight of the nine hours are night",
			start: "22:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 22:00", logoutAt: "2026-01-16 07:00",
			wantPayable: 480, wantNight: 420, wantOrdinary: 480,
		},
		{
			name:  "a day shift earns no differential at all",
			start: "09:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 09:00", logoutAt: "2026-01-15 18:00",
			wantPayable: 480, wantNight: 0, wantOrdinary: 480,
		},
		{
			name:  "an evening shift catches the hours after ten, less the unpaid hour off inside them",
			start: "18:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 18:00", logoutAt: "2026-01-16 03:00",
			wantPayable: 480, wantNight: 240, wantOrdinary: 480,
		},
		{
			name:  "a shift ending at six catches the window to the minute",
			start: "21:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 21:00", logoutAt: "2026-01-16 06:00",
			wantPayable: 480, wantNight: 420, wantOrdinary: 480,
		},
		{
			name:  "two hours past the end of a graveyard shift is overtime, and the first of them is still night",
			start: "22:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 22:00", logoutAt: "2026-01-16 09:00",
			wantPayable: 600, wantNight: 420, wantOrdinary: 480, wantOvertime: 120, wantNightOT: 0,
		},
		{
			name:  "coming in two hours early puts the overtime at the end, not the start",
			start: "22:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 20:00", logoutAt: "2026-01-16 07:00",
			wantPayable: 600, wantNight: 420, wantOrdinary: 480, wantOvertime: 120, wantNightOT: 60,
		},
		{
			name:  "half a shift worked is half a shift paid",
			start: "22:00", minutes: 9 * 60, breakAfter: 4 * 60, breakMinutes: 60,
			loginAt: "2026-01-15 22:00", logoutAt: "2026-01-16 02:00",
			wantPayable: 240, wantNight: 240, wantOrdinary: 240,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Shift{
				ID: "s00001", AgentID: "mika", ClientID: "acme",
				Date: MustParseDate("2026-01-15"), Start: MustParseClock(c.start),
				Minutes: c.minutes, Zone: "Asia/Manila",
				Breaks: []Break{{Label: "Meal break", AfterMinutes: c.breakAfter, Minutes: c.breakMinutes}},
			}
			got := priced(t, s, rate, policy, clockings(
				[2]string{"login", c.loginAt},
				[2]string{"break-start", minuteString(c.loginAt, c.breakAfter)},
				[2]string{"break-end", minuteString(c.loginAt, c.breakAfter+c.breakMinutes)},
				[2]string{"logout", c.logoutAt},
			))
			for _, check := range []struct {
				what string
				got  int
				want int
			}{
				{"payable minutes", got.PayableMinutes, c.wantPayable},
				{"night minutes", got.NightMinutes, c.wantNight},
				{"ordinary minutes", got.OrdinaryMinutes, c.wantOrdinary},
				{"overtime minutes", got.OvertimeMinutes, c.wantOvertime},
				{"night overtime minutes", got.NightOvertimeMinutes, c.wantNightOT},
			} {
				if check.got != check.want {
					t.Errorf("%s = %d, want %d", check.what, check.got, check.want)
				}
			}
			if got.OrdinaryMinutes+got.OvertimeMinutes != got.PayableMinutes {
				t.Errorf("ordinary plus overtime is %d, but %d minutes are payable",
					got.OrdinaryMinutes+got.OvertimeMinutes, got.PayableMinutes)
			}
			if got.NightOrdinaryMinutes+got.NightOvertimeMinutes != got.NightMinutes {
				t.Errorf("the night split does not add up to the night total")
			}
		})
	}
}

// minuteString shifts a timestamp by a number of minutes, for building the
// break clockings in the table above.
func minuteString(from string, plus int) string {
	m := at(from) + Minute(plus)
	return m.Format(MustLoadZone("Asia/Manila"))
}

func TestPriceShiftLines(t *testing.T) {
	policy := DefaultPolicy()
	rate := Rate{Basis: Daily, Amount: 80000} // 800 pesos a day, 100 an hour
	s := Shift{
		ID: "s00001", AgentID: "mika", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
		Breaks: []Break{{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60}},
	}
	events := clockings(
		[2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
		[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"},
	)

	t.Run("an ordinary night", func(t *testing.T) {
		got := priced(t, s, rate, policy, events)
		// Eight ordinary hours at 100 an hour, plus 420 night minutes at 10%.
		if got.Total != 80000+7000 {
			t.Fatalf("the shift comes to %s, want 870.00", got.Total)
		}
		if len(got.Lines) != 2 {
			t.Fatalf("expected an ordinary line and a night line, got %d", len(got.Lines))
		}
		for _, line := range got.Lines {
			if line.Basis == "" {
				t.Fatalf("the %q line cites no rule", line.Label)
			}
		}
	})

	t.Run("the same night on a rest day", func(t *testing.T) {
		restDay := s
		restDay.RestDay = true
		got := priced(t, restDay, rate, policy, events)
		// 130% of 800 for the eight hours, and the differential is 10% of that
		// same rate rather than of the plain one.
		if got.Total != 104000+9100 {
			t.Fatalf("the rest-day shift comes to %s, want 1,131.00", got.Total)
		}
		if got.DayKind != "rest day" {
			t.Fatalf("the day reads %q", got.DayKind)
		}
	})

	t.Run("on a regular holiday", func(t *testing.T) {
		holiday := s
		holiday.Holiday = RegularHoliday
		got := priced(t, holiday, rate, policy, events)
		if got.Total != 160000+14000 {
			t.Fatalf("the holiday shift comes to %s, want 1,740.00 — twice the rate, differential on top", got.Total)
		}
	})

	t.Run("with two hours of overtime", func(t *testing.T) {
		late := clockings(
			[2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
			[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 09:00"},
		)
		got := priced(t, s, rate, policy, late)
		if got.OvertimeMinutes != 120 {
			t.Fatalf("overtime is %d minutes, want 120", got.OvertimeMinutes)
		}
		// 800 for the eight, 125% of 100 for each overtime hour, 10% on the
		// 420 night minutes, which are all inside ordinary hours.
		if got.Total != 80000+25000+7000 {
			t.Fatalf("the shift comes to %s, want 1,120.00", got.Total)
		}
	})

	t.Run("an agent with no rate on file still gets the minutes", func(t *testing.T) {
		got := priced(t, s, Rate{}, policy, events)
		if got.Priced {
			t.Fatal("a shift with no wage rate must not claim to be priced")
		}
		if got.PayableMinutes != 480 || got.NightMinutes != 420 {
			t.Fatalf("the minutes still have to be counted: %+v", got)
		}
		if got.Total != 0 {
			t.Fatalf("an unpriced shift totals %s, want nothing", got.Total)
		}
		if n := TotalPay([]ShiftPay{got}).Unpriced; n != 1 {
			t.Fatalf("the period total should flag %d unpriced shifts, got %d", 1, n)
		}
	})
}

func TestNightWindowIsMeasuredWhereTheAgentIs(t *testing.T) {
	// A client's 09:00 is the agent's 22:00. The differential follows the
	// agent's own night, not the client's working day — which is the whole
	// reason a Philippine BPO pays one at all.
	policy := DefaultPolicy()
	s := Shift{
		ID: "s00001", AgentID: "mika", Date: MustParseDate("2026-01-15"),
		Start: MustParseClock("09:00"), Minutes: 9 * 60, Zone: "America/New_York",
		Breaks: []Break{{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60}},
	}
	w, err := s.Resolve(MustLoadZone(policy.HomeZone))
	if err != nil {
		t.Fatalf("resolving: %v", err)
	}
	events := []Event{
		{Seq: 1, Kind: Login, AgentID: "mika", At: w.Window.From},
		{Seq: 2, Kind: BreakStart, AgentID: "mika", At: w.Window.From + 240},
		{Seq: 3, Kind: BreakEnd, AgentID: "mika", At: w.Window.From + 300},
		{Seq: 4, Kind: Logout, AgentID: "mika", At: w.Window.To},
	}
	measured := Measure(w, events, w.Window.To, policy)
	got, err := PriceShift(measured, s, Rate{Basis: Daily, Amount: 80000}, policy)
	if err != nil {
		t.Fatalf("pricing: %v", err)
	}
	if got.NightMinutes != 420 {
		t.Fatalf("night minutes = %d, want 420 — 22:00 to 06:00 Manila less the hour off", got.NightMinutes)
	}
}

// A holiday or special day on the rest day: the first eight hours and the hours
// past them, at the current minimums and as a file saved before 22 December
// 2026 (which has neither rate) still comes to.
func TestHolidayOnARestDay(t *testing.T) {
	old := DefaultPolicy()
	old.SpecialRestDayBP, old.HolidayRestDayBP = 0, 0
	higher := DefaultPolicy()
	higher.SpecialDayBP = 6000 // a shop paying more than 50% on any special day

	for _, c := range []struct {
		name        string
		holiday     HolidayKind
		restDay     bool
		policy      Policy
		dayBP, otBP int
		outOfDate   bool
	}{
		{"special day alone", SpecialDay, false, DefaultPolicy(), 13000, 16900, false},
		{"special day on the rest day", SpecialDay, true, DefaultPolicy(), 15000, 19500, false},
		{"special day on the rest day, older file", SpecialDay, true, old, 13000, 16900, true},
		{"special day alone, older file", SpecialDay, false, old, 13000, 16900, false},
		{"special day on the rest day, higher own premium", SpecialDay, true, higher, 16000, 20800, false},
		{"regular holiday alone", RegularHoliday, false, DefaultPolicy(), 20000, 26000, false},
		{"regular holiday on the rest day", RegularHoliday, true, DefaultPolicy(), 26000, 33800, false},
		{"regular holiday on the rest day, older file", RegularHoliday, true, old, 20000, 26000, true},
		{"rest day alone, older file", NotHoliday, true, old, 13000, 16900, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			// 08:00 to 18:00 with no break: eight hours and two of overtime.
			got := priced(t, Shift{
				ID: "s00001", AgentID: "mika", Date: MustParseDate("2026-01-15"),
				Start: MustParseClock("08:00"), Minutes: 10 * 60, Zone: "Asia/Manila",
				RestDay: c.restDay, Holiday: c.holiday,
			}, Rate{Basis: Daily, Amount: 80000}, c.policy, clockings(
				[2]string{"login", "2026-01-15 08:00"}, [2]string{"logout", "2026-01-15 18:00"},
			))
			if len(got.Lines) != 2 || got.Lines[0].RateBP != c.dayBP || got.Lines[1].RateBP != c.otBP {
				t.Fatalf("lines %+v, want %d and %d basis points", got.Lines, c.dayBP, c.otBP)
			}
			// 800.00 for eight hours, 200.00 for two.
			if want := Centavos(8*c.dayBP + 2*c.otBP); got.Total != want {
				t.Errorf("total %s, want %s", got.Total, want)
			}
			if got.OutOfDate != c.outOfDate {
				t.Errorf("out of date = %t, want %t", got.OutOfDate, c.outOfDate)
			}
		})
	}
}
