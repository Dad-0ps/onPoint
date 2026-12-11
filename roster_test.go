package main

import (
	"database/sql"
	"testing"
	"time"
)

func newTestRoster(t *testing.T) *Roster {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	// One connection so every query sees the same in-memory database.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewRoster(db)
}

var battleStart = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

const testBattle = "HatchBattle"

func evaluate(t *testing.T, r *Roster, at time.Time, members ...MemberScore) []RosterEvent {
	t.Helper()
	events, err := r.Evaluate("0fcl", testBattle, members, at)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return events
}

func TestFirstSightingOfAClanIsSilent(t *testing.T) {
	r := newTestRoster(t)

	events := evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 200},
	)

	if len(events) != 0 {
		t.Fatalf("first sighting should emit no events, got %+v", events)
	}
}

func TestAPlayerJoiningAfterFirstSightingIsAJoin(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})

	events := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 1, Score: 120},
		MemberScore{UserID: 2, Score: 0},
	)

	want := []RosterEvent{{Kind: Joined, UserID: 2, Score: 0}}
	assertEvents(t, events, want)
}

func TestAPlayerLeavingIsALeaveWithTheScoreTheyGaveUp(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 300},
	)

	events := evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 1, Score: 110})

	want := []RosterEvent{{Kind: Left, UserID: 2, Score: 300}}
	assertEvents(t, events, want)
}

func TestAJoinAndALeaveInTheSameEvaluationAreBothReported(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 50},
	)

	events := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 3, Score: 0},
	)

	want := []RosterEvent{
		{Kind: Joined, UserID: 3, Score: 0},
		{Kind: Left, UserID: 2, Score: 50},
	}
	assertEvents(t, events, want)
}

func TestALeaverGivesUpTheirLastSeenScoreNotTheirFirst(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 0}, MemberScore{UserID: 2, Score: 100})
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 1, Score: 0}, MemberScore{UserID: 2, Score: 250})
	evaluate(t, r, battleStart.Add(2*time.Minute), MemberScore{UserID: 1, Score: 0}, MemberScore{UserID: 2, Score: 1_200_000})

	events := evaluate(t, r, battleStart.Add(3*time.Minute), MemberScore{UserID: 1, Score: 0})

	assertEvents(t, events, []RosterEvent{{Kind: Left, UserID: 2, Score: 1_200_000}})
}

func TestMembersShowLastSeenScoreAndWhenTheBotFirstSawThem(t *testing.T) {
	r := newTestRoster(t)
	joinTime := battleStart.Add(5 * time.Minute)
	later := battleStart.Add(10 * time.Minute)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})
	evaluate(t, r, joinTime, MemberScore{UserID: 1, Score: 150}, MemberScore{UserID: 2, Score: 0})
	evaluate(t, r, later, MemberScore{UserID: 1, Score: 400}, MemberScore{UserID: 2, Score: 75})

	members, err := r.Members("0fcl")
	if err != nil {
		t.Fatalf("members: %v", err)
	}

	want := []RosterMember{
		{UserID: 1, Score: 400, FirstSeen: battleStart},
		{UserID: 2, Score: 75, FirstSeen: joinTime},
	}
	if len(members) != len(want) {
		t.Fatalf("members = %+v, want %+v", members, want)
	}
	for i := range want {
		if members[i].UserID != want[i].UserID || members[i].Score != want[i].Score || !members[i].FirstSeen.Equal(want[i].FirstSeen) {
			t.Fatalf("members = %+v, want %+v", members, want)
		}
	}
}

func TestClansAreEvaluatedIndependently(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})

	events, err := r.Evaluate("other", testBattle, []MemberScore{{UserID: 9, Score: 0}}, battleStart.Add(time.Minute))
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("first sighting of another clan should be silent, got %+v", events)
	}
	assertEvents(t, evaluate(t, r, battleStart.Add(2*time.Minute), MemberScore{UserID: 1, Score: 100}), nil)
}

func assertEvents(t *testing.T, got, want []RosterEvent) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("events = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %+v, want %+v", got, want)
		}
	}
}
