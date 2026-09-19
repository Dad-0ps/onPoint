package main

import (
	"database/sql"
	"log"
	"sync"
	"time"
)

type Tracker struct {
	db     *sql.DB
	mu     sync.RWMutex
	cfg    *Config
	stopCh chan struct{}
}

func NewTracker(db *sql.DB, cfg *Config) *Tracker {
	return &Tracker{db: db, cfg: cfg, stopCh: make(chan struct{})}
}

func (t *Tracker) Start() {
	go t.loop()
}

func (t *Tracker) Stop() {
	close(t.stopCh)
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

	// Build set of clan names to poll: top N from leaderboard + all tracked clans
	pollSet := make(map[string]bool, len(clans))
	for _, clan := range clans {
		pollSet[clan.Name] = true
	}

	configs, err := GetClanConfigs(t.db)
	if err == nil {
		for _, cfg := range configs {
			pollSet[cfg.ClanName] = true
		}
	}

	for clanName := range pollSet {
		clanData, err := FetchClan(clanName)
		if err != nil {
			log.Printf("[tracker] fetch clan %s: %v", clanName, err)
			continue
		}

		battle, ok := clanData.Battles[battleID]
		if !ok || len(battle.PointContributions) == 0 {
			continue
		}

		t.mu.Lock()
		for _, contrib := range battle.PointContributions {
			t.db.Exec("INSERT INTO snapshots (clan, user_id, points, ts) VALUES (?, ?, ?, ?)",
				clanName, contrib.UserID, contrib.Points, now)
		}
		t.mu.Unlock()

		time.Sleep(200 * time.Millisecond)
	}

	// Prune snapshots older than 24 hours
	t.mu.Lock()
	cutoff := time.Now().Add(-24 * time.Hour).Unix()
	t.db.Exec("DELETE FROM snapshots WHERE ts < ?", cutoff)
	t.mu.Unlock()

	log.Printf("[tracker] poll complete, tracked %d clans", len(pollSet))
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

// GetPointsGained returns points gained per user since the given timestamp.
func (t *Tracker) GetPointsGained(clanName string, sinceSec int64) map[int64]int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make(map[int64]int64)
	since := time.Now().Unix() - sinceSec

	rows, err := t.db.Query(`
		SELECT user_id,
		       MAX(points) - MIN(points) as gained
		FROM snapshots
		WHERE LOWER(clan) = LOWER(?) AND ts >= ?
		GROUP BY user_id
	`, clanName, since)
	if err != nil {
		return result
	}
	defer rows.Close()

	for rows.Next() {
		var userID int64
		var gained int64
		if err := rows.Scan(&userID, &gained); err != nil {
			continue
		}
		result[userID] = gained
	}
	return result
}
