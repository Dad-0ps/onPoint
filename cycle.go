package main

import (
	"database/sql"
	"sort"
	"time"
)

type slotRef struct {
	id    int64
	label string
}

// cycleSlot is the Slot a Cycle happens in, and where it is recorded.
type cycleSlot struct {
	clan     string
	battleID string
	id       int64
	label    string
}

// matchCycles turns a leave and a join by partners of the same Slot into one
// Cycle, recording it under the Battle. The two may come in the same
// evaluation or apart: a partner leaving their Slot with no Holder leaves it
// Vacant, and the next other partner of that Slot to join completes the
// Cycle. A partner leaving an Overlapping Slot cycles out to the Holder who
// arrived after them. Other joins and leaves stay plain.
func matchCycles(tx *sql.Tx, clan, battleID string, members []MemberScore, stored map[int64]storedMember,
	joined, left []RosterEvent, now int64) ([]RosterEvent, error) {
	partners, err := loadPartnerSlots(tx, clan)
	if err != nil {
		return nil, err
	}
	// Holders who were already in each Slot and still are, newest first.
	stayed := make(map[int64][]int64)
	for _, m := range members {
		slot, ok := partners[m.UserID]
		if _, was := stored[m.UserID]; ok && was {
			stayed[slot.id] = append(stayed[slot.id], m.UserID)
		}
	}
	for _, ids := range stayed {
		sort.Slice(ids, func(i, j int) bool {
			a, b := stored[ids[i]].firstSeen, stored[ids[j]].firstSeen
			return a > b || (a == b && ids[i] < ids[j])
		})
	}

	slotJoins, plainJoins := bySlot(joined, partners)
	slotLeaves, plainLeaves := bySlot(left, partners)

	slots := make(map[int64]cycleSlot)
	for _, p := range partners {
		slots[p.id] = cycleSlot{clan: clan, battleID: battleID, id: p.id, label: p.label}
	}
	slotIDs := make([]int64, 0, len(slots))
	for id := range slots {
		slotIDs = append(slotIDs, id)
	}
	sort.Slice(slotIDs, func(i, j int) bool { return slotIDs[i] < slotIDs[j] })

	var cycles []RosterEvent
	for _, slotID := range slotIDs {
		slot := slots[slotID]
		ins, outs := slotJoins[slotID], slotLeaves[slotID]

		// Same-minute handovers.
		n := min(len(ins), len(outs))
		for i := 0; i < n; i++ {
			cycle, err := recordCycle(tx, slot, outs[i], ins[i].UserID, now)
			if err != nil {
				return nil, err
			}
			cycles = append(cycles, cycle)
		}

		// Joins into a Vacant Slot complete its Cycle.
		for _, ev := range ins[n:] {
			cycle, ok, err := completeVacancy(tx, slot, ev.UserID, now)
			if err != nil {
				return nil, err
			}
			if ok {
				cycles = append(cycles, cycle)
				continue
			}
			ev.Slot = slot.label
			plainJoins = append(plainJoins, ev)
		}

		// Leaves from an Overlapping Slot cycle out to a newer Holder; a
		// leave that empties the Slot leaves it Vacant.
		remaining := stayed[slotID]
		for _, ev := range outs[n:] {
			if len(remaining) > 0 && stored[remaining[0]].firstSeen > stored[ev.UserID].firstSeen {
				cycle, err := recordCycle(tx, slot, ev, remaining[0], now)
				if err != nil {
					return nil, err
				}
				cycles = append(cycles, cycle)
				remaining = remaining[1:]
				continue
			}
			if len(stayed[slotID]) == 0 && len(ins) == 0 {
				if err := recordVacancy(tx, slot, ev, now); err != nil {
					return nil, err
				}
			}
			ev.Slot = slot.label
			plainLeaves = append(plainLeaves, ev)
		}
	}

	sortByUser(plainJoins)
	sortByUser(plainLeaves)
	sort.Slice(cycles, func(i, j int) bool { return cycles[i].Slot < cycles[j].Slot })
	events := append(plainJoins, plainLeaves...)
	return append(events, cycles...), nil
}

// bySlot splits events into those by registered Slot Partners, grouped by
// Slot ID, and the rest.
func bySlot(events []RosterEvent, partners map[int64]slotRef) (map[int64][]RosterEvent, []RosterEvent) {
	grouped := make(map[int64][]RosterEvent)
	var plain []RosterEvent
	for _, ev := range events {
		if slot, ok := partners[ev.UserID]; ok {
			grouped[slot.id] = append(grouped[slot.id], ev)
		} else {
			plain = append(plain, ev)
		}
	}
	return grouped, plain
}

// recordCycle stores a completed Cycle: out left giving up their Score, and
// joinedUserID took the Slot.
func recordCycle(tx *sql.Tx, slot cycleSlot, out RosterEvent, joinedUserID, now int64) (RosterEvent, error) {
	_, err := tx.Exec(`
		INSERT INTO cycles (clan_name, battle_id, slot_id, slot_label, left_user_id, score_given_up, left_at, joined_user_id, joined_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		slot.clan, slot.battleID, slot.id, slot.label, out.UserID, out.Score, now, joinedUserID, now)
	if err != nil {
		return RosterEvent{}, err
	}
	return RosterEvent{Kind: Cycled, Slot: slot.label, CycledOut: out.UserID, Score: out.Score, UserID: joinedUserID}, nil
}

// recordVacancy stores the first half of a Cycle: out left the Slot with no
// Holder, giving up their Score. A partner joining later completes it.
func recordVacancy(tx *sql.Tx, slot cycleSlot, out RosterEvent, now int64) error {
	_, err := tx.Exec(`
		INSERT INTO cycles (clan_name, battle_id, slot_id, slot_label, left_user_id, score_given_up, left_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		slot.clan, slot.battleID, slot.id, slot.label, out.UserID, out.Score, now)
	return err
}

// completeVacancy fills the Slot's oldest pending Cycle with the joining
// partner, returning the completed Cycle. It belongs to the Battle it
// completes in (or keeps its Battle if the current one is unknown). A partner
// rejoining a Slot they left only cancels their own pending Cycle. ok is
// false if no Cycle was completed.
func completeVacancy(tx *sql.Tx, slot cycleSlot, userID, now int64) (cycle RosterEvent, ok bool, err error) {
	res, err := tx.Exec(`
		DELETE FROM cycles
		WHERE clan_name = ? AND slot_id = ? AND left_user_id = ? AND joined_user_id IS NULL`, slot.clan, slot.id, userID)
	if err != nil {
		return RosterEvent{}, false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return RosterEvent{}, false, err
	} else if n > 0 {
		return RosterEvent{}, false, nil
	}

	var cycleID int64
	err = tx.QueryRow(`
		SELECT cycle_id, left_user_id, score_given_up FROM cycles
		WHERE clan_name = ? AND slot_id = ? AND joined_user_id IS NULL
		ORDER BY left_at, cycle_id LIMIT 1`, slot.clan, slot.id).
		Scan(&cycleID, &cycle.CycledOut, &cycle.Score)
	if err == sql.ErrNoRows {
		return RosterEvent{}, false, nil
	}
	if err != nil {
		return RosterEvent{}, false, err
	}
	if _, err := tx.Exec(`
		UPDATE cycles
		SET joined_user_id = ?, joined_at = ?, slot_label = ?,
		    battle_id = CASE WHEN ? = '' THEN battle_id ELSE ? END
		WHERE cycle_id = ?`,
		userID, now, slot.label, slot.battleID, slot.battleID, cycleID); err != nil {
		return RosterEvent{}, false, err
	}
	cycle.Kind = Cycled
	cycle.Slot = slot.label
	cycle.UserID = userID
	return cycle, true, nil
}

// CycleRecord is one completed Cycle in a Battle's history.
type CycleRecord struct {
	Slot         string // the Slot's label when the Cycle completed
	CycledOut    int64
	ScoreGivenUp int64
	CycledIn     int64
	LeftAt       time.Time
	At           time.Time // when the Cycle completed: the partner joined
}

// Cycles returns the clan's completed Cycles in a Battle, oldest first.
func (r *Roster) Cycles(clan, battleID string) ([]CycleRecord, error) {
	rows, err := r.db.Query(`
		SELECT slot_label, left_user_id, score_given_up, joined_user_id, left_at, joined_at
		FROM cycles
		WHERE clan_name = ? AND battle_id = ? AND joined_user_id IS NOT NULL
		ORDER BY joined_at, cycle_id`, clan, battleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var history []CycleRecord
	for rows.Next() {
		var c CycleRecord
		var leftAt, joinedAt int64
		if err := rows.Scan(&c.Slot, &c.CycledOut, &c.ScoreGivenUp, &c.CycledIn, &leftAt, &joinedAt); err != nil {
			return nil, err
		}
		c.LeftAt = time.Unix(leftAt, 0).UTC()
		c.At = time.Unix(joinedAt, 0).UTC()
		history = append(history, c)
	}
	return history, rows.Err()
}

// loadPartnerSlots maps each registered Slot Partner in the clan to their Slot.
func loadPartnerSlots(tx *sql.Tx, clan string) (map[int64]slotRef, error) {
	rows, err := tx.Query(`
		SELECT p.user_id, s.slot_id, s.label
		FROM slot_partners p JOIN slots s ON s.slot_id = p.slot_id
		WHERE p.clan_name = ?`, clan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	partners := make(map[int64]slotRef)
	for rows.Next() {
		var userID int64
		var slot slotRef
		if err := rows.Scan(&userID, &slot.id, &slot.label); err != nil {
			return nil, err
		}
		partners[userID] = slot
	}
	return partners, rows.Err()
}
