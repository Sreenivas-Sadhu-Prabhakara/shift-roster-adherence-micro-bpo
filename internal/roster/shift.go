package roster

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Limits on what a roster row may hold. They exist so a slipped digit shows up
// as a refused edit rather than as a 240-hour shift on somebody's payslip.
const (
	// MaxShiftMinutes is 24 hours. A longer single shift is a typo, not a
	// roster; split it.
	MaxShiftMinutes = 24 * 60
	// MaxBreaksPerShift caps the breaks on one shift.
	MaxBreaksPerShift = 8
	// MaxNameLength caps every free-text field the owner types.
	MaxNameLength = 120
	// MaxNoteLength caps a note.
	MaxNoteLength = 600
)

// HolidayKind marks a shift that falls on a day the law prices differently.
//
// The two Philippine categories are not interchangeable and the rates are not
// the same, so the roster records which one the ops lead meant rather than
// inferring it: there is no shipped list of holiday dates in this tool, because
// the regular holidays and special non-working days are proclaimed yearly and a
// stale list would be worse than none.
type HolidayKind string

const (
	// NotHoliday is an ordinary day.
	NotHoliday HolidayKind = ""
	// SpecialDay is a special (non-working) day.
	SpecialDay HolidayKind = "special"
	// RegularHoliday is a regular holiday.
	RegularHoliday HolidayKind = "regular"
)

// Label names the holiday kind for the interface.
func (h HolidayKind) Label() string {
	switch h {
	case SpecialDay:
		return "special (non-working) day"
	case RegularHoliday:
		return "regular holiday"
	default:
		return "ordinary day"
	}
}

// ParseHolidayKind reads the kind from a form field.
func ParseHolidayKind(raw string) (HolidayKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "none", "ordinary":
		return NotHoliday, nil
	case "special":
		return SpecialDay, nil
	case "regular":
		return RegularHoliday, nil
	}
	return "", fmt.Errorf("%q is not a holiday kind: use special, regular or leave it blank", raw)
}

// Break is one scheduled break inside a shift, placed by how far into the shift
// it starts rather than by a wall-clock time.
//
// Elapsed minutes from the start, not a clock, is the representation that
// survives a clock change: a meal break "five hours in" is five hours in
// whatever the client's clocks did that night, whereas a break written as
// "03:00" either vanishes or happens twice on the two nights a year the zone
// moves.
type Break struct {
	Label        string `json:"label"`
	AfterMinutes int    `json:"afterMinutes"`
	Minutes      int    `json:"minutes"`
	// Paid says the break is inside paid hours. The Labor Code's sixty-minute
	// meal period is time off and ordinarily unpaid; the short coffee breaks a
	// BPO runs are compensable. Which is which is the employer's own
	// arrangement, so the roster records it per break.
	Paid bool `json:"paid"`
}

// Shift is one rostered stretch of work for one agent, for one client.
//
// Date and Start are written in Zone — the zone the hours were sold in. A shop
// that staffs a New York client writes 09:00 America/New_York and the tool
// works out what that is in Manila on that date, which is not the same answer
// in January as it is in July. Minutes is the length of the whole span
// including breaks, so a shift that crosses midnight needs no second date and
// cannot be stored the wrong way round.
type Shift struct {
	ID       string `json:"id"`
	AgentID  string `json:"agentId"`
	ClientID string `json:"clientId"`

	Date    Date   `json:"date"`
	Start   Clock  `json:"start"`
	Minutes int    `json:"minutes"`
	Zone    string `json:"zone"`

	Breaks []Break `json:"breaks"`

	// RestDay says the shift falls on this agent's weekly rest day, which the
	// law prices at a premium. It is recorded, not inferred: a 24x7 shop moves
	// rest days around and only the ops lead knows which day was whose.
	RestDay bool        `json:"restDay"`
	Holiday HolidayKind `json:"holiday"`

	Published bool   `json:"published"`
	Note      string `json:"note"`
}

// ShiftWindow is a shift resolved to instants, which is the form every later
// calculation uses.
type ShiftWindow struct {
	Shift Shift `json:"shift"`

	// Window is the whole span from the first minute to the last.
	Window Interval `json:"window"`
	// Paid is the window with the unpaid breaks taken out: the minutes the
	// agent is expected to be working, and the denominator of adherence.
	Paid Intervals `json:"paid"`
	// Breaks are every scheduled break; Unpaid are the ones outside paid time.
	Breaks Intervals `json:"breaks"`
	Unpaid Intervals `json:"unpaid"`

	// Warning records what the client's clocks did to the start time.
	Warning  ClockWarning `json:"warning"`
	WarnNote string       `json:"warnNote"`

	// HomeStart and HomeEnd are the shift in the agents' own zone, which is
	// the only form the people working it recognise.
	HomeStartDate Date  `json:"homeStartDate"`
	HomeStart     Clock `json:"homeStart"`
	HomeEndDate   Date  `json:"homeEndDate"`
	HomeEnd       Clock `json:"homeEnd"`

	// Offset is the client zone's offset from UTC at the start of the shift.
	Offset int `json:"offsetMinutes"`
}

// CrossesMidnight reports a shift with work in it on a later calendar day than
// it starts, in the zone it was written in. A shift that ends exactly at
// midnight does not cross it: the last minute worked is 23:59.
func (s Shift) CrossesMidnight() bool { return int(s.Start)+s.Minutes > MinutesPerDay }

// EndClock is the wall-clock time the shift ends at, in its own zone.
func (s Shift) EndClock() Clock { return Clock((int(s.Start) + s.Minutes) % MinutesPerDay) }

// EndDate is the calendar date the shift's end instant falls on, in its own
// zone. The end is exclusive, so a shift ending exactly at midnight reports the
// following date at 00:00 — the same instant written the other way round.
func (s Shift) EndDate() Date { return s.Date.AddDays((int(s.Start) + s.Minutes) / MinutesPerDay) }

// UnpaidBreakMinutes is how much of the span is unpaid break.
func (s Shift) UnpaidBreakMinutes() int {
	total := 0
	for _, b := range s.Breaks {
		if !b.Paid {
			total += b.Minutes
		}
	}
	return total
}

// ScheduledMinutes is the paid length of the shift: the span less the unpaid
// breaks. This is what adherence is measured against and what overtime is
// counted beyond.
func (s Shift) ScheduledMinutes() int { return s.Minutes - s.UnpaidBreakMinutes() }

// Describe renders the shift in its own zone, as the roster reads.
func (s Shift) Describe() string {
	out := fmt.Sprintf("%s %s–%s", s.Date, s.Start, s.EndClock())
	if s.CrossesMidnight() {
		out += " (+1)"
	}
	return out
}

// Validate checks one roster row on its own. Cross-checks against the rest of
// the register — that the agent exists, that the shift does not overlap another
// of the same agent's — belong to the register.
func (s Shift) Validate() error {
	if strings.TrimSpace(s.AgentID) == "" {
		return fmt.Errorf("a shift needs an agent")
	}
	if s.Date.Zero() {
		return fmt.Errorf("a shift needs a date")
	}
	if !s.Start.Valid() {
		return fmt.Errorf("%s is not a start time inside one day", s.Start)
	}
	if s.Minutes <= 0 {
		return fmt.Errorf("a shift needs a length in minutes")
	}
	if s.Minutes > MaxShiftMinutes {
		return fmt.Errorf("a shift of %s is longer than a day — split it into two rows", Shorthand(s.Minutes))
	}
	if _, err := LoadZone(s.Zone); err != nil {
		return err
	}
	if _, err := ParseHolidayKind(string(s.Holiday)); err != nil {
		return err
	}
	if len(s.Breaks) > MaxBreaksPerShift {
		return fmt.Errorf("a shift carries at most %d breaks", MaxBreaksPerShift)
	}
	if len(s.Note) > MaxNoteLength {
		return fmt.Errorf("the note on a shift is longer than %d characters", MaxNoteLength)
	}

	// Breaks have to sit inside the shift and not on top of each other, or the
	// paid minutes stop adding up and adherence is measured against a
	// denominator nobody can reconstruct.
	sorted := append([]Break{}, s.Breaks...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a].AfterMinutes < sorted[b].AfterMinutes })
	previousEnd := 0
	for _, b := range sorted {
		if b.Minutes <= 0 {
			return fmt.Errorf("a break needs a length in minutes")
		}
		if b.AfterMinutes < 0 {
			return fmt.Errorf("a break cannot start before the shift does")
		}
		if b.AfterMinutes+b.Minutes > s.Minutes {
			return fmt.Errorf("a %s break %s into the shift runs past the end of a %s shift",
				Shorthand(b.Minutes), Shorthand(b.AfterMinutes), Shorthand(s.Minutes))
		}
		if b.AfterMinutes < previousEnd {
			return fmt.Errorf("two breaks overlap at %s into the shift", Shorthand(b.AfterMinutes))
		}
		previousEnd = b.AfterMinutes + b.Minutes
		if len(b.Label) > MaxNameLength {
			return fmt.Errorf("a break label is longer than %d characters", MaxNameLength)
		}
	}
	if s.UnpaidBreakMinutes() >= s.Minutes {
		return fmt.Errorf("the unpaid breaks account for the whole shift, leaving no paid minutes")
	}
	return nil
}

// Resolve turns the roster row into instants. The zone is the shift's own; the
// home zone is where the agents are, used only to render the shift in the time
// the people working it recognise.
func (s Shift) Resolve(home *time.Location) (ShiftWindow, error) {
	loc, err := LoadZone(s.Zone)
	if err != nil {
		return ShiftWindow{}, err
	}
	if home == nil {
		home = loc
	}
	start, warning := Resolve(s.Date, s.Start, loc)

	// The end is the start plus elapsed minutes, not a second wall clock. An
	// eight-hour shift is eight hours of work however the clocks behaved: a
	// shift that starts at 22:00 the night the clocks go forward ends at 07:00
	// rather than 06:00 by the wall clock, and the agent is still owed eight
	// hours, not seven.
	window := Interval{From: start, To: start + Minute(s.Minutes)}

	out := ShiftWindow{
		Shift:   s,
		Window:  window,
		Warning: warning,
		Offset:  OffsetMinutes(start, loc),
	}
	if warning != ClockExact {
		out.WarnNote = warning.Note(s.Start, s.Zone)
	}

	breaks, unpaid := Intervals{}, Intervals{}
	for _, b := range s.Breaks {
		at := Interval{From: start + Minute(b.AfterMinutes), To: start + Minute(b.AfterMinutes+b.Minutes)}
		breaks = append(breaks, at)
		if !b.Paid {
			unpaid = append(unpaid, at)
		}
	}
	out.Breaks = breaks.Normalise()
	out.Unpaid = unpaid.Normalise()
	out.Paid = Intervals{window}.Subtract(out.Unpaid)

	out.HomeStartDate, out.HomeStart = window.From.In(home)
	out.HomeEndDate, out.HomeEnd = window.To.In(home)
	return out, nil
}

// ScheduledMinutes is the paid minutes of the resolved shift. It is derived
// from the intervals rather than from the row, so it can never disagree with
// what the adherence arithmetic actually measured against.
func (w ShiftWindow) ScheduledMinutes() int { return w.Paid.Total() }

// DescribeHome renders the shift in the agents' own zone.
func (w ShiftWindow) DescribeHome() string {
	out := fmt.Sprintf("%s %s–%s", w.HomeStartDate, w.HomeStart, w.HomeEnd)
	if w.HomeEndDate.After(w.HomeStartDate) {
		out += " (+1)"
	}
	return out
}
