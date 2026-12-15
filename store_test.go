package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/shift-roster-adherence-micro-bpo/internal/roster"
)

func tempStore(t *testing.T) *Store {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatalf("opening a fresh store: %v", err)
	}
	return store
}

func TestOpenStoreLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("opening: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("merely looking at the register must not create a file")
	}
}

func TestStoreSavesAtomicallyAndPrivately(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *roster.Register) error {
		_, err := r.PutAgent(roster.Agent{ID: "mika", Name: "Mika R.", Active: true})
		return err
	}); err != nil {
		t.Fatalf("saving: %v", err)
	}

	info, err := os.Stat(store.Path())
	if err != nil {
		t.Fatalf("the file was not written: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("the data file is %v; an employment record is readable by its owner and nobody else", mode)
	}
	// No temporary file is left beside it.
	entries, err := os.ReadDir(filepath.Dir(store.Path()))
	if err != nil {
		t.Fatalf("reading the directory: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d files were left in the directory, want just the one", len(entries))
	}

	// And it reads back.
	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatalf("reopening: %v", err)
	}
	reopened.Read(func(r *roster.Register) {
		if _, ok := r.FindAgent("mika"); !ok {
			t.Fatal("the agent did not survive the round trip")
		}
		if r.Policy.NightDiffBP != roster.NightDiffFloorBP {
			t.Fatal("the settings did not survive the round trip")
		}
	})
}

func TestStoreDoesNotSaveARejectedEdit(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *roster.Register) error {
		_, err := r.PutAgent(roster.Agent{ID: "mika", Name: "Mika R."})
		return err
	}); err != nil {
		t.Fatalf("saving: %v", err)
	}
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("reading: %v", err)
	}

	err = store.Write(func(r *roster.Register) error {
		_, putErr := r.PutShift(roster.Shift{AgentID: "nobody", Date: roster.MustParseDate("2026-01-15"), Start: 0, Minutes: 480})
		return putErr
	})
	if err == nil {
		t.Fatal("a shift for an agent who is not on the register must be refused")
	}
	after, _ := os.ReadFile(store.Path())
	if string(before) != string(after) {
		t.Fatal("a refused edit must not touch the data file")
	}
}

func TestOpenStoreRefusesRubbish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("writing: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file must be reported, not silently replaced with an empty register")
	}
}

func TestReplaceRosterKeepsTheAttendanceLog(t *testing.T) {
	store := tempStore(t)
	when := roster.Minute(29_500_000)
	if err := store.Write(func(r *roster.Register) error {
		if _, err := r.PutAgent(roster.Agent{ID: "mika", Name: "Mika R.", Active: true}); err != nil {
			return err
		}
		if _, err := r.PutShift(roster.Shift{
			AgentID: "mika", Date: roster.MustParseDate("2026-01-15"),
			Start: roster.MustParseClock("22:00"), Minutes: 540, Zone: "Asia/Manila",
		}); err != nil {
			return err
		}
		_, err := r.Record(roster.Event{Kind: roster.Login, AgentID: "mika", At: when}, when)
		return err
	}); err != nil {
		t.Fatalf("seeding: %v", err)
	}

	if err := store.ReplaceRoster([]roster.Shift{{
		AgentID: "mika", Date: roster.MustParseDate("2026-02-01"),
		Start: roster.MustParseClock("09:00"), Minutes: 480, Zone: "Asia/Manila",
	}}); err != nil {
		t.Fatalf("replacing the roster: %v", err)
	}

	store.Read(func(r *roster.Register) {
		if len(r.Shifts) != 1 || r.Shifts[0].Date.String() != "2026-02-01" {
			t.Fatalf("the roster was not replaced: %+v", r.Shifts)
		}
		if len(r.Log.Events) != 1 {
			t.Fatal("replacing a roster must never touch the attendance log")
		}
		if _, ok := r.FindAgent("mika"); !ok {
			t.Fatal("replacing a roster must not remove the agents")
		}
	})
}

func TestReplaceRosterRollsBackOnABadRow(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *roster.Register) error {
		_, err := r.PutAgent(roster.Agent{ID: "mika", Name: "Mika R.", Active: true})
		return err
	}); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	good := roster.Shift{
		AgentID: "mika", Date: roster.MustParseDate("2026-01-15"),
		Start: roster.MustParseClock("22:00"), Minutes: 540, Zone: "Asia/Manila",
	}
	if err := store.ReplaceRoster([]roster.Shift{good}); err != nil {
		t.Fatalf("the first replacement: %v", err)
	}
	bad := good
	bad.AgentID = "nobody"
	if err := store.ReplaceRoster([]roster.Shift{good, bad}); err == nil {
		t.Fatal("a replacement with a bad row must be refused as a whole")
	}
	store.Read(func(r *roster.Register) {
		if len(r.Shifts) != 1 {
			t.Fatalf("the earlier roster should still be there, got %d rows", len(r.Shifts))
		}
	})
}

func TestTheDataFileIsPlainJSONSomebodyCanRead(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *roster.Register) error {
		_, err := r.PutAgent(roster.Agent{ID: "mika", Name: "Mika R.", Active: true})
		return err
	}); err != nil {
		t.Fatalf("saving: %v", err)
	}
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("reading: %v", err)
	}
	var shape map[string]any
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatalf("the data file is not readable JSON: %v", err)
	}
	for _, key := range []string{"shop", "policy", "agents", "clients", "shifts", "log"} {
		if _, ok := shape[key]; !ok {
			t.Fatalf("the data file has no %q; a person has to be able to read it", key)
		}
	}
}
