package main

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

type Bot struct {
	session *discordgo.Session
	cfg     *Config
	tracker *Tracker
	db      *sql.DB
}

func NewBot(s *discordgo.Session, cfg *Config, tracker *Tracker, db *sql.DB) *Bot {
	b := &Bot{session: s, cfg: cfg, tracker: tracker, db: db}
	s.AddHandler(b.onMessage)
	return b
}

func (b *Bot) onMessage(s *discordgo.Session, m *discordgo.MessageCreate) {
	if m.Author.ID == s.State.User.ID || m.Author.Bot {
		return
	}

	content := strings.TrimSpace(m.Content)

	var cmd, args string
	var compact bool

	if strings.HasPrefix(content, "!!") {
		compact = true
		rest := strings.TrimPrefix(content, "!!")
		parts := strings.SplitN(rest, " ", 2)
		cmd = strings.ToLower(parts[0])
		if len(parts) > 1 {
			args = strings.TrimSpace(parts[1])
		}
	} else if strings.HasPrefix(content, "!") {
		compact = false
		rest := strings.TrimPrefix(content, "!")
		parts := strings.SplitN(rest, " ", 2)
		cmd = strings.ToLower(parts[0])
		if len(parts) > 1 {
			args = strings.TrimSpace(parts[1])
		}
	} else {
		return
	}

	switch cmd {
	case "battle":
		b.handleBattle(s, m, args, compact)
	case "movers":
		b.handleMovers(s, m, args, compact)
	case "clans":
		b.handleClans(s, m, args, compact)
	case "us":
		b.handleBattle(s, m, b.cfg.DefaultClan, compact)
	case "league":
		b.handleLeague(s, m, args, compact)
	case "help":
		b.handleHelp(s, m, compact)
	}
}

func (b *Bot) handleBattle(s *discordgo.Session, m *discordgo.MessageCreate, clanName string, compact bool) {
	if clanName == "" {
		clanName = b.cfg.DefaultClan
	}

	clan, err := FetchClan(clanName)
	if err != nil {
		s.ChannelMessageSend(m.ChannelID, fmt.Sprintf("Error fetching clan `%s`: %v", clanName, err))
		return
	}

	rows, err := b.buildMemberRows(clan, clanName)
	if err != nil {
		s.ChannelMessageSend(m.ChannelID, fmt.Sprintf("Error resolving names: %v", err))
		return
	}

	messages := FormatBattleTable(rows, compact)
	for _, msg := range messages {
		s.ChannelMessageSend(m.ChannelID, msg)
	}
}

func (b *Bot) handleMovers(s *discordgo.Session, m *discordgo.MessageCreate, clanName string, compact bool) {
	if clanName == "" {
		clanName = b.cfg.DefaultClan
	}

	clan, err := FetchClan(clanName)
	if err != nil {
		s.ChannelMessageSend(m.ChannelID, fmt.Sprintf("Error fetching clan `%s`: %v", clanName, err))
		return
	}

	rows, err := b.buildMemberRows(clan, clanName)
	if err != nil {
		s.ChannelMessageSend(m.ChannelID, fmt.Sprintf("Error resolving names: %v", err))
		return
	}

	messages := FormatMoversTable(rows, compact)
	for _, msg := range messages {
		s.ChannelMessageSend(m.ChannelID, msg)
	}
}

func (b *Bot) handleClans(s *discordgo.Session, m *discordgo.MessageCreate, args string, compact bool) {
	startRank := 1
	count := 10

	if args != "" {
		if strings.Contains(args, "-") {
			parts := strings.SplitN(args, "-", 2)
			start, _ := strconv.Atoi(parts[0])
			end, _ := strconv.Atoi(parts[1])
			if start > 0 && end >= start {
				startRank = start
				count = end - start + 1
			}
		} else {
			n, _ := strconv.Atoi(args)
			if n > 0 {
				count = n
			}
		}
	}

	// The API uses page/pageSize. We fetch a page that covers our startRank,
	// using pageSize=count and calculating the correct page offset.
	pageSize := count
	page := ((startRank - 1) / pageSize) + 1

	clans, err := FetchClans(page, pageSize)
	if err != nil {
		s.ChannelMessageSend(m.ChannelID, fmt.Sprintf("Error fetching clans: %v", err))
		return
	}

	// Trim if we got more than needed (shouldn't happen but be safe)
	offset := (startRank - 1) % pageSize
	if offset > 0 && offset < len(clans) {
		clans = clans[offset:]
	}
	if len(clans) > count {
		clans = clans[:count]
	}

	messages := FormatClansTable(clans, startRank, compact)
	for _, msg := range messages {
		s.ChannelMessageSend(m.ChannelID, msg)
	}
}

func (b *Bot) handleHelp(s *discordgo.Session, m *discordgo.MessageCreate, compact bool) {
	s.ChannelMessageSend(m.ChannelID, FormatHelp(compact, b.cfg.DefaultClan))
}

func (b *Bot) buildMemberRows(clan *ClanData, clanName string) ([]MemberRow, error) {
	contribMap := make(map[int64]int64)

	// Find the active battle's contributions
	activeBattle, err := FetchActiveBattle()
	if err != nil {
		activeBattle = nil
	}
	clanOverride, err := GetBattleOverride(b.db, strings.ToLower(clanName))
	if err != nil {
		clanOverride = ""
	}
	battleID, _ := ResolveBattle(BattleOverride(clanOverride, b.cfg.BattleOverride), activeBattle, clan, time.Now())
	if battleID != "" {
		if battle, ok := clan.Battles[battleID]; ok {
			for _, c := range battle.PointContributions {
				contribMap[c.UserID] = c.Points
			}
		}
	}

	allIDs := make(map[int64]bool)
	for _, id := range clan.AllMemberIDs() {
		allIDs[id] = true
	}
	for id := range contribMap {
		allIDs[id] = true
	}

	idSlice := make([]int64, 0, len(allIDs))
	for id := range allIDs {
		idSlice = append(idSlice, id)
	}

	names := CachedResolveDisplayNames(b.db, idSlice)

	ppmData := b.tracker.GetPPM(clanName)

	var rows []MemberRow
	for id := range allIDs {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("%d", id)
		}
		rows = append(rows, MemberRow{
			UserID:      id,
			DisplayName: name,
			Points:      contribMap[id],
			PPM:         ppmData[id],
		})
	}

	return rows, nil
}
