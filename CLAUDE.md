# notbangbot

Discord bot for PS99 clan battle point tracking, written in Go.

## Build & Run

```bash
go build && ./notbangbot
```

Requires a `.env` file with `DISCORD_TOKEN` set (see `.env.example`). Optional: `DB_PATH` (SQLite file, default `onpoint.db`), `GOOGLE_SERVICE_ACCOUNT_JSON` (a service account key file path or the JSON itself; turns Roster Sheets on) and `BATTLE_ID` (forces the Battle every clan's Scores are read from, unless the clan has a `/track battle` setting; see API data model).

## Tests

```bash
go vet ./... && go test ./...
```

Tests use an in-memory SQLite database (`sql.Open("sqlite", ":memory:")` plus `migrate`) and feed the Roster member/Score snapshots directly; no network calls.

## Architecture

Single-binary Go app, no external services beyond the APIs it calls. Persistence is a local SQLite file.

- `main.go` — Entry point, Discord connection, signal handling
- `config.go` — Loads `.env` via godotenv
- `db.go` — SQLite connection, schema migrations, CRUD for clan configs and rank tracking
- `battle.go` — Picks the Battle Scores are read from (`/track battle` or BATTLE_ID override, API active battle, newest-battle fallback)
- `api.go` — PS99 legacy API client + Roblox display name resolution (batched, concurrent) + avatar headshots
- `commands.go` — Parses `!`/`!!` prefix commands, dispatches to handlers
- `formatter.go` — Table formatting: wide (`!`) for desktop, compact (`!!`) for mobile
- `tracker.go` — Background goroutine that polls top clans for PPM snapshots, stores in SQLite
- `slashcommands.go` — Discord slash commands for `/track add|remove|pause|resume|list`
- `report.go` — Image generation for periodic report cards, rank change alerts, and member join/leave notifications (fogleman/gg)
- `reporter.go` — Background goroutine that posts report images, rank change alerts, member join/leave and Cycle cards, and refreshes Roster Sheets
- `roster.go` — The Roster: diffs member/Score snapshots into join, leave and Cycle events; keeps each member's last Score and first-seen time
- `cycle.go` — Matches leaves and joins within a Slot into Cycles (same-minute, slow and Overlapping), records Vacancies and the per-Battle Cycle history
- `slot.go` — Slots and Slot Partners: registration, rename/remove, and the roster view (Holders, Time Held, Vacant, Overlapping)
- `candidates.go` — Cycle Candidates: the bottom N Holders by Score from day 3 of a Battle; Battle start time
- `slotcommands.go` — `/slot` slash commands (all replies deferred and ephemeral)
- `sheet.go` — Roster Sheet link storage and the pure mapping from the roster view and Cycle history to sheet rows (holds the sorting rules)
- `sheetsclient.go` — Google Sheets adapter: writes row blocks to a Battle's tab, creates tabs, maps Google errors; holds no roster rules

## Key dependencies

- `github.com/bwmarrin/discordgo` — Discord gateway/API
- `modernc.org/sqlite` — Pure-Go SQLite driver
- `google.golang.org/api` (sheets/v4) — Roster Sheets. Pinned to v0.280.0: later versions need Go 1.26, and `go.mod` is on Go 1.25
- `github.com/fogleman/gg` — 2D image generation
- `github.com/joho/godotenv` — .env loading

## API data model

Battle contributions live at `clan.Battles[battleId].PointContributions` in the legacy `/api/clan/{name}` response — NOT in `Contribution.Battle` (which the API docs example shows but is empty during live battles). The bot fetches the active battle ID from `/api/activeClanBattle` to index into the correct battle. `/api/activeClanBattle` can lag a new battle, so `ResolveBattle` (`battle.go`) falls back to the clan's newest battle when the API's active one has finished and the clan has played a newer one; battle order comes from the key order of `Battles` in the response, recorded as `ClanData.BattleOrder`. A clan's `/track battle` setting overrides both, and `BATTLE_ID` applies to clans without one.

## Rate limits

- PS99 API: 100 requests/min/IP. The tracker adds 200ms delay between clan fetches.
- Roblox Users API: batches of 100 user IDs per request.

## Data storage

Local SQLite file at `DB_PATH` (WAL mode). Migrations run on start in `db.go`; `ALTER TABLE ... ADD COLUMN` statements are re-run each time and their "duplicate column" errors ignored.

Tables:
- `snapshots(clan, user_id, points, ts)` — PPM tracking, pruned to 24 hours
- `clan_configs(clan_name, report_channel, rank_channel, member_channel, report_interval, reports_enabled, battle_override)` — per-clan tracking config
- `player_names(user_id, display_name, updated_at)` — Roblox display name cache
- `clan_members(clan_name, user_id, last_score, first_seen)` — last known member list for join/leave detection, with each member's last seen Score
- `slots(slot_id, clan_name, label)` and `slot_partners(clan_name, slot_id, user_id)` — registered Slots and their Slot Partners
- `cycles(cycle_id, clan_name, battle_id, slot_id, slot_label, left_user_id, score_given_up, left_at, joined_user_id, joined_at)` — Cycle history; a row with no joiner yet is a pending Vacancy
- `roster_configs(clan_name, candidate_count, sheet_id)` — per-clan Cycle Candidate count and linked Roster Sheet
- `clan_ranks(clan_name, last_rank, last_points, updated_at)` — rank change detection

## Report images

Generated with `fogleman/gg`. Requires a system font — uses `/System/Library/Fonts/SFCompact.ttf` (macOS) with fallback to Helvetica. On Linux, install a TTF font and update `setFontSize()` in `report.go`.

## Slash commands

- `/track add <clan> <report_channel> <rank_channel> [member_channel] [interval]` — Start tracking a clan
- `/track remove <clan>` — Stop tracking (removes config entirely)
- `/track pause <clan>` — Pause battle reports and rank alerts (member tracking continues)
- `/track resume <clan>` — Resume battle reports and rank alerts
- `/track battle <clan> [battle]` — Set the Battle a clan is read from; no `battle` clears it (Manage Server only)
- `/track list` — Show all tracked clans, active/paused status and any Battle override
- `/slot add|partner-add|partner-remove|rename|remove` — Register and edit Slots (Manage Server only)
- `/slot candidates <clan> <n>` — Set how many Cycle Candidates the clan flags (1–100, default 10)
- `/slot sheet <clan> <url>` — Link a Roster Sheet; writes the current Battle's tab first and refuses a sheet OnPoint can't edit
- `/slot list <clan>` — Show Slots, Holders, Scores, Time Held, Cycle Candidates and the Roster Sheet link

## Roster Sheet

Each linked sheet gets a tab per Battle (named after the Battle). Columns A–F are the roster, sorted Vacant Slots first, then Slots with a Cycle Candidate, then the rest, by lowest Score. Columns H–L are the Battle's Cycle history, newest first. The bot owns those columns and never reads them back. The reporter writes right after any roster event and every 5 minutes otherwise; a change stays pending until a write succeeds. Setup steps for the bot owner and officers are in the README.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues on Dad-0ps/onPoint via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
