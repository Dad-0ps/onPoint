# notbangbot

Discord bot for PS99 clan battle point tracking, written in Go.

## Build & Run

```bash
go build && ./notbangbot
```

Requires a `.env` file with `DISCORD_TOKEN`, `TURSO_URL`, and `TURSO_AUTH_TOKEN` set (see `.env.example`).

## Architecture

Single-binary Go app, no external services beyond the APIs it calls and Turso for persistence.

- `main.go` — Entry point, Discord connection, signal handling
- `config.go` — Loads `.env` via godotenv
- `db.go` — Turso (libSQL) connection, schema migrations, CRUD for clan configs and rank tracking
- `api.go` — PS99 legacy API client + Roblox display name resolution (batched, concurrent) + avatar headshots
- `commands.go` — Parses `!`/`!!` prefix commands, dispatches to handlers
- `formatter.go` — Table formatting: wide (`!`) for desktop, compact (`!!`) for mobile
- `tracker.go` — Background goroutine that polls top clans for PPM snapshots, stores in Turso
- `slashcommands.go` — Discord slash commands for `/track add|remove|pause|resume|list`
- `report.go` — Image generation for periodic report cards, rank change alerts, and member join/leave notifications (fogleman/gg)
- `reporter.go` — Background goroutine that posts report images, rank change alerts, and member join/leave notifications

## Key dependencies

- `github.com/bwmarrin/discordgo` — Discord gateway/API
- `github.com/tursodatabase/libsql-client-go` — Turso remote client (direct HTTP connection, no local replica)
- `github.com/fogleman/gg` — 2D image generation
- `github.com/joho/godotenv` — .env loading

## API data model

Battle contributions live at `clan.Battles[battleId].PointContributions` in the legacy `/api/clan/{name}` response — NOT in `Contribution.Battle` (which the API docs example shows but is empty during live battles). The bot fetches the active battle ID from `/api/activeClanBattle` to index into the correct battle.

## Rate limits

- PS99 API: 100 requests/min/IP. The tracker adds 200ms delay between clan fetches.
- Roblox Users API: batches of 100 user IDs per request.

## Data storage

Turso (libSQL) via direct HTTP connection — no local replica or syncs.

Tables:
- `snapshots(clan, user_id, points, ts)` — PPM tracking, pruned to 24 hours
- `clan_configs(clan_name, report_channel, rank_channel, member_channel, report_interval, reports_enabled)` — per-clan tracking config
- `player_names(user_id, display_name, updated_at)` — Roblox display name cache
- `clan_members(clan_name, user_id)` — last known member list for join/leave detection
- `clan_ranks(clan_name, last_rank, last_points, updated_at)` — rank change detection

## Report images

Generated with `fogleman/gg`. Requires a system font — uses `/System/Library/Fonts/SFCompact.ttf` (macOS) with fallback to Helvetica. On Linux, install a TTF font and update `setFontSize()` in `report.go`.

## Slash commands

- `/track add <clan> <report_channel> <rank_channel> [member_channel] [interval]` — Start tracking a clan
- `/track remove <clan>` — Stop tracking (removes config entirely)
- `/track pause <clan>` — Pause battle reports and rank alerts (member tracking continues)
- `/track resume <clan>` — Resume battle reports and rank alerts
- `/track list` — Show all tracked clans and active/paused status
