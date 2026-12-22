package roster

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// The spreadsheet is where a shop's roster already lives, so it has to be the
// way in and the way out. Both directions are plain CSV with a header row, no
// formulas and no merged cells.
//
// Import never replaces the attendance log, only appends to it: a timesheet is
// an employment record and a CSV that could overwrite one would make the whole
// append-only discipline decorative.

// WriteRosterCSV writes the roster as a spreadsheet, in the zone each row was
// written in and again in the agents' own zone.
func WriteRosterCSV(w io.Writer, windows []ShiftWindow) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"shift_id", "agent", "client", "zone", "date", "start", "end", "crosses_midnight",
		"span_minutes", "paid_minutes", "break_minutes", "unpaid_break_minutes",
		"home_date", "home_start", "home_end", "rest_day", "holiday", "published", "clock_warning", "note",
	}); err != nil {
		return err
	}
	for _, x := range windows {
		s := x.Shift
		crosses := "no"
		if s.CrossesMidnight() {
			crosses = "yes"
		}
		if err := out.Write([]string{
			s.ID, s.AgentID, s.ClientID, s.Zone,
			s.Date.String(), s.Start.String(), s.EndClock().String(), crosses,
			strconv.Itoa(s.Minutes), strconv.Itoa(x.ScheduledMinutes()),
			strconv.Itoa(x.Breaks.Total()), strconv.Itoa(s.UnpaidBreakMinutes()),
			x.HomeStartDate.String(), x.HomeStart.String(), x.HomeEnd.String(),
			yesNo(s.RestDay), string(s.Holiday), yesNo(s.Published), string(x.Warning), s.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteAdherenceCSV writes the measured shifts.
func WriteAdherenceCSV(w io.Writer, rows []Adherence, zoneName string) error {
	loc, err := LoadZone(zoneName)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"shift_id", "agent", "client", "date", "shift", "scheduled_minutes",
		"in_seat_minutes", "adhered_minutes", "shrinkage_minutes",
		"late_minutes", "early_out_minutes", "away_minutes", "absent_minutes", "extra_minutes",
		"adherence_pct", "conformance_pct", "shrinkage_pct",
		"first_login", "last_logout", "late_by_minutes", "left_early_by_minutes",
		"absent", "on_time", "open_session", "backdated_entries", "problems",
	}); err != nil {
		return err
	}
	for _, r := range rows {
		problems := make([]string, 0, len(r.Problems))
		for _, p := range r.Problems {
			problems = append(problems, p.What)
		}
		if err := out.Write([]string{
			r.ShiftID, r.AgentID, r.ClientID, r.Date.String(), r.Shift,
			strconv.Itoa(r.ScheduledMinutes), strconv.Itoa(r.InSeatMinutes),
			strconv.Itoa(r.AdheredMinutes), strconv.Itoa(r.ShrinkageMinutes),
			strconv.Itoa(r.LateMinutes), strconv.Itoa(r.EarlyOutMinutes),
			strconv.Itoa(r.AwayMinutes), strconv.Itoa(r.AbsentMinutes), strconv.Itoa(r.ExtraMinutes),
			pct(r.AdherenceBP), pct(r.ConformanceBP), pct(r.ShrinkageBP),
			stampOrBlank(r.FirstLogin, loc), stampOrBlank(r.LastLogout, loc),
			strconv.Itoa(r.LateBy), strconv.Itoa(r.LeftEarlyBy),
			yesNo(r.Absent), yesNo(r.OnTime), yesNo(r.OpenSession),
			strconv.Itoa(r.Backdated), strings.Join(problems, "; "),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WritePayrollCSV writes the minute counts and the indicative amounts that feed
// payroll, one row per shift.
func WritePayrollCSV(w io.Writer, rows []ShiftPay) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"shift_id", "agent", "client", "date", "day_kind",
		"payable_minutes", "ordinary_minutes", "overtime_minutes",
		"night_minutes", "night_ordinary_minutes", "night_overtime_minutes",
		"amount_php", "priced", "rest_day_rate_missing",
	}); err != nil {
		return err
	}
	for _, r := range rows {
		amount := ""
		if r.Priced {
			amount = r.Total.String()
		}
		if err := out.Write([]string{
			r.ShiftID, r.AgentID, r.ClientID, r.Date.String(), r.DayKind,
			strconv.Itoa(r.PayableMinutes), strconv.Itoa(r.OrdinaryMinutes), strconv.Itoa(r.OvertimeMinutes),
			strconv.Itoa(r.NightMinutes), strconv.Itoa(r.NightOrdinaryMinutes), strconv.Itoa(r.NightOvertimeMinutes),
			amount, yesNo(r.Priced), yesNo(r.OutOfDate),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteIntervalCSV writes the reporting grid.
func WriteIntervalCSV(w io.Writer, rows []Bucket, zoneName string) error {
	loc, err := LoadZone(zoneName)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"date", "interval_start", "interval_end", "rostered_heads", "in_seat_heads",
		"scheduled_minutes", "in_seat_minutes", "adhered_minutes", "adherence_pct",
	}); err != nil {
		return err
	}
	for _, b := range rows {
		d, from := b.From.In(loc)
		_, to := b.To.In(loc)
		if err := out.Write([]string{
			d.String(), from.String(), to.String(),
			strconv.Itoa(b.Heads), strconv.Itoa(b.InSeatHeads),
			strconv.Itoa(b.ScheduledMinutes), strconv.Itoa(b.InSeatMinutes),
			strconv.Itoa(b.AdheredMinutes), pct(b.AdherenceBP),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteAttendanceCSV writes the whole log, superseded entries included.
//
// Every line of the record is exported, including the ones a correction
// replaced, because that is what an append-only record is for. The
// superseded_by column says which entry replaced which.
func WriteAttendanceCSV(w io.Writer, log *Log, zoneName string) error {
	loc, err := LoadZone(zoneName)
	if err != nil {
		return err
	}
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"seq", "agent", "kind", "at", "recorded_at", "lag_minutes", "backdated",
		"source", "supersedes", "superseded_by", "reason", "note",
	}); err != nil {
		return err
	}
	superseded := log.Superseded()
	for _, e := range log.Events {
		by := ""
		if n := superseded[e.Seq]; n > 0 {
			by = strconv.Itoa(n)
		}
		supersedes := ""
		if e.Supersedes > 0 {
			supersedes = strconv.Itoa(e.Supersedes)
		}
		if err := out.Write([]string{
			strconv.Itoa(e.Seq), e.AgentID, string(e.Kind),
			e.At.Format(loc), e.RecordedAt.Format(loc),
			strconv.Itoa(e.LagMinutes), yesNo(e.Backdated),
			e.Source, supersedes, by, e.Reason, e.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// ReadRosterCSV reads roster rows from a spreadsheet. The columns it needs are
// agent, date, start and either end or minutes; everything else is optional.
// Unknown columns are ignored, so a shop's own spreadsheet with extra notes in
// it can be imported as it stands.
func ReadRosterCSV(reader io.Reader, defaultZone string) ([]Shift, []string, error) {
	rows, header, err := readTable(reader)
	if err != nil {
		return nil, nil, err
	}
	for _, needed := range []string{"agent", "date", "start"} {
		if _, ok := header[needed]; !ok {
			return nil, nil, fmt.Errorf("the file needs a %q column; the header row read %s", needed, strings.Join(headerNames(header), ", "))
		}
	}
	_, hasEnd := header["end"]
	_, hasMinutes := header["minutes"]
	_, hasSpan := header["span_minutes"]
	if !hasEnd && !hasMinutes && !hasSpan {
		return nil, nil, fmt.Errorf("the file needs an %q column or a %q column so the length of each shift is known", "end", "minutes")
	}

	shifts := []Shift{}
	warnings := []string{}
	for n, row := range rows {
		line := n + 2
		get := func(name string) string {
			if i, ok := header[name]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if get("agent") == "" && get("date") == "" {
			continue
		}

		date, err := ParseDate(get("date"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		start, err := ParseClock(get("start"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}

		minutes := 0
		switch {
		case get("minutes") != "":
			minutes, err = strconv.Atoi(get("minutes"))
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("line %d: %q is not a number of minutes", line, get("minutes")))
				continue
			}
		case get("span_minutes") != "":
			minutes, err = strconv.Atoi(get("span_minutes"))
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("line %d: %q is not a number of minutes", line, get("span_minutes")))
				continue
			}
		default:
			end, err := ParseClock(get("end"))
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
				continue
			}
			// An end earlier than the start is the overnight shift this whole
			// tool exists for, not a mistake: 22:00 to 07:00 is nine hours.
			minutes = int(end) - int(start)
			if minutes <= 0 {
				minutes += MinutesPerDay
			}
		}

		shift := Shift{
			ID:        strings.TrimSpace(get("shift_id")),
			AgentID:   get("agent"),
			ClientID:  get("client"),
			Date:      date,
			Start:     start,
			Minutes:   minutes,
			Zone:      get("zone"),
			Breaks:    []Break{},
			RestDay:   truthy(get("rest_day")),
			Published: get("published") == "" || truthy(get("published")),
			Note:      get("note"),
		}
		if shift.Zone == "" {
			shift.Zone = defaultZone
		}
		if kind, err := ParseHolidayKind(get("holiday")); err == nil {
			shift.Holiday = kind
		} else {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
		}

		// A single unpaid meal break is the common case and the one a
		// spreadsheet records: a column of minutes, placed in the middle of
		// the shift unless the file says where.
		if raw := get("break_minutes"); raw != "" {
			length, err := strconv.Atoi(raw)
			if err != nil || length < 0 {
				warnings = append(warnings, fmt.Sprintf("line %d: %q is not a number of break minutes", line, raw))
			} else if length > 0 {
				after := (minutes - length) / 2
				if raw := get("break_after_minutes"); raw != "" {
					if parsed, err := strconv.Atoi(raw); err == nil {
						after = parsed
					}
				}
				shift.Breaks = append(shift.Breaks, Break{
					Label:        "Meal break",
					AfterMinutes: after,
					Minutes:      length,
					Paid:         truthy(get("break_paid")),
				})
			}
		}

		if err := shift.Validate(); err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		shifts = append(shifts, shift)
	}
	return shifts, warnings, nil
}

// ReadAttendanceCSV reads attendance entries for appending. The times are read
// in the zone given, unless the cell carries its own offset.
//
// Nothing here is given a sequence number or a back-dating stamp: those are the
// log's to assign when the entries are appended, which is what stops an import
// from laundering a late entry into one that looks live.
func ReadAttendanceCSV(reader io.Reader, loc *time.Location) ([]Event, []string, error) {
	rows, header, err := readTable(reader)
	if err != nil {
		return nil, nil, err
	}
	for _, needed := range []string{"agent", "kind", "at"} {
		if _, ok := header[needed]; !ok {
			return nil, nil, fmt.Errorf("the file needs a %q column; the header row read %s", needed, strings.Join(headerNames(header), ", "))
		}
	}

	events := []Event{}
	warnings := []string{}
	for n, row := range rows {
		line := n + 2
		get := func(name string) string {
			if i, ok := header[name]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if get("agent") == "" {
			continue
		}
		kind, err := ParseEventKind(get("kind"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		at, err := ParseMinute(get("at"), loc)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if at == 0 {
			warnings = append(warnings, fmt.Sprintf("line %d: no time on the entry", line))
			continue
		}
		source := get("source")
		if source == "" {
			source = "import"
		}
		events = append(events, Event{
			Kind:    kind,
			AgentID: slug(get("agent")),
			At:      at,
			Source:  source,
			Reason:  get("reason"),
			Note:    get("note"),
		})
	}
	return events, warnings, nil
}

// readTable reads a CSV with a header row and returns the rows plus a map from
// a normalised column name to its position.
func readTable(reader io.Reader) ([][]string, map[string]int, error) {
	parser := csv.NewReader(reader)
	parser.FieldsPerRecord = -1
	parser.TrimLeadingSpace = true
	records, err := parser.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("that file is not readable as CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, fmt.Errorf("that file is empty")
	}
	header := map[string]int{}
	for i, name := range records[0] {
		key := strings.ToLower(strings.TrimSpace(name))
		key = strings.ReplaceAll(key, " ", "_")
		key = strings.ReplaceAll(key, "-", "_")
		key = strings.TrimPrefix(key, "\xef\xbb\xbf") // a byte order mark from a spreadsheet export
		if key == "" {
			continue
		}
		if _, taken := header[key]; !taken {
			header[key] = i
		}
	}
	return records[1:], header, nil
}

func headerNames(header map[string]int) []string {
	out := make([]string, 0, len(header))
	for name := range header {
		out = append(out, name)
	}
	return out
}

func truthy(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "yes", "y", "true", "1", "oo":
		return true
	}
	return false
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func pct(bp int) string { return strconv.FormatFloat(float64(bp)/100, 'f', 2, 64) }

func stampOrBlank(at Minute, loc *time.Location) string {
	if at == 0 {
		return ""
	}
	return at.Format(loc)
}
