package main

import (
	"errors"
	"reflect"
	"testing"
)

func view(t *testing.T, r *Roster) []RosterSlot {
	t.Helper()
	slots, err := r.View("0fcl", battleStart, battleStart)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	return slots
}

func assertView(t *testing.T, got, want []RosterSlot) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("roster view =\n  %+v\nwant\n  %+v", got, want)
	}
}

func TestARegisteredSlotShowsItsHolderAndScoreAlongsideMembersWithoutPartners(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 900},
		MemberScore{UserID: 3, Score: 500},
	)

	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	assertView(t, view(t, r), []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}}},
		{Holders: []RosterHolder{{UserID: 2, Score: 900}}},
		{Holders: []RosterHolder{{UserID: 3, Score: 500}}},
	})
}

func TestAPlayerAlreadyInAnotherSlotCannotBeRegisteredAgain(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	err := r.CreateSlot("0fcl", "Friends", []int64{20, 11})

	var taken *AlreadyInSlotError
	if !errors.As(err, &taken) || taken.UserID != 11 || taken.Label != "Alts" {
		t.Fatalf("err = %v, want player 11 refused as already in Slot Alts", err)
	}
	assertView(t, view(t, r), []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}}},
	})
}

func TestOfficersCanAddAndRemoveSlotPartners(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 300},
	)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	if err := r.AddPartner("0fcl", "alts", 2); err != nil {
		t.Fatalf("add partner: %v", err)
	}
	if err := r.AddPartner("0fcl", "Alts", 11); err != nil {
		t.Fatalf("add partner: %v", err)
	}
	assertView(t, view(t, r), []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 2, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}, {UserID: 2, Score: 300}}},
	})

	if err := r.RemovePartner("0fcl", 2); err != nil {
		t.Fatalf("remove partner: %v", err)
	}
	assertView(t, view(t, r), []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}}},
		{Holders: []RosterHolder{{UserID: 2, Score: 300}}},
	})
}

func TestPartnerChangesToAnUnknownSlotOrPlayerAreRefused(t *testing.T) {
	r := newTestRoster(t)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	if err := r.AddPartner("0fcl", "Nope", 2); !errors.Is(err, ErrSlotNotFound) {
		t.Fatalf("add to unknown Slot: err = %v, want ErrSlotNotFound", err)
	}
	if err := r.RemovePartner("0fcl", 2); !errors.Is(err, ErrNotAPartner) {
		t.Fatalf("remove unregistered player: err = %v, want ErrNotAPartner", err)
	}
	var taken *AlreadyInSlotError
	if err := r.AddPartner("0fcl", "Alts", 1); !errors.As(err, &taken) {
		t.Fatalf("add existing partner: err = %v, want AlreadyInSlotError", err)
	}
}

func TestOfficersCanRenameASlot(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	if err := r.RenameSlot("0fcl", "alts", "Bob's alts"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	assertView(t, view(t, r), []RosterSlot{
		{Label: "Bob's alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}}},
	})
	if err := r.RenameSlot("0fcl", "Alts", "Other"); !errors.Is(err, ErrSlotNotFound) {
		t.Fatalf("rename old label: err = %v, want ErrSlotNotFound", err)
	}
}

func TestASlotLabelCanOnlyBeUsedOncePerClan(t *testing.T) {
	r := newTestRoster(t)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1}); err != nil {
		t.Fatalf("create slot: %v", err)
	}
	if err := r.CreateSlot("0fcl", "Friends", []int64{2}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	if err := r.CreateSlot("0fcl", "ALTS", []int64{3}); !errors.Is(err, ErrLabelTaken) {
		t.Fatalf("create duplicate label: err = %v, want ErrLabelTaken", err)
	}
	if err := r.RenameSlot("0fcl", "Friends", "alts"); !errors.Is(err, ErrLabelTaken) {
		t.Fatalf("rename onto taken label: err = %v, want ErrLabelTaken", err)
	}
	if err := r.CreateSlot("other", "Alts", []int64{1}); err != nil {
		t.Fatalf("same label in another clan should be allowed: %v", err)
	}
}

func TestRemovingASlotReturnsItsPartnersToSlotsOfTheirOwn(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart,
		MemberScore{UserID: 1, Score: 100},
		MemberScore{UserID: 2, Score: 200},
	)
	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	if err := r.RemoveSlot("0fcl", "alts"); err != nil {
		t.Fatalf("remove slot: %v", err)
	}

	assertView(t, view(t, r), []RosterSlot{
		{Holders: []RosterHolder{{UserID: 2, Score: 200}}},
		{Holders: []RosterHolder{{UserID: 1, Score: 100}}},
	})
	if err := r.RemoveSlot("0fcl", "Alts"); !errors.Is(err, ErrSlotNotFound) {
		t.Fatalf("remove twice: err = %v, want ErrSlotNotFound", err)
	}
	// Former partners are free to join a new Slot.
	if err := r.CreateSlot("0fcl", "New", []int64{11}); err != nil {
		t.Fatalf("re-register former partner: %v", err)
	}
}

func TestListingTheSamePlayerTwiceWhenCreatingASlotRegistersThemOnce(t *testing.T) {
	r := newTestRoster(t)
	evaluate(t, r, battleStart, MemberScore{UserID: 1, Score: 100})

	if err := r.CreateSlot("0fcl", "Alts", []int64{1, 11, 1}); err != nil {
		t.Fatalf("create slot: %v", err)
	}

	assertView(t, view(t, r), []RosterSlot{
		{Label: "Alts", Partners: []int64{1, 11}, Holders: []RosterHolder{{UserID: 1, Score: 100}}},
	})
}
