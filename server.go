package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/shift-roster-adherence-micro-bpo/internal/roster"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and a month of timesheets is well inside this.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	// now is injectable so the tests can fix the clock. In production it is
	// the machine's own.
	now func() roster.Minute
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{
		store: store,
		ui:    ui,
		mux:   http.NewServeMux(),
		now:   func() roster.Minute { return roster.Minute(time.Now().Unix() / 60) },
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's hours and wage rate.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/roster", s.handleRoster)
	s.mux.HandleFunc("GET /api/adherence", s.handleAdherence)
	s.mux.HandleFunc("GET /api/agents", s.handleAgentsReport)
	s.mux.HandleFunc("GET /api/intervals", s.handleIntervals)
	s.mux.HandleFunc("GET /api/coverage", s.handleCoverage)
	s.mux.HandleFunc("GET /api/pay", s.handlePay)
	s.mux.HandleFunc("GET /api/log", s.handleLog)

	s.mux.HandleFunc("GET /api/roster.csv", s.handleRosterCSV)
	s.mux.HandleFunc("GET /api/adherence.csv", s.handleAdherenceCSV)
	s.mux.HandleFunc("GET /api/payroll.csv", s.handlePayrollCSV)
	s.mux.HandleFunc("GET /api/intervals.csv", s.handleIntervalsCSV)
	s.mux.HandleFunc("GET /api/attendance.csv", s.handleAttendanceCSV)

	s.mux.HandleFunc("PUT /api/agent", s.handlePutAgent)
	s.mux.HandleFunc("DELETE /api/agent", s.handleDeleteAgent)
	s.mux.HandleFunc("PUT /api/client", s.handlePutClient)
	s.mux.HandleFunc("DELETE /api/client", s.handleDeleteClient)
	s.mux.HandleFunc("PUT /api/shift", s.handlePutShift)
	s.mux.HandleFunc("DELETE /api/shift", s.handleDeleteShift)
	s.mux.HandleFunc("POST /api/clocking", s.handleClocking)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/settings/rest-day-rates", s.handleTakeRestDayRates)
	s.mux.HandleFunc("POST /api/roster.csv", s.handleImportRoster)
	s.mux.HandleFunc("POST /api/attendance.csv", s.handleImportAttendance)
}

// ---------- reads ----------

type stateResponse struct {
	Today    roster.Date     `json:"today"`
	Now      roster.Minute   `json:"now"`
	DataFile string          `json:"dataFile"`
	Shop     roster.Shop     `json:"shop"`
	Policy   roster.Policy   `json:"policy"`
	Agents   []roster.Agent  `json:"agents"`
	Clients  []roster.Client `json:"clients"`
	Teams    []string        `json:"teams"`
	Zones    []string        `json:"zones"`
	Shifts   int             `json:"shifts"`
	Events   int             `json:"events"`
	Defaults roster.Policy   `json:"defaults"`
	Floors   floorsInfo      `json:"floors"`
	// RestDayRatesMissing says the file predates the two rates for a holiday
	// or special day on a rest day; HolidayRestDays is how many shifts on the
	// roster fall on such a day.
	RestDayRatesMissing bool `json:"restDayRatesMissing"`
	HolidayRestDays     int  `json:"holidayRestDays"`
}

// floorsInfo is what the Labor Code sets as the minimum, shown beside every
// editable rate so a shop can see which way its own figure differs.
type floorsInfo struct {
	NightDiffBP       int    `json:"nightDiffBp"`
	OvertimeBP        int    `json:"overtimeBp"`
	RestDayOvertimeBP int    `json:"restDayOvertimeBp"`
	RestDayPremiumBP  int    `json:"restDayPremiumBp"`
	RegularHolidayBP  int    `json:"regularHolidayBp"`
	SpecialRestDayBP  int    `json:"specialRestDayBp"`
	HolidayRestDayBP  int    `json:"holidayRestDayBp"`
	NormalDayMinutes  int    `json:"normalDayMinutes"`
	MealPeriodMinutes int    `json:"mealPeriodMinutes"`
	NightWindow       string `json:"nightWindow"`
	WeeklyRestDays    int    `json:"weeklyRestAfterDays"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{
		Now:      now,
		DataFile: s.store.Path(),
		Agents:   []roster.Agent{},
		Clients:  []roster.Client{},
		Defaults: roster.DefaultPolicy(),
		Floors: floorsInfo{
			NightDiffBP:       roster.NightDiffFloorBP,
			OvertimeBP:        roster.OvertimeFloorBP,
			RestDayOvertimeBP: roster.RestDayOvertimeFloorBP,
			RestDayPremiumBP:  roster.RestDayPremiumFloorBP,
			RegularHolidayBP:  roster.RegularHolidayFloorBP,
			SpecialRestDayBP:  roster.SpecialRestDayFloorBP,
			HolidayRestDayBP:  roster.HolidayRestDayFloorBP,
			NormalDayMinutes:  roster.NormalDayFloorMinutes,
			MealPeriodMinutes: roster.MealPeriodFloorMinutes,
			NightWindow:       roster.DailyWindow{Start: roster.NightWindowStart, End: roster.NightWindowEnd}.String(),
			WeeklyRestDays:    roster.WeeklyRestAfterDays,
		},
	}
	s.store.Read(func(register *roster.Register) {
		out.Shop = register.Shop
		out.Policy = register.Policy
		out.RestDayRatesMissing = register.Policy.RestDayRatesMissing()
		for _, shift := range register.Shifts {
			if shift.RestDay && shift.Holiday != roster.NotHoliday {
				out.HolidayRestDays++
			}
		}
		out.Agents = append(out.Agents, register.Agents...)
		out.Clients = append(out.Clients, register.Clients...)
		out.Teams = register.Teams()
		out.Zones = register.Zones()
		out.Shifts = len(register.Shifts)
		out.Events = len(register.Log.Events)
		// Today is the day where the agents are, which is the day the roster
		// is read in — not the day on a server somewhere else.
		if loc, err := roster.LoadZone(register.Policy.HomeZone); err == nil {
			out.Today, _ = now.In(loc)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type rosterResponse struct {
	From     roster.Date          `json:"from"`
	To       roster.Date          `json:"to"`
	Rows     []roster.ShiftWindow `json:"rows"`
	Rest     []roster.RestWarning `json:"restWarnings"`
	Rostered int                  `json:"rosteredMinutes"`
}

func (s *Server) handleRoster(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := rosterResponse{From: filter.From, To: filter.To, Rows: []roster.ShiftWindow{}, Rest: []roster.RestWarning{}}
	s.store.Read(func(register *roster.Register) {
		out.Rows = append(out.Rows, register.Roster(filter)...)
		out.Rest = append(out.Rest, register.RestWarnings(filter)...)
	})
	for _, row := range out.Rows {
		out.Rostered += row.ScheduledMinutes()
	}
	writeJSON(w, http.StatusOK, out)
}

type adherenceResponse struct {
	From    roster.Date        `json:"from"`
	To      roster.Date        `json:"to"`
	Rows    []roster.Adherence `json:"rows"`
	Summary roster.Summary     `json:"summary"`
}

func (s *Server) handleAdherence(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := adherenceResponse{From: filter.From, To: filter.To, Rows: []roster.Adherence{}}
	now := s.now()
	s.store.Read(func(register *roster.Register) {
		out.Rows = append(out.Rows, register.Measure(filter, now)...)
		out.Summary = roster.Summarise(out.Rows, register.Policy)
	})
	writeJSON(w, http.StatusOK, out)
}

type agentsResponse struct {
	Rows    []roster.AgentLine `json:"rows"`
	Summary roster.Summary     `json:"summary"`
}

func (s *Server) handleAgentsReport(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := agentsResponse{Rows: []roster.AgentLine{}}
	now := s.now()
	var failure error
	s.store.Read(func(register *roster.Register) {
		rows, err := register.ByAgent(filter, now)
		if err != nil {
			failure = err
			return
		}
		out.Rows = append(out.Rows, rows...)
		out.Summary = roster.Summarise(register.Measure(filter, now), register.Policy)
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type intervalsResponse struct {
	Zone string          `json:"zone"`
	Rows []roster.Bucket `json:"rows"`
}

func (s *Server) handleIntervals(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := intervalsResponse{Rows: []roster.Bucket{}}
	now := s.now()
	s.store.Read(func(register *roster.Register) {
		out.Zone = register.Policy.HomeZone
		out.Rows = append(out.Rows, register.IntervalReport(filter, now)...)
	})
	writeJSON(w, http.StatusOK, out)
}

type coverageResponse struct {
	ClientID string               `json:"clientId"`
	Zone     string               `json:"zone"`
	Rows     []roster.CoverageRow `json:"rows"`
	Short    int                  `json:"shortIntervals"`
	Gaps     int                  `json:"uncoveredIntervals"`
}

func (s *Server) handleCoverage(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if filter.ClientID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("a coverage check needs a client"))
		return
	}
	out := coverageResponse{ClientID: filter.ClientID, Rows: []roster.CoverageRow{}}
	now := s.now()
	var failure error
	s.store.Read(func(register *roster.Register) {
		client, ok := register.FindClient(filter.ClientID)
		if ok {
			out.Zone = client.Zone
		}
		rows, err := register.Coverage(filter.ClientID, filter.From, filter.To, now)
		if err != nil {
			failure = err
			return
		}
		out.Rows = append(out.Rows, rows...)
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	for _, row := range out.Rows {
		if row.Short > 0 {
			out.Short++
		}
		if row.Uncovered {
			out.Gaps++
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type payResponse struct {
	Rows   []roster.ShiftPay `json:"rows"`
	Totals roster.PayTotals  `json:"totals"`
}

func (s *Server) handlePay(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := payResponse{Rows: []roster.ShiftPay{}}
	now := s.now()
	var failure error
	s.store.Read(func(register *roster.Register) {
		rows, err := register.Pay(filter, now)
		if err != nil {
			failure = err
			return
		}
		out.Rows = append(out.Rows, rows...)
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	out.Totals = roster.TotalPay(out.Rows)
	writeJSON(w, http.StatusOK, out)
}

type logEntry struct {
	roster.Event
	SupersededBy int `json:"supersededBy"`
}

type logResponse struct {
	Zone    string     `json:"zone"`
	Total   int        `json:"total"`
	Showing int        `json:"showing"`
	Rows    []logEntry `json:"rows"`
}

// handleLog returns the tail of the attendance log, newest first. The whole log
// is exportable as CSV; the interface only ever shows the recent end of it.
func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 2000 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("the number of entries to show runs from 1 to 2000"))
			return
		}
		limit = parsed
	}
	agent := strings.TrimSpace(r.URL.Query().Get("agent"))

	out := logResponse{Rows: []logEntry{}}
	s.store.Read(func(register *roster.Register) {
		out.Zone = register.Policy.HomeZone
		superseded := register.Log.Superseded()
		events := register.Log.Events
		for i := len(events) - 1; i >= 0; i-- {
			if agent != "" && events[i].AgentID != agent {
				continue
			}
			out.Total++
			if len(out.Rows) < limit {
				out.Rows = append(out.Rows, logEntry{Event: events[i], SupersededBy: superseded[events[i].Seq]})
			}
		}
	})
	out.Showing = len(out.Rows)
	writeJSON(w, http.StatusOK, out)
}

// ---------- exports ----------

func (s *Server) handleRosterCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	attach(w, "roster.csv")
	s.store.Read(func(register *roster.Register) {
		_ = roster.WriteRosterCSV(w, register.Roster(filter))
	})
}

func (s *Server) handleAdherenceCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	attach(w, "adherence.csv")
	s.store.Read(func(register *roster.Register) {
		_ = roster.WriteAdherenceCSV(w, register.Measure(filter, now), register.Policy.HomeZone)
	})
}

func (s *Server) handlePayrollCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	attach(w, "payroll.csv")
	s.store.Read(func(register *roster.Register) {
		rows, err := register.Pay(filter, now)
		if err != nil {
			return
		}
		_ = roster.WritePayrollCSV(w, rows)
	})
}

func (s *Server) handleIntervalsCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := filterFrom(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	attach(w, "intervals.csv")
	s.store.Read(func(register *roster.Register) {
		_ = roster.WriteIntervalCSV(w, register.IntervalReport(filter, now), register.Policy.HomeZone)
	})
}

func (s *Server) handleAttendanceCSV(w http.ResponseWriter, r *http.Request) {
	attach(w, "attendance.csv")
	s.store.Read(func(register *roster.Register) {
		_ = roster.WriteAttendanceCSV(w, register.Log, register.Policy.HomeZone)
	})
}

// ---------- writes ----------

func (s *Server) handlePutAgent(w http.ResponseWriter, r *http.Request) {
	var in roster.Agent
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved roster.Agent
	if err := s.store.Write(func(register *roster.Register) error {
		var err error
		saved, err = register.PutAgent(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *roster.Register) error {
		return register.RemoveAgent(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutClient(w http.ResponseWriter, r *http.Request) {
	var in roster.Client
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved roster.Client
	if err := s.store.Write(func(register *roster.Register) error {
		var err error
		saved, err = register.PutClient(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteClient(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *roster.Register) error {
		return register.RemoveClient(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handlePutShift(w http.ResponseWriter, r *http.Request) {
	var in roster.Shift
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved roster.Shift
	if err := s.store.Write(func(register *roster.Register) error {
		var err error
		saved, err = register.PutShift(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteShift(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *roster.Register) error {
		return register.RemoveShift(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

type clockingRequest struct {
	Kind       roster.EventKind `json:"kind"`
	AgentID    string           `json:"agentId"`
	At         string           `json:"at"`
	Source     string           `json:"source"`
	Reason     string           `json:"reason"`
	Note       string           `json:"note"`
	Supersedes int              `json:"supersedes"`
}

func (s *Server) handleClocking(w http.ResponseWriter, r *http.Request) {
	var in clockingRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	var saved roster.Event
	if err := s.store.Write(func(register *roster.Register) error {
		loc, err := roster.LoadZone(register.Policy.HomeZone)
		if err != nil {
			return err
		}
		at := now
		if strings.TrimSpace(in.At) != "" {
			at, err = roster.ParseMinute(in.At, loc)
			if err != nil {
				return err
			}
		}
		saved, err = register.Record(roster.Event{
			Kind:       in.Kind,
			AgentID:    in.AgentID,
			At:         at,
			Source:     in.Source,
			Reason:     in.Reason,
			Note:       in.Note,
			Supersedes: in.Supersedes,
		}, now)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type settingsRequest struct {
	Shop   *roster.Shop   `json:"shop"`
	Policy *roster.Policy `json:"policy"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *roster.Register) error {
		if in.Policy != nil {
			candidate := in.Policy.Normalise()
			// Left out or blank means "as it was", so saving another setting
			// neither takes these two rates nor drops them.
			if candidate.SpecialRestDayBP == 0 {
				candidate.SpecialRestDayBP = register.Policy.SpecialRestDayBP
			}
			if candidate.HolidayRestDayBP == 0 {
				candidate.HolidayRestDayBP = register.Policy.HolidayRestDayBP
			}
			if err := candidate.Validate(); err != nil {
				return err
			}
			register.Policy = candidate
		}
		if in.Shop != nil {
			if len(in.Shop.Name) > 200 || len(in.Shop.Note) > 600 {
				return fmt.Errorf("that is longer than this record allows")
			}
			register.Shop = *in.Shop
		}
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// handleTakeRestDayRates puts the missing rest-day rates into an older file, on
// the shop's say-so.
func (s *Server) handleTakeRestDayRates(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Write(func(register *roster.Register) error {
		register.Policy = register.Policy.TakeRestDayRates()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Mode     string   `json:"mode"`
	Read     int      `json:"read"`
	Accepted int      `json:"accepted"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportRoster(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	var zone string
	s.store.Read(func(register *roster.Register) { zone = register.Policy.HomeZone })

	shifts, warnings, err := roster.ReadRosterCSV(strings.NewReader(body), zone)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "merge"
	}
	out := importResponse{Mode: mode, Read: len(shifts), Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}

	switch mode {
	case "replace":
		if err := s.store.ReplaceRoster(shifts); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		out.Accepted = len(shifts)
	case "merge":
		if err := s.store.Write(func(register *roster.Register) error {
			for _, shift := range shifts {
				shift.ID = ""
				if _, err := register.PutShift(shift); err != nil {
					out.Warnings = append(out.Warnings, err.Error())
					continue
				}
				out.Accepted++
			}
			return nil
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"merge\" or \"replace\"", mode))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleImportAttendance appends imported entries to the log. There is no
// replace mode and there will not be one: a timesheet is an employment record,
// and a file that could overwrite one would make the append-only rule a
// decoration.
func (s *Server) handleImportAttendance(w http.ResponseWriter, r *http.Request) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, err)
		return
	}
	reason := strings.TrimSpace(r.URL.Query().Get("reason"))
	now := s.now()

	out := importResponse{Mode: "append", Warnings: []string{}}
	var failure error
	if err := s.store.Write(func(register *roster.Register) error {
		loc, err := roster.LoadZone(register.Policy.HomeZone)
		if err != nil {
			return err
		}
		events, warnings, err := roster.ReadAttendanceCSV(strings.NewReader(body), loc)
		if err != nil {
			failure = err
			return err
		}
		out.Read = len(events)
		out.Warnings = append(out.Warnings, warnings...)
		for _, e := range events {
			if e.Reason == "" {
				e.Reason = reason
			}
			if _, err := register.Record(e, now); err != nil {
				out.Warnings = append(out.Warnings, err.Error())
				continue
			}
			out.Accepted++
		}
		return nil
	}); err != nil {
		if failure != nil {
			writeError(w, http.StatusBadRequest, failure)
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

// filterFrom reads the report window and the narrowing from the query. An
// absent window is the whole register, which is what a small shop usually
// wants in its first week.
func filterFrom(r *http.Request) (roster.Filter, error) {
	query := r.URL.Query()
	from, err := roster.ParseDate(query.Get("from"))
	if err != nil {
		return roster.Filter{}, err
	}
	to, err := roster.ParseDate(query.Get("to"))
	if err != nil {
		return roster.Filter{}, err
	}
	if !from.Zero() && !to.Zero() && to.Before(from) {
		return roster.Filter{}, fmt.Errorf("the report ends on %s, before it starts on %s", to, from)
	}
	return roster.Filter{
		From:     from,
		To:       to,
		AgentID:  strings.TrimSpace(query.Get("agent")),
		ClientID: strings.TrimSpace(query.Get("client")),
		Team:     strings.TrimSpace(query.Get("team")),
	}, nil
}

func readBody(w http.ResponseWriter, r *http.Request) (string, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return "", fmt.Errorf("that file is too large to import: %w", err)
	}
	return string(body), nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func attach(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
