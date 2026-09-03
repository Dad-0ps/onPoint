package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/bwmarrin/discordgo"
)

func main() {
	cfg, err := LoadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if cfg.DiscordToken == "" {
		fmt.Fprintln(os.Stderr, "DISCORD_TOKEN not set. Copy .env.example to .env and fill it in.")
		os.Exit(1)
	}

	tracker, err := NewTracker(cfg)
	if err != nil {
		log.Fatalf("tracker: %v", err)
	}

	dg, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		log.Fatalf("discord session: %v", err)
	}

	dg.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsDirectMessages | discordgo.IntentsMessageContent

	NewBot(dg, cfg, tracker)

	if err := dg.Open(); err != nil {
		log.Fatalf("discord open: %v", err)
	}
	defer dg.Close()

	tracker.Start()
	defer tracker.Stop()

	log.Printf("notbangbot is running. Default clan: %s, tracking top %d clans every %ds",
		cfg.DefaultClan, cfg.TrackerClans, cfg.TrackerIntervalSec)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Println("shutting down")
}
