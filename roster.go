package main

import (
	"database/sql"
	"sort"
	"time"
)

// Roster owns the clan rotation rules: who is in each tracked clan, their
// last seen Score, and when the bot first saw them. It is driven once a
// minute with fresh clan data and reports what changed. It never calls
// Discord or the PS99 API itself.
type Roster struct {
	db *sql.DB
}

func NewRoster(db *sql.DB) *Roster {
	return &Roster{db: db}
}

// MemberScore is one current clan member and their Score in the active Battle.
type MemberScore struct {
	UserID int64
	Score  int64
}

type RosterEventKind int

const (
	Joined RosterEventKind = iota
	Left
	Cycled
)

// RosterEvent is a change the Roster detected between two evaluations.
//
//   - Joined: UserID joined with Score.
//   - Left: UserID left, giving up Score (their last seen Score).
//   - Cycled: in Slot, CycledOut left giving up Score, and UserID joined.
//
// Slot is also set on a join or leave by a registered Slot Partner.
type RosterEvent struct {
	Kind      RosterEventKind
	UserID    int64
	Score     int64
	Slot      string
	CycledOut int64
}

type storedMember struct {
	score     int64
	firstSeen int64
}

// Evaluate compares a clan's current members against the stored state,
// stores the new state, and returns the events since the last evaluation.
// battleID is the active Battle, under which any Cycles are recorded.
// The first evaluation of a clan only seeds state and returns no events.
func (r *Roster) Evaluate(clan, battleID string, members []MemberScore, now time.Time) ([]RosterEvent, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	stored, err := loadMembers(tx, clan)
	if err != nil {
		return nil, err
	}
	firstSighting := len(stored) == 0

	var events []RosterEvent
	if !firstSighting {
		var joined, left []RosterEvent
		current := make(map[int64]bool, len(members))
		for _, m := range members {
			current[m.UserID] = true
			if _, ok := stored[m.UserID]; !ok {
				joined = append(joined, RosterEvent{Kind: Joined, UserID: m.UserID, Score: m.Score})
			}
		}
		for id, m := range stored {
			if !current[id] {
				left = append(left, RosterEvent{Kind: Left, UserID: id, Score: m.score})
			}
		}
		sortByUser(joined)
		sortByUser(left)
		events, err = matchCycles(tx, clan, battleID, members, stored, joined, left, now.Unix())
		if err != nil {
			return nil, err
		}
	}

	if err := saveMembers(tx, clan, members, stored, now.Unix()); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return events, nil
}

func loadMembers(tx *sql.Tx, clan string) (map[int64]storedMember, error) {
	rows, err := tx.Query("SELECT user_id, last_score, first_seen FROM clan_members WHERE clan_name = ?", clan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stored := make(map[int64]storedMember)
	for rows.Next() {
		var id int64
		var m storedMember
		if err := rows.Scan(&id, &m.score, &m.firstSeen); err != nil {
			return nil, err
		}
		stored[id] = m
	}
	return stored, rows.Err()
}

// saveMembers replaces the clan's stored members with the current ones,
// keeping each continuing member's first-seen time.
func saveMembers(tx *sql.Tx, clan string, members []MemberScore, stored map[int64]storedMember, now int64) error {
	if _, err := tx.Exec("DELETE FROM clan_members WHERE clan_name = ?", clan); err != nil {
		return err
	}
	stmt, err := tx.Prepare("INSERT INTO clan_members (clan_name, user_id, last_score, first_seen) VALUES (?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, m := range members {
		firstSeen := now
		if prev, ok := stored[m.UserID]; ok && prev.firstSeen != 0 {
			firstSeen = prev.firstSeen
		}
		if _, err := stmt.Exec(clan, m.UserID, m.Score, firstSeen); err != nil {
			return err
		}
	}
	return nil
}

func sortByUser(events []RosterEvent) {
	sort.Slice(events, func(i, j int) bool { return events[i].UserID < events[j].UserID })
}

// RosterMember is a current clan member as the Roster last saw them.
type RosterMember struct {
	UserID    int64
	Score     int64     // last seen Score
	FirstSeen time.Time // when the bot first saw them in the clan
}

// Members returns the clan's current members, ordered by user ID.
func (r *Roster) Members(clan string) ([]RosterMember, error) {
	rows, err := r.db.Query(
		"SELECT user_id, last_score, first_seen FROM clan_members WHERE clan_name = ? ORDER BY user_id", clan)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []RosterMember
	for rows.Next() {
		var m RosterMember
		var firstSeen int64
		if err := rows.Scan(&m.UserID, &m.Score, &firstSeen); err != nil {
			return nil, err
		}
		m.FirstSeen = time.Unix(firstSeen, 0).UTC()
		members = append(members, m)
	}
	return members, rows.Err()
}
