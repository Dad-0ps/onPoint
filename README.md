# notbangbot

Discord bot for tracking Pet Simulator 99 clan battle points per member.

## Features

### Text Commands
- **`!battle [clan]` / `!!battle [clan]`** — Show each member's battle points. `!` = wide (desktop), `!!` = compact (mobile).
- **`!movers [clan]` / `!!movers [clan]`** — Members sorted by points per minute (PPM).
- **`!clans [range]` / `!!clans [range]`** — Clan leaderboard. Supports `10` (top 10) or `11-20` (range).
- **`!us` / `!!us`** — Shortcut for default clan battle info.
- **`!help` / `!!help`** — Command list.

### Automated Reports
- **Periodic report images** — Styled clan report cards posted every 30 minutes (configurable), showing all members, points gained, active/offline status, and clan rank.
- **Rank change alerts** — When a tracked clan's leaderboard position changes, a rank change image is posted to a separate alert channel.
- **Member join/leave notifications** — Detects when players join or leave a tracked clan and posts styled notification images with Roblox avatars to a configurable channel.

### Slash Commands
- **`/track add <clan> <report_channel> <rank_channel> [member_channel] [interval]`** — Start tracking a clan with periodic reports, rank alerts, and optional member join/leave notifications.
- **`/track remove <clan>`** — Stop tracking a clan entirely (removes all config).
- **`/track pause <clan>`** — Pause battle reports and rank alerts (member tracking continues).
- **`/track resume <clan>`** — Resume battle reports and rank alerts.
- **`/track list`** — Show all tracked clans, their settings, and active/paused status.

## Setup

1. Create a Discord bot at https://discord.com/developers/applications
   - Enable the **Message Content** privileged intent under Bot settings
   - Under OAuth2, enable `bot` and `applications.commands` scopes
   - Grant `Send Messages`, `Attach Files`, and `Read Message History` permissions
2. Create a Turso database:
   ```bash
   turso db create notbangbot
   ```
   Or import an existing SQLite file:
   ```bash
   turso db create notbangbot --from-file notbangbot.db
   ```
3. Copy `.env.example` to `.env` and fill in values:
   ```
   cp .env.example .env
   ```
4. Build and run:
   ```
   go build && ./notbangbot
   ```

## Configuration

| Variable | Default | Description |
|---|---|---|
| `DISCORD_TOKEN` | (required) | Discord bot token |
| `DEFAULT_CLAN` | `0fcl` | Clan used by `!us` and when no clan argument given |
| `TRACKER_CLANS` | `50` | Number of top clans to poll for PPM tracking |
| `TRACKER_INTERVAL_SECONDS` | `180` | Seconds between PPM tracking polls |
| `TURSO_URL` | (required) | Turso database URL |
| `TURSO_AUTH_TOKEN` | (required) | Turso auth token |

## How it works

- Battle points come from the PS99 legacy API (`/api/clan/{name}`), looking up the active battle's `PointContributions`.
- Display names are resolved via the Roblox Users API in batches and cached in Turso to reduce API calls.
- PPM tracking runs in the background, polling the top N clans and storing snapshots in Turso.
- Turso is accessed via direct HTTP connection — no local replica or sync overhead.
- Report images are generated with [fogleman/gg](https://github.com/fogleman/gg) and posted as PNG attachments.
- Messages are split into chunks of 25 members to stay under Discord's 2000-character limit.

## APIs used

- [PS99 Public API](https://github.com/BIG-Games-LLC/ps99-public-api-docs) — clan data, battle info, clan leaderboard
- [Roblox Users API](https://users.roblox.com/docs) — display name resolution
- [Roblox Thumbnails API](https://thumbnails.roblox.com/docs) — avatar headshots for member notifications
- [Turso](https://turso.tech) — managed SQLite for persistent storage
