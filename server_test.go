package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/shift-roster-adherence-micro-bpo/internal/roster"
)

// fixedNow is 2026-01-16 07:00 Manila, the morning after the graveyard shift
// the tests roster. A fixed clock is what makes the back-dating rules testable.
func fixedNow() roster.Minute {
	at, _ := roster.Resolve(roster.MustParseDate("2026-01-16"), roster.MustParseClock("07:00"),
		roster.MustLoadZone("Asia/Manila"))
	return at
}

// atManila reads a wall clock in the agents' zone as an instant.
func atManila(raw string) roster.Minute {
	at, err := roster.ParseMinute(raw, roster.MustLoadZone("Asia/Manila"))
	if err != nil {
		panic(err)
	}
	return at
}

// clockAt records one attendance entry with the machine's clock set to the
// moment it happened, which is what a live timeclock does. Without it every
// entry in a test looks back-dated, because the fixed clock sits at the end of
// the shift.
func clockAt(t *testing.T, s *Server, kind, agent, when string) {
	t.Helper()
	at := atManila(when)
	s.now = func() roster.Minute { return at }
	defer func() { s.now = fixedNow }()
	mustDo(t, s, "POST", "/api/clocking",
		`{"kind":"`+kind+`","agentId":"`+agent+`","at":"`+when+`","source":"biometric"}`)
}

func testServer(t *testing.T) *Server {
	t.Helper()
	store := tempStore(t)
	s := NewServer(store, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}})
	s.now = fixedNow
	return s
}

func do(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func mustDo(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := do(t, s, method, target, body)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s = %d: %s", method, target, w.Code, w.Body.String())
	}
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", w.Body.String(), err)
	}
	return out
}

// seedShop puts one agent, one client and one graveyard shift on the register.
func seedShop(t *testing.T, s *Server) {
	t.Helper()
	mustDo(t, s, "PUT", "/api/agent", `{"id":"mika","name":"Mika R.","team":"Night","active":true,"rate":{"basis":"daily","amount":80000}}`)
	mustDo(t, s, "PUT", "/api/client", `{"id":"acme","name":"Acme Support","zone":"America/New_York","cover":{"start":"09:00","end":"17:00"},"minAgents":1}`)
	mustDo(t, s, "PUT", "/api/shift", `{"agentId":"mika","clientId":"acme","date":"2026-01-15","start":"22:00","minutes":540,"zone":"Asia/Manila","breaks":[{"label":"Meal break","afterMinutes":240,"minutes":60,"paid":false}],"published":true}`)
}

func TestStateEndpoint(t *testing.T) {
	s := testServer(t)
	got := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if got.Today.String() != "2026-01-16" {
		t.Fatalf("today reads %s; it has to be the day where the agents are", got.Today)
	}
	if got.Policy.NightDiffBP != roster.NightDiffFloorBP || got.Floors.NightDiffBP != roster.NightDiffFloorBP {
		t.Fatalf("the statutory floors are missing from the state: %+v", got.Floors)
	}
	if got.DataFile == "" {
		t.Fatal("the interface has to be able to show which file it is editing")
	}
	if len(got.Zones) == 0 {
		t.Fatal("the zone list is empty")
	}
}

func TestTheInterfaceIsServedAndNothingLeaksInIt(t *testing.T) {
	s := testServer(t)
	w := mustDo(t, s, "GET", "/", "")
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options is %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control is %q; somebody's hours do not belong in a disk cache", got)
	}
}

func TestRosterAndAdherenceEndToEnd(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)

	// Ten minutes late, break taken as rostered, logged out on time.
	clockAt(t, s, "login", "mika", "2026-01-15 22:10")
	clockAt(t, s, "break-start", "mika", "2026-01-16 02:00")
	clockAt(t, s, "break-end", "mika", "2026-01-16 03:00")
	clockAt(t, s, "logout", "mika", "2026-01-16 07:00")

	rosterOut := decode[rosterResponse](t, mustDo(t, s, "GET", "/api/roster?from=2026-01-15&to=2026-01-16", ""))
	if len(rosterOut.Rows) != 1 || rosterOut.Rostered != 480 {
		t.Fatalf("the roster reads %+v", rosterOut)
	}

	adherence := decode[adherenceResponse](t, mustDo(t, s, "GET", "/api/adherence?from=2026-01-15&to=2026-01-16", ""))
	if len(adherence.Rows) != 1 {
		t.Fatalf("expected one measured shift, got %d", len(adherence.Rows))
	}
	row := adherence.Rows[0]
	if row.LateBy != 10 || row.AdheredMinutes != 470 || row.ShrinkageMinutes != 10 {
		t.Fatalf("ten minutes late should read as ten minutes of shrinkage: %+v", row)
	}
	if adherence.Summary.AdherenceBP != roster.BasisPoints(470, 480) {
		t.Fatalf("the summary disagrees with the row: %d", adherence.Summary.AdherenceBP)
	}

	pay := decode[payResponse](t, mustDo(t, s, "GET", "/api/pay?from=2026-01-15&to=2026-01-16", ""))
	if len(pay.Rows) != 1 {
		t.Fatalf("expected one priced shift, got %d", len(pay.Rows))
	}
	if pay.Rows[0].NightMinutes != 410 {
		t.Fatalf("night minutes = %d, want 410", pay.Rows[0].NightMinutes)
	}
	if pay.Totals.Total == 0 {
		t.Fatal("the period total came to nothing")
	}

	agents := decode[agentsResponse](t, mustDo(t, s, "GET", "/api/agents", ""))
	if len(agents.Rows) != 1 || agents.Rows[0].AgentID != "mika" {
		t.Fatalf("the per-agent report reads %+v", agents.Rows)
	}

	intervals := decode[intervalsResponse](t, mustDo(t, s, "GET", "/api/intervals?from=2026-01-15&to=2026-01-16", ""))
	if len(intervals.Rows) == 0 {
		t.Fatal("the interval grid is empty")
	}

	coverage := decode[coverageResponse](t, mustDo(t, s, "GET", "/api/coverage?client=acme&from=2026-01-15&to=2026-01-15", ""))
	if len(coverage.Rows) == 0 {
		t.Fatal("the coverage check returned nothing for a client with sold hours")
	}

	log := decode[logResponse](t, mustDo(t, s, "GET", "/api/log", ""))
	if log.Total != 4 || len(log.Rows) != 4 {
		t.Fatalf("the log shows %d of %d entries, want 4 of 4", len(log.Rows), log.Total)
	}
	if log.Rows[0].Kind != roster.Logout {
		t.Fatalf("the log should read newest first, got %s", log.Rows[0].Kind)
	}
}

func TestClockingRefusesWhatItShould(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)

	for _, c := range []struct {
		name string
		body string
	}{
		{"an agent who is not on the register", `{"kind":"login","agentId":"ghost","at":"2026-01-15 22:00"}`},
		{"an entry in the future", `{"kind":"login","agentId":"mika","at":"2026-01-17 22:00"}`},
		{"an entry nobody will explain", `{"kind":"login","agentId":"mika","at":"2026-01-10 22:00"}`},
		{"a kind nobody recognises", `{"kind":"teleport","agentId":"mika","at":"2026-01-15 22:00"}`},
		{"a time nobody can read", `{"kind":"login","agentId":"mika","at":"last tuesday"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := do(t, s, "POST", "/api/clocking", c.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("%s returned %d: %s", c.name, w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), `"error"`) {
				t.Fatalf("the refusal has to say why: %s", w.Body.String())
			}
		})
	}

	// The same back-dated entry, with a reason, is accepted and marked.
	w := mustDo(t, s, "POST", "/api/clocking",
		`{"kind":"login","agentId":"mika","at":"2026-01-10 22:00","reason":"the biometric clock was down that week"}`)
	saved := decode[roster.Event](t, w)
	if !saved.Backdated {
		t.Fatal("an entry six days old is back-dated and the record has to say so")
	}
}

func TestCorrectionLeavesBothLinesInTheLog(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	clockAt(t, s, "login", "mika", "2026-01-15 22:10")
	first := decode[logResponse](t, mustDo(t, s, "GET", "/api/log", "")).Rows[0].Event

	if w := do(t, s, "POST", "/api/clocking",
		`{"kind":"login","agentId":"mika","at":"2026-01-15 22:00","supersedes":1}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a correction with no reason returned %d", w.Code)
	}

	mustDo(t, s, "POST", "/api/clocking",
		`{"kind":"login","agentId":"mika","at":"2026-01-15 22:00","supersedes":1,"reason":"clocked in at the other terminal"}`)

	log := decode[logResponse](t, mustDo(t, s, "GET", "/api/log", ""))
	if log.Total != 2 {
		t.Fatalf("the log holds %d entries; a correction adds a line", log.Total)
	}
	var superseded int
	for _, row := range log.Rows {
		if row.Seq == first.Seq {
			superseded = row.SupersededBy
		}
	}
	if superseded == 0 {
		t.Fatal("the log has to show which entry replaced the wrong one")
	}

	// And the measurement now uses the corrected time.
	adherence := decode[adherenceResponse](t, mustDo(t, s, "GET", "/api/adherence", ""))
	if adherence.Rows[0].LateBy != 0 {
		t.Fatalf("after the correction the agent was on time, got %d minutes late", adherence.Rows[0].LateBy)
	}
}

func TestSettingsRefuseBelowTheStatutoryFloor(t *testing.T) {
	s := testServer(t)
	w := do(t, s, "PUT", "/api/settings", `{"policy":{"nightDiffBp":500}}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a night differential below ten per cent returned %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Labor Code") {
		t.Fatalf("the refusal should name the rule: %s", w.Body.String())
	}

	// Above the floor is the shop's own business.
	got := decode[stateResponse](t, mustDo(t, s, "PUT", "/api/settings", `{"policy":{"nightDiffBp":1500,"lateGraceMinutes":0}}`))
	if got.Policy.NightDiffBP != 1500 || got.Policy.LateGraceMinutes != 0 {
		t.Fatalf("the settings did not take: %+v", got.Policy)
	}
}

func TestShiftEndpointRefusesAClash(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	w := do(t, s, "PUT", "/api/shift",
		`{"agentId":"mika","clientId":"acme","date":"2026-01-16","start":"06:00","minutes":480,"zone":"Asia/Manila"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("an overlapping shift the next morning returned %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "overlaps") {
		t.Fatalf("the refusal should say what it clashes with: %s", w.Body.String())
	}
}

func TestDeleteEndpoints(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	if w := do(t, s, "DELETE", "/api/agent?id=mika", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("an agent with shifts on the roster returned %d", w.Code)
	}
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if state.Shifts != 1 {
		t.Fatalf("the register holds %d shifts", state.Shifts)
	}
	roster := decode[rosterResponse](t, mustDo(t, s, "GET", "/api/roster", ""))
	mustDo(t, s, "DELETE", "/api/shift?id="+roster.Rows[0].Shift.ID, "")
	mustDo(t, s, "DELETE", "/api/agent?id=mika", "")
	mustDo(t, s, "DELETE", "/api/client?id=acme", "")
	if w := do(t, s, "DELETE", "/api/shift?id=nothing", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("deleting a shift that is not there returned %d", w.Code)
	}
}

func TestImportRoster(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	body := "agent,client,date,start,end,break_minutes\nmika,acme,2026-01-20,22:00,07:00,60\nmika,acme,2026-01-21,22:00,07:00,60\nghost,acme,2026-01-22,22:00,07:00,60\n"
	got := decode[importResponse](t, mustDo(t, s, "POST", "/api/roster.csv?mode=merge", body))
	if got.Accepted != 2 {
		t.Fatalf("accepted %d rows, want 2: %+v", got.Accepted, got)
	}
	if len(got.Warnings) != 1 {
		t.Fatalf("the row for an unknown agent should warn: %v", got.Warnings)
	}
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if state.Shifts != 3 {
		t.Fatalf("the register holds %d shifts, want the original plus two", state.Shifts)
	}

	// Replace swaps the roster and keeps everything else.
	replaced := decode[importResponse](t, mustDo(t, s, "POST", "/api/roster.csv?mode=replace",
		"agent,date,start,end\nmika,2026-02-01,09:00,18:00\n"))
	if replaced.Accepted != 1 {
		t.Fatalf("the replacement accepted %d rows", replaced.Accepted)
	}
	state = decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if state.Shifts != 1 {
		t.Fatalf("after replacing, the register holds %d shifts", state.Shifts)
	}
	if len(state.Agents) != 1 {
		t.Fatal("replacing a roster must not remove the agents")
	}

	if w := do(t, s, "POST", "/api/roster.csv?mode=obliterate", "agent,date,start,end\nmika,2026-02-02,09:00,18:00\n"); w.Code != http.StatusBadRequest {
		t.Fatalf("an unknown mode returned %d", w.Code)
	}
}

func TestImportAttendanceOnlyAppends(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	body := "agent,kind,at\nmika,login,2026-01-14 22:00\nmika,logout,2026-01-15 07:00\n"

	// Without a reason the entries are refused one by one, because they are
	// older than the back-dating grace window.
	got := decode[importResponse](t, mustDo(t, s, "POST", "/api/attendance.csv", body))
	if got.Accepted != 0 || len(got.Warnings) != 2 {
		t.Fatalf("a week-old import with no reason should be refused row by row: %+v", got)
	}

	got = decode[importResponse](t, mustDo(t, s, "POST", "/api/attendance.csv?reason=migrated+from+the+January+sheet", body))
	if got.Accepted != 2 {
		t.Fatalf("with a reason the entries should be kept: %+v", got)
	}
	log := decode[logResponse](t, mustDo(t, s, "GET", "/api/log", ""))
	for _, row := range log.Rows {
		if !row.Backdated || row.Reason == "" {
			t.Fatalf("an imported entry has to carry its reason and its stamp: %+v", row)
		}
	}
}

func TestExports(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	clockAt(t, s, "login", "mika", "2026-01-15 22:00")
	clockAt(t, s, "logout", "mika", "2026-01-16 07:00")

	for _, c := range []struct{ path, header string }{
		{"/api/roster.csv", "shift_id,agent,client,zone,date,start,end"},
		{"/api/adherence.csv", "shift_id,agent,client,date,shift,scheduled_minutes"},
		{"/api/payroll.csv", "shift_id,agent,client,date,day_kind,payable_minutes"},
		{"/api/intervals.csv", "date,interval_start,interval_end,rostered_heads"},
		{"/api/attendance.csv", "seq,agent,kind,at,recorded_at"},
	} {
		t.Run(c.path, func(t *testing.T) {
			w := mustDo(t, s, "GET", c.path, "")
			if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
				t.Fatalf("Content-Type is %q", got)
			}
			if !strings.HasPrefix(w.Body.String(), c.header) {
				t.Fatalf("the header reads %q", strings.SplitN(w.Body.String(), "\n", 2)[0])
			}
			if len(strings.Split(strings.TrimSpace(w.Body.String()), "\n")) < 2 {
				t.Fatal("the export has a header and no rows")
			}
		})
	}
}

func TestBadQueriesAreRefusedNotGuessedAt(t *testing.T) {
	s := testServer(t)
	for _, target := range []string{
		"/api/roster?from=yesterday",
		"/api/roster?from=2026-02-30",
		"/api/adherence?from=2026-01-20&to=2026-01-10",
		"/api/coverage?from=2026-01-15&to=2026-01-15",
		"/api/coverage?client=ghost&from=2026-01-15&to=2026-01-15",
		"/api/log?limit=0",
		"/api/log?limit=everything",
	} {
		if w := do(t, s, "GET", target, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("%s returned %d: %s", target, w.Code, w.Body.String())
		}
	}
}

func TestUnknownFieldsAreRefused(t *testing.T) {
	// A typo in a field name must not be silently dropped: a shift saved with
	// "mins" instead of "minutes" would otherwise be saved as a zero-length one.
	s := testServer(t)
	seedShop(t, s)
	if w := do(t, s, "PUT", "/api/shift",
		`{"agentId":"mika","date":"2026-03-01","start":"22:00","mins":540}`); w.Code != http.StatusBadRequest {
		t.Fatalf("a request with an unknown field returned %d", w.Code)
	}
}

func TestNoOutboundReferencesInTheInterface(t *testing.T) {
	// The interface is served from the binary and must stay entirely local:
	// no CDN, no font service, no analytics.
	for _, name := range []string{"web/index.html", "web/assets/app.js", "web/assets/app.css"} {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		text := string(raw)
		for _, needle := range []string{"http://", "https://cdn", "googleapis", "unpkg", "jsdelivr", "fonts.g"} {
			if strings.Contains(text, needle) {
				t.Fatalf("%s refers to %q; this tool makes no outbound request of any kind", name, needle)
			}
		}
	}
}

// A file saved before 22 December 2026 has no rate for a holiday on a rest day.
// It opens, comes to the same money and says what is missing; the shop takes
// the rates with one action, and saving another setting does not do it for it.
func TestAnOlderFileKeepsItsAmountsUntilTheRatesAreTaken(t *testing.T) {
	s := testServer(t)
	seedShop(t, s)
	mustDo(t, s, "PUT", "/api/shift", `{"id":"s00001","agentId":"mika","clientId":"acme","date":"2026-01-15","start":"22:00","minutes":480,"zone":"Asia/Manila","breaks":[],"restDay":true,"holiday":"regular","published":true}`)
	clockAt(t, s, "login", "mika", "2026-01-15 22:00")
	clockAt(t, s, "logout", "mika", "2026-01-16 06:00")

	raw, err := os.ReadFile(s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`,\s*"(specialRestDayBp|holidayRestDayBp)": \d+`).ReplaceAll(raw, nil)
	if strings.Contains(string(old), "RestDayBp\"") {
		t.Fatalf("the two rates were not taken out of the file:\n%s", old)
	}
	path := filepath.Join(t.TempDir(), "old.json")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.store, err = OpenStore(path); err != nil {
		t.Fatal(err)
	}

	check := func(when string, total roster.Centavos, missing bool) {
		t.Helper()
		pay := decode[struct {
			Totals roster.PayTotals `json:"totals"`
		}](t, mustDo(t, s, "GET", "/api/pay?from=2026-01-15&to=2026-01-15", ""))
		state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
		if pay.Totals.Total != total || (pay.Totals.OutOfDate == 1) != missing || state.RestDayRatesMissing != missing || state.HolidayRestDays != 1 {
			t.Fatalf("%s: total %s, %d out of date, rates missing %t, %d such shifts; want %s and %t",
				when, pay.Totals.Total, pay.Totals.OutOfDate, state.RestDayRatesMissing, state.HolidayRestDays, total, missing)
		}
		csv := mustDo(t, s, "GET", "/api/payroll.csv?from=2026-01-15&to=2026-01-15", "").Body.String()
		if strings.Contains(csv, ",yes,yes\n") != missing {
			t.Fatalf("%s: the export does not say whether the rate is missing:\n%s", when, csv)
		}
	}
	// 800.00 x 200%, and 10% of that for eight night hours.
	check("as opened", 160000+16000, true)
	mustDo(t, s, "PUT", "/api/settings", `{"policy":{"lateGraceMinutes":3}}`)
	check("after another setting is saved", 160000+16000, true)
	mustDo(t, s, "POST", "/api/settings/rest-day-rates", "")
	// 800.00 x 260%, and 10% of that.
	check("after the rates are taken", 208000+20800, false)
	mustDo(t, s, "PUT", "/api/settings", `{"policy":{"lateGraceMinutes":4}}`)
	check("after a page from before the update saves", 208000+20800, false)
}
