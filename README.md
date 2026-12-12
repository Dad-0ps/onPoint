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
- **`/track battle <clan> [battle]`** — Read the clan's Scores from a named Battle (e.g. `ChristmasRngBattle2026`) when the PS99 API is stuck on an old one. Leave `battle` out to clear it and follow the API again. Needs Manage Server.
- **`/track list`** — Show all tracked clans, their settings, and active/paused status.
- **`/slot add|partner-add|partner-remove|rename|remove`** — Register and edit Slots and their Slot Partners (Manage Server only).
- **`/slot candidates <clan> <n>`** — Set how many Cycle Candidates the clan flags from day 3 of a Battle (1–100, default 10).
- **`/slot sheet <clan> <url>`** — Link a Roster Sheet (see below).
- **`/slot list <clan>`** — Show every Slot with its Holder, Score, Time Held and Cycle Candidates, plus the Roster Sheet link. Only you see the reply.

## Setup

1. Create a Discord bot at https://discord.com/developers/applications
   - Enable the **Message Content** privileged intent under Bot settings
   - Under OAuth2, enable `bot` and `applications.commands` scopes
   - Grant `Send Messages`, `Attach Files`, and `Read Message History` permissions
2. Copy `.env.example` to `.env` and fill in values:
   ```
   cp .env.example .env
   ```
   The database is a local SQLite file, created on first run at `DB_PATH` (default `onpoint.db`). No database server is needed.
3. Build and run:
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
| `DB_PATH` | `onpoint.db` | Path to the local SQLite database file |
| `GOOGLE_SERVICE_ACCOUNT_JSON` | (empty: off) | Google service account key for Roster Sheets: a path to the JSON key file, or the JSON itself |

## Roster Sheet

OnPoint can keep a Google Sheet per clan up to date with the roster, on a tab named after the current Battle:

- **Columns A–F, the roster:** every Slot with its Holder, Score, Time Held, status (Vacant or Overlapping) and Cycle Candidate flag. Vacant Slots come first, then Cycle Candidates, then everyone else, each lowest Score first.
- **Columns H–L, the Cycle history:** each Cycle in the Battle, newest first, with when it happened, the Slot, who left, the Score they gave up and who joined.

It rewrites the tab right after anyone joins, leaves or Cycles, and every 5 minutes otherwise. Past Battles' tabs are left as they were, so each keeps its own history. The bot owns columns A–F and H–L: edits there are overwritten, never read back. Column G and everything past L are free for officers' notes.

### One-time setup (bot owner)

1. In the [Google Cloud console](https://console.cloud.google.com/), create a project (or pick one) and enable the **Google Sheets API**.
2. Under **IAM & Admin → Service Accounts**, create a service account. It needs no roles.
3. On the service account, open **Keys → Add key → Create new key → JSON**, and save the file somewhere private next to the bot.
4. Set `GOOGLE_SERVICE_ACCOUNT_JSON` in `.env` to that file's path, and restart the bot. The log shows the address to share sheets with: `Roster Sheets enabled; share sheets with …@….iam.gserviceaccount.com`.

Keep the key file private: anyone with it can edit every sheet shared with the service account.

### Linking a sheet (officers)

1. Create a Google Sheet in your own Drive. You own it and decide who else can see it.
2. **Share** it with the service account's email (ask the bot owner for it) as an **Editor**.
3. In Discord, run `/slot sheet <clan> <sheet URL>`. OnPoint writes the current Battle's tab straight away. If it can't, it tells you why: usually the sheet isn't shared with the service account as an Editor.

`/slot list` includes a link to the linked sheet.

## How it works

- Battle points come from the PS99 legacy API (`/api/clan/{name}`), looking up the active battle's `PointContributions`.
- Display names are resolved via the Roblox Users API in batches and cached in SQLite to reduce API calls.
- PPM tracking runs in the background, polling the top N clans and storing snapshots in SQLite.
- Everything is stored in one local SQLite file (WAL mode). The schema is migrated automatically on start.
- Report images are generated with [fogleman/gg](https://github.com/fogleman/gg) and posted as PNG attachments.
- Messages are split into chunks of 25 members to stay under Discord's 2000-character limit.

## APIs used

- [PS99 Public API](https://github.com/BIG-Games-LLC/ps99-public-api-docs) — clan data, battle info, clan leaderboard
- [Roblox Users API](https://users.roblox.com/docs) — display name resolution
- [Roblox Thumbnails API](https://thumbnails.roblox.com/docs) — avatar headshots for member notifications
- [Google Sheets API](https://developers.google.com/sheets/api) — Roster Sheets (optional)
