package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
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

// RosterSheetRows maps the roster view to the Roster Sheet's rows: a header,
// then one row per Holder (Slot label, Holder, Score), with a blank Holder
// for a Vacant Slot. It holds no rules: order and content come from the view.
func RosterSheetRows(slots []RosterSlot, names map[int64]string) [][]any {
	name := func(id int64) string {
		if n := names[id]; n != "" {
			return n
		}
		return fmt.Sprintf("%d", id)
	}
	rows := [][]any{{"Slot", "Holder", "Score"}}
	for _, slot := range slots {
		if len(slot.Holders) == 0 {
			rows = append(rows, []any{slot.Label, "", ""})
			continue
		}
		for _, h := range slot.Holders {
			rows = append(rows, []any{slot.Label, name(h.UserID), h.Score})
		}
	}
	return rows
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

// publishRosterSheet writes the clan's roster to the Battle's tab of the
// given sheet.
func publishRosterSheet(ctx context.Context, sheetsClient *SheetsClient, db *sql.DB, roster *Roster,
	clan, sheetID, battleID string, battleStart, now time.Time) error {
	slots, err := roster.View(clan, now, battleStart)
	if err != nil {
		return err
	}
	var ids []int64
	for _, slot := range slots {
		for _, h := range slot.Holders {
			ids = append(ids, h.UserID)
		}
	}
	names := CachedResolveDisplayNames(db, ids)
	return sheetsClient.WriteRoster(ctx, sheetID, SheetTabName(battleID), RosterSheetRows(slots, names))
}
