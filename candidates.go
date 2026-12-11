package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
)

// defaultCandidateCount is how many of the lowest-Score Holders are Cycle
// Candidates unless a clan sets its own N.
const defaultCandidateCount = 10

// maxCandidateCount bounds N; a full clan has 50 members.
const maxCandidateCount = 100

// ErrCandidateCountRange refuses an N outside 1..maxCandidateCount.
var ErrCandidateCountRange = fmt.Errorf("the number of Cycle Candidates must be between 1 and %d", maxCandidateCount)

// CandidateCount is how many of the clan's lowest-Score Holders are Cycle
// Candidates: the clan's own N, or 10.
func (r *Roster) CandidateCount(clan string) (int, error) {
	var n int
	err := r.db.QueryRow("SELECT candidate_count FROM roster_configs WHERE clan_name = ?", clan).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultCandidateCount, nil
	}
	return n, err
}

// SetCandidateCount sets the clan's N.
func (r *Roster) SetCandidateCount(clan string, n int) error {
	if n < 1 || n > maxCandidateCount {
		return ErrCandidateCountRange
	}
	_, err := r.db.Exec(`
		INSERT INTO roster_configs (clan_name, candidate_count) VALUES (?, ?)
		ON CONFLICT(clan_name) DO UPDATE SET candidate_count = excluded.candidate_count`, clan, n)
	return err
}

// candidatesFrom is how long after a Battle starts Cycle Candidates appear:
// two full days, so from day 3.
const candidatesFrom = 48 * time.Hour

// CandidatesStart is when Cycle Candidates first appear in the Battle.
func CandidatesStart(battleStart time.Time) time.Time {
	return battleStart.Add(candidatesFrom)
}

// cycleCandidates picks the Holders with the clan's n lowest Scores, ties at
// the cut-off included. Before day 3 of the Battle there are none.
func cycleCandidates(holders []RosterMember, n int, now, battleStart time.Time) map[int64]bool {
	flagged := make(map[int64]bool)
	if now.Before(CandidatesStart(battleStart)) || n <= 0 || len(holders) == 0 {
		return flagged
	}

	scores := make([]int64, len(holders))
	for i, h := range holders {
		scores[i] = h.Score
	}
	sort.Slice(scores, func(i, j int) bool { return scores[i] < scores[j] })
	cutoff := scores[min(n, len(scores))-1]

	for _, h := range holders {
		if h.Score <= cutoff {
			flagged[h.UserID] = true
		}
	}
	return flagged
}

// BattleStart is when the active Battle began: the API's start time when it
// gives one for a Battle that hasn't finished, otherwise the most recent
// Saturday 00:00 UTC.
func BattleStart(battle *ActiveBattleData, now time.Time) time.Time {
	if battle != nil && battle.ConfigData.StartTime > 0 {
		finished := battle.ConfigData.FinishTime > 0 && now.Unix() >= battle.ConfigData.FinishTime
		if !finished {
			return time.Unix(battle.ConfigData.StartTime, 0).UTC()
		}
	}
	return mostRecentSaturday(now)
}

// mostRecentSaturday is the latest Saturday 00:00 UTC at or before now.
func mostRecentSaturday(now time.Time) time.Time {
	now = now.UTC()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	daysSince := (int(midnight.Weekday()) - int(time.Saturday) + 7) % 7
	return midnight.AddDate(0, 0, -daysSince)
}
