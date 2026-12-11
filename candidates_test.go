package main

import (
	"sort"
	"testing"
	"time"
)

// clanOfTwelve seeds a clan of 12 unregistered members with Scores
// 100, 200, ... 1200, user IDs 1..12.
func clanOfTwelve(t *testing.T) *Roster {
	t.Helper()
	r := newTestRoster(t)
	var members []MemberScore
	for i := int64(1); i <= 12; i++ {
		members = append(members, MemberScore{UserID: i, Score: i * 100})
	}
	evaluate(t, r, battleStart, members...)
	return r
}

func candidates(t *testing.T, r *Roster, at time.Time) []int64 {
	t.Helper()
	slots, err := r.View("0fcl", at, battleStart)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	var ids []int64
	for _, s := range slots {
		for _, h := range s.Holders {
			if h.Candidate {
				ids = append(ids, h.UserID)
			}
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func assertIDs(t *testing.T, what string, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}

func TestNoCycleCandidatesBeforeDayThree(t *testing.T) {
	r := clanOfTwelve(t)

	assertIDs(t, "Cycle Candidates just before day 3", candidates(t, r, battleStart.Add(48*time.Hour-time.Minute)), nil)
}

func TestFromDayThreeTheBottomTenHoldersAreCycleCandidates(t *testing.T) {
	r := clanOfTwelve(t)

	assertIDs(t, "Cycle Candidates at day 3", candidates(t, r, battleStart.Add(48*time.Hour)),
		[]int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})
}

func TestHoldersTiedAtTheCutOffAreAllCycleCandidates(t *testing.T) {
	r := newTestRoster(t)
	var members []MemberScore
	for i := int64(1); i <= 9; i++ {
		members = append(members, MemberScore{UserID: i, Score: i * 100})
	}
	// Three Holders share the 10th-lowest Score.
	members = append(members,
		MemberScore{UserID: 10, Score: 5000},
		MemberScore{UserID: 11, Score: 5000},
		MemberScore{UserID: 12, Score: 5000},
		MemberScore{UserID: 13, Score: 9000},
	)
	evaluate(t, r, battleStart, members...)

	assertIDs(t, "Cycle Candidates", candidates(t, r, battleStart.Add(72*time.Hour)),
		[]int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
}

func TestHoldersWithAndWithoutPartnersAreEquallyEligible(t *testing.T) {
	r := clanOfTwelve(t)
	// 1 and 3 hold registered Slots; 2 holds a Slot of their own. Partners
	// outside the clan (101, 103) are not Holders and are never flagged.
	if err := r.CreateSlot("0fcl", "A", []int64{1, 101}); err != nil {
		t.Fatalf("create slot: %v", err)
	}
	if err := r.CreateSlot("0fcl", "B", []int64{3, 103}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	got := candidates(t, r, battleStart.Add(72*time.Hour))

	assertIDs(t, "Cycle Candidates", got, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})
}

func TestOfficersCanChangeHowManyCycleCandidatesTheirClanFlags(t *testing.T) {
	r := clanOfTwelve(t)
	if n, err := r.CandidateCount("0fcl"); err != nil || n != 10 {
		t.Fatalf("default N = %d, %v; want 10", n, err)
	}

	if err := r.SetCandidateCount("0fcl", 3); err != nil {
		t.Fatalf("set N: %v", err)
	}

	assertIDs(t, "Cycle Candidates with N=3", candidates(t, r, battleStart.Add(72*time.Hour)), []int64{1, 2, 3})
	if n, _ := r.CandidateCount("other"); n != 10 {
		t.Fatalf("another clan's N = %d, want the default 10", n)
	}
}

func TestCycleCandidateCountMustBeAtLeastOne(t *testing.T) {
	r := newTestRoster(t)

	if err := r.SetCandidateCount("0fcl", 0); err == nil {
		t.Fatalf("setting N to 0 should be refused")
	}
}

func TestTheBattleStartsWhenTheAPISays(t *testing.T) {
	apiStart := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)
	battle := &ActiveBattleData{ConfigName: "ZeusBullBattle2026"}
	battle.ConfigData.StartTime = apiStart.Unix()

	got := BattleStart(battle, time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC))

	if !got.Equal(apiStart) {
		t.Fatalf("Battle start = %v, want %v from the API", got, apiStart)
	}
}

func TestWithoutAnAPIStartTheBattleStartsAtTheMostRecentSaturdayMidnightUTC(t *testing.T) {
	saturday := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"on Saturday midnight", saturday, saturday},
		{"later on Saturday", saturday.Add(13 * time.Hour), saturday},
		{"on Wednesday", time.Date(2026, 12, 9, 18, 0, 0, 0, time.UTC), saturday},
		{"late Friday", time.Date(2026, 12, 11, 23, 59, 0, 0, time.UTC), saturday},
		{"Friday in a timezone ahead of UTC", time.Date(2026, 12, 12, 1, 0, 0, 0, time.FixedZone("+3", 3*3600)), saturday},
	} {
		for _, battle := range []*ActiveBattleData{nil, {ConfigName: "NoStartTime"}} {
			if got := BattleStart(battle, tc.now); !got.Equal(tc.want) {
				t.Errorf("%s (battle %+v): start = %v, want %v", tc.name, battle, got, tc.want)
			}
		}
	}
}

func TestAFinishedBattlesStartFromTheAPIIsIgnored(t *testing.T) {
	saturday := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	battle := &ActiveBattleData{ConfigName: "ZeusBullBattle2026"}
	battle.ConfigData.StartTime = time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC).Unix()
	battle.ConfigData.FinishTime = time.Date(2026, 12, 5, 16, 0, 0, 0, time.UTC).Unix()

	got := BattleStart(battle, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))

	if !got.Equal(saturday) {
		t.Fatalf("after the API's Battle finished, start = %v, want the most recent Saturday %v", got, saturday)
	}
}

func TestBothHoldersOfAnOverlappingSlotCanBeCycleCandidates(t *testing.T) {
	r := clanOfTwelve(t)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 2}); err != nil {
		t.Fatalf("create slot: %v", err)
	}
	if err := r.SetCandidateCount("0fcl", 2); err != nil {
		t.Fatalf("set N: %v", err)
	}

	assertIDs(t, "Cycle Candidates", candidates(t, r, battleStart.Add(72*time.Hour)), []int64{1, 2})
}
