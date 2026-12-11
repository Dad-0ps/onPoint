package main

import (
	"fmt"
	"sort"
	"strings"
)

type MemberRow struct {
	UserID      int64
	Rank        int
	DisplayName string
	Points      int64
	PPM         float64
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func formatNumber(n int64) string {
	if n == 0 {
		return "0"
	}

	s := fmt.Sprintf("%d", n)
	if n < 0 {
		s = s[1:]
	}

	parts := []string{}
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)

	result := strings.Join(parts, ",")
	if n < 0 {
		result = "-" + result
	}
	return result
}

func formatPPM(ppm float64) string {
	if ppm < 1 {
		return "0"
	}
	return formatNumber(int64(ppm))
}

// FormatBattleTable formats member battle points for display.
// compact=true for !! (mobile), compact=false for ! (desktop)
func FormatBattleTable(rows []MemberRow, compact bool) []string {
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Points > rows[j].Points
	})

	for i := range rows {
		rows[i].Rank = i + 1
	}

	if compact {
		return formatCompactTable(rows)
	}
	return formatWideTable(rows)
}

// FormatMoversTable formats members sorted by PPM.
func FormatMoversTable(rows []MemberRow, compact bool) []string {
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].PPM > rows[j].PPM
	})

	for i := range rows {
		rows[i].Rank = i + 1
	}

	if compact {
		return formatCompactTable(rows)
	}
	return formatWideTable(rows)
}

func formatCompactTable(rows []MemberRow) []string {
	nameWidth := 11
	header := fmt.Sprintf("%-4s %-*s %-12s %s", "#", nameWidth, "Name", "Points", "PPM")

	var messages []string
	var lines []string
	lines = append(lines, header)

	for _, r := range rows {
		name := truncate(r.DisplayName, nameWidth)
		line := fmt.Sprintf("%-4d %-*s %-12s %s",
			r.Rank, nameWidth, name, formatNumber(r.Points), formatPPM(r.PPM))
		lines = append(lines, line)

		// Split every 25 members to stay under Discord's 2000 char limit
		if len(lines) > 25 {
			messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
			lines = []string{header}
		}
	}

	if len(lines) > 1 {
		messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
	}

	return messages
}

func formatWideTable(rows []MemberRow) []string {
	nameWidth := 18
	header := fmt.Sprintf("%-5s %-*s %-15s %s", "#", nameWidth, "Name", "Points", "PPM")

	var messages []string
	var lines []string
	lines = append(lines, header)

	for _, r := range rows {
		name := truncate(r.DisplayName, nameWidth)
		line := fmt.Sprintf("%-5d %-*s %-15s %s",
			r.Rank, nameWidth, name, formatNumber(r.Points), formatPPM(r.PPM))
		lines = append(lines, line)

		if len(lines) > 25 {
			messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
			lines = []string{header}
		}
	}

	if len(lines) > 1 {
		messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
	}

	return messages
}

// FormatClansTable formats the clan leaderboard.
func FormatClansTable(clans []ClanListEntry, startRank int, compact bool) []string {
	var nameWidth int
	if compact {
		nameWidth = 11
	} else {
		nameWidth = 18
	}

	var rankWidth int
	if compact {
		rankWidth = 4
	} else {
		rankWidth = 5
	}

	header := fmt.Sprintf("%-*s %-*s %-12s %s",
		rankWidth, "#", nameWidth, "Clan", "Points", "Members")

	var messages []string
	var lines []string
	lines = append(lines, header)

	for i, c := range clans {
		rank := startRank + i
		name := truncate(c.Name, nameWidth)
		line := fmt.Sprintf("%-*d %-*s %-12s %d/%d",
			rankWidth, rank, nameWidth, name,
			formatNumber(c.Points),
			c.Members, c.MemberCapacity)
		lines = append(lines, line)

		if len(lines) > 25 {
			messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
			lines = []string{header}
		}
	}

	if len(lines) > 1 {
		messages = append(messages, "```\n"+strings.Join(lines, "\n")+"\n```")
	}

	return messages
}

func FormatHelp(compact bool, defaultClan string) string {
	prefix := "!"
	if compact {
		prefix = "!!"
	}

	return fmt.Sprintf("```\n"+
		"%sus          %s battle info\n"+
		"%sclans [rng] Clan leaderboard\n"+
		"%sbattle [cl] Member points\n"+
		"%smovers [cl] Members by PPM\n"+
		"%sleague [tm] League top 20/team\n"+
		"%shelp        This help\n"+
		"\n"+
		"!help for full command list\n"+
		"\n"+
		"RANGE: %sclans 10, %sclans 11-20\n"+
		"```",
		prefix, defaultClan,
		prefix, prefix, prefix, prefix, prefix,
		prefix, prefix)
}
