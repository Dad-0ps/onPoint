# notbangbot

Discord bot for tracking Pet Simulator 99 clan battle points per member.

## Features

- **`!battle [clan]` / `!!battle [clan]`** — Show each member's battle points for the active clan battle. `!` gives a wide desktop-friendly format, `!!` gives a compact mobile-friendly format.
- **`!movers [clan]` / `!!movers [clan]`** — Same data sorted by points per minute (PPM).
- **`!clans [range]` / `!!clans [range]`** — Clan leaderboard by all-time points. Supports ranges like `10` (top 10) or `11-20`.
- **`!us` / `!!us`** — Shortcut for `!battle` on the default clan.
- **`!help` / `!!help`** — Command list.

## Setup

1. Create a Discord bot at https://discord.com/developers/applications
   - Enable the **Message Content** privileged intent under Bot settings
   - Invite it to your server with `Send Messages` and `Read Message History` permissions
2. Copy `.env.example` to `.env` and fill in your bot token:
   ```
   cp .env.example .env
   ```
3. Build and run:
   ```
   go build && ./notbangbot
   ```

## Configuration

| Variable | Default | Description |
|---|---|---|
| `DISCORD_TOKEN` | (required) | Discord bot token |
| `DEFAULT_CLAN` | `0fcl` | Clan used by `!us` and when no clan argument is given |
| `TRACKER_CLANS` | `50` | Number of top clans to poll for PPM tracking |
| `TRACKER_INTERVAL_SECONDS` | `180` | Seconds between PPM tracking polls |

## How it works

- Battle points come from the PS99 legacy API (`/api/clan/{name}`), looking up the active battle's `PointContributions`.
- Display names are resolved via the Roblox Users API in batches.
- PPM tracking runs in the background, polling the top N clans every 3 minutes and storing snapshots in a local SQLite database (`notbangbot.db`).
- Messages are split into chunks of 25 members to stay under Discord's 2000-character limit.

## APIs used

- [PS99 Public API](https://github.com/BIG-Games-LLC/ps99-public-api-docs) — clan data, battle info, clan leaderboard
- [Roblox Users API](https://users.roblox.com/docs) — display name resolution
