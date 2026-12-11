package main

import (
	"testing"
	"time"
)

// slotWithHolder registers Slot "Alts" with partners 1 (in the clan, Score
// 100) and 11 (outside it), alongside an unregistered member 2.
func slotWithHolder(t *testing.T) *Roster {
	t.Helper()
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 50},
	)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}
	return r
}

func TestAPartnerHandingOverInOneMinuteIsOneCycle(t *testing.T) {
	r := slotWithHolder(t)

	events := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 0},
	)

	assertEvents(t, events, []RosterEvent{
		{Kind: Cycled, Slot: "Alts", CycledOut: 1, Score: 100, UserID: 11},
	})
}

func TestThreeCyclesInOneMinuteAreEachMatchedToTheirOwnSlot(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 200},
		MemberScore{UserID: 3, Score: 300},
	)
	for _, s := range []struct {
		label    string
		partners []int64
	}{{"A", []int64{1, 11}}, {"B", []int64{2, 22}}, {"C", []int64{3, 33}}} {
		if err := r.CreateSlot("0fcl", s.label, s.partners); err != nil {
			t.Fatalf("create slot: %v", err)
		}
	}

	events := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 33, Score: 0},
		MemberScore{UserID: 11, Score: 0},
		MemberScore{UserID: 22, Score: 0},
	)

	assertEvents(t, events, []RosterEvent{
		{Kind: Cycled, Slot: "A", CycledOut: 1, Score: 100, UserID: 11},
		{Kind: Cycled, Slot: "B", CycledOut: 2, Score: 200, UserID: 22},
		{Kind: Cycled, Slot: "C", CycledOut: 3, Score: 300, UserID: 33},
	})
}

func TestALeaveAndJoinByPlayersNotPartnersOfTheSameSlotIsNoCycle(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 3, Score: 70},
	)
	if err := r.CreateSlot("0fcl", "Friends", []int64{3, 33}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	// 1 leaves Alts while 33 joins Friends; unregistered 2 leaves as 5 joins.
	events := evaluate(t, r, battleStart.Add(2*time.Minute),
		MemberScore{UserID: 3, Score: 70},
		MemberScore{UserID: 33, Score: 0},
		MemberScore{UserID: 5, Score: 0},
	)

	assertEvents(t, events, []RosterEvent{
		{Kind: Joined, UserID: 5},
		{Kind: Joined, UserID: 33, Slot: "Friends"},
		{Kind: Left, UserID: 1, Score: 100, Slot: "Alts"},
		{Kind: Left, UserID: 2, Score: 50},
	})
}

func TestAPartnerJoiningMinutesAfterTheirPartnerLeftCompletesTheCycle(t *testing.T) {
	r := slotWithHolder(t)

	leave := evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})
	assertEvents(t, leave, []RosterEvent{{Kind: Left, UserID: 1, Score: 100, Slot: "Alts"}})

	evaluate(t, r, battleStart.Add(2*time.Minute), MemberScore{UserID: 2, Score: 60})
	join := evaluate(t, r, battleStart.Add(7*time.Minute),
		MemberScore{UserID: 2, Score: 60},
		MemberScore{UserID: 11, Score: 0},
	)

	assertEvents(t, join, []RosterEvent{
		{Kind: Cycled, Slot: "Alts", CycledOut: 1, Score: 100, UserID: 11},
	})
}

func TestAPartnerJoiningASlotNobodyLeftIsAPlainJoin(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 2, Score: 50})
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	events := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 0},
	)

	assertEvents(t, events, []RosterEvent{{Kind: Joined, UserID: 11, Slot: "Alts"}})
}

func TestAnOverlappingSlotResolvesIntoACycleWhenTheOldHolderLeaves(t *testing.T) {
	r := slotWithHolder(t)

	join := evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 1, Score: 120},
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 0},
	)
	assertEvents(t, join, []RosterEvent{{Kind: Joined, UserID: 11, Slot: "Alts"}})

	leave := evaluate(t, r, battleStart.Add(3*time.Minute),
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 10},
	)
	assertEvents(t, leave, []RosterEvent{
		{Kind: Cycled, Slot: "Alts", CycledOut: 1, Score: 120, UserID: 11},
	})
}

func TestASlotLeftHeldByANewcomerIsNotVacant(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 200},
	)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 2, 3, 4}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	// Both Holders leave as 3 joins: one Cycle, one plain leave.
	handover := evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 3, Score: 0})
	assertEvents(t, handover, []RosterEvent{
		{Kind: Left, UserID: 2, Score: 200, Slot: "Alts"},
		{Kind: Cycled, Slot: "Alts", CycledOut: 1, Score: 100, UserID: 3},
	})

	// The Slot was never Vacant, so 4 joining is a plain join.
	join := evaluate(t, r, battleStart.Add(2*time.Minute),
		MemberScore{UserID: 3, Score: 0},
		MemberScore{UserID: 4, Score: 0},
	)
	assertEvents(t, join, []RosterEvent{{Kind: Joined, UserID: 4, Slot: "Alts"}})
}

func holderOf(t *testing.T, r *Roster, label string, at time.Time) RosterHolder {
	t.Helper()
	slots, err := r.View("0fcl", at, battleStart)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	for _, s := range slots {
		if s.Label == label {
			if len(s.Holders) != 1 {
				t.Fatalf("Slot %s holders = %+v, want exactly one", label, s.Holders)
			}
			return s.Holders[0]
		}
	}
	t.Fatalf("no Slot %s in %+v", label, slots)
	return RosterHolder{}
}

func TestTimeHeldResetsOnACycle(t *testing.T) {
	r := slotWithHolder(t)

	before := holderOf(t, r, "Alts", battleStart.Add(2*time.Hour))
	if before.UserID != 1 || before.TimeHeld != 2*time.Hour {
		t.Fatalf("before the Cycle, holder = %+v, want 1 holding for 2h", before)
	}

	cycleAt := battleStart.Add(3 * time.Hour)
	evaluate(t, r, cycleAt, MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})

	after := holderOf(t, r, "Alts", cycleAt.Add(45*time.Minute))
	if after.UserID != 11 || after.TimeHeld != 45*time.Minute {
		t.Fatalf("after the Cycle, holder = %+v, want 11 holding for 45m", after)
	}
}

func slotNamed(t *testing.T, r *Roster, label string, at time.Time) RosterSlot {
	t.Helper()
	slots, err := r.View("0fcl", at, battleStart)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	for _, s := range slots {
		if s.Label == label {
			return s
		}
	}
	t.Fatalf("no Slot %s in %+v", label, slots)
	return RosterSlot{}
}

func TestASlotWhosePartnerLeftWithNobodyInIsVacant(t *testing.T) {
	r := slotWithHolder(t)
	at := battleStart.Add(time.Minute)
	evaluate(t, r, at, MemberScore{UserID: 2, Score: 50})

	alts := slotNamed(t, r, "Alts", at)
	if !alts.Vacant() || alts.Overlapping() {
		t.Fatalf("Alts = %+v, want Vacant and not Overlapping", alts)
	}
}

func TestASlotWithTwoPartnersInTheClanIsOverlapping(t *testing.T) {
	r := slotWithHolder(t)
	at := battleStart.Add(time.Minute)
	evaluate(t, r, at,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 0},
	)

	alts := slotNamed(t, r, "Alts", at)
	if !alts.Overlapping() || alts.Vacant() {
		t.Fatalf("Alts = %+v, want Overlapping and not Vacant", alts)
	}
	for _, s := range view(t, r) {
		if s.Label == "" && (s.Vacant() || s.Overlapping()) {
			t.Fatalf("a member's own Slot %+v should be neither Vacant nor Overlapping", s)
		}
	}
}

func TestCycleHistoryIsKeptPerBattle(t *testing.T) {
	r := slotWithHolder(t)
	firstCycle := battleStart.Add(time.Hour)
	evaluate(t, r, firstCycle, MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})

	nextWeek := battleStart.Add(7 * 24 * time.Hour)
	if _, err := r.Evaluate("0fcl", "NextBattle", []MemberScore{{UserID: 2, Score: 0}, {UserID: 1, Score: 0}}, nextWeek); err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	assertCycles(t, r, testBattle, []CycleRecord{
		{Slot: "Alts", CycledOut: 1, ScoreGivenUp: 100, CycledIn: 11, At: firstCycle},
	})
	assertCycles(t, r, "NextBattle", []CycleRecord{
		{Slot: "Alts", CycledOut: 11, ScoreGivenUp: 0, CycledIn: 1, At: nextWeek},
	})
}

func TestAVacantSlotIsNotYetInTheCycleHistory(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})

	assertCycles(t, r, testBattle, nil)
}

func assertCycles(t *testing.T, r *Roster, battleID string, want []CycleRecord) {
	t.Helper()
	got, err := r.Cycles("0fcl", battleID)
	if err != nil {
		t.Fatalf("cycles: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("Battle %s cycles = %+v, want %+v", battleID, got, want)
	}
	for i := range want {
		if got[i].Slot != want[i].Slot || got[i].CycledOut != want[i].CycledOut || got[i].ScoreGivenUp != want[i].ScoreGivenUp ||
			got[i].CycledIn != want[i].CycledIn || !got[i].At.Equal(want[i].At) {
			t.Fatalf("Battle %s cycles = %+v, want %+v", battleID, got, want)
		}
	}
}

func TestTheNewcomerLeavingAnOverlappingSlotIsNoCycle(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute),
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 50},
		MemberScore{UserID: 11, Score: 0},
	)

	// 11 arrived after 1 and leaves first: 1 keeps the Slot.
	events := evaluate(t, r, battleStart.Add(2*time.Minute),
		MemberScore{UserID: 1, Score: 110},
		MemberScore{UserID: 2, Score: 50},
	)

	assertEvents(t, events, []RosterEvent{{Kind: Left, UserID: 11, Score: 0, Slot: "Alts"}})
	assertCycles(t, r, testBattle, nil)
}

func TestAPartnerRejoiningTheirOwnVacantSlotIsAPlainJoin(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})

	rejoin := evaluate(t, r, battleStart.Add(5*time.Minute),
		MemberScore{UserID: 1, Score: 0},
		MemberScore{UserID: 2, Score: 50},
	)
	assertEvents(t, rejoin, []RosterEvent{{Kind: Joined, UserID: 1, Slot: "Alts"}})

	// The Vacancy is gone: after 1 leaves again and 11 joins, 1 gave up their new Score.
	evaluate(t, r, battleStart.Add(6*time.Minute), MemberScore{UserID: 1, Score: 30}, MemberScore{UserID: 2, Score: 50})
	evaluate(t, r, battleStart.Add(7*time.Minute), MemberScore{UserID: 2, Score: 50})
	cycle := evaluate(t, r, battleStart.Add(8*time.Minute), MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})
	assertEvents(t, cycle, []RosterEvent{{Kind: Cycled, Slot: "Alts", CycledOut: 1, Score: 30, UserID: 11}})
}

func TestUnregisteringTheLeaverOfAVacantSlotCancelsThePendingCycle(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})

	if err := r.RemovePartner("0fcl", 1); err != nil {
		t.Fatalf("remove partner: %v", err)
	}
	events := evaluate(t, r, battleStart.Add(2*time.Minute), MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})

	assertEvents(t, events, []RosterEvent{{Kind: Joined, UserID: 11, Slot: "Alts"}})
}

func TestRemovingAVacantSlotCancelsItsPendingCycle(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})

	if err := r.RemoveSlot("0fcl", "Alts"); err != nil {
		t.Fatalf("remove slot: %v", err)
	}
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}
	events := evaluate(t, r, battleStart.Add(2*time.Minute), MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})

	assertEvents(t, events, []RosterEvent{{Kind: Joined, UserID: 11, Slot: "Alts"}})
}

func TestACycleCompletingWithTheBattleUnknownStaysInItsBattle(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})

	at := battleStart.Add(2 * time.Minute)
	if _, err := r.Evaluate("0fcl", "", []MemberScore{{UserID: 2, Score: 50}, {UserID: 11, Score: 0}}, at); err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	assertCycles(t, r, testBattle, []CycleRecord{{Slot: "Alts", CycledOut: 1, ScoreGivenUp: 100, CycledIn: 11, At: at}})
}

func TestCycleHistoryShowsTheSlotsCurrentLabel(t *testing.T) {
	r := slotWithHolder(t)
	evaluate(t, r, battleStart.Add(time.Minute), MemberScore{UserID: 2, Score: 50})
	if err := r.RenameSlot("0fcl", "Alts", "Bob"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	at := battleStart.Add(2 * time.Minute)
	evaluate(t, r, at, MemberScore{UserID: 2, Score: 50}, MemberScore{UserID: 11, Score: 0})

	assertCycles(t, r, testBattle, []CycleRecord{{Slot: "Bob", CycledOut: 1, ScoreGivenUp: 100, CycledIn: 11, At: at}})
}
