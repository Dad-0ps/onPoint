package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"
	"strings"

	"github.com/fogleman/gg"
)

// Colors matching the dark theme report style
var (
	bgColor       = color.RGBA{30, 30, 38, 255}
	headerBg      = color.RGBA{40, 40, 50, 255}
	cardBg        = color.RGBA{38, 38, 48, 255}
	textWhite     = color.RGBA{240, 240, 240, 255}
	textGray      = color.RGBA{160, 160, 170, 255}
	accentPink    = color.RGBA{255, 100, 150, 255}
	accentGreen   = color.RGBA{80, 220, 120, 255}
	accentYellow  = color.RGBA{255, 220, 50, 255}
	accentCyan    = color.RGBA{80, 220, 220, 255}
	dotActive     = color.RGBA{80, 220, 120, 255}
	dotInactive   = color.RGBA{200, 80, 80, 255}
	statBoxBorder = color.RGBA{80, 80, 100, 255}
)

// ReportMember holds data for one member in the report image.
type ReportMember struct {
	Rank        int
	DisplayName string
	Points      int64
	Active      bool // gained points in the period
}

// GenerateReportImage creates the styled clan report card.
func GenerateReportImage(
	clanName string,
	clanRank int,
	totalPoints int64,
	members []ReportMember,
	periodMinutes int,
) (image.Image, error) {
	// Layout constants
	const (
		imgWidth  = 1200
		colCount  = 3
		rowHeight = 28
		colWidth  = 380
		headerH   = 120
		padding   = 20
		colGap    = 15
	)

	totalMembers := len(members)
	activeCount := 0
	for _, m := range members {
		if m.Active {
			activeCount++
		}
	}
	zeroCount := totalMembers - activeCount

	rowsPerCol := int(math.Ceil(float64(totalMembers) / float64(colCount)))
	gridHeight := rowsPerCol*rowHeight + 40
	imgHeight := headerH + gridHeight + 60

	dc := gg.NewContext(imgWidth, imgHeight)

	// Background
	dc.SetColor(bgColor)
	dc.Clear()

	// Header background
	dc.SetColor(headerBg)
	dc.DrawRoundedRectangle(padding, padding, float64(imgWidth-2*padding), float64(headerH-10), 8)
	dc.Fill()

	// Load a font — gg uses Go's built-in font if none loaded
	setFontSize(dc, 14)

	// Clan name header
	dc.SetColor(accentPink)
	setFontSize(dc, 28)
	dc.DrawStringAnchored(fmt.Sprintf("[%s]", strings.ToUpper(clanName)), padding+90, float64(padding+25), 0, 0.5)

	// "HOURLY REPORT" label
	dc.SetColor(accentPink)
	setFontSize(dc, 12)
	dc.DrawStringAnchored("PERIODIC REPORT", padding+90, float64(padding+10), 0, 0.5)

	// Battle name + period
	dc.SetColor(textGray)
	setFontSize(dc, 12)
	dc.DrawStringAnchored(fmt.Sprintf("LAST %d MIN", periodMinutes), padding+90, float64(padding+50), 0, 0.5)

	// Stat boxes
	drawStatBox(dc, 380, float64(padding+10), "Clan Rank", fmt.Sprintf("#%d", clanRank), accentGreen)
	drawStatBox(dc, 530, float64(padding+10), "Period Points", formatCompactPoints(totalPoints), accentCyan)

	// Player stats on the right
	drawStatLabel(dc, 780, float64(padding+15), "PLAYERS", fmt.Sprintf("%d", totalMembers), textWhite)
	drawStatLabel(dc, 900, float64(padding+15), "ACTIVE", fmt.Sprintf("%d", activeCount), accentGreen)
	drawStatLabel(dc, 1020, float64(padding+15), "ZERO", fmt.Sprintf("%d", zeroCount), accentPink)

	// Member grid
	gridTop := float64(headerH + 15)

	// Sort by points desc, then alphabetically for ties
	sort.Slice(members, func(i, j int) bool {
		if members[i].Points != members[j].Points {
			return members[i].Points > members[j].Points
		}
		return members[i].DisplayName < members[j].DisplayName
	})

	for i := range members {
		members[i].Rank = i + 1
	}

	setFontSize(dc, 13)
	for i, m := range members {
		col := i / rowsPerCol
		row := i % rowsPerCol

		x := float64(padding + col*(colWidth+colGap))
		y := gridTop + float64(row*rowHeight)

		// Rank number
		dc.SetColor(textGray)
		rankStr := fmt.Sprintf("%02d", m.Rank)
		dc.DrawStringAnchored(rankStr, x+5, y+14, 0, 0.5)

		// Display name
		name := m.DisplayName
		if len(name) > 18 {
			name = name[:15] + "..."
		}
		dc.SetColor(textWhite)
		dc.DrawStringAnchored(name, x+40, y+14, 0, 0.5)

		// Points gained
		ptStr := formatCompactPoints(m.Points)
		ptW, _ := dc.MeasureString(ptStr)

		// Active dot — positioned to the left of the points text
		if m.Active {
			dc.SetColor(dotActive)
		} else {
			dc.SetColor(dotInactive)
		}
		dotX := x + colWidth - 10 - ptW - 10
		dc.DrawCircle(dotX, y+14, 4)
		dc.Fill()

		dc.SetColor(textWhite)
		dc.DrawStringAnchored(ptStr, x+colWidth-10, y+14, 1, 0.5)
	}

	// Footer
	setFontSize(dc, 10)
	dc.SetColor(textGray)
	footerY := float64(imgHeight - 15)
	dc.DrawStringAnchored("SORTED BY POINTS GAINED  •  GREEN = ACTIVE, RED = LOW / OFFLINE  •  AUTO-POSTED",
		float64(padding), footerY, 0, 0.5)

	return dc.Image(), nil
}

// GenerateRankChangeImage creates the rank change alert image.
func GenerateRankChangeImage(clanName string, oldRank, newRank int, totalPoints int64) (image.Image, error) {
	const (
		imgWidth  = 600
		imgHeight = 300
	)

	dc := gg.NewContext(imgWidth, imgHeight)

	// Dark background with gradient effect
	dc.SetColor(color.RGBA{20, 20, 30, 255})
	dc.Clear()

	// Clan name header
	setFontSize(dc, 28)
	dc.SetColor(accentCyan)
	dc.DrawStringAnchored(fmt.Sprintf("[%s]", strings.ToUpper(clanName)), 30, 40, 0, 0.5)

	// Direction badge
	diff := oldRank - newRank
	var badgeText string
	var badgeColor color.RGBA
	if diff > 0 {
		badgeText = fmt.Sprintf("Position Increased by %d", diff)
		badgeColor = accentGreen
	} else if diff < 0 {
		badgeText = fmt.Sprintf("Position Decreased by %d", -diff)
		badgeColor = accentPink
	} else {
		badgeText = "Position Unchanged"
		badgeColor = accentYellow
	}

	setFontSize(dc, 14)
	dc.SetColor(badgeColor)
	bw, _ := dc.MeasureString(badgeText)
	bx := float64(imgWidth) - 30 - bw - 20
	dc.DrawRoundedRectangle(bx, 25, bw+20, 30, 6)
	dc.Stroke()
	dc.DrawStringAnchored(badgeText, bx+10, 40, 0, 0.5)

	// Rank boxes
	boxY := 100.0
	boxW := 180.0
	boxH := 120.0

	// Old rank box
	dc.SetColor(color.RGBA{50, 50, 65, 255})
	dc.DrawRoundedRectangle(60, boxY, boxW, boxH, 10)
	dc.Fill()
	setFontSize(dc, 48)
	dc.SetColor(accentYellow)
	dc.DrawStringAnchored(fmt.Sprintf("#%d", oldRank), 60+boxW/2, boxY+boxH/2, 0.5, 0.5)

	// Arrow
	setFontSize(dc, 40)
	dc.SetColor(textGray)
	dc.DrawStringAnchored(">", float64(imgWidth)/2, boxY+boxH/2, 0.5, 0.5)

	// New rank box
	dc.SetColor(color.RGBA{50, 50, 65, 255})
	dc.DrawRoundedRectangle(float64(imgWidth)-60-boxW, boxY, boxW, boxH, 10)
	dc.Fill()
	setFontSize(dc, 48)
	dc.SetColor(accentGreen)
	dc.DrawStringAnchored(fmt.Sprintf("#%d", newRank), float64(imgWidth)-60-boxW/2, boxY+boxH/2, 0.5, 0.5)

	// Contributions line
	setFontSize(dc, 16)
	dc.SetColor(textGray)
	dc.DrawStringAnchored("Contributions", float64(imgWidth)/2, boxY+boxH+30, 0.5, 0.5)
	dc.SetColor(accentGreen)
	setFontSize(dc, 22)
	dc.DrawStringAnchored(formatCompactPoints(totalPoints), float64(imgWidth)/2, boxY+boxH+55, 0.5, 0.5)

	return dc.Image(), nil
}

// GenerateMemberChangeImage creates a join/leave notification image.
// joined=true for "Player Joined", false for "Player Left".
func GenerateMemberChangeImage(
	clanName string,
	displayName string,
	username string,
	memberCount int,
	memberCapacity int,
	avatar image.Image,
	joined bool,
) (image.Image, error) {
	const (
		imgWidth  = 700
		imgHeight = 200
	)

	dc := gg.NewContext(imgWidth, imgHeight)

	// Dark background
	dc.SetColor(color.RGBA{20, 20, 28, 255})
	dc.Clear()

	drawAccentBar(dc, imgWidth)

	// Labels and colors based on join/leave
	var labelText, actionText string
	var labelColor, titleColor color.RGBA
	if joined {
		labelText = "N E W   M E M B E R"
		actionText = "Player Joined"
		labelColor = accentGreen
		titleColor = textWhite
	} else {
		labelText = "M E M B E R   L E F T"
		actionText = "Player Left"
		labelColor = accentPink
		titleColor = textWhite
	}

	// Label
	setFontSize(dc, 12)
	dc.SetColor(labelColor)
	dc.DrawString(labelText, 30, 35)

	// Title
	setFontSize(dc, 38)
	dc.SetColor(titleColor)
	dc.DrawString(actionText, 30, 78)

	// Member count
	setFontSize(dc, 18)
	dc.SetColor(textWhite)
	dc.DrawString(fmt.Sprintf("%d/%d", memberCount, memberCapacity), 30, 115)
	setFontSize(dc, 14)
	dc.SetColor(textGray)
	dc.DrawString("Members", 90, 115)

	// "Username (DisplayName) joined/left [CLAN]."
	setFontSize(dc, 14)
	dc.SetColor(textWhite)
	verb := "joined"
	if !joined {
		verb = "left"
	}
	nameStr := displayName
	if username != "" && username != displayName {
		nameStr = fmt.Sprintf("%s (%s)", displayName, username)
	}
	dc.DrawString(fmt.Sprintf("%s %s [%s].", nameStr, verb, strings.ToUpper(clanName)), 30, 155)

	// Avatar on the right with a colorful ring
	const avatarSize = 120
	drawRingedAvatar(dc, avatar, float64(imgWidth-30-avatarSize/2), float64(imgHeight)/2, avatarSize)

	return dc.Image(), nil
}

// GenerateCycleImage creates the combined card for a Cycle: in the Slot,
// one partner cycled out giving up their Score and another cycled in.
func GenerateCycleImage(
	slotLabel string,
	outName string,
	scoreGivenUp int64,
	inName string,
	memberCount int,
	memberCapacity int,
	outAvatar image.Image,
	inAvatar image.Image,
) (image.Image, error) {
	const (
		imgWidth   = 700
		imgHeight  = 200
		avatarSize = 90
	)

	dc := gg.NewContext(imgWidth, imgHeight)
	dc.SetColor(color.RGBA{20, 20, 28, 255})
	dc.Clear()
	drawAccentBar(dc, imgWidth)

	setFontSize(dc, 12)
	dc.SetColor(accentCyan)
	dc.DrawString("S L O T   C Y C L E D", 30, 35)

	setFontSize(dc, 34)
	dc.SetColor(textWhite)
	dc.DrawString(truncate(slotLabel, 22), 30, 75)

	setFontSize(dc, 18)
	dc.SetColor(textWhite)
	dc.DrawString(fmt.Sprintf("%d/%d", memberCount, memberCapacity), 30, 108)
	setFontSize(dc, 14)
	dc.SetColor(textGray)
	dc.DrawString("Members", 90, 108)

	setFontSize(dc, 14)
	dc.SetColor(accentPink)
	dc.DrawString(fmt.Sprintf("OUT  %s, gave up %s", truncate(outName, 24), formatScore(scoreGivenUp)), 30, 145)
	dc.SetColor(accentGreen)
	dc.DrawString(fmt.Sprintf("IN   %s", truncate(inName, 30)), 30, 172)

	// Outgoing and incoming avatars on the right, with an arrow between.
	outX := float64(imgWidth - 30 - avatarSize - 50 - avatarSize/2)
	inX := float64(imgWidth - 30 - avatarSize/2)
	cy := float64(imgHeight) / 2
	drawRingedAvatar(dc, resizeSquare(outAvatar, avatarSize), outX, cy, avatarSize)
	drawRingedAvatar(dc, resizeSquare(inAvatar, avatarSize), inX, cy, avatarSize)
	setFontSize(dc, 28)
	dc.SetColor(textGray)
	dc.DrawStringAnchored("→", (outX+inX)/2, cy, 0.5, 0.5)

	return dc.Image(), nil
}

// drawAccentBar draws the rainbow bar across the top of a card.
func drawAccentBar(dc *gg.Context, width int) {
	barColors := []color.RGBA{
		{255, 80, 80, 255},
		{255, 160, 50, 255},
		{255, 220, 50, 255},
		{80, 220, 120, 255},
		{80, 180, 255, 255},
		{180, 100, 255, 255},
		{255, 100, 180, 255},
	}
	segW := float64(width) / float64(len(barColors))
	for i, c := range barColors {
		dc.SetColor(c)
		dc.DrawRectangle(float64(i)*segW, 0, segW+1, 4)
		dc.Fill()
	}
}

// drawRingedAvatar draws a circular avatar centred at (cx, cy) with a
// colorful ring. A nil avatar draws nothing.
func drawRingedAvatar(dc *gg.Context, avatar image.Image, cx, cy float64, size int) {
	if avatar == nil {
		return
	}
	ringR := float64(size)/2 + 4
	ringColors := []color.RGBA{
		{255, 80, 100, 255},
		{255, 180, 50, 255},
		{80, 220, 120, 255},
		{80, 200, 255, 255},
		{200, 100, 255, 255},
	}
	segments := len(ringColors)
	for seg := range segments {
		dc.SetColor(ringColors[seg])
		startAngle := float64(seg) * 2 * math.Pi / float64(segments)
		endAngle := float64(seg+1) * 2 * math.Pi / float64(segments)
		dc.DrawArc(cx, cy, ringR, startAngle, endAngle)
		dc.SetLineWidth(3)
		dc.Stroke()
	}

	dc.DrawCircle(cx, cy, float64(size)/2)
	dc.Clip()
	dc.DrawImageAnchored(avatar, int(cx), int(cy), 0.5, 0.5)
	dc.ResetClip()
}

// resizeSquare scales an image to size×size with nearest-neighbour sampling.
// A nil image stays nil.
func resizeSquare(src image.Image, size int) image.Image {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dst.Set(x, y, src.At(b.Min.X+x*b.Dx()/size, b.Min.Y+y*b.Dy()/size))
		}
	}
	return dst
}

// formatScore shows a Score compactly: 1.2M, 850.0K, or the plain number.
func formatScore(n int64) string {
	if n < 1_000 {
		return formatNumber(n)
	}
	return formatCompactPoints(n)
}

func drawStatBox(dc *gg.Context, x, y float64, label, value string, valueColor color.RGBA) {
	dc.SetColor(statBoxBorder)
	dc.DrawRoundedRectangle(x, y, 130, 60, 6)
	dc.SetLineWidth(1)
	dc.Stroke()

	setFontSize(dc, 10)
	dc.SetColor(textGray)
	dc.DrawStringAnchored(label, x+65, y+15, 0.5, 0.5)

	setFontSize(dc, 22)
	dc.SetColor(valueColor)
	dc.DrawStringAnchored(value, x+65, y+42, 0.5, 0.5)
}

func drawStatLabel(dc *gg.Context, x, y float64, label, value string, valueColor color.RGBA) {
	setFontSize(dc, 10)
	dc.SetColor(textGray)
	dc.DrawStringAnchored(label, x+40, y+5, 0.5, 0.5)

	setFontSize(dc, 28)
	dc.SetColor(valueColor)
	dc.DrawStringAnchored(value, x+40, y+38, 0.5, 0.5)
}

func setFontSize(dc *gg.Context, size float64) {
	fonts := []string{
		"/System/Library/Fonts/SFCompact.ttf",
		"/System/Library/Fonts/Helvetica.ttc",
		"C:\\Windows\\Fonts\\segoeui.ttf",
		"C:\\Windows\\Fonts\\arial.ttf",
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
	}
	for _, f := range fonts {
		if err := dc.LoadFontFace(f, size); err == nil {
			return
		}
	}
}

func formatCompactPoints(n int64) string {
	if n >= 1_000_000_000 {
		return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	}
	return fmt.Sprintf("+%d", n)
}

func encodeImagePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildReportMembers(clan *ClanData, battleID string, pointsGained map[int64]int64, names map[int64]string) []ReportMember {
	contribMap := make(map[int64]int64)
	if battle, ok := clan.Battles[battleID]; ok {
		for _, c := range battle.PointContributions {
			contribMap[c.UserID] = c.Points
		}
	}

	allIDs := make(map[int64]bool)
	for _, id := range clan.AllMemberIDs() {
		allIDs[id] = true
	}
	for id := range contribMap {
		allIDs[id] = true
	}

	var members []ReportMember
	for id := range allIDs {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("%d", id)
		}
		gained := pointsGained[id]
		members = append(members, ReportMember{
			DisplayName: name,
			Points:      gained,
			Active:      gained > 0,
		})
	}

	return members
}
