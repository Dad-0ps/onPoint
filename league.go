package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// League data comes from the 0FCL War Room site (not the PS99 API).
const warRoomBase = "https://zerofcl-war-room.onrender.com/league/api"

// Render free-tier instances can take a while to wake up, so allow a longer timeout.
var warRoomClient = &http.Client{Timeout: 45 * time.Second}

type LeagueTeam struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Rank   int    `json:"rank"`
	Points int64  `json:"points"`
}

type LeagueOverview struct {
	Error      *string      `json:"error"`
	LeagueEnd  string       `json:"league_end"`
	Total      int          `json:"total"`
	Teams      []LeagueTeam `json:"teams"`
	SnapshotAt string       `json:"snapshot_at"`
	Rewards    struct {
		EventTitle string `json:"event_title"`
	} `json:"league_rewards"`
}

type leagueTeamResponse struct {
	Data *struct {
		Name    string     `json:"name"`
		Points  int64      `json:"points"`
		Summary LeagueTeam `json:"summary"`
	} `json:"data"`
	Error *string `json:"error"`
}

func warRoomGet(path string, out any) (int, error) {
	resp, err := warRoomClient.Get(warRoomBase + path)
	if err != nil {
		return 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, fmt.Errorf("read body: %w", err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, fmt.Errorf("HTTP %d: decode: %w", resp.StatusCode, err)
	}
	return resp.StatusCode, nil
}

// FetchLeagueOverview returns the top 20 league teams.
func FetchLeagueOverview() (*LeagueOverview, error) {
	var ov LeagueOverview
	status, err := warRoomGet("/leagues?view=overview", &ov)
	if err != nil {
		return nil, err
	}
	if ov.Error != nil && *ov.Error != "" {
		return nil, fmt.Errorf("%s", *ov.Error)
	}
	if status != 200 {
		return nil, fmt.Errorf("HTTP %d", status)
	}
	return &ov, nil
}

// FetchLeagueTeam looks up a single team by name (case-insensitive on the server).
// Returns (nil, nil) if the team isn't found.
func FetchLeagueTeam(name string) (*LeagueTeam, error) {
	var r leagueTeamResponse
	status, err := warRoomGet("/leagues/"+url.PathEscape(name), &r)
	if r.Data == nil && r.Error != nil && strings.Contains(*r.Error, "404") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if r.Data == nil {
		msg := fmt.Sprintf("HTTP %d", status)
		if r.Error != nil {
			msg = *r.Error
		}
		return nil, fmt.Errorf("%s", msg)
	}
	t := r.Data.Summary
	if t.Name == "" {
		t.Name = r.Data.Name
	}
	if t.Points == 0 {
		t.Points = r.Data.Points
	}
	return &t, nil
}

// FormatLeagueTable formats league teams as a code-block table.
func FormatLeagueTable(teams []LeagueTeam, title string, compact bool) string {
	nameWidth, rankWidth := 18, 5
	if compact {
		nameWidth, rankWidth = 11, 4
	}
	lines := []string{fmt.Sprintf("%-*s %-*s %s", rankWidth, "#", nameWidth, "Team", "Points")}
	for _, t := range teams {
		rank := "?"
		if t.Rank > 0 {
			rank = fmt.Sprintf("%d", t.Rank)
		}
		lines = append(lines, fmt.Sprintf("%-*s %-*s %s",
			rankWidth, rank, nameWidth, truncate(t.Name, nameWidth), formatNumber(t.Points)))
	}
	out := "```\n" + strings.Join(lines, "\n") + "\n```"
	if title != "" {
		out = "**" + title + "**\n" + out
	}
	return out
}

// LeagueMessage builds the reply for a league query. Empty team = top 20.
func LeagueMessage(team string, compact bool) string {
	team = strings.TrimSpace(team)
	if team == "" {
		ov, err := FetchLeagueOverview()
		if err != nil {
			log.Printf("[league] overview: %v", err)
			return fmt.Sprintf("Error fetching league standings: %v", err)
		}
		title := "Top 20 Leagues"
		if ov.Rewards.EventTitle != "" {
			title = ov.Rewards.EventTitle + " · Top 20"
		}
		if end, err := time.Parse(time.RFC3339, ov.LeagueEnd); err == nil {
			title += fmt.Sprintf(" · ends <t:%d:R>", end.Unix())
		}
		return FormatLeagueTable(ov.Teams, title, compact)
	}

	t, err := FetchLeagueTeam(team)
	if err != nil {
		log.Printf("[league] team %q: %v", team, err)
		return fmt.Sprintf("Error fetching league team `%s`: %v", team, err)
	}
	if t == nil {
		return fmt.Sprintf("League team `%s` not found.", team)
	}
	return FormatLeagueTable([]LeagueTeam{*t}, "", compact)
}

func (b *Bot) handleLeague(s *discordgo.Session, m *discordgo.MessageCreate, args string, compact bool) {
	s.ChannelTyping(m.ChannelID)
	s.ChannelMessageSend(m.ChannelID, LeagueMessage(args, compact))
}

// RegisterLeagueCommand registers the /league slash command and its handler.
func RegisterLeagueCommand(s *discordgo.Session) {
	s.AddHandler(func(s *discordgo.Session, r *discordgo.Ready) {
		cmd := &discordgo.ApplicationCommand{
			Name:        "league",
			Description: "Show top 20 league standings, or one team's rank and points",
			Options: []*discordgo.ApplicationCommandOption{{
				Name:        "team",
				Description: "League team name (omit for the top 20)",
				Type:        discordgo.ApplicationCommandOptionString,
				Required:    false,
			}},
		}
		if _, err := s.ApplicationCommandCreate(s.State.User.ID, "", cmd); err != nil {
			log.Printf("[slash] register /league: %v", err)
		} else {
			log.Printf("[slash] registered /league command")
		}
	})

	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		if i.Type != discordgo.InteractionApplicationCommand || i.ApplicationCommandData().Name != "league" {
			return
		}
		var team string
		for _, o := range i.ApplicationCommandData().Options {
			if o.Name == "team" {
				team = o.StringValue()
			}
		}
		// Defer: the War Room host may need several seconds to respond.
		s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		})
		msg := LeagueMessage(team, false)
		s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{Content: &msg})
	})
}
