package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ErrNotASheet refuses a link that isn't a Google Sheet.
var ErrNotASheet = errors.New("that isn't a Google Sheets link")

var sheetIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{20,}$`)

// ParseSheetID reads a Google Sheet's ID from its URL, or accepts a bare ID.
func ParseSheetID(input string) (string, error) {
	input = strings.TrimSpace(input)
	if sheetIDPattern.MatchString(input) {
		return input, nil
	}
	u, err := url.Parse(input)
	if err != nil || u.Host != "docs.google.com" {
		return "", ErrNotASheet
	}
	// Paths look like /spreadsheets/d/<id>/edit or /spreadsheets/u/1/d/<id>.
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[0] != "spreadsheets" {
		return "", ErrNotASheet
	}
	for i := 1; i+1 < len(parts); i++ {
		if parts[i] == "d" && sheetIDPattern.MatchString(parts[i+1]) {
			return parts[i+1], nil
		}
	}
	return "", ErrNotASheet
}

// LinkSheet sets the clan's Roster Sheet, replacing any earlier link.
func (r *Roster) LinkSheet(clan, sheetID string) error {
	_, err := r.db.Exec(`
		INSERT INTO roster_configs (clan_name, candidate_count, sheet_id) VALUES (?, ?, ?)
		ON CONFLICT(clan_name) DO UPDATE SET sheet_id = excluded.sheet_id`, clan, defaultCandidateCount, sheetID)
	return err
}

// SheetID is the clan's linked Roster Sheet, or "" if it has none.
func (r *Roster) SheetID(clan string) (string, error) {
	var id string
	err := r.db.QueryRow("SELECT sheet_id FROM roster_configs WHERE clan_name = ?", clan).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// Ranks of a Slot in the roster area: the Slots needing an officer first.
const (
	rankVacant = iota
	rankCandidate
	rankOther
)

// RosterSheetRows maps the roster view to the Roster Sheet's roster area: a
// header, then one row per Holder with a blank Holder for a Vacant Slot.
// Slots needing an officer come first: Vacant Slots, then Slots with a
// Cycle Candidate, then the rest, each by its lowest Score. An Overlapping
// Slot's Holders stay together, lowest Score first.
func RosterSheetRows(slots []RosterSlot, names map[int64]string) [][]any {
	type rankedSlot struct {
		slot     RosterSlot
		holders  []RosterHolder
		rank     int
		lowScore int64
	}
	ranked := make([]rankedSlot, 0, len(slots))
	for _, slot := range slots {
		r := rankedSlot{slot: slot, holders: append([]RosterHolder(nil), slot.Holders...), rank: rankOther}
		sort.SliceStable(r.holders, func(i, j int) bool { return r.holders[i].Score < r.holders[j].Score })
		switch {
		case slot.Vacant():
			r.rank = rankVacant
		case len(r.holders) > 0:
			r.lowScore = r.holders[0].Score
			for _, h := range r.holders {
				if h.Candidate {
					r.rank = rankCandidate
				}
			}
		}
		ranked = append(ranked, r)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.lowScore != b.lowScore {
			return a.lowScore < b.lowScore
		}
		return naturalLess(a.slot.Label, b.slot.Label)
	})

	rows := [][]any{{"Slot", "Holder", "Score", "Time Held", "Status", "Cycle Candidate"}}
	for _, r := range ranked {
		if r.slot.Vacant() {
			rows = append(rows, []any{r.slot.Label, "", "", "", "Vacant", ""})
			continue
		}
		status := ""
		if r.slot.Overlapping() {
			status = "Overlapping"
		}
		for _, h := range r.holders {
			candidate := ""
			if h.Candidate {
				candidate = "Yes"
			}
			rows = append(rows, []any{r.slot.Label, displayName(names, h.UserID), h.Score, formatTimeHeld(h.TimeHeld), status, candidate})
		}
	}
	return rows
}

// naturalLess orders labels case-insensitively with runs of digits compared
// by value, so "Slot 2" comes before "Slot 10".
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// CycleHistoryRows maps a Battle's completed Cycles to the Roster Sheet's
// history area: a header, then one row per Cycle, newest first.
func CycleHistoryRows(cycles []CycleRecord, names map[int64]string) [][]any {
	rows := [][]any{{"Cycled at (UTC)", "Slot", "Left", "Score given up", "Joined"}}
	for i := len(cycles) - 1; i >= 0; i-- {
		c := cycles[i]
		rows = append(rows, []any{
			c.At.UTC().Format("2006-01-02 15:04"), c.Slot,
			displayName(names, c.CycledOut), c.ScoreGivenUp, displayName(names, c.CycledIn),
		})
	}
	return rows
}

// displayName is the player's display name, or their user ID when unknown.
func displayName(names map[int64]string, id int64) string {
	if n := names[id]; n != "" {
		return n
	}
	return fmt.Sprintf("%d", id)
}

// SheetTabName is the Battle's tab name: the Battle's name with characters
// Sheets refuses in tab names replaced, cut to Sheets' 100-character limit.
func SheetTabName(battleID string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]*/\?:`, r) {
			return '-'
		}
		return r
	}, battleID)
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	return name
}

// SheetURL is the link to a Roster Sheet.
func SheetURL(sheetID string) string {
	return "https://docs.google.com/spreadsheets/d/" + sheetID
}

// publishRosterSheet writes the clan's roster and the Battle's Cycle
// history to the Battle's tab of the given sheet. Other Battles' tabs are
// left as they are, so each keeps its own history.
func publishRosterSheet(ctx context.Context, sheetsClient *SheetsClient, db *sql.DB, roster *Roster,
	clan, sheetID, battleID string, battleStart, now time.Time) error {
	slots, err := roster.View(clan, now, battleStart)
	if err != nil {
		return err
	}
	cycles, err := roster.Cycles(clan, battleID)
	if err != nil {
		return err
	}
	var ids []int64
	for _, slot := range slots {
		for _, h := range slot.Holders {
			ids = append(ids, h.UserID)
		}
	}
	for _, c := range cycles {
		ids = append(ids, c.CycledOut, c.CycledIn)
	}
	names := CachedResolveDisplayNames(db, ids)
	return sheetsClient.WriteAreas(ctx, sheetID, SheetTabName(battleID), []SheetArea{
		{FirstColumn: "A", LastColumn: "F", Rows: RosterSheetRows(slots, names)},
		{FirstColumn: "H", LastColumn: "L", Rows: CycleHistoryRows(cycles, names)},
	})
}
