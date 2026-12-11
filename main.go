package main

import (
	"context"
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

	db, err := OpenDB(cfg)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	tracker := NewTracker(db, cfg)

	dg, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		log.Fatalf("discord session: %v", err)
	}

	dg.Identify.Intents = discordgo.IntentsGuildMessages | discordgo.IntentsDirectMessages | discordgo.IntentsMessageContent

	var sheetsClient *SheetsClient
	if cfg.GoogleServiceAccount != "" {
		sheetsClient, err = NewSheetsClient(context.Background(), cfg.GoogleServiceAccount)
		if err != nil {
			log.Printf("Roster Sheets disabled: %v", err)
		} else {
			log.Printf("Roster Sheets enabled; share sheets with %s", sheetsClient.Email)
		}
	}

	NewBot(dg, cfg, tracker, db)
	RegisterSlashCommands(dg, db)
	RegisterSlotCommands(dg, db, sheetsClient)
	RegisterLeagueCommand(dg)

	if err := dg.Open(); err != nil {
		log.Fatalf("discord open: %v", err)
	}
	defer dg.Close()

	tracker.Start()
	defer tracker.Stop()

	reporter := NewReporter(dg, db, tracker, sheetsClient, cfg)
	reporter.Start()
	defer reporter.Stop()

	log.Printf("notbangbot is running. Default clan: %s, tracking top %d clans every %ds",
		cfg.DefaultClan, cfg.TrackerClans, cfg.TrackerIntervalSec)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Println("shutting down")
}
