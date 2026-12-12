package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// ResolveBattle picks the Battle a clan's Scores are read from.
//
//   - override (see BattleOverride) wins when set.
//   - Otherwise the API's active Battle, while it hasn't finished.
//   - When the API's active Battle has finished and the clan has played a
//     newer one, the newest Battle on the clan. This covers the API's
//     /api/activeClanBattle lagging behind a new Battle.
//   - Otherwise the API's active Battle, or "" when it is unknown.
//
// The returned start is when that Battle began (see BattleStart); for a
// Battle the API doesn't describe it is the most recent Saturday 00:00 UTC.
func ResolveBattle(override string, active *ActiveBattleData, clan *ClanData, now time.Time) (battleID string, start time.Time) {
	activeID := activeBattleName(active)

	switch {
	case override != "":
		battleID = override
	case activeID != "" && activeFinished(active, now):
		battleID = activeID
		if newer := newestBattleAfter(clan, activeID); newer != "" {
			battleID = newer
		}
	default:
		battleID = activeID
	}

	if battleID == activeID {
		return battleID, BattleStart(active, now)
	}
	return battleID, mostRecentSaturday(now)
}

// BattleOverride is the override ResolveBattle takes: the clan's own
// /track battle setting, else the BATTLE_ID setting for every clan.
func BattleOverride(clanOverride, envOverride string) string {
	if clanOverride != "" {
		return clanOverride
	}
	return envOverride
}

func activeBattleName(active *ActiveBattleData) string {
	if active == nil {
		return ""
	}
	return active.ConfigName
}

func activeFinished(active *ActiveBattleData, now time.Time) bool {
	return active.ConfigData.FinishTime > 0 && now.Unix() >= active.ConfigData.FinishTime
}

// newestBattleAfter is the clan's newest Battle when it comes after the
// given one, else "". The given Battle must be on the clan: without it
// there is no telling whether the clan's newest Battle is newer.
func newestBattleAfter(clan *ClanData, battleID string) string {
	if clan == nil || len(clan.BattleOrder) == 0 {
		return ""
	}
	for i, id := range clan.BattleOrder {
		if id == battleID {
			if i == len(clan.BattleOrder)-1 {
				return ""
			}
			return clan.BattleOrder[len(clan.BattleOrder)-1]
		}
	}
	return ""
}

// UnmarshalJSON decodes a clan and records the order of its Battles as the
// API lists them, oldest first, since a Go map loses it.
func (c *ClanData) UnmarshalJSON(data []byte) error {
	type plain ClanData
	var raw struct {
		plain
		Battles json.RawMessage `json:"Battles"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = ClanData(raw.plain)
	if len(raw.Battles) == 0 || string(raw.Battles) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw.Battles, &c.Battles); err != nil {
		return err
	}
	order, err := objectKeys(raw.Battles)
	if err != nil {
		return fmt.Errorf("battle order: %w", err)
	}
	c.BattleOrder = order
	return nil
}

// objectKeys lists a JSON object's keys in document order.
func objectKeys(data []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("not an object")
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected key %v", tok)
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}
