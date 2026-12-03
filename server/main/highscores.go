package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

var legacyLeaderboards = []LeaderboardDefinition{
	{ID: "richest", Label: "Richest", Metric: "peakWealth"},
	{ID: "deadliest", Label: "Deadliest", Metric: "peakKillStreak"},
	{ID: "mvp", Label: "MVP", Metric: "goalsScored"},
}

type scoreMetric struct {
	label string
	value func(PlayerStatsRecord) int64
}

var scoreMetrics = map[string]scoreMetric{
	"peakWealth":     {"Peak money", func(s PlayerStatsRecord) int64 { return s.PeakWealth }},
	"peakKillStreak": {"Kill Streak", func(s PlayerStatsRecord) int64 { return s.PeakKillStreak }},
	"goalsScored":    {"Goals", func(s PlayerStatsRecord) int64 { return s.GoalsScored }},
	"killCount":      {"Player kills", func(s PlayerStatsRecord) int64 { return s.KillCount }},
	"killCountNpc":   {"NPC kills", func(s PlayerStatsRecord) int64 { return s.KillCountNpc }},
	"deathCount":     {"Deaths", func(s PlayerStatsRecord) int64 { return s.DeathCount }},
	"maxWave":        {"Max Wave", func(s PlayerStatsRecord) int64 { return s.MaxWave }},
}

func visibleLeaderboards(worldID string, manifest WorldManifest) []LeaderboardDefinition {
	if manifest.HideLeaderboards {
		return nil
	}
	if worldID == legacyWorldID && len(manifest.Leaderboards) == 0 {
		return legacyLeaderboards
	}
	return manifest.Leaderboards
}

type RankingProvider interface {
	getTopNPlayersByFieldForWorld(worldID, field string, n int) ([]PlayerRecord, error)
}

type scoreCache struct {
	sync.Mutex
	checked time.Time
	records []PlayerRecord
}

type Highscores struct {
	db     RankingProvider
	legacy sync.Map
}

type HighScoreList struct {
	Category                   string
	Columns                    []string
	Entries                    []HighScoreEntry
	PrevCategory, NextCategory string
	Home, Scores               string
}

type HighScoreEntry struct {
	Username   string
	StatValues []string
}

func (h *Highscores) records(worldID, metric string) ([]PlayerRecord, error) {
	if worldID != legacyWorldID {
		return h.db.getTopNPlayersByFieldForWorld(worldID, "stats."+metric, 10)
	}
	cache, _ := h.legacy.LoadOrStore(metric, &scoreCache{})
	entry := cache.(*scoreCache)
	entry.Lock()
	defer entry.Unlock()
	if time.Since(entry.checked) >= 15*time.Second {
		records, err := h.db.getTopNPlayersByFieldForWorld(worldID, "stats."+metric, 10)
		if err != nil {
			return nil, err
		}
		entry.records, entry.checked = records, time.Now()
	}
	return entry.records, nil
}

func (h *Highscores) serve(w http.ResponseWriter, r *http.Request, worldID string, manifest WorldManifest, path string) {
	boards := visibleLeaderboards(worldID, manifest)
	if len(boards) == 0 {
		http.NotFound(w, r)
		return
	}
	selected := 0
	if category := strings.ToLower(r.URL.Query().Get("category")); category != "" {
		selected = -1
		for i, board := range boards {
			if board.ID == category {
				selected = i
				break
			}
		}
		if selected < 0 {
			http.NotFound(w, r)
			return
		}
	}
	board := boards[selected]
	metric, ok := scoreMetrics[board.Metric]
	if !ok {
		http.NotFound(w, r)
		return
	}
	records, err := h.records(worldID, board.Metric)
	if err != nil {
		logger.Error().Err(err).Str("worldId", worldID).Msg("Load high scores")
		http.Error(w, "High scores are temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	list := HighScoreList{Category: board.Label, Columns: []string{metric.label}, Home: "/", Scores: path}
	if len(boards) > 1 {
		list.PrevCategory = boards[(selected+len(boards)-1)%len(boards)].ID
		list.NextCategory = boards[(selected+1)%len(boards)].ID
	}
	legacyKD := worldID == legacyWorldID && board.ID == "deadliest" && board.Metric == "peakKillStreak"
	if worldID == legacyWorldID {
		switch {
		case legacyKD:
			list.Columns = []string{"Streak", "K/D"}
		case board.ID == "richest" && board.Metric == "peakWealth":
			list.Columns = []string{"money"}
		case board.ID == "mvp" && board.Metric == "goalsScored":
			list.Columns = []string{"Total Goals"}
		}
	}
	for _, record := range records {
		values := []string{strconv.FormatInt(metric.value(record.Stats), 10)}
		if legacyKD {
			ratio := "NaN"
			if record.Stats.DeathCount != 0 {
				ratio = fmt.Sprintf("%.2f", float64(record.Stats.KillCount+record.Stats.KillCountNpc)/float64(record.Stats.DeathCount))
			}
			values = append(values, ratio)
		}
		list.Entries = append(list.Entries, HighScoreEntry{Username: record.Username, StatValues: values})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "highscore", list); err != nil {
		logger.Error().Err(err).Msg("Render high scores")
	}
}
