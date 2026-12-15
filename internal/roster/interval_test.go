package roster

import (
	"testing"
)

// iv builds an interval from two minute offsets off a fixed base, so the test
// tables read as clock arithmetic rather than as epoch numbers.
func iv(from, to int) Interval { return Interval{From: Minute(from), To: Minute(to)} }

func totals(s Intervals) int { return s.Total() }

func TestIntervalOverlap(t *testing.T) {
	cases := []struct {
		name string
		a, b Interval
		want Interval
	}{
		{"one inside the other", iv(0, 100), iv(20, 40), iv(20, 40)},
		{"partly over the start", iv(20, 100), iv(0, 40), iv(20, 40)},
		{"partly over the end", iv(0, 100), iv(80, 140), iv(80, 100)},
		{"touching at a point is not an overlap", iv(0, 100), iv(100, 200), Interval{}},
		{"touching the other way round", iv(100, 200), iv(0, 100), Interval{}},
		{"not near each other", iv(0, 10), iv(500, 600), Interval{}},
		{"identical", iv(0, 100), iv(0, 100), iv(0, 100)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.a.Overlap(c.b); got != c.want {
				t.Fatalf("%s overlap %s = %s, want %s", c.a, c.b, got, c.want)
			}
		})
	}
}

func TestIntervalsNormalise(t *testing.T) {
	cases := []struct {
		name string
		in   Intervals
		want Intervals
	}{
		{"already tidy", Intervals{iv(0, 10), iv(20, 30)}, Intervals{iv(0, 10), iv(20, 30)}},
		{"out of order", Intervals{iv(20, 30), iv(0, 10)}, Intervals{iv(0, 10), iv(20, 30)}},
		{"overlapping are merged", Intervals{iv(0, 20), iv(10, 30)}, Intervals{iv(0, 30)}},
		{"touching are merged", Intervals{iv(0, 10), iv(10, 20)}, Intervals{iv(0, 20)}},
		{"one swallows another", Intervals{iv(0, 100), iv(20, 30)}, Intervals{iv(0, 100)}},
		{"empties are dropped", Intervals{iv(0, 10), iv(20, 20), iv(40, 30)}, Intervals{iv(0, 10)}},
		{"nothing at all", Intervals{}, Intervals{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.in.Normalise()
			if len(got) != len(c.want) {
				t.Fatalf("Normalise%v = %v, want %v", c.in, got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("Normalise%v = %v, want %v", c.in, got, c.want)
				}
			}
		})
	}
}

func TestIntervalsSetArithmetic(t *testing.T) {
	cases := []struct {
		name                          string
		a, b                          Intervals
		wantIntersect, wantSubtract   int
		wantUnion                     int
		intersectShape, subtractShape Intervals
	}{
		{
			name: "a full shift against itself",
			a:    Intervals{iv(0, 480)}, b: Intervals{iv(0, 480)},
			wantIntersect: 480, wantSubtract: 0, wantUnion: 480,
			intersectShape: Intervals{iv(0, 480)}, subtractShape: Intervals{},
		},
		{
			name: "an hour late",
			a:    Intervals{iv(0, 480)}, b: Intervals{iv(60, 480)},
			wantIntersect: 420, wantSubtract: 60, wantUnion: 480,
			intersectShape: Intervals{iv(60, 480)}, subtractShape: Intervals{iv(0, 60)},
		},
		{
			name: "a break cut out of the middle",
			a:    Intervals{iv(0, 480)}, b: Intervals{iv(240, 300)},
			wantIntersect: 60, wantSubtract: 420, wantUnion: 480,
			intersectShape: Intervals{iv(240, 300)},
			subtractShape:  Intervals{iv(0, 240), iv(300, 480)},
		},
		{
			name: "two cuts",
			a:    Intervals{iv(0, 480)}, b: Intervals{iv(120, 135), iv(240, 300)},
			wantIntersect: 75, wantSubtract: 405, wantUnion: 480,
			intersectShape: Intervals{iv(120, 135), iv(240, 300)},
			subtractShape:  Intervals{iv(0, 120), iv(135, 240), iv(300, 480)},
		},
		{
			name: "two shifts against one stretch of cover",
			a:    Intervals{iv(0, 240), iv(300, 480)}, b: Intervals{iv(180, 360)},
			wantIntersect: 120, wantSubtract: 300, wantUnion: 480,
			intersectShape: Intervals{iv(180, 240), iv(300, 360)},
			subtractShape:  Intervals{iv(0, 180), iv(360, 480)},
		},
		{
			name: "nothing in common",
			a:    Intervals{iv(0, 100)}, b: Intervals{iv(200, 300)},
			wantIntersect: 0, wantSubtract: 100, wantUnion: 200,
			intersectShape: Intervals{}, subtractShape: Intervals{iv(0, 100)},
		},
		{
			name: "subtracting something that covers everything",
			a:    Intervals{iv(100, 200)}, b: Intervals{iv(0, 500)},
			wantIntersect: 100, wantSubtract: 0, wantUnion: 500,
			intersectShape: Intervals{iv(100, 200)}, subtractShape: Intervals{},
		},
		{
			name: "overlapping input is not double counted",
			a:    Intervals{iv(0, 100), iv(50, 150)}, b: Intervals{iv(0, 500)},
			wantIntersect: 150, wantSubtract: 0, wantUnion: 500,
			intersectShape: Intervals{iv(0, 150)}, subtractShape: Intervals{},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			intersect := c.a.Intersect(c.b)
			if got := totals(intersect); got != c.wantIntersect {
				t.Fatalf("intersect total = %d, want %d (%v)", got, c.wantIntersect, intersect)
			}
			assertShape(t, "intersect", intersect, c.intersectShape)

			subtract := c.a.Subtract(c.b)
			if got := totals(subtract); got != c.wantSubtract {
				t.Fatalf("subtract total = %d, want %d (%v)", got, c.wantSubtract, subtract)
			}
			assertShape(t, "subtract", subtract, c.subtractShape)

			if got := totals(c.a.Union(c.b)); got != c.wantUnion {
				t.Fatalf("union total = %d, want %d", got, c.wantUnion)
			}
			// Intersect and subtract have to partition the left side exactly,
			// or minutes appear from nowhere in a report.
			if sum := totals(intersect) + totals(subtract); sum != totals(c.a.Normalise()) {
				t.Fatalf("intersect + subtract = %d, but the left side is %d minutes", sum, totals(c.a.Normalise()))
			}
		})
	}
}

func assertShape(t *testing.T, what string, got, want Intervals) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

func TestDailyWindowShape(t *testing.T) {
	cases := []struct {
		name        string
		window      DailyWindow
		wantCrosses bool
		wantMinutes int
	}{
		{"the statutory night window", DailyWindow{Start: 22 * 60, End: 6 * 60}, true, 8 * 60},
		{"an ordinary office day", DailyWindow{Start: 9 * 60, End: 18 * 60}, false, 9 * 60},
		{"round the clock", DailyWindow{Start: 0, End: 0}, true, 24 * 60},
		{"the small hours only", DailyWindow{Start: 0, End: 6 * 60}, false, 6 * 60},
		{"ending exactly at midnight", DailyWindow{Start: 18 * 60, End: 0}, true, 6 * 60},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.window.CrossesMidnight(); got != c.wantCrosses {
				t.Fatalf("%s crosses midnight = %v, want %v", c.window, got, c.wantCrosses)
			}
			if got := c.window.Minutes(); got != c.wantMinutes {
				t.Fatalf("%s is %d minutes long, want %d", c.window, got, c.wantMinutes)
			}
		})
	}
}

func TestNightWindowOccurrences(t *testing.T) {
	manila := MustLoadZone("Asia/Manila")
	night := DailyWindow{Start: NightWindowStart, End: NightWindowEnd}

	// A graveyard shift, 22:00 to 07:00 Manila: the first eight hours are
	// inside the night window and the last one is not.
	start, _ := Resolve(MustParseDate("2026-01-15"), MustParseClock("22:00"), manila)
	shift := Interval{From: start, To: start + 540}
	inside := night.Occurrences(shift, manila).Intersect(Intervals{shift})
	if got := inside.Total(); got != 8*60 {
		t.Fatalf("a 22:00–07:00 Manila shift has %d night minutes, want 480", got)
	}

	// A day shift has none at all.
	dayStart, _ := Resolve(MustParseDate("2026-01-15"), MustParseClock("09:00"), manila)
	day := Interval{From: dayStart, To: dayStart + 540}
	if got := night.Occurrences(day, manila).Intersect(Intervals{day}).Total(); got != 0 {
		t.Fatalf("a 09:00–18:00 Manila shift has %d night minutes, want none", got)
	}

	// A shift that starts before the window and ends after it picks up the
	// whole eight hours plus nothing else.
	earlyStart, _ := Resolve(MustParseDate("2026-01-15"), MustParseClock("20:00"), manila)
	long := Interval{From: earlyStart, To: earlyStart + 12*60}
	if got := night.Occurrences(long, manila).Intersect(Intervals{long}).Total(); got != 8*60 {
		t.Fatalf("a 20:00–08:00 shift has %d night minutes, want the whole 480", got)
	}

	// Two consecutive graveyard shifts earn two separate nights, not one
	// merged stretch that swallows the day between them.
	twoNights := Interval{From: start, To: start + 48*60}
	occurrences := night.Occurrences(twoNights, manila)
	if len(occurrences) < 2 {
		t.Fatalf("two nights should produce at least two occurrences, got %v", occurrences)
	}
	if got := occurrences.Intersect(Intervals{twoNights}).Total(); got != 2*8*60+0 {
		t.Fatalf("48 hours from 22:00 covers %d night minutes, want 960", got)
	}
}

func TestNightWindowFollowsAZonesOwnClockChange(t *testing.T) {
	// In a zone that does move its clocks, the night is genuinely shorter the
	// night they go forward and longer the night they come back. Adding a flat
	// eight hours, or holding a fixed offset, gets both of these wrong.
	ny := MustLoadZone("America/New_York")
	night := DailyWindow{Start: NightWindowStart, End: NightWindowEnd}

	forward, _ := Resolve(MustParseDate("2026-03-07"), MustParseClock("20:00"), ny)
	span := Interval{From: forward, To: forward + 12*60}
	if got := night.Occurrences(span, ny).Intersect(Intervals{span}).Total(); got != 7*60 {
		t.Fatalf("the night the clocks go forward is %d minutes, want 420", got)
	}

	back, _ := Resolve(MustParseDate("2026-10-31"), MustParseClock("20:00"), ny)
	span = Interval{From: back, To: back + 13*60}
	if got := night.Occurrences(span, ny).Intersect(Intervals{span}).Total(); got != 9*60 {
		t.Fatalf("the night the clocks come back is %d minutes, want 540", got)
	}
}
