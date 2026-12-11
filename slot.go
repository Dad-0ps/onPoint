package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

var (
	ErrSlotNotFound = errors.New("no Slot with that label in this clan")
	ErrNotAPartner  = errors.New("player is not registered to any Slot in this clan")
	ErrLabelTaken   = errors.New("another Slot in this clan already has that label")
)

// AlreadyInSlotError refuses registering a player who is already one of
// another Slot's partners: a player belongs to at most one Slot per clan.
type AlreadyInSlotError struct {
	UserID int64
	Label  string
}

func (e *AlreadyInSlotError) Error() string {
	return fmt.Sprintf("player %d is already a partner in Slot %q", e.UserID, e.Label)
}

// RosterSlot is one Slot in a clan's roster view. A member with no registered
// partners holds a Slot of their own, with no label and no partners.
type RosterSlot struct {
	Label    string
	Partners []int64        // registered Slot Partners, in user ID order
	Holders  []RosterHolder // partners currently in the clan
}

// Vacant reports a registered Slot with no Holder in the clan.
func (s RosterSlot) Vacant() bool { return s.Label != "" && len(s.Holders) == 0 }

// Overlapping reports a Slot with more than one of its partners in the clan.
func (s RosterSlot) Overlapping() bool { return len(s.Holders) > 1 }

// RosterHolder is a member currently holding a Slot, with their Score,
// Time Held (since the bot first saw them join), and whether they are a
// Cycle Candidate.
type RosterHolder struct {
	UserID    int64
	Score     int64
	TimeHeld  time.Duration
	Candidate bool
}

// CreateSlot registers a new Slot in the clan under an officer-chosen label.
func (r *Roster) CreateSlot(clan, label string, partners []int64) error {
	return r.withTx(func(tx *sql.Tx) error {
		if err := checkLabelFree(tx, clan, label); err != nil {
			return err
		}
		res, err := tx.Exec("INSERT INTO slots (clan_name, label) VALUES (?, ?)", clan, label)
		if err != nil {
			return err
		}
		slotID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		seen := make(map[int64]bool, len(partners))
		for _, id := range partners {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := addPartner(tx, clan, slotID, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// AddPartner adds a player to an existing Slot's partners. Labels match
// regardless of case.
func (r *Roster) AddPartner(clan, label string, userID int64) error {
	return r.withTx(func(tx *sql.Tx) error {
		slotID, err := findSlot(tx, clan, label)
		if err != nil {
			return err
		}
		if err := addPartner(tx, clan, slotID, userID); err != nil {
			return err
		}
		return nil
	})
}

// RemovePartner removes a player from whichever Slot they are registered to.
// Any Cycle pending on their leave is cancelled.
func (r *Roster) RemovePartner(clan string, userID int64) error {
	return r.withTx(func(tx *sql.Tx) error {
		res, err := tx.Exec("DELETE FROM slot_partners WHERE clan_name = ? AND user_id = ?", clan, userID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotAPartner
		}
		_, err = tx.Exec("DELETE FROM cycles WHERE clan_name = ? AND left_user_id = ? AND joined_user_id IS NULL", clan, userID)
		return err
	})
}

// RenameSlot changes a Slot's label, keeping its partners.
func (r *Roster) RenameSlot(clan, label, newLabel string) error {
	return r.withTx(func(tx *sql.Tx) error {
		slotID, err := findSlot(tx, clan, label)
		if err != nil {
			return err
		}
		// Changing only the case of a Slot's own label is allowed.
		if !strings.EqualFold(label, newLabel) {
			if err := checkLabelFree(tx, clan, newLabel); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE slots SET label = ? WHERE slot_id = ?", newLabel, slotID); err != nil {
			return err
		}
		return nil
	})
}

// RemoveSlot deletes a Slot and its registrations; its partners become
// unregistered players again. Its Cycle history is kept; a pending Cycle is
// cancelled.
func (r *Roster) RemoveSlot(clan, label string) error {
	return r.withTx(func(tx *sql.Tx) error {
		slotID, err := findSlot(tx, clan, label)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM slot_partners WHERE slot_id = ?", slotID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM cycles WHERE slot_id = ? AND joined_user_id IS NULL", slotID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM slots WHERE slot_id = ?", slotID); err != nil {
			return err
		}
		return nil
	})
}

// withTx runs fn in a transaction, committing only if it succeeds.
func (r *Roster) withTx(fn func(tx *sql.Tx) error) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func checkLabelFree(tx *sql.Tx, clan, label string) error {
	_, err := findSlot(tx, clan, label)
	switch {
	case err == nil:
		return ErrLabelTaken
	case errors.Is(err, ErrSlotNotFound):
		return nil
	default:
		return err
	}
}

func findSlot(tx *sql.Tx, clan, label string) (int64, error) {
	var slotID int64
	err := tx.QueryRow("SELECT slot_id FROM slots WHERE clan_name = ? AND label = ?", clan, label).Scan(&slotID)
	if err == sql.ErrNoRows {
		return 0, ErrSlotNotFound
	}
	return slotID, err
}

// addPartner registers a player to a Slot, refusing one already in a Slot.
func addPartner(tx *sql.Tx, clan string, slotID, userID int64) error {
	var label string
	err := tx.QueryRow(`
		SELECT s.label FROM slot_partners p JOIN slots s ON s.slot_id = p.slot_id
		WHERE p.clan_name = ? AND p.user_id = ?`, clan, userID).Scan(&label)
	if err == nil {
		return &AlreadyInSlotError{UserID: userID, Label: label}
	}
	if err != sql.ErrNoRows {
		return err
	}
	_, err = tx.Exec("INSERT INTO slot_partners (clan_name, slot_id, user_id) VALUES (?, ?, ?)", clan, slotID, userID)
	return err
}

// View returns every Slot in the clan at now: registered Slots by label, then
// each member without partners as the Holder of their own Slot, highest Score
// first. From day 3 of the Battle starting at battleStart, the Holders with
// the clan's lowest Scores are flagged as Cycle Candidates.
func (r *Roster) View(clan string, now, battleStart time.Time) ([]RosterSlot, error) {
	members, err := r.Members(clan)
	if err != nil {
		return nil, err
	}
	n, err := r.CandidateCount(clan)
	if err != nil {
		return nil, err
	}
	candidate := cycleCandidates(members, n, now, battleStart)
	holder := make(map[int64]RosterHolder, len(members))
	for _, m := range members {
		holder[m.UserID] = RosterHolder{UserID: m.UserID, Score: m.Score, TimeHeld: now.Sub(m.FirstSeen), Candidate: candidate[m.UserID]}
	}

	rows, err := r.db.Query(`
		SELECT s.slot_id, s.label, p.user_id
		FROM slots s LEFT JOIN slot_partners p ON p.slot_id = s.slot_id
		WHERE s.clan_name = ?
		ORDER BY s.label COLLATE NOCASE, s.slot_id, p.user_id`, clan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var view []RosterSlot
	registered := make(map[int64]bool)
	lastSlotID := int64(-1)
	for rows.Next() {
		var slotID int64
		var label string
		var userID *int64
		if err := rows.Scan(&slotID, &label, &userID); err != nil {
			return nil, err
		}
		if slotID != lastSlotID {
			view = append(view, RosterSlot{Label: label})
			lastSlotID = slotID
		}
		if userID == nil {
			continue
		}
		slot := &view[len(view)-1]
		slot.Partners = append(slot.Partners, *userID)
		registered[*userID] = true
		if h, ok := holder[*userID]; ok {
			slot.Holders = append(slot.Holders, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var own []RosterSlot
	for _, m := range members {
		if !registered[m.UserID] {
			own = append(own, RosterSlot{Holders: []RosterHolder{holder[m.UserID]}})
		}
	}
	sort.SliceStable(own, func(i, j int) bool { return own[i].Holders[0].Score > own[j].Holders[0].Score })

	return append(view, own...), nil
}
