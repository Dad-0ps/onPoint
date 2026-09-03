package main

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

type Tracker struct {
	db       *sql.DB
	mu       sync.RWMutex
	cfg      *Config
	stopCh   chan struct{}
}

type PlayerPPM struct {
	UserID int64
	PPM    float64
}

func NewTracker(cfg *Config) (*Tracker, error) {
	db, err := sql.Open("sqlite", "notbangbot.db")
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS snapshots (
			clan       TEXT NOT NULL,
			user_id    INTEGER NOT NULL,
			points     INTEGER NOT NULL,
			ts         INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_snapshots_clan_user ON snapshots(clan, user_id);
		CREATE INDEX IF NOT EXISTS idx_snapshots_ts ON snapshots(ts);
	`)
	if err != nil {
		return nil, fmt.Errorf("create tables: %w", err)
	}

	return &Tracker{db: db, cfg: cfg, stopCh: make(chan struct{})}, nil
}

func (t *Tracker) Start() {
	go t.loop()
}

func (t *Tracker) Stop() {
	close(t.stopCh)
	t.db.Close()
}

func (t *Tracker) loop() {
	t.poll()

	ticker := time.NewTicker(time.Duration(t.cfg.TrackerIntervalSec) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			t.poll()
		case <-t.stopCh:
			return
		}
	}
}

func (t *Tracker) poll() {
	activeBattle, err := FetchActiveBattle()
	if err != nil || activeBattle == nil || activeBattle.ConfigName == "" {
		log.Printf("[tracker] no active battle, skipping poll")
		return
	}

	clans, err := FetchClans(1, t.cfg.TrackerClans)
	if err != nil {
		log.Printf("[tracker] fetch clans: %v", err)
		return
	}

	now := time.Now().Unix()
	battleID := activeBattle.ConfigName

	for _, clan := range clans {
		clanData, err := FetchClan(clan.Name)
		if err != nil {
			log.Printf("[tracker] fetch clan %s: %v", clan.Name, err)
			continue
		}

		battle, ok := clanData.Battles[battleID]
		if !ok || len(battle.PointContributions) == 0 {
			continue
		}

		t.mu.Lock()
		tx, err := t.db.Begin()
		if err != nil {
			t.mu.Unlock()
			log.Printf("[tracker] begin tx: %v", err)
			continue
		}

		stmt, err := tx.Prepare("INSERT INTO snapshots (clan, user_id, points, ts) VALUES (?, ?, ?, ?)")
		if err != nil {
			tx.Rollback()
			t.mu.Unlock()
			log.Printf("[tracker] prepare: %v", err)
			continue
		}

		for _, contrib := range battle.PointContributions {
			stmt.Exec(clan.Name, contrib.UserID, contrib.Points, now)
		}

		stmt.Close()
		tx.Commit()
		t.mu.Unlock()

		// Small delay between clan fetches to stay under rate limits
		time.Sleep(200 * time.Millisecond)
	}

	// Prune snapshots older than 24 hours
	t.mu.Lock()
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	t.db.Exec("DELETE FROM snapshots WHERE ts < ?", cutoff)
	t.mu.Unlock()

	log.Printf("[tracker] poll complete, tracked %d clans", len(clans))
}

func (t *Tracker) GetPPM(clanName string) map[int64]float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make(map[int64]float64)

	rows, err := t.db.Query(`
		SELECT user_id,
			   MAX(points) - MIN(points) as point_diff,
			   MAX(ts) - MIN(ts) as time_diff
		FROM snapshots
		WHERE LOWER(clan) = LOWER(?)
		GROUP BY user_id
		HAVING time_diff > 0
	`, clanName)
	if err != nil {
		log.Printf("[tracker] query ppm: %v", err)
		return result
	}
	defer rows.Close()

	for rows.Next() {
		var userID int64
		var pointDiff, timeDiff int64
		if err := rows.Scan(&userID, &pointDiff, &timeDiff); err != nil {
			continue
		}
		if timeDiff > 0 && pointDiff > 0 {
			minutes := float64(timeDiff) / 60.0
			result[userID] = float64(pointDiff) / minutes
		}
	}

	return result
}
