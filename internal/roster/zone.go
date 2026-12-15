package roster

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// HomeZone is where the agents physically are, and therefore the zone the
// Philippine Labor Code's night window is measured in. The Philippines has a
// single zone and has not observed daylight saving since 1978, so Manila time
// is a flat UTC+08:00 all year — which is exactly why the client's zone, not
// the agent's, is the one that moves a shift.
const HomeZone = "Asia/Manila"

// CommonZones are the zones a Philippine BPO sells into, offered in the
// interface so nobody has to remember how IANA spells them. Any other IANA
// name is accepted too; this list is a convenience, not a limit.
var CommonZones = []string{
	"Asia/Manila",
	"Australia/Sydney",
	"Australia/Perth",
	"Pacific/Auckland",
	"Asia/Singapore",
	"Asia/Tokyo",
	"Asia/Dubai",
	"Asia/Kolkata",
	"Europe/London",
	"Europe/Berlin",
	"America/New_York",
	"America/Chicago",
	"America/Denver",
	"America/Los_Angeles",
	"America/Toronto",
	"UTC",
}

// LoadZone resolves an IANA zone name. An empty name is Manila.
func LoadZone(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = HomeZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%q is not a time zone name: use a name like Asia/Manila or America/New_York", name)
	}
	return loc, nil
}

// MustLoadZone is for tests and shipped literals.
func MustLoadZone(name string) *time.Location {
	loc, err := LoadZone(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// ClockWarning says what the zone did to a wall-clock time that was asked for.
//
// Twice a year a wall clock in a zone that observes daylight saving either
// skips an hour or repeats one, and a roster written in that zone has to say
// which it meant. Silently picking one and saying nothing is how an agent ends
// up marked an hour late for a shift that never started.
type ClockWarning string

const (
	// ClockExact means the wall-clock time happened exactly once that day.
	ClockExact ClockWarning = ""
	// ClockSkipped means the time does not exist: the clocks went forward
	// over it, so the instant used is an hour away from where the roster
	// reads. Which hour the client meant is not something a zone database can
	// answer, so the shift is flagged instead of guessed at.
	ClockSkipped ClockWarning = "skipped"
	// ClockRepeated means the time happened twice: the clocks went back over
	// it. The resolved instant is the first (earlier) of the two.
	ClockRepeated ClockWarning = "repeated"
)

// Note is the sentence shown beside a shift the clocks interfered with.
func (w ClockWarning) Note(c Clock, zone string) string {
	switch w {
	case ClockSkipped:
		return fmt.Sprintf("%s does not exist on this date in %s — the clocks went forward over it, so the start is an hour away from what the roster reads. Check which hour the client meant.", c, zone)
	case ClockRepeated:
		return fmt.Sprintf("%s happens twice on this date in %s — the clocks went back, so the hour repeats. The earlier of the two is used. Check what the client expects.", c, zone)
	default:
		return ""
	}
}

// Resolve turns a roster date and a wall-clock time in a zone into an instant,
// and says whether the zone made that time ambiguous or impossible.
//
// Go's time.Date never fails: for a time the clocks skipped it returns an
// instant an hour from the one asked for, and for a time that happens twice it
// returns the earlier. Both are defensible; neither should be silent. The
// warning is derived by reading the wall clock back out of the instant, which
// is the only check that does not duplicate the zone database's own reasoning.
func Resolve(d Date, c Clock, loc *time.Location) (Minute, ClockWarning) {
	if loc == nil {
		loc = time.UTC
	}
	t := time.Date(d.Year, d.Month, d.Day, int(c)/60, int(c)%60, 0, 0, loc)
	at := Minute(t.Unix() / 60)

	if readBack := Clock(t.Hour()*60 + t.Minute()); readBack != c {
		return at, ClockSkipped
	}
	// An hour that repeats renders the same wall clock an hour later on.
	later := t.Add(time.Hour)
	if Clock(later.Hour()*60+later.Minute()) == c && later.Day() == t.Day() {
		return at, ClockRepeated
	}
	return at, ClockExact
}

// OffsetMinutes is the zone's offset from UTC at an instant, in minutes. It is
// shown beside a converted time so the reader can see which side of a clock
// change they are on.
func OffsetMinutes(at Minute, loc *time.Location) int {
	_, offset := at.Time().In(loc).Zone()
	return offset / 60
}

// OffsetLabel renders an offset as "+08:00".
func OffsetLabel(minutes int) string {
	sign := "+"
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("%s%02d:%02d", sign, minutes/60, minutes%60)
}

// ZoneAbbrev is the zone's own short name at an instant, such as PST or AEDT.
func ZoneAbbrev(at Minute, loc *time.Location) string {
	name, _ := at.Time().In(loc).Zone()
	return name
}

// KnownZones is every zone name the tool offers, with the common list first and
// the rest of a register's own zones appended. It never reads the whole IANA
// database, which runs to hundreds of names nobody wants in a dropdown.
func KnownZones(extra ...string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(CommonZones)+len(extra))
	for _, z := range CommonZones {
		if !seen[z] {
			seen[z] = true
			out = append(out, z)
		}
	}
	rest := []string{}
	for _, z := range extra {
		z = strings.TrimSpace(z)
		if z == "" || seen[z] {
			continue
		}
		seen[z] = true
		rest = append(rest, z)
	}
	sort.Strings(rest)
	return append(out, rest...)
}
