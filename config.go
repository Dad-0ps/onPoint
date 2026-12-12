package main

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	DiscordToken       string
	DefaultClan        string
	TrackerClans       int
	TrackerIntervalSec int
	DBPath             string
	// GoogleServiceAccount is the service account key for Roster Sheets:
	// a path to its JSON file or the JSON itself. Empty disables sheets.
	GoogleServiceAccount string
	// BattleOverride, when set, is the Battle every clan's Scores are read
	// from, whatever the API says is active. Clear it once the API catches up.
	BattleOverride string
}

func LoadConfig() (*Config, error) {
	godotenv.Load()

	cfg := &Config{
		DiscordToken:       os.Getenv("DISCORD_TOKEN"),
		DefaultClan:        envOrDefault("DEFAULT_CLAN", "0fcl"),
		TrackerClans:       envInt("TRACKER_CLANS", 50),
		TrackerIntervalSec: envInt("TRACKER_INTERVAL_SECONDS", 180),
		DBPath:             envOrDefault("DB_PATH", "onpoint.db"),

		GoogleServiceAccount: os.Getenv("GOOGLE_SERVICE_ACCOUNT_JSON"),
		BattleOverride:       strings.TrimSpace(os.Getenv("BATTLE_ID")),
	}

	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
