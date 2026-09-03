# notbangbot

Discord bot for PS99 clan battle point tracking, written in Go.

## Build & Run

```bash
go build && ./notbangbot
```

Requires a `.env` file with `DISCORD_TOKEN` set (see `.env.example`).

## Architecture

Single-binary Go app, no external services beyond the APIs it calls.

- `main.go` — Entry point, Discord connection, signal handling
- `config.go` — Loads `.env` via godotenv
- `api.go` — PS99 legacy API client + Roblox display name resolution (batched, concurrent)
- `commands.go` — Parses `!`/`!!` prefix commands, dispatches to handlers
- `formatter.go` — Table formatting: wide (`!`) for desktop, compact (`!!`) for mobile
- `tracker.go` — Background goroutine that polls top clans for PPM snapshots, stores in SQLite

## Key dependencies

- `github.com/bwmarrin/discordgo` — Discord gateway/API
- `modernc.org/sqlite` — Pure-Go SQLite (no CGo)
- `github.com/joho/godotenv` — .env loading

## API data model

Battle contributions live at `clan.Battles[battleId].PointContributions` in the legacy `/api/clan/{name}` response — NOT in `Contribution.Battle` (which the API docs example shows but is empty during live battles). The bot fetches the active battle ID from `/api/activeClanBattle` to index into the correct battle.

## Rate limits

- PS99 API: 100 requests/min/IP. The tracker adds 200ms delay between clan fetches.
- Roblox Users API: batches of 100 user IDs per request.

## Data storage

`notbangbot.db` (SQLite) stores PPM snapshots. Schema: `snapshots(clan, user_id, points, ts)`. Pruned to 24 hours on each poll cycle.
