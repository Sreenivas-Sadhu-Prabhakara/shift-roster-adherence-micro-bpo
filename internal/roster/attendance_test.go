package roster

import (
	"strings"
	"testing"
)

func at(raw string) Minute {
	m, err := ParseMinute(raw, MustLoadZone("Asia/Manila"))
	if err != nil {
		panic(err)
	}
	return m
}

func TestAppendAssignsSequenceAndNeverReuses(t *testing.T) {
	log := NewLog()
	policy := DefaultPolicy()
	now := at("2026-01-15 22:05")
	for i := 0; i < 3; i++ {
		e, err := log.Append(Event{Kind: Login, AgentID: "mika", At: now}, now, policy)
		if err != nil && i > 0 {
			// The second and third are duplicates in shape, not in the log's
			// eyes: the log records what was entered and the session builder
			// is what calls a duplicate a duplicate.
			t.Fatalf("appending entry %d: %v", i, err)
		}
		if err == nil && e.Seq != i+1 {
			t.Fatalf("entry %d got sequence %d", i, e.Seq)
		}
	}
	if log.NextSeq != 4 {
		t.Fatalf("the next sequence number is %d, want 4", log.NextSeq)
	}
}

func TestAppendRefusesTheFuture(t *testing.T) {
	log := NewLog()
	now := at("2026-01-15 22:00")
	if _, err := log.Append(Event{Kind: Login, AgentID: "mika", At: now + 30}, now, DefaultPolicy()); err == nil {
		t.Fatal("an entry half an hour in the future must be refused")
	}
	// A clock that is a minute out is not a forgery.
	if _, err := log.Append(Event{Kind: Login, AgentID: "mika", At: now + 1}, now, DefaultPolicy()); err != nil {
		t.Fatalf("a one-minute clock skew should be tolerated: %v", err)
	}
}

func TestAppendMarksBackDatingAndDemandsAReason(t *testing.T) {
	policy := DefaultPolicy()
	cases := []struct {
		name      string
		happened  string
		recorded  string
		reason    string
		wantErr   bool
		wantFlag  bool
		wantLagGE int
	}{
		{"entered as it happens", "2026-01-15 22:00", "2026-01-15 22:00", "", false, false, 0},
		{"entered a few minutes later", "2026-01-15 22:00", "2026-01-15 22:20", "", false, false, 20},
		{"entered at the end of the shift, inside the grace window", "2026-01-15 22:00", "2026-01-16 00:00", "", false, false, 120},
		{"entered the next day with no reason", "2026-01-15 22:00", "2026-01-16 09:00", "", true, false, 0},
		{"entered the next day with a reason", "2026-01-15 22:00", "2026-01-16 09:00", "the biometric clock was down", false, true, 660},
		{"entered a week later with a reason", "2026-01-15 22:00", "2026-01-22 09:00", "payroll query, confirmed from the queue logs", false, true, 9300},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			log := NewLog()
			e, err := log.Append(Event{
				Kind: Login, AgentID: "mika", At: at(c.happened), RecordedAt: at(c.recorded), Reason: c.reason,
			}, at(c.recorded), policy)
			if c.wantErr {
				if err == nil {
					t.Fatal("a back-dated entry with no reason must be refused")
				}
				if !strings.Contains(err.Error(), "reason") {
					t.Fatalf("the refusal should say a reason is needed: %v", err)
				}
				if len(log.Events) != 0 {
					t.Fatal("a refused entry must not land in the record")
				}
				return
			}
			if err != nil {
				t.Fatalf("appending: %v", err)
			}
			if e.Backdated != c.wantFlag {
				t.Fatalf("back-dated = %v, want %v", e.Backdated, c.wantFlag)
			}
			if e.LagMinutes != c.wantLagGE {
				t.Fatalf("the lag is %d minutes, want %d", e.LagMinutes, c.wantLagGE)
			}
		})
	}
}

func TestAppendOnlyMovesForward(t *testing.T) {
	log := NewLog()
	policy := DefaultPolicy()
	first := at("2026-01-15 22:00")
	if _, err := log.Append(Event{Kind: Login, AgentID: "mika", At: first}, first, policy); err != nil {
		t.Fatalf("the first entry: %v", err)
	}
	earlier := first - 60
	_, err := log.Append(Event{Kind: Logout, AgentID: "mika", At: earlier, RecordedAt: earlier}, earlier, policy)
	if err == nil {
		t.Fatal("the log cannot be written backwards; an entry recorded before the last one must be refused")
	}
}

func TestCorrectionsSupersedeAndNothingIsEverRemoved(t *testing.T) {
	log := NewLog()
	policy := DefaultPolicy()
	now := at("2026-01-16 07:00")
	wrong, err := log.Append(Event{Kind: Login, AgentID: "mika", At: at("2026-01-15 22:00")}, at("2026-01-15 22:00"), policy)
	if err != nil {
		t.Fatalf("the original entry: %v", err)
	}

	if _, err := log.Append(Event{
		Kind: Login, AgentID: "mika", At: at("2026-01-15 21:45"), Supersedes: wrong.Seq,
	}, now, policy); err == nil {
		t.Fatal("a correction with no reason must be refused")
	}
	if _, err := log.Append(Event{
		Kind: Login, AgentID: "ben", At: at("2026-01-15 21:45"), Supersedes: wrong.Seq, Reason: "typo",
	}, now, policy); err == nil {
		t.Fatal("a correction must belong to the same agent as the entry it corrects")
	}
	if _, err := log.Append(Event{
		Kind: Login, AgentID: "mika", At: at("2026-01-15 21:45"), Supersedes: 99, Reason: "typo",
	}, now, policy); err == nil {
		t.Fatal("a correction must point at an entry that exists")
	}

	fixed, err := log.Append(Event{
		Kind: Login, AgentID: "mika", At: at("2026-01-15 21:45"), Supersedes: wrong.Seq,
		Reason: "clocked in at the other terminal; confirmed on the floor log",
	}, now, policy)
	if err != nil {
		t.Fatalf("the correction: %v", err)
	}
	if !fixed.Backdated {
		t.Fatal("a correction entered nine hours later is back-dated and should say so")
	}

	if len(log.Events) != 2 {
		t.Fatalf("the log holds %d entries; a correction adds a line, it does not edit one", len(log.Events))
	}
	if got := log.Superseded()[wrong.Seq]; got != fixed.Seq {
		t.Fatalf("entry #%d should be marked superseded by #%d, got %d", wrong.Seq, fixed.Seq, got)
	}
	live := log.Live()
	if len(live) != 1 || live[0].Seq != fixed.Seq {
		t.Fatalf("only the correction should count towards the figures, got %v", live)
	}

	if _, err := log.Append(Event{
		Kind: Login, AgentID: "mika", At: at("2026-01-15 21:50"), Supersedes: wrong.Seq, Reason: "again",
	}, now, policy); err == nil {
		t.Fatal("an entry that has already been corrected cannot be corrected a second time")
	}
}

func TestVoidWithdrawsWithoutReplacing(t *testing.T) {
	log := NewLog()
	policy := DefaultPolicy()
	now := at("2026-01-16 07:00")
	wrong, _ := log.Append(Event{Kind: Login, AgentID: "mika", At: at("2026-01-15 22:00")}, at("2026-01-15 22:00"), policy)

	if _, err := log.Append(Event{Kind: Void, AgentID: "mika", Reason: "entered against the wrong agent"}, now, policy); err == nil {
		t.Fatal("a withdrawal has to name the entry it withdraws")
	}
	if _, err := log.Append(Event{
		Kind: Void, AgentID: "mika", Supersedes: wrong.Seq, Reason: "entered against the wrong agent",
	}, now, policy); err != nil {
		t.Fatalf("withdrawing: %v", err)
	}
	if len(log.Live()) != 0 {
		t.Fatal("a withdrawn login leaves nothing to count")
	}
	if len(log.Events) != 2 {
		t.Fatal("both lines stay in the record")
	}
}

func TestBuildSessions(t *testing.T) {
	// 22:00 to 07:00 Manila with an hour's break in the middle.
	events := func(raw ...[2]string) []Event {
		out := []Event{}
		for i, pair := range raw {
			kind, err := ParseEventKind(pair[0])
			if err != nil {
				t.Fatalf("bad fixture %q", pair[0])
			}
			out = append(out, Event{Seq: i + 1, Kind: kind, AgentID: "mika", At: at(pair[1])})
		}
		return out
	}

	cases := []struct {
		name          string
		in            []Event
		cutOff        string
		wantLoggedIn  int
		wantBreaks    int
		wantOpen      bool
		wantProblems  int
		wantFirst     string
		wantLastLogin string
	}{
		{
			name: "a clean shift",
			in: events([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"break-end", "2026-01-16 03:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 540, wantBreaks: 60,
			wantFirst: "2026-01-15 22:00", wantLastLogin: "2026-01-16 07:00",
		},
		{
			name:   "a login nobody closed",
			in:     events([2]string{"login", "2026-01-15 22:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 540, wantOpen: true, wantProblems: 1,
			wantFirst: "2026-01-15 22:00", wantLastLogin: "2026-01-16 07:00",
		},
		{
			name:   "a logout with no login",
			in:     events([2]string{"logout", "2026-01-16 07:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 0, wantProblems: 1,
		},
		{
			name: "logging in twice",
			in: events([2]string{"login", "2026-01-15 22:00"}, [2]string{"login", "2026-01-15 22:30"},
				[2]string{"logout", "2026-01-16 07:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 540, wantProblems: 1,
			wantFirst: "2026-01-15 22:00", wantLastLogin: "2026-01-16 07:00",
		},
		{
			name: "a break that was never ended",
			in: events([2]string{"login", "2026-01-15 22:00"}, [2]string{"break-start", "2026-01-16 02:00"},
				[2]string{"logout", "2026-01-16 07:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 540, wantBreaks: 300, wantProblems: 1,
			wantFirst: "2026-01-15 22:00", wantLastLogin: "2026-01-16 07:00",
		},
		{
			name: "two sessions in one night",
			in: events([2]string{"login", "2026-01-15 22:00"}, [2]string{"logout", "2026-01-16 00:00"},
				[2]string{"login", "2026-01-16 01:00"}, [2]string{"logout", "2026-01-16 07:00"}),
			cutOff: "2026-01-16 07:00", wantLoggedIn: 480,
			wantFirst: "2026-01-15 22:00", wantLastLogin: "2026-01-16 07:00",
		},
		{
			name:   "a break with no login is ignored",
			in:     events([2]string{"break-start", "2026-01-16 02:00"}, [2]string{"break-end", "2026-01-16 03:00"}),
			cutOff: "2026-01-16 07:00", wantProblems: 2,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := BuildSessions(c.in, at(c.cutOff))
			if total := got.LoggedIn.Total(); total != c.wantLoggedIn {
				t.Fatalf("logged in for %d minutes, want %d", total, c.wantLoggedIn)
			}
			if total := got.Breaks.Total(); total != c.wantBreaks {
				t.Fatalf("on break for %d minutes, want %d", total, c.wantBreaks)
			}
			if got.Open != c.wantOpen {
				t.Fatalf("open = %v, want %v", got.Open, c.wantOpen)
			}
			if len(got.Problems) != c.wantProblems {
				t.Fatalf("%d problems reported, want %d: %v", len(got.Problems), c.wantProblems, got.Problems)
			}
			if c.wantFirst != "" && got.FirstLogin() != at(c.wantFirst) {
				t.Fatalf("first login %s, want %s", got.FirstLogin(), c.wantFirst)
			}
			if c.wantLastLogin != "" && got.LastLogout() != at(c.wantLastLogin) {
				t.Fatalf("last logout %s, want %s", got.LastLogout(), c.wantLastLogin)
			}
		})
	}
}

func TestBreaksCannotExceedTheSession(t *testing.T) {
	// A break recorded outside the logged-in time would otherwise subtract
	// minutes the agent never had, pushing in-seat time negative.
	in := []Event{
		{Seq: 1, Kind: Login, AgentID: "mika", At: at("2026-01-15 22:00")},
		{Seq: 2, Kind: Logout, AgentID: "mika", At: at("2026-01-16 02:00")},
		{Seq: 3, Kind: BreakStart, AgentID: "mika", At: at("2026-01-16 03:00")},
		{Seq: 4, Kind: BreakEnd, AgentID: "mika", At: at("2026-01-16 04:00")},
	}
	got := BuildSessions(in, at("2026-01-16 07:00"))
	if got.Breaks.Total() != 0 {
		t.Fatalf("a break outside every session counts for %d minutes, want 0", got.Breaks.Total())
	}
	if got.LoggedIn.Subtract(got.Breaks).Total() != 240 {
		t.Fatal("in-seat time must not go below the session it came from")
	}
}
