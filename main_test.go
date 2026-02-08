package main

import (
	"testing"
)

func intPtr(v int) *int { return &v }

func TestTicksToMin(t *testing.T) {
	tests := []struct {
		ticks    int64
		expected float64
	}{
		{0, 0},
		{600000000, 1.0},
		{36000000000, 60.0},
		{54000000000, 90.0},
	}
	for _, tt := range tests {
		got := ticksToMin(tt.ticks)
		if got != tt.expected {
			t.Errorf("ticksToMin(%d) = %f, want %f", tt.ticks, got, tt.expected)
		}
	}
}

func TestEpisodeGroupKey_TvdbPriority(t *testing.T) {
	item := EmbyItem{
		SeriesId:          "series-123",
		SeriesName:        "Test Show",
		Name:              "Episode 1",
		IndexNumber:       intPtr(1),
		ParentIndexNumber: intPtr(2),
		ProviderIds:       map[string]string{"Tvdb": "99999"},
	}
	got := episodeGroupKey(item)
	if got != "tvdb:99999" {
		t.Errorf("expected tvdb key, got %q", got)
	}
}

func TestEpisodeGroupKey_SeriesIdFallback(t *testing.T) {
	item := EmbyItem{
		SeriesId:          "series-123",
		SeriesName:        "Test Show",
		Name:              "Episode 1",
		IndexNumber:       intPtr(5),
		ParentIndexNumber: intPtr(3),
		ProviderIds:       map[string]string{},
	}
	got := episodeGroupKey(item)
	if got != "series:series-123:s3e5" {
		t.Errorf("expected series key, got %q", got)
	}
}

func TestEpisodeGroupKey_NameFallback(t *testing.T) {
	item := EmbyItem{
		SeriesName:  "Test Show",
		Name:        "Christmas Special",
		ProviderIds: map[string]string{},
	}
	got := episodeGroupKey(item)
	if got != "name:Test Show:Christmas Special" {
		t.Errorf("expected name key, got %q", got)
	}
}

func TestEpisodeGroupKey_Empty(t *testing.T) {
	item := EmbyItem{
		ProviderIds: map[string]string{},
	}
	got := episodeGroupKey(item)
	if got != "" {
		t.Errorf("expected empty key, got %q", got)
	}
}

func TestEpisodeLabel(t *testing.T) {
	tests := []struct {
		name     string
		item     EmbyItem
		expected string
	}{
		{
			name: "with season and episode",
			item: EmbyItem{
				SeriesName:        "Alan Carr's Epic Gameshow",
				Name:              "Play Your Cards Right",
				IndexNumber:       intPtr(10),
				ParentIndexNumber: intPtr(2),
			},
			expected: "Alan Carr's Epic Gameshow - S02E10 - Play Your Cards Right",
		},
		{
			name: "with season name only",
			item: EmbyItem{
				SeriesName: "Test Show",
				Name:       "Special Episode",
				SeasonName: "Specials",
			},
			expected: "Test Show - Specials - Special Episode",
		},
		{
			name: "no season info",
			item: EmbyItem{
				SeriesName: "Test Show",
				Name:       "Pilot",
			},
			expected: "Test Show - Pilot",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := episodeLabel(tt.item)
			if got != tt.expected {
				t.Errorf("episodeLabel() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestDetectMovieDuplicates(t *testing.T) {
	items := []EmbyItem{
		{Name: "Movie A", ID: "1", RunTimeTicks: 72000000000, ProductionYear: 2020, ProviderIds: map[string]string{"Tmdb": "100"}},
		{Name: "Movie A", ID: "2", RunTimeTicks: 70000000000, ProductionYear: 2020, ProviderIds: map[string]string{"Tmdb": "100"}},
		{Name: "Movie A", ID: "3", RunTimeTicks: 68000000000, ProductionYear: 2020, ProviderIds: map[string]string{"Tmdb": "100"}},
		{Name: "Movie B", ID: "4", RunTimeTicks: 60000000000, ProductionYear: 2019, ProviderIds: map[string]string{"Tmdb": "200"}},
		{Name: "Movie C", ID: "5", RunTimeTicks: 54000000000, ProductionYear: 2021, ProviderIds: map[string]string{"Tmdb": "300"}},
		{Name: "Movie C", ID: "6", RunTimeTicks: 52000000000, ProductionYear: 2021, ProviderIds: map[string]string{"Tmdb": "300"}},
	}

	groups := detectMovieDuplicates(items, 0)

	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}

	// Groups should be sorted alphabetically
	if groups[0].Name != "Movie A" {
		t.Errorf("first group should be Movie A, got %s", groups[0].Name)
	}
	if groups[1].Name != "Movie C" {
		t.Errorf("second group should be Movie C, got %s", groups[1].Name)
	}

	// Movie A: keep longest (ID=1), remove 2 others
	if groups[0].Keep.ID != "1" {
		t.Errorf("Movie A: should keep ID=1 (longest), got %s", groups[0].Keep.ID)
	}
	if len(groups[0].Remove) != 2 {
		t.Errorf("Movie A: should remove 2, got %d", len(groups[0].Remove))
	}

	// Movie C: keep longest (ID=5), remove 1
	if groups[1].Keep.ID != "5" {
		t.Errorf("Movie C: should keep ID=5 (longest), got %s", groups[1].Keep.ID)
	}
	if len(groups[1].Remove) != 1 {
		t.Errorf("Movie C: should remove 1, got %d", len(groups[1].Remove))
	}
}

func TestDetectMovieDuplicates_MinRuntime(t *testing.T) {
	items := []EmbyItem{
		{Name: "Movie A", ID: "1", RunTimeTicks: 72000000000, ProviderIds: map[string]string{"Tmdb": "100"}},
		{Name: "Movie A", ID: "2", RunTimeTicks: 6000000000, ProviderIds: map[string]string{"Tmdb": "100"}},  // 10 min
		{Name: "Movie A", ID: "3", RunTimeTicks: 3000000000, ProviderIds: map[string]string{"Tmdb": "100"}},  // 5 min
	}

	// With min runtime of 60 min, only item 1 qualifies - so no duplicate group
	groups := detectMovieDuplicates(items, 60)
	if len(groups) != 0 {
		t.Errorf("expected 0 groups with 60min filter, got %d", len(groups))
	}

	// With min runtime of 5 min, items 1 and 2 qualify - one group
	groups = detectMovieDuplicates(items, 5)
	if len(groups) != 1 {
		t.Errorf("expected 1 group with 5min filter, got %d", len(groups))
	}
}

func TestDetectMovieDuplicates_NoTmdb(t *testing.T) {
	items := []EmbyItem{
		{Name: "Movie A", ID: "1", RunTimeTicks: 72000000000, ProviderIds: map[string]string{}},
		{Name: "Movie A", ID: "2", RunTimeTicks: 70000000000, ProviderIds: map[string]string{}},
	}

	groups := detectMovieDuplicates(items, 0)
	if len(groups) != 0 {
		t.Errorf("expected 0 groups without TMDB IDs, got %d", len(groups))
	}
}

func TestDetectTVDuplicates_ByTvdb(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Show A", Name: "Ep 1", ID: "1", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5001"}},
		{SeriesName: "Show A", Name: "Ep 1 (copy)", ID: "2", RunTimeTicks: 35000000000, ProviderIds: map[string]string{"Tvdb": "5001"}},
		{SeriesName: "Show A", Name: "Ep 2", ID: "3", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5002"}},
	}

	groups := detectTVDuplicates(items, 0)
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Keep.ID != "1" {
		t.Errorf("should keep ID=1 (longest), got %s", groups[0].Keep.ID)
	}
	if len(groups[0].Remove) != 1 {
		t.Errorf("should remove 1, got %d", len(groups[0].Remove))
	}
}

func TestDetectTVDuplicates_BySeriesSeasonEpisode(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Show B", SeriesId: "sid-1", Name: "Episode Title", ID: "10", RunTimeTicks: 40000000000,
			ParentIndexNumber: intPtr(2), IndexNumber: intPtr(5), ProviderIds: map[string]string{}},
		{SeriesName: "Show B", SeriesId: "sid-1", Name: "Episode Title (copy 1)", ID: "11", RunTimeTicks: 38000000000,
			ParentIndexNumber: intPtr(2), IndexNumber: intPtr(5), ProviderIds: map[string]string{}},
	}

	groups := detectTVDuplicates(items, 0)
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Keep.ID != "10" {
		t.Errorf("should keep ID=10 (longest), got %s", groups[0].Keep.ID)
	}
}

func TestDetectTVDuplicates_ByName(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Show C", Name: "Christmas Special", ID: "20", RunTimeTicks: 50000000000, ProviderIds: map[string]string{}},
		{SeriesName: "Show C", Name: "Christmas Special", ID: "21", RunTimeTicks: 48000000000, ProviderIds: map[string]string{}},
	}

	groups := detectTVDuplicates(items, 0)
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Keep.ID != "20" {
		t.Errorf("should keep ID=20 (longest), got %s", groups[0].Keep.ID)
	}
}

func TestDetectTVDuplicates_SortOrder(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Zebra Show", Name: "Ep 1", ID: "1", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "1001"}},
		{SeriesName: "Zebra Show", Name: "Ep 1", ID: "2", RunTimeTicks: 35000000000, ProviderIds: map[string]string{"Tvdb": "1001"}},
		{SeriesName: "Alpha Show", Name: "Ep 1", ID: "3", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "2001"}},
		{SeriesName: "Alpha Show", Name: "Ep 1", ID: "4", RunTimeTicks: 35000000000, ProviderIds: map[string]string{"Tvdb": "2001"}},
	}

	groups := detectTVDuplicates(items, 0)
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if groups[0].Name != "Alpha Show" {
		t.Errorf("first group should be Alpha Show, got %s", groups[0].Name)
	}
	if groups[1].Name != "Zebra Show" {
		t.Errorf("second group should be Zebra Show, got %s", groups[1].Name)
	}
}

func TestDetectTVDuplicates_NoDuplicates(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Show A", Name: "Ep 1", ID: "1", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5001"}},
		{SeriesName: "Show A", Name: "Ep 2", ID: "2", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5002"}},
		{SeriesName: "Show A", Name: "Ep 3", ID: "3", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5003"}},
	}

	groups := detectTVDuplicates(items, 0)
	if len(groups) != 0 {
		t.Errorf("expected 0 groups, got %d", len(groups))
	}
}

func TestDetectTVDuplicates_MinRuntime(t *testing.T) {
	items := []EmbyItem{
		{SeriesName: "Show A", Name: "Ep 1", ID: "1", RunTimeTicks: 36000000000, ProviderIds: map[string]string{"Tvdb": "5001"}},
		{SeriesName: "Show A", Name: "Ep 1", ID: "2", RunTimeTicks: 3000000000, ProviderIds: map[string]string{"Tvdb": "5001"}}, // 5 min
	}

	// With 30 min filter, only one item qualifies
	groups := detectTVDuplicates(items, 30)
	if len(groups) != 0 {
		t.Errorf("expected 0 groups with 30min filter, got %d", len(groups))
	}
}
