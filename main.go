package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type EmbyResponse struct {
	Items            []EmbyItem `json:"Items"`
	TotalRecordCount int        `json:"TotalRecordCount"`
}

type EmbyItem struct {
	Name              string            `json:"Name"`
	ID                string            `json:"Id"`
	Path              string            `json:"Path"`
	RunTimeTicks      int64             `json:"RunTimeTicks"`
	ProductionYear    int               `json:"ProductionYear"`
	ProviderIds       map[string]string `json:"ProviderIds"`
	Type              string            `json:"Type"`
	MediaType         string            `json:"MediaType"`
	SeriesName        string            `json:"SeriesName"`
	SeriesId          string            `json:"SeriesId"`
	SeasonName        string            `json:"SeasonName"`
	IndexNumber       *int              `json:"IndexNumber"`
	ParentIndexNumber *int              `json:"ParentIndexNumber"`
}

type AuthResponse struct {
	AccessToken string `json:"AccessToken"`
	User        struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	} `json:"User"`
}

type DuplicateGroup struct {
	TMDB   string
	Name   string
	Year   int
	Label  string // display label for the group
	Items  []EmbyItem
	Keep   EmbyItem
	Remove []EmbyItem
}

func main() {
	serverURL := flag.String("server", "http://10.0.0.151:8096", "Emby server URL")
	apiKey := flag.String("apikey", "", "Emby API key (for reading library)")
	username := flag.String("username", "", "Emby username (required for deletion)")
	password := flag.String("password", "", "Emby password (required for deletion)")
	dryRun := flag.Bool("dry-run", true, "List duplicates without deleting (default: true)")
	minRuntime := flag.Float64("min-runtime", 0, "Minimum runtime in minutes to consider a valid copy (0 = no filter)")
	itemType := flag.String("type", "movie", "Library type to deduplicate: movie or tv")
	seriesFilter := flag.String("series", "", "Filter TV episodes to this series name (substring match)")
	flag.Parse()

	if *apiKey == "" {
		fmt.Fprintln(os.Stderr, "Error: -apikey is required")
		fmt.Fprintln(os.Stderr, "Usage: emby-dedup -apikey KEY [-type movie|tv] -username USER -password PASS [-dry-run=false]")
		os.Exit(1)
	}

	if *itemType != "movie" && *itemType != "tv" {
		fmt.Fprintln(os.Stderr, "Error: -type must be 'movie' or 'tv'")
		os.Exit(1)
	}

	fmt.Printf("Connecting to Emby at %s...\n", *serverURL)

	var groups []DuplicateGroup

	switch *itemType {
	case "movie":
		items, err := fetchAllMovies(*serverURL, *apiKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error fetching movies: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Fetched %d movies from library\n\n", len(items))
		groups = detectMovieDuplicates(items, *minRuntime)

	case "tv":
		items, err := fetchAllEpisodes(*serverURL, *apiKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error fetching episodes: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Fetched %d episodes from library\n", len(items))
		if *seriesFilter != "" {
			var filtered []EmbyItem
			for _, item := range items {
				if strings.Contains(strings.ToLower(item.SeriesName), strings.ToLower(*seriesFilter)) {
					filtered = append(filtered, item)
				}
			}
			fmt.Printf("Filtered to %d episodes matching %q\n", len(filtered), *seriesFilter)
			items = filtered
		}
		fmt.Println()
		groups = detectTVDuplicates(items, *minRuntime)
	}

	if len(groups) == 0 {
		fmt.Println("No duplicates found!")
		return
	}

	// Print summary
	totalRemove := 0
	for _, g := range groups {
		totalRemove += len(g.Remove)
	}
	fmt.Printf("Found %d duplicate groups (%d items to remove)\n\n", len(groups), totalRemove)

	// Print details
	for i, g := range groups {
		fmt.Printf("[%d] %s\n", i+1, g.Label)
		fmt.Printf("  KEEP:   EmbyID=%-8s %6.1fmin  %s\n", g.Keep.ID, ticksToMin(g.Keep.RunTimeTicks), g.Keep.Path)
		for _, r := range g.Remove {
			fmt.Printf("  DELETE: EmbyID=%-8s %6.1fmin  %s\n", r.ID, ticksToMin(r.RunTimeTicks), r.Path)
		}
		fmt.Println()
	}

	if *dryRun {
		fmt.Println("=== DRY RUN MODE - no deletions performed ===")
		fmt.Println("Run with -dry-run=false -username USER -password PASS to delete duplicates")
		return
	}

	// For deletion, we need user auth (API key alone returns 400)
	if *username == "" || *password == "" {
		fmt.Fprintln(os.Stderr, "Error: -username and -password are required for deletion")
		os.Exit(1)
	}

	// Authenticate to get session token
	fmt.Printf("Authenticating as %s...\n", *username)
	sessionToken, err := authenticate(*serverURL, *username, *password)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Authentication failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Authenticated successfully")

	// Confirm before deleting
	fmt.Printf("\nAbout to delete %d duplicate items (files will be removed from disk). Type 'yes' to confirm: ", totalRemove)
	var confirm string
	fmt.Scanln(&confirm)
	if strings.ToLower(strings.TrimSpace(confirm)) != "yes" {
		fmt.Println("Aborted.")
		return
	}

	// Delete duplicates
	deleted := 0
	failed := 0
	for _, g := range groups {
		for _, r := range g.Remove {
			fmt.Printf("Deleting: %s (EmbyID=%s) ... ", r.Path, r.ID)
			err := deleteItem(*serverURL, sessionToken, r.ID)
			if err != nil {
				fmt.Printf("FAILED: %v\n", err)
				failed++
			} else {
				fmt.Println("OK")
				deleted++
			}
			time.Sleep(200 * time.Millisecond)
		}
	}

	fmt.Printf("\nDone. Deleted: %d, Failed: %d\n", deleted, failed)
}

func authenticate(serverURL, username, password string) (string, error) {
	authURL := fmt.Sprintf("%s/emby/Users/AuthenticateByName", serverURL)
	body, _ := json.Marshal(map[string]string{
		"Username": username,
		"Pw":       password,
	})

	req, err := http.NewRequest("POST", authURL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Emby-Authorization", `MediaBrowser Client="EmbyDedup", Device="CLI", DeviceId="emby-dedup-cli", Version="1.0"`)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	var authResp AuthResponse
	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
		return "", fmt.Errorf("decoding auth response: %w", err)
	}
	return authResp.AccessToken, nil
}

func fetchAllMovies(serverURL, apiKey string) ([]EmbyItem, error) {
	countURL := fmt.Sprintf("%s/emby/Items?IncludeItemTypes=Movie&Recursive=true&Fields=Path,ProductionYear,ProviderIds&Limit=0", serverURL)
	countResp, err := doEmbyGet(countURL, apiKey)
	if err != nil {
		return nil, fmt.Errorf("getting count: %w", err)
	}
	total := countResp.TotalRecordCount
	fmt.Printf("Total movies in library: %d\n", total)

	var allItems []EmbyItem
	batchSize := 500
	for start := 0; start < total; start += batchSize {
		fetchURL := fmt.Sprintf("%s/emby/Items?IncludeItemTypes=Movie&Recursive=true&Fields=Path,ProductionYear,ProviderIds&StartIndex=%d&Limit=%d",
			serverURL, start, batchSize)
		resp, err := doEmbyGet(fetchURL, apiKey)
		if err != nil {
			return nil, fmt.Errorf("fetching batch at %d: %w", start, err)
		}
		allItems = append(allItems, resp.Items...)
		fmt.Printf("  Fetched %d/%d\n", len(allItems), total)
	}
	return allItems, nil
}

func fetchAllEpisodes(serverURL, apiKey string) ([]EmbyItem, error) {
	fields := "Path,SeriesName,SeasonName,IndexNumber,ParentIndexNumber,ProviderIds"
	countURL := fmt.Sprintf("%s/emby/Items?IncludeItemTypes=Episode&Recursive=true&Fields=%s&Limit=0", serverURL, fields)
	countResp, err := doEmbyGet(countURL, apiKey)
	if err != nil {
		return nil, fmt.Errorf("getting count: %w", err)
	}
	total := countResp.TotalRecordCount
	fmt.Printf("Total episodes in library: %d\n", total)

	var allItems []EmbyItem
	batchSize := 500
	for start := 0; start < total; start += batchSize {
		fetchURL := fmt.Sprintf("%s/emby/Items?IncludeItemTypes=Episode&Recursive=true&Fields=%s&StartIndex=%d&Limit=%d",
			serverURL, fields, start, batchSize)
		resp, err := doEmbyGet(fetchURL, apiKey)
		if err != nil {
			return nil, fmt.Errorf("fetching batch at %d: %w", start, err)
		}
		allItems = append(allItems, resp.Items...)
		fmt.Printf("  Fetched %d/%d\n", len(allItems), total)
	}
	return allItems, nil
}

func doEmbyGet(rawURL, apiKey string) (*EmbyResponse, error) {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Emby-Token", apiKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	var result EmbyResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return &result, nil
}

func detectMovieDuplicates(items []EmbyItem, minRuntime float64) []DuplicateGroup {
	byTMDB := make(map[string][]EmbyItem)
	for _, item := range items {
		tmdb := item.ProviderIds["Tmdb"]
		if tmdb == "" {
			continue
		}
		if minRuntime > 0 && ticksToMin(item.RunTimeTicks) < minRuntime {
			continue
		}
		byTMDB[tmdb] = append(byTMDB[tmdb], item)
	}

	var groups []DuplicateGroup
	for tmdb, copies := range byTMDB {
		if len(copies) < 2 {
			continue
		}

		// Sort by runtime descending - keep the longest (most complete) copy
		sort.Slice(copies, func(i, j int) bool {
			return copies[i].RunTimeTicks > copies[j].RunTimeTicks
		})

		groups = append(groups, DuplicateGroup{
			TMDB:   tmdb,
			Name:   copies[0].Name,
			Year:   copies[0].ProductionYear,
			Label:  fmt.Sprintf("%s (%d) [TMDB: %s]", copies[0].Name, copies[0].ProductionYear, tmdb),
			Items:  copies,
			Keep:   copies[0],
			Remove: copies[1:],
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
	})

	return groups
}

func detectTVDuplicates(items []EmbyItem, minRuntime float64) []DuplicateGroup {
	byKey := make(map[string][]EmbyItem)

	for _, item := range items {
		if minRuntime > 0 && ticksToMin(item.RunTimeTicks) < minRuntime {
			continue
		}

		key := episodeGroupKey(item)
		if key == "" {
			continue
		}
		byKey[key] = append(byKey[key], item)
	}

	var groups []DuplicateGroup
	for _, copies := range byKey {
		if len(copies) < 2 {
			continue
		}

		// Sort by runtime descending - keep the longest (most complete) copy
		sort.Slice(copies, func(i, j int) bool {
			return copies[i].RunTimeTicks > copies[j].RunTimeTicks
		})

		groups = append(groups, DuplicateGroup{
			Name:   copies[0].SeriesName,
			Label:  episodeLabel(copies[0]),
			Items:  copies,
			Keep:   copies[0],
			Remove: copies[1:],
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Name != groups[j].Name {
			return strings.ToLower(groups[i].Name) < strings.ToLower(groups[j].Name)
		}
		return groups[i].Label < groups[j].Label
	})

	return groups
}

// episodeGroupKey returns a dedup key for an episode using a priority hierarchy:
// 1. Tvdb provider ID (most reliable unique episode identifier)
// 2. SeriesId + season number + episode number
// 3. SeriesName + episode Name (for specials without season/episode numbers)
func episodeGroupKey(item EmbyItem) string {
	if tvdb := item.ProviderIds["Tvdb"]; tvdb != "" {
		return "tvdb:" + tvdb
	}

	if item.SeriesId != "" && item.ParentIndexNumber != nil && item.IndexNumber != nil {
		return fmt.Sprintf("series:%s:s%de%d", item.SeriesId, *item.ParentIndexNumber, *item.IndexNumber)
	}

	if item.SeriesName != "" && item.Name != "" {
		return fmt.Sprintf("name:%s:%s", item.SeriesName, item.Name)
	}

	return ""
}

// episodeLabel returns a display label like "Series Name - S02E10 - Episode Title"
func episodeLabel(item EmbyItem) string {
	var parts []string
	parts = append(parts, item.SeriesName)

	if item.ParentIndexNumber != nil && item.IndexNumber != nil {
		parts = append(parts, fmt.Sprintf("S%02dE%02d", *item.ParentIndexNumber, *item.IndexNumber))
	} else if item.SeasonName != "" {
		parts = append(parts, item.SeasonName)
	}

	parts = append(parts, item.Name)
	return strings.Join(parts, " - ")
}

func deleteItem(serverURL, sessionToken, itemID string) error {
	delURL := fmt.Sprintf("%s/emby/Items/%s", serverURL, itemID)

	req, err := http.NewRequest("DELETE", delURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Emby-Token", sessionToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func ticksToMin(ticks int64) float64 {
	return float64(ticks) / 600000000.0
}
