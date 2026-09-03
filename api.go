package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	ps99Base  = "https://ps99.biggamesapi.io"
	robloxAPI = "https://users.roblox.com/v1/users"
)

var httpClient = &http.Client{Timeout: 15 * time.Second}

type APIResponse[T any] struct {
	Status string `json:"status"`
	Data   T      `json:"data"`
}

// Legacy /api/clan/{name} response
type ClanData struct {
	Name           string                  `json:"Name"`
	Icon           string                  `json:"Icon"`
	Members        []ClanMember            `json:"Members"`
	MemberCapacity int                     `json:"MemberCapacity"`
	CountryCode    string                  `json:"CountryCode"`
	Battles        map[string]ClanBattle   `json:"Battles"`
	GoldMedals     int                     `json:"GoldMedals"`
	SilverMedals   int                     `json:"SilverMedals"`
	BronzeMedals   int                     `json:"BronzeMedals"`
}

type ClanBattle struct {
	BattleID           string               `json:"BattleID"`
	Points             int64                `json:"Points"`
	PointContributions []BattleContribution `json:"PointContributions"`
}

type ClanMember struct {
	UserID          int64 `json:"UserID"`
	PermissionLevel int   `json:"PermissionLevel"`
	JoinTime        int64 `json:"JoinTime"`
}

type BattleContribution struct {
	UserID int64 `json:"UserID"`
	Points int64 `json:"Points"`
}

// Legacy /api/clans paginated response
type ClanListEntry struct {
	Name              string `json:"Name"`
	Icon              string `json:"Icon"`
	Members           int    `json:"Members"`
	MemberCapacity    int    `json:"MemberCapacity"`
	DepositedDiamonds int64  `json:"DepositedDiamonds"`
	CountryCode       string `json:"CountryCode"`
	Points            int64  `json:"Points"`
}

// Legacy /api/activeClanBattle response
type ActiveBattleData struct {
	ConfigName string `json:"configName"`
}

// Roblox user resolution
type RobloxUserRequest struct {
	UserIDs            []int64 `json:"userIds"`
	ExcludeBannedUsers bool    `json:"excludeBannedUsers"`
}

type RobloxUser struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

type RobloxUserResponse struct {
	Data []RobloxUser `json:"data"`
}

func fetchJSON[T any](url string) (*T, error) {
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	var apiResp APIResponse[T]
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}

	if apiResp.Status != "ok" {
		return nil, fmt.Errorf("API error: %s", string(body))
	}

	return &apiResp.Data, nil
}

func FetchClan(name string) (*ClanData, error) {
	return fetchJSON[ClanData](fmt.Sprintf("%s/api/clan/%s", ps99Base, name))
}

func FetchClans(page, pageSize int) ([]ClanListEntry, error) {
	url := fmt.Sprintf("%s/api/clans?page=%d&pageSize=%d&sort=Points&sortOrder=desc", ps99Base, page, pageSize)
	result, err := fetchJSON[[]ClanListEntry](url)
	if err != nil {
		return nil, err
	}
	return *result, nil
}

func FetchActiveBattle() (*ActiveBattleData, error) {
	return fetchJSON[ActiveBattleData](fmt.Sprintf("%s/api/activeClanBattle", ps99Base))
}

func ResolveDisplayNames(userIDs []int64) (map[int64]string, error) {
	result := make(map[int64]string)
	if len(userIDs) == 0 {
		return result, nil
	}

	// Roblox API accepts max 100 users per request
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error

	for i := 0; i < len(userIDs); i += 100 {
		end := i + 100
		if end > len(userIDs) {
			end = len(userIDs)
		}
		batch := userIDs[i:end]

		wg.Add(1)
		go func(ids []int64) {
			defer wg.Done()

			reqBody := RobloxUserRequest{
				UserIDs:            ids,
				ExcludeBannedUsers: false,
			}
			bodyBytes, err := json.Marshal(reqBody)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			resp, err := httpClient.Post(robloxAPI, "application/json", strings.NewReader(string(bodyBytes)))
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			defer resp.Body.Close()

			body, err := io.ReadAll(resp.Body)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			var robloxResp RobloxUserResponse
			if err := json.Unmarshal(body, &robloxResp); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}

			mu.Lock()
			for _, u := range robloxResp.Data {
				result[u.ID] = u.DisplayName
			}
			mu.Unlock()
		}(batch)
	}

	wg.Wait()
	return result, firstErr
}
