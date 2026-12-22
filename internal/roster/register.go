package roster

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Caps on the size of a register. A micro-BPO is tens of agents, not thousands,
// and a bound keeps one bad import from filling a laptop's memory.
const (
	MaxAgents  = 500
	MaxClients = 200
	MaxShifts  = 50000
	MaxEvents  = 400000
)

// Agent is one person on the roster.
//
// The wage rate is here because the night differential and the overtime premium
// are percentages of it. Nothing else about the person is kept: no address, no
// government numbers, no bank details. This is a roster, not an HR system, and
// a tool that holds less is a tool that can leak less.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Team string `json:"team"`
	Rate Rate   `json:"rate"`
	// RestDay is the weekday the agent is ordinarily off, used only to prompt
	// when a shift is rostered on it. The shift itself carries the flag that
	// prices it, because a 24x7 shop moves rest days about.
	RestDay *time.Weekday `json:"restDay"`
	Active  bool          `json:"active"`
	Note    string        `json:"note"`
}

// Client is one account the shop staffs, and the hours it has been sold.
type Client struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Zone is the zone the client's hours are quoted in. It is the default for
	// a shift on this account and the zone the cover window is read in.
	Zone string `json:"zone"`
	// Cover is the stretch of the client's own day that must be staffed, and
	// MinAgents how many heads it takes. Start equal to End means round the
	// clock.
	Cover     DailyWindow `json:"cover"`
	MinAgents int         `json:"minAgents"`
	Note      string      `json:"note"`
}

// Shop is who the register belongs to. It never leaves the machine.
type Shop struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

// Register is the whole local record: who works here, who they work for, the
// roster, the attendance log and the settings behind every figure.
type Register struct {
	Shop    Shop     `json:"shop"`
	Policy  Policy   `json:"policy"`
	Agents  []Agent  `json:"agents"`
	Clients []Client `json:"clients"`
	Shifts  []Shift  `json:"shifts"`
	Log     *Log     `json:"log"`
	// NextShiftSeq numbers new shifts. Kept on the record so an id is never
	// reused after a deletion.
	NextShiftSeq int `json:"nextShiftSeq"`
}

// New starts an empty register at the statutory defaults.
func New() *Register {
	return &Register{
		Policy:       DefaultPolicy(),
		Agents:       []Agent{},
		Clients:      []Client{},
		Shifts:       []Shift{},
		Log:          NewLog(),
		NextShiftSeq: 1,
	}
}

// Normalise repairs a register read from disk.
func (r *Register) Normalise() {
	r.Policy = r.Policy.Normalise()
	if r.Agents == nil {
		r.Agents = []Agent{}
	}
	if r.Clients == nil {
		r.Clients = []Client{}
	}
	if r.Shifts == nil {
		r.Shifts = []Shift{}
	}
	if r.Log == nil {
		r.Log = NewLog()
	}
	r.Log.Normalise()

	highest := 0
	for i := range r.Shifts {
		if r.Shifts[i].Zone == "" {
			r.Shifts[i].Zone = r.Policy.HomeZone
		}
		if r.Shifts[i].Breaks == nil {
			r.Shifts[i].Breaks = []Break{}
		}
		if n := shiftSeq(r.Shifts[i].ID); n > highest {
			highest = n
		}
	}
	if r.NextShiftSeq <= highest {
		r.NextShiftSeq = highest + 1
	}
	if r.NextShiftSeq < 1 {
		r.NextShiftSeq = 1
	}
	sort.SliceStable(r.Shifts, func(a, b int) bool {
		if r.Shifts[a].Date != r.Shifts[b].Date {
			return r.Shifts[a].Date.Before(r.Shifts[b].Date)
		}
		if r.Shifts[a].Start != r.Shifts[b].Start {
			return r.Shifts[a].Start < r.Shifts[b].Start
		}
		return r.Shifts[a].AgentID < r.Shifts[b].AgentID
	})
}

func shiftSeq(id string) int {
	var n int
	if _, err := fmt.Sscanf(id, "s%d", &n); err != nil {
		return 0
	}
	return n
}

// Home is the zone the agents work in.
func (r *Register) Home() *time.Location {
	loc, err := LoadZone(r.Policy.HomeZone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// ---------- agents ----------

// FindAgent looks an agent up by id.
func (r *Register) FindAgent(id string) (Agent, bool) {
	for _, a := range r.Agents {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

// PutAgent adds or replaces an agent.
func (r *Register) PutAgent(in Agent) (Agent, error) {
	in.ID = slug(in.ID)
	in.Name = strings.TrimSpace(in.Name)
	in.Team = strings.TrimSpace(in.Team)
	in.Note = strings.TrimSpace(in.Note)
	if in.ID == "" {
		in.ID = slug(in.Name)
	}
	if in.ID == "" {
		return Agent{}, fmt.Errorf("an agent needs a short handle, such as a nickname or a staff number")
	}
	if in.Name == "" {
		return Agent{}, fmt.Errorf("an agent needs a name")
	}
	if len(in.Name) > MaxNameLength || len(in.Team) > MaxNameLength || len(in.Note) > MaxNoteLength {
		return Agent{}, fmt.Errorf("that is longer than this record allows")
	}
	if in.Rate.Basis == "" {
		in.Rate.Basis = Daily
	}
	if err := in.Rate.Validate(); err != nil {
		return Agent{}, err
	}
	if in.RestDay != nil && (*in.RestDay < time.Sunday || *in.RestDay > time.Saturday) {
		return Agent{}, fmt.Errorf("that is not a day of the week")
	}

	for i := range r.Agents {
		if r.Agents[i].ID == in.ID {
			r.Agents[i] = in
			return in, nil
		}
	}
	if len(r.Agents) >= MaxAgents {
		return Agent{}, fmt.Errorf("this register holds at most %d agents", MaxAgents)
	}
	r.Agents = append(r.Agents, in)
	sort.SliceStable(r.Agents, func(a, b int) bool { return r.Agents[a].ID < r.Agents[b].ID })
	return in, nil
}

// RemoveAgent takes an agent off the register. Their attendance entries stay:
// the log is append-only and an employment record is not deleted because
// somebody left.
func (r *Register) RemoveAgent(id string) error {
	for _, s := range r.Shifts {
		if s.AgentID == id {
			return fmt.Errorf("%s still has shifts on the roster; remove those first", id)
		}
	}
	for i, a := range r.Agents {
		if a.ID == id {
			r.Agents = append(r.Agents[:i], r.Agents[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no agent %q on this register", id)
}

// ---------- clients ----------

// FindClient looks a client up by id.
func (r *Register) FindClient(id string) (Client, bool) {
	for _, c := range r.Clients {
		if c.ID == id {
			return c, true
		}
	}
	return Client{}, false
}

// PutClient adds or replaces a client account.
func (r *Register) PutClient(in Client) (Client, error) {
	in.ID = slug(in.ID)
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.ID == "" {
		in.ID = slug(in.Name)
	}
	if in.ID == "" {
		return Client{}, fmt.Errorf("a client needs a short code")
	}
	if in.Name == "" {
		return Client{}, fmt.Errorf("a client needs a name")
	}
	if len(in.Name) > MaxNameLength || len(in.Note) > MaxNoteLength {
		return Client{}, fmt.Errorf("that is longer than this record allows")
	}
	if _, err := LoadZone(in.Zone); err != nil {
		return Client{}, err
	}
	if in.Zone == "" {
		in.Zone = r.Policy.HomeZone
	}
	if !in.Cover.Start.Valid() || !in.Cover.End.Valid() {
		return Client{}, fmt.Errorf("the cover window needs two times of day")
	}
	if in.MinAgents < 0 || in.MinAgents > MaxAgents {
		return Client{}, fmt.Errorf("the heads needed during cover runs from 0 to %d", MaxAgents)
	}

	for i := range r.Clients {
		if r.Clients[i].ID == in.ID {
			r.Clients[i] = in
			return in, nil
		}
	}
	if len(r.Clients) >= MaxClients {
		return Client{}, fmt.Errorf("this register holds at most %d clients", MaxClients)
	}
	r.Clients = append(r.Clients, in)
	sort.SliceStable(r.Clients, func(a, b int) bool { return r.Clients[a].ID < r.Clients[b].ID })
	return in, nil
}

// RemoveClient takes a client off the register.
func (r *Register) RemoveClient(id string) error {
	for _, s := range r.Shifts {
		if s.ClientID == id {
			return fmt.Errorf("%s still has shifts on the roster; remove those first", id)
		}
	}
	for i, c := range r.Clients {
		if c.ID == id {
			r.Clients = append(r.Clients[:i], r.Clients[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no client %q on this register", id)
}

// ---------- shifts ----------

// FindShift looks a roster row up by id.
func (r *Register) FindShift(id string) (Shift, bool) {
	for _, s := range r.Shifts {
		if s.ID == id {
			return s, true
		}
	}
	return Shift{}, false
}

// PutShift adds or replaces a roster row, after checking it against the rest of
// the register: the agent and the client have to exist, and the agent cannot be
// in two places at once.
func (r *Register) PutShift(in Shift) (Shift, error) {
	in.ID = strings.TrimSpace(in.ID)
	in.AgentID = slug(in.AgentID)
	in.ClientID = slug(in.ClientID)
	in.Note = strings.TrimSpace(in.Note)
	if in.Zone == "" {
		if client, ok := r.FindClient(in.ClientID); ok && client.Zone != "" {
			in.Zone = client.Zone
		} else {
			in.Zone = r.Policy.HomeZone
		}
	}
	if in.Breaks == nil {
		in.Breaks = []Break{}
	}
	if err := in.Validate(); err != nil {
		return Shift{}, err
	}
	if _, ok := r.FindAgent(in.AgentID); !ok {
		return Shift{}, fmt.Errorf("there is no agent %q on this register", in.AgentID)
	}
	if in.ClientID != "" {
		if _, ok := r.FindClient(in.ClientID); !ok {
			return Shift{}, fmt.Errorf("there is no client %q on this register", in.ClientID)
		}
	}

	resolved, err := in.Resolve(r.Home())
	if err != nil {
		return Shift{}, err
	}
	for _, other := range r.Shifts {
		if other.ID == in.ID || other.AgentID != in.AgentID {
			continue
		}
		// Only shifts within a couple of days can possibly overlap; resolving
		// every row in the register for each edit would be wasteful.
		if abs(other.Date.DaysBetween(in.Date)) > 2 {
			continue
		}
		otherResolved, err := other.Resolve(r.Home())
		if err != nil {
			continue
		}
		if clash := resolved.Window.Overlap(otherResolved.Window); !clash.Empty() {
			return Shift{}, fmt.Errorf("%s is already rostered %s on %s, which overlaps this shift by %s",
				in.AgentID, other.Describe(), other.Zone, Shorthand(clash.Span()))
		}
	}

	if in.ID == "" {
		in.ID = fmt.Sprintf("s%05d", r.NextShiftSeq)
		r.NextShiftSeq++
	}
	for i := range r.Shifts {
		if r.Shifts[i].ID == in.ID {
			r.Shifts[i] = in
			r.Normalise()
			return in, nil
		}
	}
	if len(r.Shifts) >= MaxShifts {
		return Shift{}, fmt.Errorf("this register holds at most %d shifts", MaxShifts)
	}
	r.Shifts = append(r.Shifts, in)
	r.Normalise()
	return in, nil
}

// RemoveShift takes a roster row off.
func (r *Register) RemoveShift(id string) error {
	for i, s := range r.Shifts {
		if s.ID == id {
			r.Shifts = append(r.Shifts[:i], r.Shifts[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no shift %q on this roster", id)
}

// Record appends one attendance entry.
func (r *Register) Record(e Event, now Minute) (Event, error) {
	if _, ok := r.FindAgent(e.AgentID); !ok {
		return Event{}, fmt.Errorf("there is no agent %q on this register", e.AgentID)
	}
	if len(r.Log.Events) >= MaxEvents {
		return Event{}, fmt.Errorf("this attendance log holds at most %d entries; start a new data file for the next period", MaxEvents)
	}
	return r.Log.Append(e, now, r.Policy)
}

// ---------- reporting ----------

// Filter narrows a report to part of the register.
type Filter struct {
	From     Date
	To       Date
	AgentID  string
	ClientID string
	Team     string
}

func (f Filter) matches(s Shift, agent Agent) bool {
	if !f.From.Zero() && s.EndDate().Before(f.From) {
		return false
	}
	if !f.To.Zero() && s.Date.After(f.To) {
		return false
	}
	if f.AgentID != "" && s.AgentID != f.AgentID {
		return false
	}
	if f.ClientID != "" && s.ClientID != f.ClientID {
		return false
	}
	if f.Team != "" && !strings.EqualFold(agent.Team, f.Team) {
		return false
	}
	return true
}

// Roster is the resolved roster rows a filter selects.
func (r *Register) Roster(f Filter) []ShiftWindow {
	home := r.Home()
	out := []ShiftWindow{}
	for _, s := range r.Shifts {
		agent, _ := r.FindAgent(s.AgentID)
		if !f.matches(s, agent) {
			continue
		}
		resolved, err := s.Resolve(home)
		if err != nil {
			continue
		}
		out = append(out, resolved)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Window.From < out[b].Window.From })
	return out
}

// entriesFor is the entries that belong to one shift, and how many payable
// minutes the agent already had that working day when it started. Shifts on the
// same home date are one working day, and so is one that starts the minute the
// last one ended, which is how a night is entered when a holiday begins at
// midnight. Article 83's eight hours are a day's, not a roster row's.
func (r *Register) entriesFor(w ShiftWindow, now Minute) (own []Event, earlier int) {
	reach := Interval{From: w.Window.From - 2*MinutesPerDay, To: w.Window.To + 2*MinutesPerDay}
	shifts := []ShiftWindow{}
	for _, s := range r.Shifts {
		if s.AgentID != w.Shift.AgentID || s.Date.Before(w.Shift.Date.AddDays(-4)) || s.Date.After(w.Shift.Date.AddDays(4)) {
			continue
		}
		if other, err := s.Resolve(r.Home()); err == nil && !other.Window.Overlap(reach).Empty() {
			shifts = append(shifts, other)
		}
	}
	sort.SliceStable(shifts, func(a, b int) bool { return shifts[a].Window.From < shifts[b].Window.From })
	which := slices.IndexFunc(shifts, func(o ShiftWindow) bool { return o.Shift.ID == w.Shift.ID })
	if which < 0 {
		return nil, 0
	}
	events := r.Log.LiveFor(w.Shift.AgentID, reach)
	for i := which - 1; i >= 0; i-- {
		before, after := shifts[i], shifts[i+1]
		if before.HomeStartDate != after.HomeStartDate && before.Window.To != after.Window.From {
			break
		}
		earlier += Measure(before, entriesOf(i, shifts, events), cutOffFor(before, now), r.Policy).PayableMinutes
	}
	return entriesOf(which, shifts, events), earlier
}

// cutOffFor is the end of a shift, or now while it is under way.
func cutOffFor(w ShiftWindow, now Minute) Minute {
	if now > 0 && now < w.Window.To {
		return now
	}
	return w.Window.To
}

// Measure compares every selected roster row with the attendance log.
func (r *Register) Measure(f Filter, now Minute) []Adherence {
	out := []Adherence{}
	for _, w := range r.Roster(f) {
		events, earlier := r.entriesFor(w, now)
		measured := Measure(w, events, cutOffFor(w, now), r.Policy)
		measured.EarlierMinutes = earlier
		out = append(out, measured)
	}
	return out
}

// Pay prices every selected roster row from what was actually worked. A shift
// is paid in the period it starts in, so a night that ends on the first day of
// the next period is not paid twice.
func (r *Register) Pay(f Filter, now Minute) ([]ShiftPay, error) {
	out := []ShiftPay{}
	for _, a := range r.Measure(f, now) {
		shift, ok := r.FindShift(a.ShiftID)
		if !ok || !f.From.Zero() && a.Date.Before(f.From) {
			continue
		}
		agent, _ := r.FindAgent(a.AgentID)
		priced, err := PriceShift(a, shift, agent.Rate, r.Policy)
		if err != nil {
			return nil, err
		}
		out = append(out, priced)
	}
	return out, nil
}

// AgentLine is one agent's row in a period report.
type AgentLine struct {
	AgentID string    `json:"agentId"`
	Name    string    `json:"name"`
	Team    string    `json:"team"`
	Summary Summary   `json:"summary"`
	Pay     PayTotals `json:"pay"`
}

// ByAgent rolls a period up per agent, worst adherence first — the order the
// ops lead actually wants, because the top of the list is the morning's
// conversations.
func (r *Register) ByAgent(f Filter, now Minute) ([]AgentLine, error) {
	measured := r.Measure(f, now)
	priced, err := r.Pay(f, now)
	if err != nil {
		return nil, err
	}

	byAgent := map[string][]Adherence{}
	for _, a := range measured {
		byAgent[a.AgentID] = append(byAgent[a.AgentID], a)
	}
	payByAgent := map[string][]ShiftPay{}
	for _, p := range priced {
		payByAgent[p.AgentID] = append(payByAgent[p.AgentID], p)
	}

	out := make([]AgentLine, 0, len(byAgent))
	for id, rows := range byAgent {
		agent, _ := r.FindAgent(id)
		out = append(out, AgentLine{
			AgentID: id,
			Name:    agent.Name,
			Team:    agent.Team,
			Summary: Summarise(rows, r.Policy),
			Pay:     TotalPay(payByAgent[id]),
		})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Summary.AdherenceBP != out[b].Summary.AdherenceBP {
			return out[a].Summary.AdherenceBP < out[b].Summary.AdherenceBP
		}
		return out[a].AgentID < out[b].AgentID
	})
	return out, nil
}

// IntervalReport is the half-hour grid for a selection, the form a capacity
// plan is read from.
func (r *Register) IntervalReport(f Filter, now Minute) []Bucket {
	sets := [][]Bucket{}
	for _, w := range r.Roster(f) {
		cutOff := cutOffFor(w, now)
		events, _ := r.entriesFor(w, now)
		measured := Measure(w, events, cutOff, r.Policy)
		sessions := BuildSessions(events, cutOff)
		inSeat := sessions.LoggedIn.Subtract(sessions.Breaks)
		sets = append(sets, measured.Intervals(w.Paid, inSeat, r.Policy))
	}
	return RegradeBuckets(MergeBuckets(sets...), r.Policy)
}

// CoverageRow is one interval of one client's day: what was sold, what is
// rostered against it and who was actually there.
type CoverageRow struct {
	From     Minute `json:"from"`
	To       Minute `json:"to"`
	Required int    `json:"required"`
	Rostered int    `json:"rostered"`
	InSeat   int    `json:"inSeat"`
	Short    int    `json:"short"`
	// Uncovered marks an interval with nobody rostered at all, which is the
	// gap a spreadsheet hides.
	Uncovered bool `json:"uncovered"`
}

// Coverage checks a client's sold hours against the roster, interval by
// interval, and says where the shop is short.
//
// The cover window is read in the client's own zone, which is the point: a
// window sold as 09:00–18:00 New York is a different nine hours of the agents'
// day in January than it is in July, and a roster built once in the summer
// quietly loses an hour of cover in the autumn.
func (r *Register) Coverage(clientID string, from, to Date, now Minute) ([]CoverageRow, error) {
	client, ok := r.FindClient(clientID)
	if !ok {
		return nil, fmt.Errorf("there is no client %q on this register", clientID)
	}
	if from.Zero() || to.Zero() {
		return nil, fmt.Errorf("a coverage check needs a date range")
	}
	if to.Before(from) {
		return nil, fmt.Errorf("the range ends on %s, before it starts on %s", to, from)
	}
	if days := from.DaysBetween(to); days > 62 {
		return nil, fmt.Errorf("a coverage check covers at most 62 days at a time")
	}
	loc, err := LoadZone(client.Zone)
	if err != nil {
		return nil, err
	}

	start, _ := Resolve(from, 0, loc)
	end, _ := Resolve(to.AddDays(1), 0, loc)
	span := Interval{From: start, To: end}
	required := client.Cover.Occurrences(span, loc).Clip(span)

	rostered := []Intervals{}
	inSeat := []Intervals{}
	for _, w := range r.Roster(Filter{From: from.AddDays(-1), To: to.AddDays(1), ClientID: clientID}) {
		rostered = append(rostered, w.Paid)
		events, _ := r.entriesFor(w, now)
		sessions := BuildSessions(events, cutOffFor(w, now))
		inSeat = append(inSeat, sessions.LoggedIn.Subtract(sessions.Breaks).Clip(w.Window))
	}

	out := []CoverageRow{}
	for _, slot := range BucketGrid(span, r.Policy.IntervalMinutes) {
		if slot.To <= span.From || slot.From >= span.To {
			continue
		}
		row := CoverageRow{From: slot.From, To: slot.To}
		if required.Clip(slot).Total() == 0 {
			continue
		}
		row.Required = client.MinAgents
		for _, set := range rostered {
			if set.Clip(slot).Total() > 0 {
				row.Rostered++
			}
		}
		for _, set := range inSeat {
			if set.Clip(slot).Total() > 0 {
				row.InSeat++
			}
		}
		if row.Required > row.Rostered {
			row.Short = row.Required - row.Rostered
		}
		row.Uncovered = row.Rostered == 0
		out = append(out, row)
	}
	return out, nil
}

// RestWarning is a run of work with no weekly rest in it.
type RestWarning struct {
	AgentID string `json:"agentId"`
	Name    string `json:"name"`
	Days    int    `json:"days"`
	From    Date   `json:"from"`
	To      Date   `json:"to"`
	Note    string `json:"note"`
}

// RestWarnings finds agents rostered for more than six consecutive working days
// without twenty-four consecutive hours off.
//
// Article 91 of the Labor Code requires a rest period of not less than
// twenty-four consecutive hours after every six consecutive normal working
// days. The check is done on the clock rather than on the calendar, because a
// night-shift roster can put seven dates in a row on a spreadsheet and still
// leave a clear day between two of the shifts — and it can equally put six
// dates in a row with barely eight hours between each, which the calendar view
// makes look fine.
func (r *Register) RestWarnings(f Filter) []RestWarning {
	byAgent := map[string][]ShiftWindow{}
	for _, w := range r.Roster(f) {
		byAgent[w.Shift.AgentID] = append(byAgent[w.Shift.AgentID], w)
	}

	out := []RestWarning{}
	for id, windows := range byAgent {
		sort.Slice(windows, func(a, b int) bool { return windows[a].Window.From < windows[b].Window.From })
		agent, _ := r.FindAgent(id)

		runDays := 0
		var runFrom Date
		var previousEnd Minute
		reported := false
		for _, w := range windows {
			if runDays > 0 && int(w.Window.From-previousEnd) >= MinutesPerDay {
				runDays, reported = 0, false
			}
			if runDays == 0 {
				runFrom = w.HomeStartDate
			}
			runDays++
			if previousEnd < w.Window.To {
				previousEnd = w.Window.To
			}
			if runDays > WeeklyRestAfterDays && !reported {
				out = append(out, RestWarning{
					AgentID: id,
					Name:    agent.Name,
					Days:    runDays,
					From:    runFrom,
					To:      w.HomeEndDate,
					Note: fmt.Sprintf("%d shifts in a row with less than 24 consecutive hours off between them. Article 91 of the Labor Code requires a rest period of not less than 24 consecutive hours after every six consecutive normal work days.",
						runDays),
				})
				reported = true
			}
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].From != out[b].From {
			return out[a].From.Before(out[b].From)
		}
		return out[a].AgentID < out[b].AgentID
	})
	return out
}

// Teams is every team name on the register.
func (r *Register) Teams() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, a := range r.Agents {
		if a.Team == "" || seen[a.Team] {
			continue
		}
		seen[a.Team] = true
		out = append(out, a.Team)
	}
	sort.Strings(out)
	return out
}

// Zones is every zone this register uses, for the interface's dropdown.
func (r *Register) Zones() []string {
	extra := []string{r.Policy.HomeZone}
	for _, c := range r.Clients {
		extra = append(extra, c.Zone)
	}
	for _, s := range r.Shifts {
		extra = append(extra, s.Zone)
	}
	return KnownZones(extra...)
}

// slug normalises a short code: lower case, spaces to hyphens, nothing exotic.
func slug(raw string) string {
	var out strings.Builder
	for _, ch := range strings.ToLower(strings.TrimSpace(raw)) {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			out.WriteRune(ch)
		case ch == ' ' || ch == '-' || ch == '_' || ch == '.':
			out.WriteByte('-')
		}
	}
	trimmed := strings.Trim(out.String(), "-")
	for strings.Contains(trimmed, "--") {
		trimmed = strings.ReplaceAll(trimmed, "--", "-")
	}
	if len(trimmed) > 40 {
		trimmed = trimmed[:40]
	}
	return trimmed
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
