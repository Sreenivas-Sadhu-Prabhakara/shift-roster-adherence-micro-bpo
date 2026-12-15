package roster

import (
	"fmt"
	"sort"
	"time"
)

// Interval is a half-open stretch of time, [From, To): the minute at From is
// inside it, the minute at To is not.
//
// Half-open is the whole reason the arithmetic in this package adds up. Two
// shifts that run 06:00–14:00 and 14:00–22:00 touch without overlapping, a
// break that ends at 03:00 and work that resumes at 03:00 count the minute once
// between them, and the night window that ends at 06:00 does not claim the
// minute that the day window starts with.
type Interval struct {
	From Minute `json:"from"`
	To   Minute `json:"to"`
}

// Span is the length in whole minutes; never negative.
func (i Interval) Span() int {
	if i.To <= i.From {
		return 0
	}
	return int(i.To - i.From)
}

// Empty reports an interval with nothing in it.
func (i Interval) Empty() bool { return i.To <= i.From }

// Contains reports whether an instant falls inside the interval.
func (i Interval) Contains(at Minute) bool { return at >= i.From && at < i.To }

// Overlap is the stretch two intervals share, empty when they only touch.
func (i Interval) Overlap(o Interval) Interval {
	from, to := i.From, i.To
	if o.From > from {
		from = o.From
	}
	if o.To < to {
		to = o.To
	}
	if to <= from {
		return Interval{}
	}
	return Interval{From: from, To: to}
}

func (i Interval) String() string {
	if i.Empty() {
		return "(empty)"
	}
	return fmt.Sprintf("%s..%s", i.From, i.To)
}

// Intervals is a set of stretches of time, kept sorted and non-overlapping by
// Normalise. Every "how many minutes" question in this tool — minutes worked,
// minutes adhered, minutes inside the night window, minutes of overtime — is
// this type intersected or subtracted against another.
type Intervals []Interval

// Normalise sorts, drops the empties and merges anything that overlaps or
// touches, so the set holds each minute exactly once. Everything downstream
// assumes a normalised set; Total double-counts without it, which is precisely
// the bug that makes a timesheet show more hours than the day has.
func (s Intervals) Normalise() Intervals {
	kept := make(Intervals, 0, len(s))
	for _, i := range s {
		if !i.Empty() {
			kept = append(kept, i)
		}
	}
	if len(kept) == 0 {
		return Intervals{}
	}
	sort.Slice(kept, func(a, b int) bool {
		if kept[a].From != kept[b].From {
			return kept[a].From < kept[b].From
		}
		return kept[a].To < kept[b].To
	})
	out := Intervals{kept[0]}
	for _, i := range kept[1:] {
		last := &out[len(out)-1]
		if i.From <= last.To {
			if i.To > last.To {
				last.To = i.To
			}
			continue
		}
		out = append(out, i)
	}
	return out
}

// Total is the number of minutes the set covers.
func (s Intervals) Total() int {
	total := 0
	for _, i := range s {
		total += i.Span()
	}
	return total
}

// Intersect is the minutes in both sets. Both sides are normalised first, so a
// caller cannot get a total larger than either input.
func (s Intervals) Intersect(o Intervals) Intervals {
	left, right := s.Normalise(), o.Normalise()
	out := Intervals{}
	a, b := 0, 0
	for a < len(left) && b < len(right) {
		if shared := left[a].Overlap(right[b]); !shared.Empty() {
			out = append(out, shared)
		}
		// Advance whichever ends first; the other may still overlap the next.
		if left[a].To < right[b].To {
			a++
		} else {
			b++
		}
	}
	return out
}

// Subtract is the minutes in this set and not in the other.
func (s Intervals) Subtract(o Intervals) Intervals {
	left, right := s.Normalise(), o.Normalise()
	out := Intervals{}
	for _, i := range left {
		cursor := i.From
		for _, cut := range right {
			if cut.To <= cursor {
				continue
			}
			if cut.From >= i.To {
				break
			}
			if cut.From > cursor {
				out = append(out, Interval{From: cursor, To: cut.From})
			}
			if cut.To > cursor {
				cursor = cut.To
			}
			if cursor >= i.To {
				break
			}
		}
		if cursor < i.To {
			out = append(out, Interval{From: cursor, To: i.To})
		}
	}
	return out
}

// Union is the minutes in either set.
func (s Intervals) Union(o Intervals) Intervals {
	return append(append(Intervals{}, s...), o...).Normalise()
}

// Bounds is the earliest start and the latest end, empty for an empty set.
func (s Intervals) Bounds() Interval {
	normalised := s.Normalise()
	if len(normalised) == 0 {
		return Interval{}
	}
	return Interval{From: normalised[0].From, To: normalised[len(normalised)-1].To}
}

// Clip keeps only the part of the set inside one interval.
func (s Intervals) Clip(window Interval) Intervals {
	if window.Empty() {
		return Intervals{}
	}
	return s.Intersect(Intervals{window})
}

// DailyWindow is a stretch of the clock that repeats every day in one zone,
// such as the 22:00-to-06:00 night window. Start may be later than End, which
// is what makes it cross midnight.
type DailyWindow struct {
	Start Clock `json:"start"`
	End   Clock `json:"end"`
}

// CrossesMidnight reports a window whose end clock is earlier than its start.
func (w DailyWindow) CrossesMidnight() bool { return w.End <= w.Start }

// Minutes is how long one occurrence of the window lasts.
func (w DailyWindow) Minutes() int {
	if w.Start == w.End {
		return MinutesPerDay
	}
	if w.CrossesMidnight() {
		return MinutesPerDay - int(w.Start) + int(w.End)
	}
	return int(w.End - w.Start)
}

func (w DailyWindow) String() string { return w.Start.String() + "–" + w.End.String() }

// Occurrences lists every occurrence of the daily window that touches the given
// stretch of time, resolved in a zone.
//
// This is where a night differential is actually earned or lost. The window is
// resolved against each calendar date in the zone rather than by adding a fixed
// number of minutes, so a shift that spans a clock change gets the right number
// of night minutes on both sides of it: on the night the clocks go forward in a
// client's zone the agent's own Manila night window is untouched, and in a zone
// that does move, the window is genuinely an hour shorter or longer that night.
func (w DailyWindow) Occurrences(over Interval, loc *time.Location) Intervals {
	if over.Empty() {
		return Intervals{}
	}
	// Start a day before and end a day after, because an occurrence anchored
	// to the previous date can reach into the window and vice versa.
	startDate, _ := over.From.In(loc)
	endDate, _ := over.To.In(loc)
	out := Intervals{}
	for d := startDate.AddDays(-1); !d.After(endDate.AddDays(1)); d = d.AddDays(1) {
		from, _ := Resolve(d, w.Start, loc)
		var to Minute
		if w.CrossesMidnight() {
			to, _ = Resolve(d.AddDays(1), w.End, loc)
		} else {
			to, _ = Resolve(d, w.End, loc)
		}
		if shared := (Interval{From: from, To: to}).Overlap(over); !shared.Empty() {
			out = append(out, shared)
		}
	}
	return out.Normalise()
}
