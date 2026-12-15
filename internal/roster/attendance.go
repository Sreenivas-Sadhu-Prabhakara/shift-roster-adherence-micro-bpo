package roster

import (
	"fmt"
	"sort"
	"strings"
)

// EventKind is what an attendance entry records.
type EventKind string

const (
	// Login is the agent becoming available for work.
	Login EventKind = "login"
	// Logout is the agent ceasing to be available.
	Logout EventKind = "logout"
	// BreakStart and BreakEnd bracket a break inside a logged-in stretch.
	BreakStart EventKind = "break-start"
	BreakEnd   EventKind = "break-end"
	// Void withdraws an earlier entry without replacing it. The entry it
	// withdraws stays in the log; this is how a mistake is corrected in a
	// record that is never edited.
	Void EventKind = "void"
)

// ParseEventKind reads a kind from a form field or a CSV column.
func ParseEventKind(raw string) (EventKind, error) {
	switch k := EventKind(strings.ToLower(strings.TrimSpace(raw))); k {
	case Login, Logout, BreakStart, BreakEnd, Void:
		return k, nil
	case "break_start", "breakstart":
		return BreakStart, nil
	case "break_end", "breakend":
		return BreakEnd, nil
	}
	return "", fmt.Errorf("%q is not an attendance entry: use login, logout, break-start, break-end or void", raw)
}

// Label names the kind for the interface.
func (k EventKind) Label() string {
	switch k {
	case BreakStart:
		return "break starts"
	case BreakEnd:
		return "break ends"
	case Void:
		return "withdrawn"
	default:
		return string(k)
	}
}

// Event is one line of the attendance log.
//
// Attendance is an employment record. Every entry here is evidence in a wage
// dispute, so the log is append-only: nothing in it is ever edited and nothing
// is ever deleted. A wrong entry is corrected by appending another that
// supersedes it, with a reason, and both lines stay visible for ever.
//
// Two separate times are kept and they are not the same question. At is when
// the thing happened; RecordedAt is when somebody wrote it down. An entry
// written down well after the fact may be perfectly honest — the system was
// down, the agent forgot to clock out — but it cannot be allowed to look
// identical to one captured live, so the gap is measured, stamped on the entry
// and shown.
type Event struct {
	// Seq is assigned on append, from one upwards, and never reused. It is
	// the identity a correction points at.
	Seq int `json:"seq"`

	Kind    EventKind `json:"kind"`
	AgentID string    `json:"agentId"`

	// At is when it happened, and RecordedAt is when it was entered.
	At         Minute `json:"at"`
	RecordedAt Minute `json:"recordedAt"`

	// Source is who entered it: the agent, a captain, an import.
	Source string `json:"source"`

	// Supersedes is the Seq of the entry this one replaces, zero for an
	// ordinary entry. The superseded entry is ignored by every calculation
	// and still printed in the log.
	Supersedes int `json:"supersedes"`

	// Reason is required for an entry that is back-dated beyond the grace
	// window and for every correction. It is the audit trail.
	Reason string `json:"reason"`

	// Backdated is decided once, when the entry is appended, and frozen.
	// Recomputing it later from a shifting "now" would let the record change
	// its own story.
	Backdated bool `json:"backdated"`
	// LagMinutes is RecordedAt less At: how long after the event it was
	// written down. Negative means it was entered before it happened.
	LagMinutes int `json:"lagMinutes"`

	Note string `json:"note"`
}

// Describe renders the entry for a log line.
func (e Event) Describe(zone string) string {
	loc, err := LoadZone(zone)
	if err != nil {
		loc = nil
	}
	at := e.At.String()
	if loc != nil {
		at = e.At.Format(loc)
	}
	out := fmt.Sprintf("#%d %s %s %s", e.Seq, e.AgentID, e.Kind, at)
	if e.Supersedes > 0 {
		out += fmt.Sprintf(" (supersedes #%d)", e.Supersedes)
	}
	if e.Backdated {
		out += fmt.Sprintf(" (entered %s later)", Shorthand(e.LagMinutes))
	}
	return out
}

// Log is the append-only attendance record.
type Log struct {
	Events []Event `json:"events"`
	// NextSeq is kept on the record rather than derived from the length, so a
	// log that is ever filtered or split cannot start reusing numbers.
	NextSeq int `json:"nextSeq"`
}

// NewLog starts an empty log.
func NewLog() *Log { return &Log{Events: []Event{}, NextSeq: 1} }

// Normalise repairs a log read from disk: it fills in sequence numbers from an
// older file and makes sure NextSeq is past every entry.
func (l *Log) Normalise() {
	if l.Events == nil {
		l.Events = []Event{}
	}
	highest := 0
	for i := range l.Events {
		if l.Events[i].Seq == 0 {
			l.Events[i].Seq = i + 1
		}
		if l.Events[i].Seq > highest {
			highest = l.Events[i].Seq
		}
	}
	if l.NextSeq <= highest {
		l.NextSeq = highest + 1
	}
	if l.NextSeq < 1 {
		l.NextSeq = 1
	}
}

// Find returns the entry with a sequence number.
func (l *Log) Find(seq int) (Event, bool) {
	for _, e := range l.Events {
		if e.Seq == seq {
			return e, true
		}
	}
	return Event{}, false
}

// Superseded is the set of sequence numbers a later entry has replaced.
func (l *Log) Superseded() map[int]int {
	out := map[int]int{}
	for _, e := range l.Events {
		if e.Supersedes > 0 {
			out[e.Supersedes] = e.Seq
		}
	}
	return out
}

// Live is every entry that still counts: not superseded, and not a withdrawal
// marker. Sorted by when things happened, with the sequence number breaking a
// tie so the order is total and stable.
func (l *Log) Live() []Event {
	superseded := l.Superseded()
	out := make([]Event, 0, len(l.Events))
	for _, e := range l.Events {
		if superseded[e.Seq] > 0 || e.Kind == Void {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].At != out[b].At {
			return out[a].At < out[b].At
		}
		return out[a].Seq < out[b].Seq
	})
	return out
}

// LiveFor is the live entries for one agent inside a window, with the window
// widened by a day on each side so a session that began before it or ends after
// it is still seen whole.
func (l *Log) LiveFor(agentID string, window Interval) []Event {
	widened := Interval{From: window.From - MinutesPerDay, To: window.To + MinutesPerDay}
	out := []Event{}
	for _, e := range l.Live() {
		if e.AgentID != agentID {
			continue
		}
		if !widened.Contains(e.At) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// Append writes one entry. The entry's Seq, Backdated and LagMinutes are set
// here and the caller's values for them are ignored, because an entry that gets
// to describe its own provenance is not a record.
//
// Three rules are enforced and none of them can be turned off:
//   - The log only ever moves forward. An entry cannot be recorded earlier than
//     the entry before it was recorded.
//   - Nothing is recorded as having happened in the future, beyond a small
//     allowance for a clock that is a minute out.
//   - An entry recorded more than the grace window after the event it
//     describes is marked back-dated and must carry a reason. So must every
//     correction. A back-dated entry is accepted, stamped and shown — it is
//     not refused, because the honest ones are common and refusing them is how
//     a shop ends up keeping the real record somewhere else.
func (l *Log) Append(e Event, now Minute, policy Policy) (Event, error) {
	l.Normalise()

	kind, err := ParseEventKind(string(e.Kind))
	if err != nil {
		return Event{}, err
	}
	e.Kind = kind
	e.AgentID = strings.TrimSpace(e.AgentID)
	if e.AgentID == "" {
		return Event{}, fmt.Errorf("an attendance entry needs an agent")
	}
	e.Source = strings.TrimSpace(e.Source)
	if e.Source == "" {
		e.Source = "captain"
	}
	if len(e.Source) > MaxNameLength || len(e.Reason) > MaxNoteLength || len(e.Note) > MaxNoteLength {
		return Event{}, fmt.Errorf("an attendance entry's text is longer than this record allows")
	}

	recordedAt := e.RecordedAt
	if recordedAt == 0 {
		recordedAt = now
	}
	if len(l.Events) > 0 {
		previous := l.Events[len(l.Events)-1].RecordedAt
		if recordedAt < previous {
			return Event{}, fmt.Errorf("this log was last written at %s; an entry cannot be recorded before that", previous)
		}
	}
	e.RecordedAt = recordedAt

	if e.Supersedes > 0 {
		target, ok := l.Find(e.Supersedes)
		if !ok {
			return Event{}, fmt.Errorf("there is no entry #%d to correct", e.Supersedes)
		}
		if target.AgentID != e.AgentID {
			return Event{}, fmt.Errorf("entry #%d belongs to %s, not to %s", e.Supersedes, target.AgentID, e.AgentID)
		}
		if replaced := l.Superseded()[e.Supersedes]; replaced > 0 {
			return Event{}, fmt.Errorf("entry #%d was already corrected by #%d; correct that one instead", e.Supersedes, replaced)
		}
		if strings.TrimSpace(e.Reason) == "" {
			return Event{}, fmt.Errorf("correcting entry #%d needs a reason; it stays in the record for ever", e.Supersedes)
		}
	}

	if e.Kind == Void {
		if e.Supersedes == 0 {
			return Event{}, fmt.Errorf("a withdrawal has to say which entry it withdraws")
		}
		// A withdrawal is a marker, not a moment: it is stamped with when it
		// was entered so the log reads in order.
		e.At = recordedAt
	} else {
		if e.At == 0 {
			return Event{}, fmt.Errorf("an attendance entry needs the time it happened")
		}
		if e.At > recordedAt+Minute(policy.FutureGraceMinutes) {
			return Event{}, fmt.Errorf("that entry is dated %s, which is in the future; attendance is recorded after the fact",
				e.At)
		}
	}

	e.LagMinutes = int(recordedAt - e.At)
	e.Backdated = e.LagMinutes > policy.BackdateGraceMinutes
	if e.Backdated && strings.TrimSpace(e.Reason) == "" {
		return Event{}, fmt.Errorf("that entry is being recorded %s after it happened, past the %s allowed without one — give a reason and it will be kept and marked",
			Shorthand(e.LagMinutes), Shorthand(policy.BackdateGraceMinutes))
	}

	e.Seq = l.NextSeq
	l.NextSeq++
	l.Events = append(l.Events, e)
	return e, nil
}

// SessionProblem is something wrong with the shape of an agent's entries: a
// login that was never closed, a logout nobody logged in for, a break that
// opened twice. These are reported rather than silently patched, because each
// one is a conversation with the agent.
type SessionProblem struct {
	Seq  int    `json:"seq"`
	At   Minute `json:"at"`
	What string `json:"what"`
}

// Sessions is what an agent's entries say actually happened.
type Sessions struct {
	// LoggedIn is every stretch the agent was logged in.
	LoggedIn Intervals `json:"loggedIn"`
	// Breaks is every stretch the agent was on a recorded break.
	Breaks Intervals `json:"breaks"`
	// Open is set when the last login was never closed, in which case LoggedIn
	// runs to the cut-off passed in and the real end is unknown.
	Open     bool             `json:"open"`
	Problems []SessionProblem `json:"problems"`
}

// FirstLogin is when the agent first became available, zero when never.
func (s Sessions) FirstLogin() Minute {
	if len(s.LoggedIn) == 0 {
		return 0
	}
	return s.LoggedIn.Normalise()[0].From
}

// LastLogout is when the agent last stopped, zero when never.
func (s Sessions) LastLogout() Minute {
	normalised := s.LoggedIn.Normalise()
	if len(normalised) == 0 {
		return 0
	}
	return normalised[len(normalised)-1].To
}

// BuildSessions turns a sorted run of one agent's entries into intervals.
//
// cutOff closes a session that was never logged out of — the end of the shift
// being reported on, or now. Nothing is invented past it: the session is marked
// open and the reader is told.
func BuildSessions(events []Event, cutOff Minute) Sessions {
	out := Sessions{LoggedIn: Intervals{}, Breaks: Intervals{}, Problems: []SessionProblem{}}

	var loginAt, breakAt Minute
	loggedIn, onBreak := false, false

	for _, e := range events {
		switch e.Kind {
		case Login:
			if loggedIn {
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"logged in again without logging out; the earlier login stands"})
				continue
			}
			loggedIn, loginAt = true, e.At
		case Logout:
			if !loggedIn {
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"logged out without a login on record; the entry is ignored"})
				continue
			}
			if onBreak {
				// A logout while on break closes the break at the same moment,
				// which is the only reading that does not invent time.
				out.Breaks = append(out.Breaks, Interval{From: breakAt, To: e.At})
				onBreak = false
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"logged out while still on break; the break is closed at the logout"})
			}
			out.LoggedIn = append(out.LoggedIn, Interval{From: loginAt, To: e.At})
			loggedIn = false
		case BreakStart:
			if onBreak {
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"a second break started before the first ended; the earlier one stands"})
				continue
			}
			if !loggedIn {
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"a break started with no login on record; the entry is ignored"})
				continue
			}
			onBreak, breakAt = true, e.At
		case BreakEnd:
			if !onBreak {
				out.Problems = append(out.Problems, SessionProblem{e.Seq, e.At,
					"a break ended with no break on record; the entry is ignored"})
				continue
			}
			out.Breaks = append(out.Breaks, Interval{From: breakAt, To: e.At})
			onBreak = false
		}
	}

	if onBreak {
		out.Breaks = append(out.Breaks, Interval{From: breakAt, To: cutOff})
		out.Problems = append(out.Problems, SessionProblem{0, breakAt, "this break was never ended"})
	}
	if loggedIn {
		out.Open = true
		out.LoggedIn = append(out.LoggedIn, Interval{From: loginAt, To: cutOff})
		out.Problems = append(out.Problems, SessionProblem{0, loginAt,
			"this login was never closed; the session is counted only to the end of the shift"})
	}

	out.LoggedIn = out.LoggedIn.Normalise()
	out.Breaks = out.Breaks.Normalise().Intersect(out.LoggedIn)
	return out
}
