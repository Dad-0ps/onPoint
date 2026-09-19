package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Reporter handles periodic report image posting and rank change alerts.
type Reporter struct {
	session *discordgo.Session
	db      *sql.DB
	tracker *Tracker
	cfg     *Config
	stopCh  chan struct{}
}

func NewReporter(s *discordgo.Session, db *sql.DB, tracker *Tracker, cfg *Config) *Reporter {
	return &Reporter{
		session: s,
		db:      db,
		tracker: tracker,
		cfg:     cfg,
		stopCh:  make(chan struct{}),
	}
}

func (r *Reporter) Start() {
	go r.loop()
}

func (r *Reporter) Stop() {
	close(r.stopCh)
}

func (r *Reporter) loop() {
	// Wait a bit for initial tracker data to populate
	select {
	case <-time.After(30 * time.Second):
	case <-r.stopCh:
		return
	}

	// Check every minute; each clan has its own interval
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	// Track when each clan was last reported
	lastReport := make(map[string]time.Time)

	for {
		select {
		case <-ticker.C:
			r.tick(lastReport)
		case <-r.stopCh:
			return
		}
	}
}

func (r *Reporter) tick(lastReport map[string]time.Time) {
	configs, err := GetClanConfigs(r.db)
	if err != nil {
		log.Printf("[reporter] get configs: %v", err)
		return
	}

	now := time.Now()

	for _, cfg := range configs {
		// Member changes checked every tick regardless of pause state
		r.checkMemberChanges(cfg)

		if !cfg.ReportsEnabled {
			continue
		}

		interval := time.Duration(cfg.ReportInterval) * time.Minute
		last, ok := lastReport[cfg.ClanName]
		if ok && now.Sub(last) < interval {
			continue
		}

		r.generateAndPostReport(cfg)
		r.checkRankChange(cfg)
		lastReport[cfg.ClanName] = now
	}
}

func (r *Reporter) generateAndPostReport(cfg ClanConfig) {
	activeBattle, err := FetchActiveBattle()
	if err != nil || activeBattle == nil || activeBattle.ConfigName == "" {
		return
	}

	clan, err := FetchClan(cfg.ClanName)
	if err != nil {
		log.Printf("[reporter] fetch clan %s: %v", cfg.ClanName, err)
		return
	}

	// Get all user IDs (including owner)
	allIDs := make(map[int64]bool)
	for _, id := range clan.AllMemberIDs() {
		allIDs[id] = true
	}
	if battle, ok := clan.Battles[activeBattle.ConfigName]; ok {
		for _, c := range battle.PointContributions {
			allIDs[c.UserID] = true
		}
	}

	idSlice := make([]int64, 0, len(allIDs))
	for id := range allIDs {
		idSlice = append(idSlice, id)
	}
	names := CachedResolveDisplayNames(r.db, idSlice)

	// Get points gained in the period
	pointsGained := r.tracker.GetPointsGained(cfg.ClanName, int64(cfg.ReportInterval*60))

	members := buildReportMembers(clan, activeBattle.ConfigName, pointsGained, names)

	// Find clan rank — search up to 500 clans to find tracked clans outside the top N
	clanRank := 0
	var totalPeriodPoints int64
	searchSize := r.cfg.TrackerClans
	if searchSize < 500 {
		searchSize = 500
	}
	clans, err := FetchClans(1, searchSize)
	if err == nil {
		for i, c := range clans {
			if equalsIgnoreCase(c.Name, cfg.ClanName) {
				clanRank = i + 1
				break
			}
		}
	}
	for _, m := range members {
		totalPeriodPoints += m.Points
	}

	img, err := GenerateReportImage(cfg.ClanName, clanRank, totalPeriodPoints, members, cfg.ReportInterval)
	if err != nil {
		log.Printf("[reporter] generate image for %s: %v", cfg.ClanName, err)
		return
	}

	pngData, err := encodeImagePNG(img)
	if err != nil {
		log.Printf("[reporter] encode png for %s: %v", cfg.ClanName, err)
		return
	}

	_, err = r.session.ChannelFileSend(cfg.ReportChannel, fmt.Sprintf("%s_report.png", cfg.ClanName),
		bytes.NewReader(pngData))
	if err != nil {
		log.Printf("[reporter] send report for %s: %v", cfg.ClanName, err)
		return
	}

	log.Printf("[reporter] posted report for %s", cfg.ClanName)
}

func (r *Reporter) checkRankChange(cfg ClanConfig) {
	if cfg.RankChannel == "" {
		return
	}

	searchSize := r.cfg.TrackerClans
	if searchSize < 500 {
		searchSize = 500
	}
	clans, err := FetchClans(1, searchSize)
	if err != nil {
		return
	}

	currentRank := 0
	var currentPoints int64
	for i, c := range clans {
		if equalsIgnoreCase(c.Name, cfg.ClanName) {
			currentRank = i + 1
			currentPoints = c.Points
			break
		}
	}
	if currentRank == 0 {
		return
	}

	prev, err := GetClanRank(r.db, cfg.ClanName)
	if err != nil {
		log.Printf("[reporter] get rank for %s: %v", cfg.ClanName, err)
		return
	}

	now := time.Now().Unix()

	if prev == nil {
		UpsertClanRank(r.db, ClanRank{
			ClanName:  cfg.ClanName,
			LastRank:  currentRank,
			LastPoints: currentPoints,
			UpdatedAt: now,
		})
		return
	}

	if currentRank != prev.LastRank {
		img, err := GenerateRankChangeImage(cfg.ClanName, prev.LastRank, currentRank, currentPoints)
		if err != nil {
			log.Printf("[reporter] generate rank image for %s: %v", cfg.ClanName, err)
		} else {
			pngData, err := encodeImagePNG(img)
			if err == nil {
				r.session.ChannelFileSend(cfg.RankChannel, fmt.Sprintf("%s_rank.png", cfg.ClanName),
					bytes.NewReader(pngData))
				log.Printf("[reporter] rank change for %s: #%d -> #%d", cfg.ClanName, prev.LastRank, currentRank)
			}
		}
	}

	UpsertClanRank(r.db, ClanRank{
		ClanName:  cfg.ClanName,
		LastRank:  currentRank,
		LastPoints: currentPoints,
		UpdatedAt: now,
	})
}

func (r *Reporter) checkMemberChanges(cfg ClanConfig) {
	if cfg.MemberChannel == "" {
		return
	}

	clan, err := FetchClan(cfg.ClanName)
	if err != nil {
		return
	}

	currentIDSlice := clan.AllMemberIDs()
	currentIDs := make(map[int64]bool, len(currentIDSlice))
	for _, id := range currentIDSlice {
		currentIDs[id] = true
	}

	storedIDs, err := GetStoredMembers(r.db, cfg.ClanName)
	if err != nil {
		log.Printf("[reporter] get stored members for %s: %v", cfg.ClanName, err)
		return
	}

	// First run — seed the stored members, no notifications
	if len(storedIDs) == 0 {
		if err := SetStoredMembers(r.db, cfg.ClanName, currentIDSlice); err != nil {
			log.Printf("[reporter] seed members for %s: %v", cfg.ClanName, err)
		}
		return
	}

	// Detect joins and leaves
	var joined, left []int64
	for id := range currentIDs {
		if !storedIDs[id] {
			joined = append(joined, id)
		}
	}
	for id := range storedIDs {
		if !currentIDs[id] {
			left = append(left, id)
		}
	}

	if len(joined) == 0 && len(left) == 0 {
		return
	}

	changedIDs := append(joined, left...)
	names := CachedResolveDisplayNames(r.db, changedIDs)

	for _, uid := range joined {
		displayName := names[uid]
		if displayName == "" {
			displayName = fmt.Sprintf("%d", uid)
		}

		avatar, _ := FetchAvatarHeadshot(uid)

		img, err := GenerateMemberChangeImage(
			cfg.ClanName, displayName, "", clan.TotalMembers(), clan.MemberCapacity, avatar, true,
		)
		if err != nil {
			log.Printf("[reporter] generate join image: %v", err)
			continue
		}

		pngData, err := encodeImagePNG(img)
		if err != nil {
			continue
		}
		r.session.ChannelFileSend(cfg.MemberChannel, fmt.Sprintf("%s_joined.png", displayName),
			bytes.NewReader(pngData))
		log.Printf("[reporter] %s joined %s", displayName, cfg.ClanName)
	}

	for _, uid := range left {
		displayName := names[uid]
		if displayName == "" {
			displayName = fmt.Sprintf("%d", uid)
		}

		avatar, _ := FetchAvatarHeadshot(uid)

		img, err := GenerateMemberChangeImage(
			cfg.ClanName, displayName, "", clan.TotalMembers(), clan.MemberCapacity, avatar, false,
		)
		if err != nil {
			log.Printf("[reporter] generate leave image: %v", err)
			continue
		}

		pngData, err := encodeImagePNG(img)
		if err != nil {
			continue
		}
		r.session.ChannelFileSend(cfg.MemberChannel, fmt.Sprintf("%s_left.png", displayName),
			bytes.NewReader(pngData))
		log.Printf("[reporter] %s left %s", displayName, cfg.ClanName)
	}

	// Update stored members — must succeed or next tick will re-detect the same changes
	if err := SetStoredMembers(r.db, cfg.ClanName, currentIDSlice); err != nil {
		log.Printf("[reporter] update stored members for %s: %v", cfg.ClanName, err)
	}
}

func equalsIgnoreCase(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 32
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 32
		}
		if ca != cb {
			return false
		}
	}
	return true
}
