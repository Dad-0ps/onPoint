package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func RegisterSlashCommands(s *discordgo.Session, db *sql.DB) {
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}
		data := i.ApplicationCommandData()
		if data.Name != "track" {
			return
		}
		if len(data.Options) == 0 {
			respond(s, i, "Usage: /track add|remove|list")
			return
		}

		sub := data.Options[0]
		switch sub.Name {
		case "add":
			handleTrackAdd(s, i, sub, db)
		case "remove":
			handleTrackRemove(s, i, sub, db)
		case "list":
			handleTrackList(s, i, db)
		case "pause":
			handleTrackPauseResume(s, i, sub, db, false)
		case "resume":
			handleTrackPauseResume(s, i, sub, db, true)
		case "battle":
			handleTrackBattle(s, i, sub, db)
		}
	})

	s.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		cmd := &discordgo.ApplicationCommand{
			Name:        "track",
			Description: "Manage clan tracking for reports and rank alerts",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "add",
					Description: "Add a clan to track",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandOption{
						{
							Name:        "clan",
							Description: "Clan name (e.g. 0fcl)",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    true,
						},
						{
							Name:        "report_channel",
							Description: "Channel for periodic report images",
							Type:        discordgo.ApplicationCommandOptionChannel,
							Required:    true,
						},
						{
							Name:        "rank_channel",
							Description: "Channel for rank change alerts",
							Type:        discordgo.ApplicationCommandOptionChannel,
							Required:    true,
						},
						{
							Name:        "member_channel",
							Description: "Channel for member join/leave notifications",
							Type:        discordgo.ApplicationCommandOptionChannel,
							Required:    false,
						},
						{
							Name:        "interval",
							Description: "Report interval in minutes (default 30)",
							Type:        discordgo.ApplicationCommandOptionInteger,
							Required:    false,
						},
					},
				},
				{
					Name:        "remove",
					Description: "Stop tracking a clan",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandOption{
						{
							Name:        "clan",
							Description: "Clan name to stop tracking",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    true,
						},
					},
				},
				{
					Name:        "list",
					Description: "List all tracked clans",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
				},
				{
					Name:        "pause",
					Description: "Pause battle reports for a clan (member tracking continues)",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandOption{
						{
							Name:        "clan",
							Description: "Clan name to pause reports for",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    true,
						},
					},
				},
				{
					Name:        "resume",
					Description: "Resume battle reports for a clan",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandOption{
						{
							Name:        "clan",
							Description: "Clan name to resume reports for",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    true,
						},
					},
				},
				{
					Name:        "battle",
					Description: "Set the Battle a clan is read from, or leave battle out to follow the API again",
					Type:        discordgo.ApplicationCommandOptionSubCommand,
					Options: []*discordgo.ApplicationCommandOption{
						{
							Name:        "clan",
							Description: "Clan name (e.g. 0fcl)",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    true,
						},
						{
							Name:        "battle",
							Description: "Battle ID (e.g. ChristmasRngBattle2026); leave out to clear",
							Type:        discordgo.ApplicationCommandOptionString,
							Required:    false,
						},
					},
				},
			},
		}

		// Delete any existing /track command to force Discord to pick up changes
		existing, _ := s.ApplicationCommands(s.State.User.ID, "")
		for _, c := range existing {
			if c.Name == "track" {
				s.ApplicationCommandDelete(s.State.User.ID, "", c.ID)
				log.Printf("[slash] deleted old /track command")
			}
		}

		_, err := s.ApplicationCommandCreate(s.State.User.ID, "", cmd)
		if err != nil {
			log.Printf("[slash] register /track: %v", err)
		} else {
			log.Printf("[slash] registered /track command")
		}

		// Register /yesmommy command
		reconcileCmd := &discordgo.ApplicationCommand{
			Name:        "yesmommy",
			Description: "Force-refresh clan data from the API and sync stored member list",
			Options: []*discordgo.ApplicationCommandOption{
				{
					Name:        "clan",
					Description: "Clan name to reconcile (e.g. 0fcl)",
					Type:        discordgo.ApplicationCommandOptionString,
					Required:    true,
				},
			},
		}

		for _, c := range existing {
			if c.Name == "yesmommy" || c.Name == "reconcile" {
				s.ApplicationCommandDelete(s.State.User.ID, "", c.ID)
				log.Printf("[slash] deleted old /%s command", c.Name)
			}
		}

		_, err = s.ApplicationCommandCreate(s.State.User.ID, "", reconcileCmd)
		if err != nil {
			log.Printf("[slash] register /yesmommy: %v", err)
		} else {
			log.Printf("[slash] registered /yesmommy command")
		}

		// Register /fafo command
		fafoCmd := &discordgo.ApplicationCommand{
			Name:        "fafo",
			Description: "Find out what happens when you've been naughty",
		}

		for _, c := range existing {
			if c.Name == "fafo" {
				s.ApplicationCommandDelete(s.State.User.ID, "", c.ID)
				log.Printf("[slash] deleted old /fafo command")
			}
		}

		_, err = s.ApplicationCommandCreate(s.State.User.ID, "", fafoCmd)
		if err != nil {
			log.Printf("[slash] register /fafo: %v", err)
		} else {
			log.Printf("[slash] registered /fafo command")
		}
	})

	// Handler for /yesmommy
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}
		data := i.ApplicationCommandData()
		if data.Name != "yesmommy" {
			return
		}
		handleReconcile(s, i, db)
	})

	// Handler for /fafo
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}
		data := i.ApplicationCommandData()
		if data.Name != "fafo" {
			return
		}
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		})

		// Download the gif and send as attachment so Discord auto-plays it
		resp, err := http.Get("https://static.klipy.com/ii/4e7bea9f7a3371424e6c16ebc93252fe/9f/52/HoquvKcDZSOps.mp4")
		if err != nil {
			s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
				Content: "Oh you've been _NAUGHTY_",
			})
			return
		}
		defer resp.Body.Close()

		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: "Oh you've been _NAUGHTY_",
			Files: []*discordgo.File{
				{
					Name:   "naughty.mp4",
					Reader: resp.Body,
				},
			},
		})
	})
}

func handleTrackAdd(s *discordgo.Session, i *discordgo.InteractionCreate, sub *discordgo.ApplicationCommandInteractionDataOption, db *sql.DB) {
	opts := sub.Options
	clan := ""
	reportCh := ""
	rankCh := ""
	memberCh := ""
	interval := 30

	for _, o := range opts {
		switch o.Name {
		case "clan":
			clan = o.StringValue()
		case "report_channel":
			ch := o.ChannelValue(s)
			if ch != nil {
				reportCh = ch.ID
			}
		case "rank_channel":
			ch := o.ChannelValue(s)
			if ch != nil {
				rankCh = ch.ID
			}
		case "member_channel":
			ch := o.ChannelValue(s)
			if ch != nil {
				memberCh = ch.ID
			}
		case "interval":
			interval = int(o.IntValue())
			if interval < 5 {
				interval = 5
			}
		}
	}

	if clan == "" || reportCh == "" || rankCh == "" {
		respond(s, i, "All fields (clan, report_channel, rank_channel) are required.")
		return
	}

	err := UpsertClanConfig(db, ClanConfig{
		ClanName:       strings.ToLower(clan),
		ReportChannel:  reportCh,
		RankChannel:    rankCh,
		MemberChannel:  memberCh,
		ReportInterval: interval,
		ReportsEnabled: true,
	})
	if err != nil {
		respond(s, i, fmt.Sprintf("Error saving config: %v", err))
		return
	}

	msg := fmt.Sprintf("Now tracking **%s** — reports every %d min to <#%s>, rank alerts to <#%s>",
		clan, interval, reportCh, rankCh)
	if memberCh != "" {
		msg += fmt.Sprintf(", member join/leave to <#%s>", memberCh)
	}
	respond(s, i, msg)
}

func handleTrackRemove(s *discordgo.Session, i *discordgo.InteractionCreate, sub *discordgo.ApplicationCommandInteractionDataOption, db *sql.DB) {
	clan := ""
	for _, o := range sub.Options {
		if o.Name == "clan" {
			clan = o.StringValue()
		}
	}

	if clan == "" {
		respond(s, i, "Clan name is required.")
		return
	}

	err := DeleteClanConfig(db, strings.ToLower(clan))
	if err != nil {
		respond(s, i, fmt.Sprintf("Error removing config: %v", err))
		return
	}

	respond(s, i, fmt.Sprintf("Stopped tracking **%s**.", clan))
}

func handleTrackList(s *discordgo.Session, i *discordgo.InteractionCreate, db *sql.DB) {
	configs, err := GetClanConfigs(db)
	if err != nil {
		respond(s, i, fmt.Sprintf("Error: %v", err))
		return
	}

	if len(configs) == 0 {
		respond(s, i, "No clans are being tracked. Use `/track add` to start.")
		return
	}

	var lines []string
	for _, c := range configs {
		status := "active"
		if !c.ReportsEnabled {
			status = "PAUSED"
		}
		line := fmt.Sprintf("**%s** [%s] — reports every %d min to <#%s>, rank alerts to <#%s>",
			c.ClanName, status, c.ReportInterval, c.ReportChannel, c.RankChannel)
		if c.BattleOverride != "" {
			line += fmt.Sprintf(", Battle set to `%s`", c.BattleOverride)
		}
		if c.MemberChannel != "" {
			line += fmt.Sprintf(", member alerts to <#%s>", c.MemberChannel)
		}
		lines = append(lines, line)
	}

	respond(s, i, strings.Join(lines, "\n"))
}

func handleTrackPauseResume(s *discordgo.Session, i *discordgo.InteractionCreate, sub *discordgo.ApplicationCommandInteractionDataOption, db *sql.DB, enable bool) {
	clan := ""
	for _, o := range sub.Options {
		if o.Name == "clan" {
			clan = o.StringValue()
		}
	}
	if clan == "" {
		respond(s, i, "Clan name is required.")
		return
	}

	err := SetReportsEnabled(db, strings.ToLower(clan), enable)
	if err != nil {
		respond(s, i, fmt.Sprintf("Error: %v", err))
		return
	}

	if enable {
		respond(s, i, fmt.Sprintf("Resumed battle reports for **%s**.", clan))
	} else {
		respond(s, i, fmt.Sprintf("Paused battle reports for **%s**. Member tracking continues.", clan))
	}
}

// handleTrackBattle sets or clears a clan's Battle override. Manage Server
// only, like /slot: it changes what every report and sheet shows.
func handleTrackBattle(s *discordgo.Session, i *discordgo.InteractionCreate, sub *discordgo.ApplicationCommandInteractionDataOption, db *sql.DB) {
	if i.Member == nil || i.Member.Permissions&discordgo.PermissionManageGuild == 0 {
		respond(s, i, "You need Manage Server to change the Battle.")
		return
	}
	clan, battleID := "", ""
	for _, o := range sub.Options {
		switch o.Name {
		case "clan":
			clan = strings.ToLower(strings.TrimSpace(o.StringValue()))
		case "battle":
			battleID = strings.TrimSpace(o.StringValue())
		}
	}
	if clan == "" {
		respond(s, i, "Clan name is required.")
		return
	}

	// The API calls below can take longer than Discord's 3 seconds.
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})
	followup := func(msg string) {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{Content: msg})
	}

	if err := SetBattleOverride(db, clan, battleID); err != nil {
		followup(fmt.Sprintf("Error: %v", err))
		return
	}

	clanData, _ := FetchClan(clan)
	active, err := FetchActiveBattle()
	if err != nil {
		active = nil
	}
	followup(trackBattleReply(clan, battleID, clanData, active, time.Now()))
}

// trackBattleReply says what /track battle changed and which Battle the
// clan is read from now.
func trackBattleReply(clan, battleID string, clanData *ClanData, active *ActiveBattleData, now time.Time) string {
	if battleID == "" {
		resolved, _ := ResolveBattle("", active, clanData, now)
		if resolved == "" {
			return fmt.Sprintf("Cleared the Battle override for **%s**. The API has no active Battle right now.", clan)
		}
		return fmt.Sprintf("Cleared the Battle override for **%s**. Following the API again: reading **%s**.", clan, resolved)
	}
	msg := fmt.Sprintf("**%s** now reads **%s** until you run `/track battle %s` with no battle.", clan, battleID, clan)
	if clanData != nil {
		if _, ok := clanData.Battles[battleID]; !ok {
			msg += fmt.Sprintf("\n⚠️ %s has no Scores in a Battle named `%s` yet. Check the spelling", clan, battleID)
			if n := len(clanData.BattleOrder); n > 0 {
				msg += fmt.Sprintf("; its newest Battle is `%s`", clanData.BattleOrder[n-1])
			}
			msg += "."
		}
	}
	return msg
}

func handleReconcile(s *discordgo.Session, i *discordgo.InteractionCreate, db *sql.DB) {
	data := i.ApplicationCommandData()
	clan := ""
	for _, o := range data.Options {
		if o.Name == "clan" {
			clan = o.StringValue()
		}
	}
	if clan == "" {
		respond(s, i, "Clan name is required.")
		return
	}
	clan = strings.ToLower(clan)

	// Defer response since API calls take a moment
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	// Fetch fresh clan data from API
	clanData, err := FetchClan(clan)
	if err != nil {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: fmt.Sprintf("Error fetching clan **%s** from API: %v", clan, err),
		})
		return
	}

	// Get current API member IDs (including owner)
	apiIDSlice := clanData.AllMemberIDs()
	apiIDs := make(map[int64]bool, len(apiIDSlice))
	for _, id := range apiIDSlice {
		apiIDs[id] = true
	}

	// Get stored member IDs
	storedIDs, err := GetStoredMembers(db, clan)
	if err != nil {
		storedIDs = make(map[int64]bool)
	}

	// Find differences
	var newMembers, missingMembers []int64
	for id := range apiIDs {
		if !storedIDs[id] {
			newMembers = append(newMembers, id)
		}
	}
	for id := range storedIDs {
		if !apiIDs[id] {
			missingMembers = append(missingMembers, id)
		}
	}

	// Resolve names for all current members (for the full roster)
	names := CachedResolveDisplayNames(db, apiIDSlice)

	// Update stored members to match API
	SetStoredMembers(db, clan, apiIDSlice)

	// Build response
	msg := fmt.Sprintf("**Reconcile: %s**\n", strings.ToUpper(clan))
	msg += fmt.Sprintf("API reports: **%d/%d** members\n", clanData.TotalMembers(), clanData.MemberCapacity)
	msg += fmt.Sprintf("Previously stored: **%d** members\n\n", len(storedIDs))

	if len(newMembers) == 0 && len(missingMembers) == 0 {
		msg += "No differences found — stored list matches the API.\n"
	} else {
		if len(newMembers) > 0 {
			msg += fmt.Sprintf("**Added** (%d):\n", len(newMembers))
			for _, id := range newMembers {
				name := names[id]
				if name == "" {
					name = fmt.Sprintf("%d", id)
				}
				msg += fmt.Sprintf("  + %s\n", name)
			}
		}
		if len(missingMembers) > 0 {
			msg += fmt.Sprintf("**Removed** (%d):\n", len(missingMembers))
			for _, id := range missingMembers {
				name := names[id]
				if name == "" {
					name = fmt.Sprintf("%d", id)
				}
				msg += fmt.Sprintf("  - %s\n", name)
			}
		}
		msg += "\nStored member list updated to match API.\n"
	}

	s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
		Content: msg,
	})

	// Post full member roster, split into chunks to stay under Discord's 2000-char limit
	roster := fmt.Sprintf("**Current Members (%d):**\n", len(apiIDSlice))
	for idx, id := range apiIDSlice {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("%d", id)
		}
		line := fmt.Sprintf("%d. %s\n", idx+1, name)
		if len(roster)+len(line) > 1900 {
			s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
				Content: roster,
			})
			roster = ""
		}
		roster += line
	}
	if roster != "" {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: roster,
		})
	}
}

func respond(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
		},
	})
}
