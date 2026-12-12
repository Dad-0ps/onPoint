package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	ps99Base       = "https://ps99.biggamesapi.io"
	robloxAPI      = "https://users.roblox.com/v1/users"
	robloxAvatarAPI = "https://thumbnails.roblox.com/v1/users/avatar-headshot"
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
	Owner          int64                   `json:"Owner"`
	Members        []ClanMember            `json:"Members"`
	MemberCapacity int                     `json:"MemberCapacity"`
	CountryCode    string                  `json:"CountryCode"`
	Battles        map[string]ClanBattle   `json:"Battles"`
	GoldMedals     int                     `json:"GoldMedals"`
	SilverMedals   int                     `json:"SilverMedals"`
	BronzeMedals   int                     `json:"BronzeMedals"`

	// BattleOrder is the Battles' keys as the API lists them, oldest
	// first. Set when decoding; see ClanData.UnmarshalJSON.
	BattleOrder []string `json:"-"`
}

// AllMemberIDs returns all member user IDs including the owner.
func (c *ClanData) AllMemberIDs() []int64 {
	ids := make([]int64, 0, len(c.Members)+1)
	if c.Owner != 0 {
		ids = append(ids, c.Owner)
	}
	for _, m := range c.Members {
		ids = append(ids, m.UserID)
	}
	return ids
}

// TotalMembers returns the total member count including the owner.
func (c *ClanData) TotalMembers() int {
	n := len(c.Members)
	if c.Owner != 0 {
		n++
	}
	return n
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
	ConfigData struct {
		StartTime  int64 `json:"StartTime"`  // Unix seconds; 0 if absent
		FinishTime int64 `json:"FinishTime"` // Unix seconds; 0 if absent
	} `json:"configData"`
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

// FetchAvatarHeadshot fetches a Roblox user's avatar headshot as a PNG image.
func FetchAvatarHeadshot(userID int64) (image.Image, error) {
	url := fmt.Sprintf("%s?userIds=%d&size=150x150&format=Png&isCircular=false", robloxAvatarAPI, userID)
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var result struct {
		Data []struct {
			ImageURL string `json:"imageUrl"`
			State    string `json:"state"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	if len(result.Data) == 0 || result.Data[0].ImageURL == "" {
		return nil, fmt.Errorf("no avatar for user %d", userID)
	}

	imgResp, err := httpClient.Get(result.Data[0].ImageURL)
	if err != nil {
		return nil, err
	}
	defer imgResp.Body.Close()

	img, _, err := image.Decode(imgResp.Body)
	return img, err
}

// CachedResolveDisplayNames checks the DB cache first, fetches missing names
// from the Roblox API, and stores any new results back to the cache.
func CachedResolveDisplayNames(db *sql.DB, userIDs []int64) map[int64]string {
	if len(userIDs) == 0 {
		return make(map[int64]string)
	}

	cached, err := GetCachedNames(db, userIDs)
	if err != nil {
		log.Printf("[api] cache read: %v", err)
		cached = make(map[int64]string)
	}

	var missing []int64
	for _, id := range userIDs {
		if _, ok := cached[id]; !ok {
			missing = append(missing, id)
		}
	}

	if len(missing) == 0 {
		return cached
	}

	fresh, err := ResolveDisplayNames(missing)
	if err != nil {
		log.Printf("[api] resolve %d names: %v", len(missing), err)
	}

	if len(fresh) > 0 {
		for id, name := range fresh {
			cached[id] = name
		}
		if err := SetCachedNames(db, fresh); err != nil {
			log.Printf("[api] cache write: %v", err)
		}
	}

	return cached
}

const robloxUsernamesAPI = "https://users.roblox.com/v1/usernames/users"

type robloxUsernameRequest struct {
	Usernames          []string `json:"usernames"`
	ExcludeBannedUsers bool     `json:"excludeBannedUsers"`
}

type robloxUsernameResponse struct {
	Data []struct {
		RequestedUsername string `json:"requestedUsername"`
		ID                int64  `json:"id"`
	} `json:"data"`
}

// ResolveUsernames looks up Roblox user IDs by username. The result is keyed
// by lowercased username; usernames that don't exist are absent.
func ResolveUsernames(usernames []string) (map[string]int64, error) {
	result := make(map[string]int64, len(usernames))
	for i := 0; i < len(usernames); i += 100 {
		end := min(i+100, len(usernames))
		body, err := json.Marshal(robloxUsernameRequest{Usernames: usernames[i:end]})
		if err != nil {
			return nil, err
		}

		resp, err := httpClient.Post(robloxUsernamesAPI, "application/json", strings.NewReader(string(body)))
		if err != nil {
			return nil, fmt.Errorf("request failed: %w", err)
		}
		respBody, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read body: %w", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
		}

		var decoded robloxUsernameResponse
		if err := json.Unmarshal(respBody, &decoded); err != nil {
			return nil, fmt.Errorf("decode: %w", err)
		}
		for _, u := range decoded.Data {
			result[strings.ToLower(u.RequestedUsername)] = u.ID
		}
	}
	return result, nil
}
