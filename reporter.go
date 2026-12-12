package main

import (
	"bytes"
	"context"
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
	roster  *Roster
	sheets  *SheetsClient // nil when no service account is configured
	cfg     *Config
	stopCh  chan struct{}

	// lastSheetWrite is when each clan's Roster Sheet was last written.
	// Only the reporter loop touches it.
	lastSheetWrite map[string]time.Time
	// sheetPending marks clans whose roster changed since their Roster
	// Sheet was last written, so a change isn't lost while the Battle is
	// unknown or a write fails.
	sheetPending map[string]bool
	// lastBattle is the Battle each clan was last read from, so a switch
	// is logged once.
	lastBattle map[string]string
}

// sheetRefreshInterval is how often a Roster Sheet is rewritten when
// nobody has joined or left.
const sheetRefreshInterval = 5 * time.Minute

func NewReporter(s *discordgo.Session, db *sql.DB, tracker *Tracker, sheets *SheetsClient, cfg *Config) *Reporter {
	return &Reporter{
		session:        s,
		db:             db,
		tracker:        tracker,
		roster:         NewRoster(db),
		sheets:         sheets,
		cfg:            cfg,
		stopCh:         make(chan struct{}),
		lastSheetWrite: make(map[string]time.Time),
		sheetPending:   make(map[string]bool),
		lastBattle:     make(map[string]string),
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

	// Scores come from the Battle ResolveBattle picks. If it is unknown
	// (fetch failed or no battle running), members keep their last seen Score.
	activeBattle, err := FetchActiveBattle()
	if err != nil {
		log.Printf("[reporter] fetch active battle: %v", err)
		activeBattle = nil
	}

	for _, cfg := range configs {
		// One clan fetch per tick, shared by the roster and the report.
		clan, err := FetchClan(cfg.ClanName)
		if err != nil {
			log.Printf("[reporter] fetch clan %s: %v", cfg.ClanName, err)
		}

		override := BattleOverride(cfg.BattleOverride, r.cfg.BattleOverride)
		battleID, battleStart := ResolveBattle(override, activeBattle, clan, now)
		if battleID != r.lastBattle[cfg.ClanName] {
			log.Printf("[reporter] %s: reading Battle %q (API active %q, /track battle %q, BATTLE_ID %q)",
				cfg.ClanName, battleID, activeBattleName(activeBattle), cfg.BattleOverride, r.cfg.BattleOverride)
			r.lastBattle[cfg.ClanName] = battleID
		}

		// Roster evaluated every tick regardless of pause state or member channel
		if clan != nil {
			changed := r.evaluateRoster(cfg, clan, battleID)
			r.refreshSheet(cfg.ClanName, battleID, battleStart, changed)
		}

		if !cfg.ReportsEnabled {
			continue
		}

		interval := time.Duration(cfg.ReportInterval) * time.Minute
		last, ok := lastReport[cfg.ClanName]
		if ok && now.Sub(last) < interval {
			continue
		}

		if clan != nil && battleID != "" {
			r.generateAndPostReport(cfg, clan, battleID)
		}
		r.checkRankChange(cfg)
		lastReport[cfg.ClanName] = now
	}
}

func (r *Reporter) generateAndPostReport(cfg ClanConfig, clan *ClanData, battleID string) {
	// Get all user IDs (including owner)
	allIDs := make(map[int64]bool)
	for _, id := range clan.AllMemberIDs() {
		allIDs[id] = true
	}
	if battle, ok := clan.Battles[battleID]; ok {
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

	members := buildReportMembers(clan, battleID, pointsGained, names)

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

// evaluateRoster runs the clan through the Roster and, when the clan has a
// member channel, posts a card for each event: joined, left, or one combined
// card for a Cycle. It reports whether anything changed.
func (r *Reporter) evaluateRoster(cfg ClanConfig, clan *ClanData, battleID string) (changed bool) {
	scores, err := r.currentScores(cfg.ClanName, clan, battleID)
	if err != nil {
		log.Printf("[reporter] read roster for %s: %v", cfg.ClanName, err)
		return false
	}

	events, err := r.roster.Evaluate(cfg.ClanName, battleID, scores, time.Now())
	if err != nil {
		log.Printf("[reporter] evaluate roster for %s: %v", cfg.ClanName, err)
		return false
	}

	if cfg.MemberChannel == "" || len(events) == 0 {
		return len(events) > 0
	}

	changedIDs := make([]int64, 0, len(events))
	for _, ev := range events {
		changedIDs = append(changedIDs, ev.UserID)
		if ev.Kind == Cycled {
			changedIDs = append(changedIDs, ev.CycledOut)
		}
	}
	names := CachedResolveDisplayNames(r.db, changedIDs)

	for _, ev := range events {
		if ev.Kind == Cycled {
			r.postCycleCard(cfg, clan, ev, names)
			continue
		}
		r.postMemberChangeCard(cfg, clan, ev.UserID, names[ev.UserID], ev.Kind == Joined)
	}
	return true
}

func (r *Reporter) postCycleCard(cfg ClanConfig, clan *ClanData, ev RosterEvent, names map[int64]string) {
	name := func(id int64) string {
		if n := names[id]; n != "" {
			return n
		}
		return fmt.Sprintf("%d", id)
	}
	outName, inName := name(ev.CycledOut), name(ev.UserID)

	outAvatar, _ := FetchAvatarHeadshot(ev.CycledOut)
	inAvatar, _ := FetchAvatarHeadshot(ev.UserID)

	img, err := GenerateCycleImage(ev.Slot, outName, ev.Score, inName,
		clan.TotalMembers(), clan.MemberCapacity, outAvatar, inAvatar)
	if err != nil {
		log.Printf("[reporter] generate cycle image: %v", err)
		return
	}
	pngData, err := encodeImagePNG(img)
	if err != nil {
		return
	}
	r.session.ChannelFileSend(cfg.MemberChannel, "slot_cycled.png", bytes.NewReader(pngData))
	log.Printf("[reporter] Slot %s cycled in %s: %s out, %s in", ev.Slot, cfg.ClanName, outName, inName)
}

// currentScores pairs every current clan member (owner included) with their
// Score in the active battle; a member who has earned nothing has a Score of 0.
// With no known battle, members keep their last seen Score.
func (r *Reporter) currentScores(clanName string, clan *ClanData, battleID string) ([]MemberScore, error) {
	scores := make(map[int64]int64)
	if battleID == "" {
		known, err := r.roster.Members(clanName)
		if err != nil {
			return nil, err
		}
		for _, m := range known {
			scores[m.UserID] = m.Score
		}
	} else if battle, ok := clan.Battles[battleID]; ok {
		for _, c := range battle.PointContributions {
			scores[c.UserID] = c.Points
		}
	}

	ids := clan.AllMemberIDs()
	members := make([]MemberScore, 0, len(ids))
	for _, id := range ids {
		members = append(members, MemberScore{UserID: id, Score: scores[id]})
	}
	return members, nil
}

func (r *Reporter) postMemberChangeCard(cfg ClanConfig, clan *ClanData, uid int64, displayName string, joined bool) {
	if displayName == "" {
		displayName = fmt.Sprintf("%d", uid)
	}

	avatar, _ := FetchAvatarHeadshot(uid)

	img, err := GenerateMemberChangeImage(
		cfg.ClanName, displayName, "", clan.TotalMembers(), clan.MemberCapacity, avatar, joined,
	)
	if err != nil {
		if joined {
			log.Printf("[reporter] generate join image: %v", err)
		} else {
			log.Printf("[reporter] generate leave image: %v", err)
		}
		return
	}

	verb := "left"
	if joined {
		verb = "joined"
	}

	pngData, err := encodeImagePNG(img)
	if err != nil {
		return
	}
	r.session.ChannelFileSend(cfg.MemberChannel, fmt.Sprintf("%s_%s.png", displayName, verb),
		bytes.NewReader(pngData))
	log.Printf("[reporter] %s %s %s", displayName, verb, cfg.ClanName)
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

// refreshSheet writes the clan's Roster Sheet right after a change, and
// otherwise at most every sheetRefreshInterval. It does nothing without a
// linked sheet, a service account, or a known Battle to name the tab after.
func (r *Reporter) refreshSheet(clan, battleID string, battleStart time.Time, changed bool) {
	if changed {
		r.sheetPending[clan] = true
	}
	if r.sheets == nil || battleID == "" {
		return
	}
	now := time.Now()
	if !r.sheetPending[clan] && now.Sub(r.lastSheetWrite[clan]) < sheetRefreshInterval {
		return
	}
	sheetID, err := r.roster.SheetID(clan)
	if err != nil {
		log.Printf("[reporter] sheet link for %s: %v", clan, err)
		return
	}
	if sheetID == "" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := publishRosterSheet(ctx, r.sheets, r.db, r.roster, clan, sheetID, battleID, battleStart, now); err != nil {
		// Not marked written, so the next tick tries again.
		log.Printf("[reporter] write Roster Sheet for %s: %v", clan, err)
		return
	}
	r.lastSheetWrite[clan] = now
	delete(r.sheetPending, clan)
}
