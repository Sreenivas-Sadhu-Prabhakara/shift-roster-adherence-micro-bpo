package roster

import (
	"strings"
	"testing"
)

func TestReadRosterCSV(t *testing.T) {
	in := `agent,client,date,start,end,break_minutes,zone,note
mika,acme,2026-01-15,22:00,07:00,60,Asia/Manila,graveyard
ben,acme,2026-01-15,09:00,18:00,60,America/New_York,client hours
mika,acme,2026-01-16,22:00,07:00,,,no break recorded
`
	shifts, warnings, err := ReadRosterCSV(strings.NewReader(in), "Asia/Manila")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if len(shifts) != 3 {
		t.Fatalf("read %d shifts, want 3", len(shifts))
	}

	// The overnight row: an end earlier than the start is nine hours, not a
	// negative shift and not an error.
	if shifts[0].Minutes != 9*60 {
		t.Fatalf("22:00 to 07:00 read as %d minutes, want 540", shifts[0].Minutes)
	}
	if len(shifts[0].Breaks) != 1 || shifts[0].Breaks[0].Minutes != 60 {
		t.Fatalf("the break did not come through: %+v", shifts[0].Breaks)
	}
	// With no position given, the break is placed in the middle of the shift.
	if shifts[0].Breaks[0].AfterMinutes != 240 {
		t.Fatalf("the break landed %d minutes in, want 240", shifts[0].Breaks[0].AfterMinutes)
	}
	if shifts[0].ScheduledMinutes() != 8*60 {
		t.Fatalf("the paid minutes are %d, want 480", shifts[0].ScheduledMinutes())
	}
	if shifts[1].Zone != "America/New_York" {
		t.Fatalf("the zone column was ignored: %q", shifts[1].Zone)
	}
	if shifts[2].Zone != "Asia/Manila" {
		t.Fatalf("a blank zone should fall back to the one given, got %q", shifts[2].Zone)
	}
	if !shifts[0].Published {
		t.Fatal("a roster imported from a spreadsheet is a published roster unless it says otherwise")
	}
}

func TestReadRosterCSVWithMinutesInsteadOfAnEnd(t *testing.T) {
	in := "Agent,Date,Start,Minutes,Rest Day,Holiday\nmika,2026-01-15,22:00,540,yes,regular\n"
	shifts, warnings, err := ReadRosterCSV(strings.NewReader(in), "Asia/Manila")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(warnings) != 0 || len(shifts) != 1 {
		t.Fatalf("read %d shifts with warnings %v", len(shifts), warnings)
	}
	if shifts[0].Minutes != 540 || !shifts[0].RestDay || shifts[0].Holiday != RegularHoliday {
		t.Fatalf("the row read as %+v", shifts[0])
	}
}

func TestReadRosterCSVReportsBadRowsAndKeepsTheGoodOnes(t *testing.T) {
	in := `agent,date,start,end
mika,2026-01-15,22:00,07:00
ben,2026-02-30,09:00,18:00
sam,2026-01-15,25:00,18:00
,,,
mika,2026-01-17,22:00,07:00
`
	shifts, warnings, err := ReadRosterCSV(strings.NewReader(in), "Asia/Manila")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(shifts) != 2 {
		t.Fatalf("read %d good rows, want 2", len(shifts))
	}
	if len(warnings) != 2 {
		t.Fatalf("expected two warnings, got %v", warnings)
	}
	for _, w := range warnings {
		if !strings.HasPrefix(w, "line ") {
			t.Fatalf("a warning has to name the line it came from: %q", w)
		}
	}
}

func TestReadRosterCSVNeedsItsColumns(t *testing.T) {
	for _, in := range []string{
		"",
		"date,start,end\n2026-01-15,22:00,07:00\n",
		"agent,start,end\nmika,22:00,07:00\n",
		"agent,date,start\nmika,2026-01-15,22:00\n",
	} {
		if _, _, err := ReadRosterCSV(strings.NewReader(in), "Asia/Manila"); err == nil {
			t.Fatalf("a file without the columns it needs must be refused: %q", in)
		}
	}
}

func TestReadAttendanceCSV(t *testing.T) {
	manila := MustLoadZone("Asia/Manila")
	in := `agent,kind,at,source
mika,login,2026-01-15 22:00,biometric
mika,break-start,2026-01-16 02:00,biometric
mika,break_end,2026-01-16T03:00,biometric
mika,logout,2026-01-16T07:00:00+08:00,biometric
mika,teleport,2026-01-16 08:00,biometric
`
	events, warnings, err := ReadAttendanceCSV(strings.NewReader(in), manila)
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("read %d entries, want 4", len(events))
	}
	if len(warnings) != 1 {
		t.Fatalf("the unreadable kind should warn once, got %v", warnings)
	}
	if events[0].At != at("2026-01-15 22:00") {
		t.Fatalf("the first entry is at %s", events[0].At)
	}
	if events[3].At != at("2026-01-16 07:00") {
		t.Fatalf("a timestamp with its own offset read as %s", events[3].At)
	}
	// Nothing read from a file gets to arrive pre-stamped.
	for _, e := range events {
		if e.Seq != 0 || e.Backdated || e.RecordedAt != 0 {
			t.Fatalf("an imported entry must not carry its own provenance: %+v", e)
		}
	}
}

func TestImportedAttendanceIsStampedByTheLogNotByTheFile(t *testing.T) {
	// The point of the import rule: a timesheet from last week, loaded today,
	// is back-dated and the record has to say so.
	r := seeded(t)
	events, _, err := ReadAttendanceCSV(strings.NewReader(
		"agent,kind,at\nmika,login,2026-01-15 22:00\n"), MustLoadZone("Asia/Manila"))
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	now := at("2026-01-22 09:00")
	if _, err := r.Record(events[0], now); err == nil {
		t.Fatal("importing a week-old entry with no reason must be refused")
	}
	events[0].Reason = "migrated from the January spreadsheet"
	saved, err := r.Record(events[0], now)
	if err != nil {
		t.Fatalf("importing with a reason: %v", err)
	}
	if !saved.Backdated || saved.LagMinutes != 9300 {
		t.Fatalf("the imported entry is not stamped as back-dated: %+v", saved)
	}
}

func TestWriteCSVsHaveHeadersAndRows(t *testing.T) {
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
	}{{Login, "2026-01-15 22:00"}, {Logout, "2026-01-16 07:00"}} {
		if _, err := r.Record(Event{Kind: e.kind, AgentID: "mika", At: at(e.at)}, at(e.at)); err != nil {
			t.Fatalf("recording: %v", err)
		}
	}

	filter := Filter{}
	measured := r.Measure(filter, 0)
	pay, err := r.Pay(filter, 0)
	if err != nil {
		t.Fatalf("pricing: %v", err)
	}

	for _, c := range []struct {
		name        string
		write       func(*strings.Builder) error
		wantHeader  string
		wantContent string
	}{
		{"roster", func(b *strings.Builder) error { return WriteRosterCSV(b, r.Roster(filter)) },
			"shift_id,agent,client,zone,date,start,end,crosses_midnight", "s00001,mika,acme,Asia/Manila,2026-01-15,22:00,07:00,yes"},
		{"adherence", func(b *strings.Builder) error { return WriteAdherenceCSV(b, measured, r.Policy.HomeZone) },
			"shift_id,agent,client,date,shift,scheduled_minutes", "100.00"},
		{"payroll", func(b *strings.Builder) error { return WritePayrollCSV(b, pay) },
			"shift_id,agent,client,date,day_kind,payable_minutes", "ordinary day,540,480,60,480,480,0"},
		{"intervals", func(b *strings.Builder) error {
			return WriteIntervalCSV(b, r.IntervalReport(filter, 0), r.Policy.HomeZone)
		}, "date,interval_start,interval_end,rostered_heads", "2026-01-15,22:00,22:30,1,1"},
		{"attendance", func(b *strings.Builder) error { return WriteAttendanceCSV(b, r.Log, r.Policy.HomeZone) },
			"seq,agent,kind,at,recorded_at,lag_minutes,backdated", "1,mika,login,2026-01-15 22:00"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out strings.Builder
			if err := c.write(&out); err != nil {
				t.Fatalf("writing: %v", err)
			}
			text := out.String()
			if !strings.HasPrefix(text, c.wantHeader) {
				t.Fatalf("the header reads %q", strings.SplitN(text, "\n", 2)[0])
			}
			if !strings.Contains(text, c.wantContent) {
				t.Fatalf("the rows do not contain %q:\n%s", c.wantContent, text)
			}
		})
	}
}

func TestAttendanceExportKeepsSupersededLines(t *testing.T) {
	r := seeded(t)
	first, err := r.Record(Event{Kind: Login, AgentID: "mika", At: at("2026-01-15 22:00")}, at("2026-01-15 22:00"))
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	if _, err := r.Record(Event{
		Kind: Login, AgentID: "mika", At: at("2026-01-15 21:45"), Supersedes: first.Seq,
		Reason: "clocked in at the other terminal",
	}, at("2026-01-15 22:30")); err != nil {
		t.Fatalf("correcting: %v", err)
	}

	var out strings.Builder
	if err := WriteAttendanceCSV(&out, r.Log, r.Policy.HomeZone); err != nil {
		t.Fatalf("writing: %v", err)
	}
	text := out.String()
	if strings.Count(text, "mika,login") != 2 {
		t.Fatalf("both the wrong entry and its correction have to appear:\n%s", text)
	}
	if !strings.Contains(text, "clocked in at the other terminal") {
		t.Fatal("the reason for the correction belongs in the export")
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if !strings.Contains(lines[1], ",2,") {
		t.Fatalf("the superseded line has to say which entry replaced it: %q", lines[1])
	}
}

func TestRosterCSVRoundTrip(t *testing.T) {
	r := seeded(t)
	for i := 0; i < 3; i++ {
		if _, err := r.PutShift(Shift{
			AgentID: "mika", ClientID: "acme", Date: MustParseDate("2026-01-15").AddDays(i * 2),
			Start: MustParseClock("22:00"), Minutes: 9 * 60, Zone: "Asia/Manila",
			Breaks: []Break{{Label: "Meal break", AfterMinutes: 4 * 60, Minutes: 60}},
		}); err != nil {
			t.Fatalf("rostering: %v", err)
		}
	}
	var out strings.Builder
	if err := WriteRosterCSV(&out, r.Roster(Filter{})); err != nil {
		t.Fatalf("writing: %v", err)
	}
	back, warnings, err := ReadRosterCSV(strings.NewReader(out.String()), "Asia/Manila")
	if err != nil {
		t.Fatalf("reading it back: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("a file this tool wrote should read back clean: %v", warnings)
	}
	if len(back) != 3 {
		t.Fatalf("read %d rows back, want 3", len(back))
	}
	for i, s := range back {
		original := r.Shifts[i]
		if s.AgentID != original.AgentID || s.Date != original.Date || s.Start != original.Start {
			t.Fatalf("row %d changed shape: %+v against %+v", i, s, original)
		}
		if s.Minutes != original.Minutes {
			t.Fatalf("row %d is %d minutes, was %d", i, s.Minutes, original.Minutes)
		}
		if s.ScheduledMinutes() != original.ScheduledMinutes() {
			t.Fatalf("row %d has %d paid minutes, was %d", i, s.ScheduledMinutes(), original.ScheduledMinutes())
		}
	}
}

func TestReadTableToleratesSpreadsheetHabits(t *testing.T) {
	// A header with capitals, spaces, a trailing empty column and a byte order
	// mark from Excel. All of these arrive in real files.
	in := "\xef\xbb\xbfAgent , Date ,Start,End,\nmika,2026-01-15,22:00,07:00,\n"
	shifts, warnings, err := ReadRosterCSV(strings.NewReader(in), "Asia/Manila")
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	if len(shifts) != 1 || len(warnings) != 0 {
		t.Fatalf("read %d rows with warnings %v", len(shifts), warnings)
	}
	if shifts[0].AgentID != "mika" {
		t.Fatalf("the agent column read as %q", shifts[0].AgentID)
	}
}
