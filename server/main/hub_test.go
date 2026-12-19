package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mockRankProvider struct {
	calls []string
}

func (m *mockRankProvider) getTopNPlayersByFieldForWorld(worldID, field string, n int) ([]PlayerRecord, error) {
	m.calls = append(m.calls, worldID+"/"+field)
	return []PlayerRecord{{Username: "Ada", Stats: PlayerStatsRecord{MaxWave: 12, KillCount: 10, DeathCount: 2, PeakKillStreak: 4}}}, nil
}

func TestHighscoresUsePublishedWorldBoardsAndKeepLegacyDefaults(t *testing.T) {
	mock := &mockRankProvider{}
	h := &Highscores{db: mock}
	manifest := WorldManifest{Leaderboards: []LeaderboardDefinition{
		{ID: "max-wave", Label: "Max Wave", Metric: "maxWave"},
		{ID: "streak", Label: "Kill Streak", Metric: "peakKillStreak"},
	}}
	render := func(world, path, query string, m WorldManifest) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.serve(w, httptest.NewRequest(http.MethodGet, path+query, nil), world, m, path)
		return w
	}
	page := render("zombloop", "/w/zombloop/highscore", "", manifest)
	for _, want := range []string{"Max Wave High Scores", "<td>12</td>", `href="/w/zombloop/highscore?category=streak"`} {
		if !strings.Contains(page.Body.String(), want) {
			t.Errorf("page omitted %q", want)
		}
	}
	if page.Code != 200 || len(mock.calls) != 1 || mock.calls[0] != "zombloop/stats.maxWave" {
		t.Fatalf("unexpected response or ranking query: %d %v", page.Code, mock.calls)
	}
	if bad := render("zombloop", "/w/zombloop/highscore", "?category=deadliest", manifest); bad.Code != 404 {
		t.Fatalf("unknown leaderboard returned %d", bad.Code)
	}
	manifest.HideLeaderboards = true
	if hidden := render("zombloop", "/w/zombloop/highscore", "", manifest); hidden.Code != 404 || len(mock.calls) != 1 {
		t.Fatalf("hidden leaderboard returned %d with %d queries", hidden.Code, len(mock.calls))
	}
	for range 2 {
		old := render(legacyWorldID, "/highscore", "?category=deadliest", WorldManifest{})
		if old.Code != 200 || !strings.Contains(old.Body.String(), "5.00") || !strings.Contains(old.Body.String(), "Deadliest High Scores") {
			t.Fatalf("legacy board changed: %d %s", old.Code, old.Body)
		}
	}
	if len(mock.calls) != 2 || mock.calls[1] != "legacy/stats.peakKillStreak" {
		t.Fatalf("unexpected legacy calls: %v", mock.calls)
	}
}
