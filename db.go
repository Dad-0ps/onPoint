package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

func OpenDB(cfg *Config) (*sql.DB, error) {
	db, err := sql.Open("sqlite", cfg.DBPath+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("sqlite open: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("sqlite ping: %w", err)
	}

	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	return db, nil
}

func migrate(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS snapshots (
			clan       TEXT NOT NULL,
			user_id    INTEGER NOT NULL,
			points     INTEGER NOT NULL,
			ts         INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_snapshots_clan_user ON snapshots(clan, user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_snapshots_ts ON snapshots(ts)`,

		`CREATE TABLE IF NOT EXISTS clan_configs (
			clan_name        TEXT PRIMARY KEY,
			report_channel   TEXT NOT NULL DEFAULT '',
			rank_channel     TEXT NOT NULL DEFAULT '',
			member_channel   TEXT NOT NULL DEFAULT '',
			report_interval  INTEGER NOT NULL DEFAULT 30
		)`,

		`ALTER TABLE clan_configs ADD COLUMN member_channel TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE clan_configs ADD COLUMN reports_enabled INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE clan_configs ADD COLUMN battle_override TEXT NOT NULL DEFAULT ''`,

		`CREATE TABLE IF NOT EXISTS clan_members (
			clan_name   TEXT NOT NULL,
			user_id     INTEGER NOT NULL,
			PRIMARY KEY (clan_name, user_id)
		)`,
		`ALTER TABLE clan_members ADD COLUMN last_score INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE clan_members ADD COLUMN first_seen INTEGER NOT NULL DEFAULT 0`,

		`CREATE TABLE IF NOT EXISTS slots (
			slot_id     INTEGER PRIMARY KEY AUTOINCREMENT,
			clan_name   TEXT NOT NULL,
			label       TEXT NOT NULL COLLATE NOCASE,
			UNIQUE (clan_name, label)
		)`,

		`CREATE TABLE IF NOT EXISTS slot_partners (
			clan_name   TEXT NOT NULL,
			slot_id     INTEGER NOT NULL,
			user_id     INTEGER NOT NULL,
			PRIMARY KEY (clan_name, user_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_slot_partners_slot ON slot_partners(slot_id)`,

		`CREATE TABLE IF NOT EXISTS cycles (
			cycle_id        INTEGER PRIMARY KEY AUTOINCREMENT,
			clan_name       TEXT NOT NULL,
			battle_id       TEXT NOT NULL,
			slot_id         INTEGER NOT NULL,
			slot_label      TEXT NOT NULL,
			left_user_id    INTEGER NOT NULL,
			score_given_up  INTEGER NOT NULL,
			left_at         INTEGER NOT NULL,
			joined_user_id  INTEGER,
			joined_at       INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cycles_clan_battle ON cycles(clan_name, battle_id)`,

		`CREATE TABLE IF NOT EXISTS roster_configs (
			clan_name        TEXT PRIMARY KEY,
			candidate_count  INTEGER NOT NULL
		)`,
		`ALTER TABLE roster_configs ADD COLUMN sheet_id TEXT NOT NULL DEFAULT ''`,

		`CREATE TABLE IF NOT EXISTS player_names (
			user_id      INTEGER PRIMARY KEY,
			display_name TEXT NOT NULL,
			updated_at   INTEGER NOT NULL
		)`,

		`CREATE TABLE IF NOT EXISTS clan_ranks (
			clan_name   TEXT PRIMARY KEY,
			last_rank   INTEGER NOT NULL,
			last_points INTEGER NOT NULL DEFAULT 0,
			updated_at  INTEGER NOT NULL
		)`,
	}

	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			// ALTER TABLE ADD COLUMN fails if column already exists — safe to ignore
			if strings.Contains(s, "ALTER TABLE") && strings.Contains(err.Error(), "duplicate column") {
				continue
			}
			return fmt.Errorf("exec %q: %w", s[:40], err)
		}
	}
	return nil
}

// ClanConfig holds per-clan tracking configuration.
type ClanConfig struct {
	ClanName       string
	ReportChannel  string
	RankChannel    string
	MemberChannel  string
	ReportInterval int
	ReportsEnabled bool
	// BattleOverride, set with /track battle, is the Battle this clan's
	// Scores are read from whatever the API says; "" when unset.
	BattleOverride string
}

func GetClanConfigs(db *sql.DB) ([]ClanConfig, error) {
	rows, err := db.Query("SELECT clan_name, report_channel, rank_channel, member_channel, report_interval, reports_enabled, battle_override FROM clan_configs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var configs []ClanConfig
	for rows.Next() {
		var c ClanConfig
		var enabled int
		if err := rows.Scan(&c.ClanName, &c.ReportChannel, &c.RankChannel, &c.MemberChannel, &c.ReportInterval, &enabled, &c.BattleOverride); err != nil {
			return nil, err
		}
		c.ReportsEnabled = enabled != 0
		configs = append(configs, c)
	}
	return configs, nil
}

func UpsertClanConfig(db *sql.DB, c ClanConfig) error {
	enabled := 0
	if c.ReportsEnabled {
		enabled = 1
	}
	_, err := db.Exec(`
		INSERT INTO clan_configs (clan_name, report_channel, rank_channel, member_channel, report_interval, reports_enabled)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(clan_name) DO UPDATE SET
			report_channel = excluded.report_channel,
			rank_channel = excluded.rank_channel,
			member_channel = excluded.member_channel,
			report_interval = excluded.report_interval,
			reports_enabled = excluded.reports_enabled
	`, c.ClanName, c.ReportChannel, c.RankChannel, c.MemberChannel, c.ReportInterval, enabled)
	return err
}

// SetReportsEnabled toggles battle reports for a clan without changing other settings.
func SetReportsEnabled(db *sql.DB, clanName string, enabled bool) error {
	val := 0
	if enabled {
		val = 1
	}
	res, err := db.Exec("UPDATE clan_configs SET reports_enabled = ? WHERE clan_name = ?", val, clanName)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("clan %q is not tracked", clanName)
	}
	return nil
}

// SetBattleOverride sets the Battle a tracked clan's Scores are read from;
// "" clears it.
func SetBattleOverride(db *sql.DB, clanName, battleID string) error {
	res, err := db.Exec("UPDATE clan_configs SET battle_override = ? WHERE clan_name = ?", battleID, clanName)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("clan %q is not tracked", clanName)
	}
	return nil
}

// GetBattleOverride is a clan's /track battle override, "" when unset or
// the clan isn't tracked.
func GetBattleOverride(db *sql.DB, clanName string) (string, error) {
	var battleID string
	err := db.QueryRow("SELECT battle_override FROM clan_configs WHERE clan_name = ?", clanName).Scan(&battleID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return battleID, err
}

func DeleteClanConfig(db *sql.DB, clanName string) error {
	_, err := db.Exec("DELETE FROM clan_configs WHERE clan_name = ?", clanName)
	return err
}

// ClanRank tracks the last known rank for a clan.
type ClanRank struct {
	ClanName   string
	LastRank   int
	LastPoints int64
	UpdatedAt  int64
}

func GetClanRank(db *sql.DB, clanName string) (*ClanRank, error) {
	var r ClanRank
	err := db.QueryRow("SELECT clan_name, last_rank, last_points, updated_at FROM clan_ranks WHERE clan_name = ?", clanName).
		Scan(&r.ClanName, &r.LastRank, &r.LastPoints, &r.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func UpsertClanRank(db *sql.DB, r ClanRank) error {
	_, err := db.Exec(`
		INSERT INTO clan_ranks (clan_name, last_rank, last_points, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(clan_name) DO UPDATE SET
			last_rank = excluded.last_rank,
			last_points = excluded.last_points,
			updated_at = excluded.updated_at
	`, r.ClanName, r.LastRank, r.LastPoints, r.UpdatedAt)
	return err
}

// GetStoredMembers returns the last known member IDs for a clan.
func GetStoredMembers(db *sql.DB, clanName string) (map[int64]bool, error) {
	rows, err := db.Query("SELECT user_id FROM clan_members WHERE clan_name = ?", clanName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	members := make(map[int64]bool)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		members[id] = true
	}
	return members, nil
}

// SetStoredMembers replaces the stored member list for a clan, keeping the
// last seen Score and first-seen time of members who are still present.
func SetStoredMembers(db *sql.DB, clanName string, memberIDs []int64) error {
	stored, err := GetStoredMembers(db, clanName)
	if err != nil {
		return err
	}

	keep := make(map[int64]bool, len(memberIDs))
	for _, id := range memberIDs {
		keep[id] = true
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id := range stored {
		if keep[id] {
			continue
		}
		if _, err := tx.Exec("DELETE FROM clan_members WHERE clan_name = ? AND user_id = ?", clanName, id); err != nil {
			return err
		}
	}

	now := time.Now().Unix()
	for _, id := range memberIDs {
		if _, err := tx.Exec(
			"INSERT OR IGNORE INTO clan_members (clan_name, user_id, last_score, first_seen) VALUES (?, ?, 0, ?)",
			clanName, id, now); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// GetCachedNames returns cached display names for the given user IDs.
func GetCachedNames(db *sql.DB, userIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string)
	if len(userIDs) == 0 {
		return result, nil
	}

	placeholders := make([]string, len(userIDs))
	args := make([]interface{}, len(userIDs))
	for i, id := range userIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf("SELECT user_id, display_name FROM player_names WHERE user_id IN (%s)",
		strings.Join(placeholders, ","))
	rows, err := db.Query(query, args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	for rows.Next() {
		var uid int64
		var name string
		if err := rows.Scan(&uid, &name); err != nil {
			continue
		}
		result[uid] = name
	}
	return result, nil
}

// SetCachedNames stores display names in the cache.
func SetCachedNames(db *sql.DB, names map[int64]string) error {
	if len(names) == 0 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}

	stmt, err := tx.Prepare(`INSERT INTO player_names (user_id, display_name, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET display_name = excluded.display_name, updated_at = excluded.updated_at`)
	if err != nil {
		tx.Rollback()
		return err
	}

	now := time.Now().Unix()
	for uid, name := range names {
		stmt.Exec(uid, name, now)
	}
	stmt.Close()

	return tx.Commit()
}
