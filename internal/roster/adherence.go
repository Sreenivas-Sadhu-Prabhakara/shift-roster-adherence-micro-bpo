package roster

import (
	"fmt"
	"sort"
)

// BasisPoints is a proportion as hundredths of a per cent: 9543 is 95.43%.
//
// Adherence is reported in integers on purpose. A percentage carried as a
// binary float is a number that fails to equal itself when two reports are
// compared, and this one gets argued over in payroll meetings.
func BasisPoints(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	// Rounded half-up, in integers.
	return (part*20000 + whole) / (whole * 2)
}

// Grade is the traffic light a figure gets against the target.
type Grade string

const (
	// GradeGood is at or above the target.
	GradeGood Grade = "good"
	// GradeNear is within five points of the target.
	GradeNear Grade = "near"
	// GradeBad is further below.
	GradeBad Grade = "bad"
	// GradeNone is "nothing to measure".
	GradeNone Grade = "none"
)

// GradeAgainst scores a basis-point figure against a target.
func GradeAgainst(bp, targetBP int, measured bool) Grade {
	switch {
	case !measured:
		return GradeNone
	case bp >= targetBP:
		return GradeGood
	case bp >= targetBP-500:
		return GradeNear
	default:
		return GradeBad
	}
}

// Adherence is one shift measured: what was rostered, what the attendance log
// says happened, and the gap between the two broken down into the four things
// it can be.
//
// The three figures mean different things and a shop that confuses them will
// manage the wrong one:
//
//   - Adherence asks whether the agent was in seat at the times they were
//     rostered for. Being in seat at the wrong time earns nothing.
//   - Conformance asks only whether the hours add up, whenever they were
//     worked. An agent can have 100% conformance and 60% adherence by working
//     a full shift two hours late.
//   - Shrinkage is the mirror of adherence in minutes rather than per cent,
//     which is the form a capacity plan needs.
type Adherence struct {
	ShiftID  string `json:"shiftId"`
	AgentID  string `json:"agentId"`
	ClientID string `json:"clientId"`

	Date  Date   `json:"date"`
	Zone  string `json:"zone"`
	Shift string `json:"shift"`
	Home  string `json:"home"`

	// Window is the whole rostered span, whether or not it has happened yet.
	Window Interval `json:"window"`
	// MeasuredTo is how far into it this report goes: the end of the shift
	// for one that is over, and the current minute for one under way.
	MeasuredTo Minute `json:"measuredTo"`
	// NotStarted marks a shift that has not begun. It has no adherence,
	// which is a different thing from an adherence of nought.
	NotStarted bool `json:"notStarted"`
	// ScheduledMinutes is the rostered minutes inside the measured part, less
	// the unpaid breaks: the denominator of everything below.
	ScheduledMinutes int `json:"scheduledMinutes"`

	// InSeat is the minutes the agent was logged in and not on a break,
	// wherever those minutes fell. Adhered is the part of it inside the
	// rostered time; Extra is the part outside.
	InSeatMinutes  int `json:"inSeatMinutes"`
	AdheredMinutes int `json:"adheredMinutes"`
	ExtraMinutes   int `json:"extraMinutes"`

	// The four shapes of shrinkage. They add up to ShrinkageMinutes.
	ShrinkageMinutes int `json:"shrinkageMinutes"`
	LateMinutes      int `json:"lateMinutes"`
	EarlyOutMinutes  int `json:"earlyOutMinutes"`
	AwayMinutes      int `json:"awayMinutes"`
	AbsentMinutes    int `json:"absentMinutes"`

	AdherenceBP   int   `json:"adherenceBp"`
	ConformanceBP int   `json:"conformanceBp"`
	ShrinkageBP   int   `json:"shrinkageBp"`
	Grade         Grade `json:"grade"`

	// Punctuality. Late and EarlyOut above are minutes of lost cover; these
	// are the clock facts, before any grace window is applied.
	FirstLogin     Minute `json:"firstLogin"`
	LastLogout     Minute `json:"lastLogout"`
	LateBy         int    `json:"lateBy"`
	LeftEarlyBy    int    `json:"leftEarlyBy"`
	StayedLateBy   int    `json:"stayedLateBy"`
	OnTime         bool   `json:"onTime"`
	Absent         bool   `json:"absent"`
	OpenSession    bool   `json:"openSession"`
	WithinGrace    bool   `json:"withinGrace"`
	BreakMinutes   int    `json:"breakMinutes"`
	PayableMinutes int    `json:"payableMinutes"`
	// EarlierMinutes is what the agent had already worked that working day on
	// other shifts. It only moves the start of overtime.
	EarlierMinutes int `json:"earlierMinutes"`

	// Payable is the actual worked time that feeds the payroll figures: logged
	// in, less the breaks that are not inside a paid scheduled break.
	Payable Intervals `json:"payable"`

	// ClockWarning carries forward whatever the client's clocks did to the
	// shift, because a shift that started in a skipped hour will look late to
	// anyone who has not been told.
	ClockWarning ClockWarning `json:"clockWarning"`
	WarnNote     string       `json:"warnNote"`

	Problems []SessionProblem `json:"problems"`
	// Backdated is how many of the entries behind this shift were written down
	// late enough to need a reason.
	Backdated int `json:"backdated"`
}

// Measure compares one resolved shift with what the log says happened.
//
// cutOff is the moment the report is taken. Pass the current minute to watch a
// shift under way and nought — or anything at or past the end — to report on a
// finished one. Only the part of the shift that has actually elapsed is
// measured: an agent cannot be late for a shift that has not started, and a
// roster published for next week is not a week of absences.
func Measure(w ShiftWindow, events []Event, cutOff Minute, policy Policy) Adherence {
	policy = policy.Normalise()

	measureTo, notStarted := w.Window.To, false
	if cutOff > 0 && cutOff < w.Window.To {
		measureTo = cutOff
		if measureTo <= w.Window.From {
			measureTo, notStarted = w.Window.From, true
		}
	}
	elapsed := Interval{From: w.Window.From, To: measureTo}
	scheduled := w.Paid.Clip(elapsed)
	sessions := BuildSessions(events, measureTo)

	// A break that falls inside a scheduled paid break is still paid; every
	// other minute away is not.
	paidBreaks := w.Breaks.Subtract(w.Unpaid)
	unpaidActual := sessions.Breaks.Subtract(paidBreaks)

	inSeat := sessions.LoggedIn.Subtract(sessions.Breaks)
	adhered := scheduled.Intersect(inSeat)
	shrink := scheduled.Subtract(inSeat)

	out := Adherence{
		ShiftID:          w.Shift.ID,
		AgentID:          w.Shift.AgentID,
		ClientID:         w.Shift.ClientID,
		Date:             w.Shift.Date,
		Zone:             w.Shift.Zone,
		Shift:            w.Shift.Describe(),
		Home:             w.DescribeHome(),
		Window:           w.Window,
		MeasuredTo:       measureTo,
		NotStarted:       notStarted,
		ScheduledMinutes: scheduled.Total(),
		InSeatMinutes:    inSeat.Total(),
		AdheredMinutes:   adhered.Total(),
		ExtraMinutes:     inSeat.Subtract(scheduled).Total(),
		ShrinkageMinutes: shrink.Total(),
		BreakMinutes:     sessions.Breaks.Total(),
		Payable:          sessions.LoggedIn.Subtract(unpaidActual),
		FirstLogin:       sessions.FirstLogin(),
		LastLogout:       sessions.LastLogout(),
		OpenSession:      sessions.Open,
		ClockWarning:     w.Warning,
		WarnNote:         w.WarnNote,
		Problems:         sessions.Problems,
	}
	out.PayableMinutes = out.Payable.Total()

	for _, e := range events {
		if e.Backdated {
			out.Backdated++
		}
	}

	// Break the shrinkage into the four things it can be. An agent who never
	// logged in is absent, which is a different conversation from one who was
	// twenty minutes late.
	switch {
	case notStarted:
		// Nothing to break down: the shift is in the future.
	case out.InSeatMinutes == 0 && len(sessions.LoggedIn) == 0:
		out.Absent = true
		out.AbsentMinutes = out.ShrinkageMinutes
	default:
		first, last := out.FirstLogin, out.LastLogout
		before := shrink.Clip(Interval{From: w.Window.From, To: first})
		after := shrink.Clip(Interval{From: last, To: measureTo})
		out.LateMinutes = before.Total()
		out.EarlyOutMinutes = after.Total()
		out.AwayMinutes = out.ShrinkageMinutes - out.LateMinutes - out.EarlyOutMinutes

		if first > w.Window.From {
			out.LateBy = int(first - w.Window.From)
		}
		if last > 0 && last < w.Window.To {
			out.LeftEarlyBy = int(w.Window.To - last)
		}
		if last > w.Window.To {
			out.StayedLateBy = int(last - w.Window.To)
		}
	}

	out.AdherenceBP = BasisPoints(out.AdheredMinutes, out.ScheduledMinutes)
	out.ConformanceBP = BasisPoints(out.InSeatMinutes, out.ScheduledMinutes)
	out.ShrinkageBP = BasisPoints(out.ShrinkageMinutes, out.ScheduledMinutes)
	out.Grade = GradeAgainst(out.AdherenceBP, policy.AdherenceTargetBP, out.ScheduledMinutes > 0)
	out.OnTime = !out.Absent && !notStarted && out.LateBy <= policy.LateGraceMinutes
	out.WithinGrace = out.OnTime && out.LeftEarlyBy <= policy.EarlyLogoutGraceMinutes
	return out
}

// Bucket is one reporting interval — half an hour by convention — of one
// shift or of a whole team.
//
// The interval report is the one a capacity plan is built from: an average over
// a shift hides the fact that everybody took lunch at the same time and the
// queue was unanswered for forty minutes.
type Bucket struct {
	From             Minute `json:"from"`
	To               Minute `json:"to"`
	ScheduledMinutes int    `json:"scheduledMinutes"`
	InSeatMinutes    int    `json:"inSeatMinutes"`
	AdheredMinutes   int    `json:"adheredMinutes"`
	// Heads is how many agents were rostered in this interval, and InSeatHeads
	// how many were actually in seat for any part of it.
	Heads       int   `json:"heads"`
	InSeatHeads int   `json:"inSeatHeads"`
	AdherenceBP int   `json:"adherenceBp"`
	Grade       Grade `json:"grade"`
}

// Label renders the interval's start in a zone.
func (b Bucket) Label(zoneName string) string {
	loc, err := LoadZone(zoneName)
	if err != nil {
		return b.From.String()
	}
	_, c := b.From.In(loc)
	return c.String()
}

// BucketGrid lays out the reporting intervals covering a span, aligned to the
// clock rather than to the first shift: a report whose rows start at 09:07
// cannot be compared with yesterday's.
func BucketGrid(over Interval, intervalMinutes int) []Interval {
	if over.Empty() || intervalMinutes <= 0 {
		return nil
	}
	step := Minute(intervalMinutes)
	start := over.From - (over.From%step+step)%step
	out := []Interval{}
	for at := start; at < over.To; at += step {
		out = append(out, Interval{From: at, To: at + step})
	}
	return out
}

// Intervals breaks one measured shift into reporting intervals.
func (a Adherence) Intervals(scheduled Intervals, inSeat Intervals, policy Policy) []Bucket {
	policy = policy.Normalise()
	scheduled = scheduled.Clip(Interval{From: a.Window.From, To: a.MeasuredTo})
	out := []Bucket{}
	for _, slot := range BucketGrid(Interval{From: a.Window.From, To: a.MeasuredTo}, policy.IntervalMinutes) {
		b := Bucket{
			From:             slot.From,
			To:               slot.To,
			ScheduledMinutes: scheduled.Clip(slot).Total(),
			InSeatMinutes:    inSeat.Clip(slot).Total(),
		}
		b.AdheredMinutes = scheduled.Intersect(inSeat).Clip(slot).Total()
		if b.ScheduledMinutes > 0 {
			b.Heads = 1
		}
		if b.InSeatMinutes > 0 {
			b.InSeatHeads = 1
		}
		b.AdherenceBP = BasisPoints(b.AdheredMinutes, b.ScheduledMinutes)
		b.Grade = GradeAgainst(b.AdherenceBP, policy.AdherenceTargetBP, b.ScheduledMinutes > 0)
		out = append(out, b)
	}
	return out
}

// MergeBuckets adds up interval rows from many shifts into one grid, which is
// how a team or a client's whole day is reported.
func MergeBuckets(rows ...[]Bucket) []Bucket {
	byStart := map[Minute]*Bucket{}
	for _, set := range rows {
		for _, b := range set {
			existing, ok := byStart[b.From]
			if !ok {
				copied := b
				byStart[b.From] = &copied
				continue
			}
			existing.ScheduledMinutes += b.ScheduledMinutes
			existing.InSeatMinutes += b.InSeatMinutes
			existing.AdheredMinutes += b.AdheredMinutes
			existing.Heads += b.Heads
			existing.InSeatHeads += b.InSeatHeads
		}
	}
	out := make([]Bucket, 0, len(byStart))
	for _, b := range byStart {
		out = append(out, *b)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].From < out[b].From })
	return out
}

// RegradeBuckets recomputes the percentage and the traffic light after a merge.
func RegradeBuckets(rows []Bucket, policy Policy) []Bucket {
	policy = policy.Normalise()
	for i := range rows {
		rows[i].AdherenceBP = BasisPoints(rows[i].AdheredMinutes, rows[i].ScheduledMinutes)
		rows[i].Grade = GradeAgainst(rows[i].AdherenceBP, policy.AdherenceTargetBP, rows[i].ScheduledMinutes > 0)
	}
	return rows
}

// Summary rolls many measured shifts into one line, for an agent, a client, a
// team or a whole period.
//
// The percentage is computed from the summed minutes and never from an average
// of the per-shift percentages. Averaging percentages gives a four-hour shift
// the same weight as a twelve-hour one, which is how a report ends up
// disagreeing with the timesheet it was built from.
type Summary struct {
	Shifts           int `json:"shifts"`
	ScheduledMinutes int `json:"scheduledMinutes"`
	InSeatMinutes    int `json:"inSeatMinutes"`
	AdheredMinutes   int `json:"adheredMinutes"`
	ShrinkageMinutes int `json:"shrinkageMinutes"`
	LateMinutes      int `json:"lateMinutes"`
	EarlyOutMinutes  int `json:"earlyOutMinutes"`
	AwayMinutes      int `json:"awayMinutes"`
	AbsentMinutes    int `json:"absentMinutes"`
	ExtraMinutes     int `json:"extraMinutes"`
	PayableMinutes   int `json:"payableMinutes"`

	Absences    int `json:"absences"`
	LateShifts  int `json:"lateShifts"`
	OpenShifts  int `json:"openShifts"`
	Backdated   int `json:"backdated"`
	WithProblem int `json:"withProblem"`

	AdherenceBP   int   `json:"adherenceBp"`
	ConformanceBP int   `json:"conformanceBp"`
	ShrinkageBP   int   `json:"shrinkageBp"`
	Grade         Grade `json:"grade"`
}

// Summarise adds up measured shifts.
func Summarise(rows []Adherence, policy Policy) Summary {
	policy = policy.Normalise()
	out := Summary{}
	for _, r := range rows {
		if r.NotStarted {
			// Counted as rostered, not as measured: a report that spans the
			// rest of the week must not read as a week of no-shows.
			out.Shifts++
			continue
		}
		out.Shifts++
		out.ScheduledMinutes += r.ScheduledMinutes
		out.InSeatMinutes += r.InSeatMinutes
		out.AdheredMinutes += r.AdheredMinutes
		out.ShrinkageMinutes += r.ShrinkageMinutes
		out.LateMinutes += r.LateMinutes
		out.EarlyOutMinutes += r.EarlyOutMinutes
		out.AwayMinutes += r.AwayMinutes
		out.AbsentMinutes += r.AbsentMinutes
		out.ExtraMinutes += r.ExtraMinutes
		out.PayableMinutes += r.PayableMinutes
		out.Backdated += r.Backdated
		if r.Absent {
			out.Absences++
		}
		if !r.Absent && !r.OnTime {
			out.LateShifts++
		}
		if r.OpenSession {
			out.OpenShifts++
		}
		if len(r.Problems) > 0 {
			out.WithProblem++
		}
	}
	out.AdherenceBP = BasisPoints(out.AdheredMinutes, out.ScheduledMinutes)
	out.ConformanceBP = BasisPoints(out.InSeatMinutes, out.ScheduledMinutes)
	out.ShrinkageBP = BasisPoints(out.ShrinkageMinutes, out.ScheduledMinutes)
	out.Grade = GradeAgainst(out.AdherenceBP, policy.AdherenceTargetBP, out.ScheduledMinutes > 0)
	return out
}

// Describe renders a summary as one line, for a CSV note or a log.
func (s Summary) Describe() string {
	return fmt.Sprintf("%d shifts · %s rostered · %s adhered · adherence %s · shrinkage %s",
		s.Shifts, Shorthand(s.ScheduledMinutes), Shorthand(s.AdheredMinutes),
		Percent(s.AdherenceBP), Percent(s.ShrinkageBP))
}
