package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	_ "modernc.org/sqlite"
)

const (
	ps99Base  = "https://ps99.biggamesapi.io"
	robloxAPI = "https://users.roblox.com/v1/users"
)

var client = &http.Client{Timeout: 15 * time.Second}

type APIResponse struct {
	Status string   `json:"status"`
	Data   ClanData `json:"data"`
}

type ClanData struct {
	Owner   int64 `json:"Owner"`
	Members []struct {
		UserID int64 `json:"UserID"`
	} `json:"Members"`
}

type RobloxRequest struct {
	UserIDs            []int64 `json:"userIds"`
	ExcludeBannedUsers bool    `json:"excludeBannedUsers"`
}

type RobloxResponse struct {
	Data []struct {
		ID          int64  `json:"id"`
		DisplayName string `json:"displayName"`
	} `json:"data"`
}

func main() {
	godotenv.Load()

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "onpoint.db"
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "turso: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	// Ensure table exists
	db.Exec(`CREATE TABLE IF NOT EXISTS player_names (
		user_id      INTEGER PRIMARY KEY,
		display_name TEXT NOT NULL,
		updated_at   INTEGER NOT NULL
	)`)

	clans := os.Args[1:]
	if len(clans) == 0 {
		clans = []string{"0fcl", "1fcl"}
	}

	allIDs := make(map[int64]bool)

	for _, clan := range clans {
		fmt.Printf("Fetching members for %s...\n", clan)
		resp, err := client.Get(fmt.Sprintf("%s/api/clan/%s", ps99Base, clan))
		if err != nil {
			fmt.Fprintf(os.Stderr, "  error fetching %s: %v\n", clan, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var apiResp APIResponse
		if err := json.Unmarshal(body, &apiResp); err != nil {
			fmt.Fprintf(os.Stderr, "  error parsing %s: %v\n", clan, err)
			continue
		}

		if apiResp.Data.Owner != 0 {
			allIDs[apiResp.Data.Owner] = true
		}
		for _, m := range apiResp.Data.Members {
			allIDs[m.UserID] = true
		}
		total := len(apiResp.Data.Members)
		if apiResp.Data.Owner != 0 {
			total++
		}
		fmt.Printf("  %d members (including owner)\n", total)
	}

	ids := make([]int64, 0, len(allIDs))
	for id := range allIDs {
		ids = append(ids, id)
	}
	fmt.Printf("\n%d unique user IDs to resolve\n", len(ids))

	// Resolve in batches of 100 with a delay to avoid rate limits
	names := make(map[int64]string)
	for i := 0; i < len(ids); i += 100 {
		end := i + 100
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[i:end]

		reqBody, _ := json.Marshal(RobloxRequest{UserIDs: batch, ExcludeBannedUsers: false})
		resp, err := client.Post(robloxAPI, "application/json", strings.NewReader(string(reqBody)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "  batch %d-%d error: %v\n", i, end, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != 200 {
			fmt.Fprintf(os.Stderr, "  batch %d-%d HTTP %d, retrying in 15s...\n", i, end, resp.StatusCode)
			time.Sleep(15 * time.Second)
			resp, err = client.Post(robloxAPI, "application/json", strings.NewReader(string(reqBody)))
			if err != nil {
				continue
			}
			body, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 200 {
				fmt.Fprintf(os.Stderr, "  batch %d-%d retry failed\n", i, end)
				continue
			}
		}

		var robloxResp RobloxResponse
		if err := json.Unmarshal(body, &robloxResp); err != nil {
			fmt.Fprintf(os.Stderr, "  batch %d-%d parse error: %v\n", i, end, err)
			continue
		}

		for _, u := range robloxResp.Data {
			names[u.ID] = u.DisplayName
		}

		fmt.Printf("  resolved %d-%d (%d names so far)\n", i, end, len(names))
		time.Sleep(10 * time.Second)
	}

	fmt.Printf("\nWriting %d names to database...\n", len(names))
	now := time.Now().Unix()

	tx, err := db.Begin()
	if err != nil {
		fmt.Fprintf(os.Stderr, "begin tx: %v\n", err)
		os.Exit(1)
	}

	stmt, err := tx.Prepare(`INSERT INTO player_names (user_id, display_name, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET display_name = excluded.display_name, updated_at = excluded.updated_at`)
	if err != nil {
		tx.Rollback()
		fmt.Fprintf(os.Stderr, "prepare: %v\n", err)
		os.Exit(1)
	}

	for id, name := range names {
		if _, err := stmt.Exec(id, name, now); err != nil {
			fmt.Fprintf(os.Stderr, "  insert %d (%s): %v\n", id, name, err)
		}
	}
	stmt.Close()

	if err := tx.Commit(); err != nil {
		fmt.Fprintf(os.Stderr, "commit: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Done — %d names cached.\n", len(names))
}
