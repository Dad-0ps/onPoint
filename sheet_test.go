package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/googleapi"
)

const testSheetID = "1AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_xyz"

func TestASheetIsIdentifiedFromItsURL(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"edit URL", "https://docs.google.com/spreadsheets/d/" + testSheetID + "/edit#gid=0"},
		{"URL with no path after the ID", "https://docs.google.com/spreadsheets/d/" + testSheetID},
		{"URL with a user index", "https://docs.google.com/spreadsheets/u/1/d/" + testSheetID + "/edit"},
		{"bare ID", testSheetID},
		{"surrounding spaces", "  " + testSheetID + " "},
	} {
		got, err := ParseSheetID(tc.input)
		if err != nil || got != testSheetID {
			t.Errorf("%s: ParseSheetID = %q, %v; want %q", tc.name, got, err, testSheetID)
		}
	}
}

func TestSomethingThatIsNotASheetIsRefused(t *testing.T) {
	for _, input := range []string{
		"",
		"https://docs.google.com/document/d/" + testSheetID + "/edit",
		"https://example.com/spreadsheets/d/" + testSheetID,
		"not a sheet",
	} {
		if _, err := ParseSheetID(input); !errors.Is(err, ErrNotASheet) {
			t.Errorf("ParseSheetID(%q) err = %v, want ErrNotASheet", input, err)
		}
	}
}

func TestAClanLinksOneRosterSheet(t *testing.T) {
	r := newTestRoster(t)
	if id, err := r.SheetID("0fcl"); err != nil || id != "" {
		t.Fatalf("before linking, SheetID = %q, %v; want none", id, err)
	}

	if err := r.LinkSheet("0fcl", "first"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := r.LinkSheet("0fcl", testSheetID); err != nil {
		t.Fatalf("relink: %v", err)
	}

	if id, _ := r.SheetID("0fcl"); id != testSheetID {
		t.Fatalf("SheetID = %q, want the latest link %q", id, testSheetID)
	}
	if id, _ := r.SheetID("other"); id != "" {
		t.Fatalf("another clan's SheetID = %q, want none", id)
	}
}

func TestLinkingASheetKeepsTheClansCycleCandidateCount(t *testing.T) {
	r := newTestRoster(t)
	if err := r.SetCandidateCount("0fcl", 4); err != nil {
		t.Fatalf("set N: %v", err)
	}

	if err := r.LinkSheet("0fcl", testSheetID); err != nil {
		t.Fatalf("link: %v", err)
	}

	if n, _ := r.CandidateCount("0fcl"); n != 4 {
		t.Fatalf("N after linking = %d, want 4", n)
	}
}

func TestTheRosterAreaPutsVacantSlotsThenCycleCandidatesThenLowScoresFirst(t *testing.T) {
	slots := []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100, TimeHeld: 90 * time.Minute}}},
		{Label: "Busy", Partners: []int64{3, 33}, Holders: []RosterHolder{
			{UserID: 3, Score: 70, TimeHeld: 26 * time.Hour, Candidate: true},
			{UserID: 33, Score: 0, TimeHeld: 5 * time.Minute, Candidate: true},
		}},
		{Label: "Empty", Partners: []int64{4}},
		{Holders: []RosterHolder{{UserID: 2, Score: 900, TimeHeld: 50 * time.Hour}}},
		{Holders: []RosterHolder{{UserID: 5, Score: 40, TimeHeld: 3 * time.Hour}}},
	}
	names := map[int64]string{1: "Bob", 2: "Dee", 3: "Cat", 33: "CatAlt", 5: "Eve"}

	got := RosterSheetRows(slots, names)

	want := [][]any{
		{"Slot", "Holder", "Score", "Time Held", "Status", "Cycle Candidate"},
		{"Empty", "", "", "", "Vacant", ""},
		{"Busy", "CatAlt", int64(0), "5m", "Overlapping", "Yes"},
		{"Busy", "Cat", int64(70), "1d 2h", "Overlapping", "Yes"},
		{"", "Eve", int64(40), "3h 0m", "", ""},
		{"Alts", "Bob", int64(100), "1h 30m", "", ""},
		{"", "Dee", int64(900), "2d 2h", "", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows =\n  %v\nwant\n  %v", got, want)
	}
}

func TestAHolderWithNoKnownNameIsShownByUserID(t *testing.T) {
	got := RosterSheetRows([]RosterSlot{{Holders: []RosterHolder{{UserID: 42, Score: 5}}}}, nil)

	if got[1][1] != "42" {
		t.Fatalf("holder cell = %v, want the user ID 42", got[1][1])
	}
}

func TestEachBattlesTabIsNamedAfterTheBattle(t *testing.T) {
	for _, tc := range []struct{ battle, want string }{
		{"ZeusBullBattle2026", "ZeusBullBattle2026"},
		{"Hatch: Week 2 [Final]?", "Hatch- Week 2 -Final--"},
		{"a/b\\c*d", "a-b-c-d"},
		{strings.Repeat("x", 120), strings.Repeat("x", 100)},
	} {
		if got := SheetTabName(tc.battle); got != tc.want {
			t.Errorf("SheetTabName(%q) = %q, want %q", tc.battle, got, tc.want)
		}
	}
}

func TestGoogleErrorsBecomeOnesOfficersCanActOn(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  *googleapi.Error
		want error
	}{
		{"not shared", &googleapi.Error{Code: 403, Message: "The caller does not have permission"}, ErrSheetNotShared},
		{"API disabled", &googleapi.Error{Code: 403, Errors: []googleapi.ErrorItem{{Reason: "accessNotConfigured"}}}, ErrSheetsAPIOff},
		{"API never used", &googleapi.Error{Code: 403, Message: "Google Sheets API has not been used in project 123"}, ErrSheetsAPIOff},
		{"missing sheet", &googleapi.Error{Code: 404}, ErrSheetNotFound},
		{"rate limited", &googleapi.Error{Code: 429}, ErrSheetRateLimited},
	} {
		if got := sheetsError(tc.err); !errors.Is(got, tc.want) {
			t.Errorf("%s: sheetsError = %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := sheetsError(nil); got != nil {
		t.Errorf("sheetsError(nil) = %v, want nil", got)
	}
}

func TestTheCycleHistoryListsEachCycleNewestFirst(t *testing.T) {
	cycles := []CycleRecord{
		{Slot: "Alts", CycledOut: 1, ScoreGivenUp: 100, CycledIn: 11,
			LeftAt: time.Date(2026, 11, 29, 9, 58, 0, 0, time.UTC), At: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)},
		{Slot: "Busy", CycledOut: 3, ScoreGivenUp: 70, CycledIn: 33,
			LeftAt: time.Date(2026, 11, 30, 18, 5, 0, 0, time.UTC), At: time.Date(2026, 11, 30, 18, 5, 0, 0, time.UTC)},
	}
	names := map[int64]string{1: "Bob", 11: "BobAlt", 3: "Cat"}

	got := CycleHistoryRows(cycles, names)

	want := [][]any{
		{"Cycled at (UTC)", "Slot", "Left", "Score given up", "Joined"},
		{"2026-11-30 18:05", "Busy", "Cat", int64(70), "33"},
		{"2026-11-29 10:00", "Alts", "Bob", int64(100), "BobAlt"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows =\n  %v\nwant\n  %v", got, want)
	}
}

func TestABattleWithNoCyclesShowsAnEmptyHistory(t *testing.T) {
	got := CycleHistoryRows(nil, nil)

	if len(got) != 1 || got[0][0] != "Cycled at (UTC)" {
		t.Fatalf("rows = %v, want only the header", got)
	}
}

func TestAnOverlappingSlotStaysTogetherAndSlotNumbersSortByValue(t *testing.T) {
	slots := []RosterSlot{
		{Label: "Slot 10", Partners: []int64{10}},
		{Label: "Slot 2", Partners: []int64{2}},
		{Label: "Busy", Partners: []int64{3, 33}, Holders: []RosterHolder{
			{UserID: 3, Score: 500}, {UserID: 33, Score: 10},
		}},
		{Holders: []RosterHolder{{UserID: 5, Score: 40}}},
	}
	names := map[int64]string{3: "Cat", 33: "CatAlt", 5: "Eve"}

	var got []string
	for _, row := range RosterSheetRows(slots, names)[1:] {
		got = append(got, fmt.Sprint(row[0], "/", row[1]))
	}

	want := []string{"Slot 2/", "Slot 10/", "Busy/CatAlt", "Busy/Cat", "/Eve"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}
