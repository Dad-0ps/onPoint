package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// RegisterSlotCommands adds the /slot command group, which officers use to
// register Slot Partners and view the clan's roster. It defaults to members
// with Manage Server; admins can grant an officer role through
// Server Settings → Integrations.
// sheetsClient may be nil when no Google service account is configured.
func RegisterSlotCommands(s *discordgo.Session, db *sql.DB, sheetsClient *SheetsClient) {
	roster := NewRoster(db)

	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand {
			return
		}
		data := i.ApplicationCommandData()
		if data.Name != "slot" || len(data.Options) == 0 {
			return
		}
		// Roblox lookups can outlast Discord's 3-second window, so defer.
		// Every /slot reply is visible only to the officer who ran it.
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
		})
		replyEphemeral(s, i, runSlotCommand(db, roster, sheetsClient, data.Options[0]))
	})

	s.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		if _, err := s.ApplicationCommandCreate(s.State.User.ID, "", slotCommand()); err != nil {
			log.Printf("[slash] register /slot: %v", err)
			return
		}
		log.Printf("[slash] registered /slot command")
	})
}

// runSlotCommand carries out one /slot subcommand and returns the reply lines.
func runSlotCommand(db *sql.DB, roster *Roster, sheetsClient *SheetsClient, sub *discordgo.ApplicationCommandInteractionDataOption) []string {
	opts := slotOptions(sub)
	clan := strings.ToLower(strings.TrimSpace(opts["clan"]))
	tracked, err := isTrackedClan(db, clan)
	if err != nil {
		return []string{fmt.Sprintf("Error: %v", err)}
	}
	if !tracked {
		return []string{fmt.Sprintf("**%s** isn't tracked. Use `/track add` first.", clan)}
	}

	switch sub.Name {
	case "add":
		return []string{slotAdd(roster, clan, opts)}
	case "partner-add":
		return []string{slotPartnerAdd(roster, clan, opts)}
	case "partner-remove":
		return []string{slotPartnerRemove(roster, clan, opts)}
	case "rename":
		return []string{slotRename(roster, clan, opts)}
	case "remove":
		return []string{slotRemove(roster, clan, opts)}
	case "candidates":
		return []string{slotCandidates(roster, clan, opts)}
	case "sheet":
		return []string{slotSheet(db, roster, sheetsClient, clan, opts)}
	case "list":
		return slotList(db, roster, clan)
	}
	return []string{"Unknown /slot command."}
}

func slotCommand() *discordgo.ApplicationCommand {
	manageServer := int64(discordgo.PermissionManageGuild)
	minCandidates := 1.0
	clan := &discordgo.ApplicationCommandOption{
		Name: "clan", Description: "Clan name (e.g. 0fcl)",
		Type: discordgo.ApplicationCommandOptionString, Required: true,
	}
	label := func(desc string) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{
			Name: "label", Description: desc,
			Type: discordgo.ApplicationCommandOptionString, Required: true,
		}
	}
	username := &discordgo.ApplicationCommandOption{
		Name: "username", Description: "Roblox username",
		Type: discordgo.ApplicationCommandOptionString, Required: true,
	}
	sub := func(name, desc string, opts ...*discordgo.ApplicationCommandOption) *discordgo.ApplicationCommandOption {
		return &discordgo.ApplicationCommandOption{
			Name: name, Description: desc,
			Type: discordgo.ApplicationCommandOptionSubCommand, Options: opts,
		}
	}

	return &discordgo.ApplicationCommand{
		Name:                     "slot",
		Description:              "Manage Slots and Slot Partners for clan rotation",
		DefaultMemberPermissions: &manageServer,
		Contexts:                 &[]discordgo.InteractionContextType{discordgo.InteractionContextGuild},
		Options: []*discordgo.ApplicationCommandOption{
			sub("add", "Register a Slot with its partners", clan, label("Label for the Slot"),
				&discordgo.ApplicationCommandOption{
					Name: "usernames", Description: "Roblox usernames of the partners, separated by spaces or commas",
					Type: discordgo.ApplicationCommandOptionString, Required: true,
				}),
			sub("partner-add", "Add a partner to a Slot", clan, label("Label of the Slot"), username),
			sub("partner-remove", "Remove a player from their Slot", clan, username),
			sub("rename", "Rename a Slot", clan, label("Current label of the Slot"),
				&discordgo.ApplicationCommandOption{
					Name: "new_label", Description: "New label for the Slot",
					Type: discordgo.ApplicationCommandOptionString, Required: true,
				}),
			sub("remove", "Remove a Slot and all its registrations", clan, label("Label of the Slot")),
			sub("candidates", "Set how many of the lowest-Score Holders are Cycle Candidates (default 10)", clan,
				&discordgo.ApplicationCommandOption{
					Name: "n", Description: "Number of Cycle Candidates",
					Type: discordgo.ApplicationCommandOptionInteger, Required: true,
					MinValue: &minCandidates, MaxValue: maxCandidateCount,
				}),
			sub("sheet", "Link a Google Sheet that OnPoint keeps current with the roster", clan,
				&discordgo.ApplicationCommandOption{
					Name: "url", Description: "Link to the Google Sheet, shared with OnPoint's service account as an Editor",
					Type: discordgo.ApplicationCommandOptionString, Required: true,
				}),
			sub("list", "Show every Slot with its Holder, Score and Cycle Candidates (only you see it)", clan),
		},
	}
}

func slotOptions(sub *discordgo.ApplicationCommandInteractionDataOption) map[string]string {
	opts := make(map[string]string, len(sub.Options))
	for _, o := range sub.Options {
		if o.Type == discordgo.ApplicationCommandOptionInteger {
			opts[o.Name] = strconv.FormatInt(o.IntValue(), 10)
			continue
		}
		opts[o.Name] = o.StringValue()
	}
	return opts
}

func isTrackedClan(db *sql.DB, clan string) (bool, error) {
	configs, err := GetClanConfigs(db)
	if err != nil {
		return false, err
	}
	for _, c := range configs {
		if c.ClanName == clan {
			return true, nil
		}
	}
	return false, nil
}

// resolvePlayers turns Roblox usernames into user IDs, naming any that don't exist.
func resolvePlayers(usernames []string) ([]int64, error) {
	found, err := ResolveUsernames(usernames)
	if err != nil {
		return nil, fmt.Errorf("couldn't look up usernames on Roblox: %w", err)
	}
	ids := make([]int64, 0, len(usernames))
	var unknown []string
	for _, u := range usernames {
		id, ok := found[strings.ToLower(u)]
		if !ok {
			unknown = append(unknown, u)
			continue
		}
		ids = append(ids, id)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("no Roblox user named %s", strings.Join(unknown, ", "))
	}
	return ids, nil
}

func splitUsernames(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// describeSlotError turns a Roster refusal into a message for officers,
// using usernames for the player IDs it may mention.
func describeSlotError(err error, clan, label string, names map[int64]string) string {
	var taken *AlreadyInSlotError
	switch {
	case errors.As(err, &taken):
		name := names[taken.UserID]
		if name == "" {
			name = fmt.Sprintf("%d", taken.UserID)
		}
		return fmt.Sprintf("**%s** is already a partner in Slot **%s**. Remove them from it first.", name, taken.Label)
	case errors.Is(err, ErrSlotNotFound):
		return fmt.Sprintf("There's no Slot **%s** in **%s**.", label, clan)
	case errors.Is(err, ErrLabelTaken):
		return fmt.Sprintf("**%s** already has a Slot labelled **%s**.", clan, label)
	case errors.Is(err, ErrNotAPartner):
		return "That player isn't registered to any Slot in this clan."
	default:
		return fmt.Sprintf("Error: %v", err)
	}
}

func idNames(usernames []string, ids []int64) map[int64]string {
	names := make(map[int64]string, len(ids))
	for i, id := range ids {
		names[id] = usernames[i]
	}
	return names
}

func slotAdd(roster *Roster, clan string, opts map[string]string) string {
	label := strings.TrimSpace(opts["label"])
	usernames := splitUsernames(opts["usernames"])
	if label == "" || len(usernames) == 0 {
		return "A label and at least one username are required."
	}
	ids, err := resolvePlayers(usernames)
	if err != nil {
		return err.Error()
	}
	if err := roster.CreateSlot(clan, label, ids); err != nil {
		return describeSlotError(err, clan, label, idNames(usernames, ids))
	}
	return fmt.Sprintf("Registered Slot **%s** in **%s** with partners: %s", label, clan, strings.Join(usernames, ", "))
}

func slotPartnerAdd(roster *Roster, clan string, opts map[string]string) string {
	label := strings.TrimSpace(opts["label"])
	username := strings.TrimSpace(opts["username"])
	ids, err := resolvePlayers([]string{username})
	if err != nil {
		return err.Error()
	}
	if err := roster.AddPartner(clan, label, ids[0]); err != nil {
		return describeSlotError(err, clan, label, idNames([]string{username}, ids))
	}
	return fmt.Sprintf("Added **%s** to Slot **%s** in **%s**.", username, label, clan)
}

func slotPartnerRemove(roster *Roster, clan string, opts map[string]string) string {
	username := strings.TrimSpace(opts["username"])
	ids, err := resolvePlayers([]string{username})
	if err != nil {
		return err.Error()
	}
	if err := roster.RemovePartner(clan, ids[0]); err != nil {
		return describeSlotError(err, clan, "", nil)
	}
	return fmt.Sprintf("Removed **%s** from their Slot in **%s**.", username, clan)
}

func slotRename(roster *Roster, clan string, opts map[string]string) string {
	label := strings.TrimSpace(opts["label"])
	newLabel := strings.TrimSpace(opts["new_label"])
	if newLabel == "" {
		return "The new label can't be empty."
	}
	if err := roster.RenameSlot(clan, label, newLabel); err != nil {
		shown := label
		if errors.Is(err, ErrLabelTaken) {
			shown = newLabel
		}
		return describeSlotError(err, clan, shown, nil)
	}
	return fmt.Sprintf("Renamed Slot **%s** to **%s** in **%s**.", label, newLabel, clan)
}

func slotRemove(roster *Roster, clan string, opts map[string]string) string {
	label := strings.TrimSpace(opts["label"])
	if err := roster.RemoveSlot(clan, label); err != nil {
		return describeSlotError(err, clan, label, nil)
	}
	return fmt.Sprintf("Removed Slot **%s** from **%s**.", label, clan)
}

func slotCandidates(roster *Roster, clan string, opts map[string]string) string {
	n, err := strconv.Atoi(opts["n"])
	if err == nil {
		err = roster.SetCandidateCount(clan, n)
	}
	if err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return fmt.Sprintf("**%s** now flags its lowest **%d** Holders as Cycle Candidates from day 3 of each Battle.", clan, n)
}

// slotSheet links the clan's Roster Sheet. It writes the current Battle's
// tab first, so a sheet OnPoint can't edit is refused rather than linked.
func slotSheet(db *sql.DB, roster *Roster, sheetsClient *SheetsClient, clan string, opts map[string]string) string {
	if sheetsClient == nil {
		return "Roster Sheets aren't set up on this bot: it has no Google service account (`GOOGLE_SERVICE_ACCOUNT_JSON`)."
	}
	sheetID, err := ParseSheetID(opts["url"])
	if err != nil {
		return "That isn't a Google Sheets link. Paste the sheet's URL from your browser."
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	now := time.Now()
	battle, err := FetchActiveBattle()
	if err != nil {
		log.Printf("[slash] /slot sheet: fetch active battle: %v", err)
	}
	if battle != nil && battle.ConfigName != "" {
		err = publishRosterSheet(ctx, sheetsClient, db, roster, clan, sheetID, battle.ConfigName, BattleStart(battle, now), now)
	} else {
		err = sheetsClient.CheckAccess(ctx, sheetID)
	}
	switch {
	case errors.Is(err, ErrSheetNotShared):
		return fmt.Sprintf("OnPoint can't edit that sheet. Share it with **%s** as an **Editor**, then run this again.", sheetsClient.Email)
	case errors.Is(err, ErrSheetNotFound):
		return "No Google Sheet found at that link. Check the URL and that the sheet hasn't been deleted."
	case errors.Is(err, ErrSheetsAPIOff):
		return "The bot's Google Cloud project doesn't have the Google Sheets API enabled. Ask the bot owner to enable it."
	case errors.Is(err, ErrSheetRateLimited):
		return "Google Sheets is busy right now. Try again in a minute."
	case err != nil:
		return fmt.Sprintf("Couldn't write to that sheet: %v", err)
	}

	if err := roster.LinkSheet(clan, sheetID); err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	msg := fmt.Sprintf("Linked the Roster Sheet for **%s**: %s", clan, SheetURL(sheetID))
	if battle != nil && battle.ConfigName != "" {
		msg += fmt.Sprintf("\nThe **%s** tab is filled in and updates after every join, leave or Cycle, and every %d minutes.",
			SheetTabName(battle.ConfigName), int(sheetRefreshInterval.Minutes()))
	} else {
		msg += "\nNo Battle is running, so it will fill in when the next one starts."
	}
	return msg
}

func slotList(db *sql.DB, roster *Roster, clan string) []string {
	now := time.Now()
	battle, err := FetchActiveBattle()
	if err != nil {
		log.Printf("[slash] /slot list: fetch active battle: %v", err)
	}
	start := BattleStart(battle, now)

	slots, err := roster.View(clan, now, start)
	if err != nil {
		return []string{fmt.Sprintf("Error: %v", err)}
	}
	n, err := roster.CandidateCount(clan)
	if err != nil {
		return []string{fmt.Sprintf("Error: %v", err)}
	}
	if len(slots) == 0 {
		return []string{fmt.Sprintf("No members seen in **%s** yet. The roster fills in within a minute of tracking.", clan)}
	}

	var ids []int64
	for _, slot := range slots {
		ids = append(ids, slot.Partners...)
		for _, h := range slot.Holders {
			ids = append(ids, h.UserID)
		}
	}
	names := CachedResolveDisplayNames(db, ids)
	name := func(id int64) string {
		if n := names[id]; n != "" {
			return n
		}
		return fmt.Sprintf("%d", id)
	}

	holderText := func(h RosterHolder) string {
		text := fmt.Sprintf("%s (%s, held %s)", name(h.UserID), formatNumber(h.Score), formatTimeHeld(h.TimeHeld))
		if h.Candidate {
			text = "⚠️ " + text
		}
		return text
	}

	lines := []string{fmt.Sprintf("**Roster: %s** (%d Slots)", clan, len(slots))}
	if sheetID, err := roster.SheetID(clan); err == nil && sheetID != "" {
		lines = append(lines, "📄 Roster Sheet: "+SheetURL(sheetID))
	}
	lines = append(lines, candidateSummary(slots, n, now, start, holderText)...)
	lines = append(lines, "")
	for _, slot := range slots {
		holders := make([]string, 0, len(slot.Holders))
		for _, h := range slot.Holders {
			holders = append(holders, holderText(h))
		}
		if slot.Label == "" {
			lines = append(lines, "• "+strings.Join(holders, ", "))
			continue
		}
		holder := strings.Join(holders, ", ")
		switch {
		case slot.Vacant():
			holder = "🟥 **Vacant**"
		case slot.Overlapping():
			holder = "🟨 **Overlapping**: " + holder
		}
		partners := make([]string, 0, len(slot.Partners))
		for _, id := range slot.Partners {
			partners = append(partners, name(id))
		}
		lines = append(lines, fmt.Sprintf("• **%s**: %s — partners: %s", slot.Label, holder, strings.Join(partners, ", ")))
	}

	return lines
}

// chunkLines joins lines into messages no longer than limit characters.
func chunkLines(lines []string, limit int) []string {
	var chunks []string
	current := ""
	for _, line := range lines {
		if current != "" && len(current)+1+len(line) > limit {
			chunks = append(chunks, current)
			current = ""
		}
		if current != "" {
			current += "\n"
		}
		current += line
	}
	return append(chunks, current)
}

// replyEphemeral fills in a deferred ephemeral response, splitting the lines
// into follow-up messages to stay under Discord's 2000-character limit.
func replyEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, lines []string) {
	chunks := chunkLines(lines, 1900)
	if _, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &chunks[0]}); err != nil {
		log.Printf("[slash] /slot reply: %v", err)
		return
	}
	for _, c := range chunks[1:] {
		s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: c,
			Flags:   discordgo.MessageFlagsEphemeral,
		})
	}
}

// formatTimeHeld shows Time Held as days and hours, or hours and minutes.
func formatTimeHeld(d time.Duration) string {
	d = d.Round(time.Minute)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
}

// candidateSummary lists the clan's Cycle Candidates, lowest Score first, or
// says when they will appear.
func candidateSummary(slots []RosterSlot, n int, now, battleStart time.Time, holderText func(RosterHolder) string) []string {
	if from := CandidatesStart(battleStart); now.Before(from) {
		return []string{fmt.Sprintf("Cycle Candidates (lowest %d) appear <t:%d:R>.", n, from.Unix())}
	}
	var flagged []RosterHolder
	for _, slot := range slots {
		for _, h := range slot.Holders {
			if h.Candidate {
				flagged = append(flagged, h)
			}
		}
	}
	sort.Slice(flagged, func(i, j int) bool {
		return flagged[i].Score < flagged[j].Score || (flagged[i].Score == flagged[j].Score && flagged[i].UserID < flagged[j].UserID)
	})
	lines := []string{fmt.Sprintf("**Cycle Candidates** (lowest %d):", n)}
	for _, h := range flagged {
		lines = append(lines, "  "+holderText(h))
	}
	return lines
}
