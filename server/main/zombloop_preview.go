package main

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/sessions"
)

func loadLocalZombloopSeed() (WorldManifest, map[string][]byte, error) {
	root := seedRootFromEnvironment()
	collection, err := loadSeedCollection(root, "zombloop")
	if err != nil {
		return WorldManifest{}, nil, err
	}
	dir := filepath.Join(root, "zombloop")
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return WorldManifest{}, nil, err
	}
	var manifest WorldManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, nil, err
	}
	palette, err := os.ReadFile(filepath.Join(dir, "colors.json"))
	if err != nil {
		return manifest, nil, err
	}
	colors, err := decodeWorldPalette(palette)
	if err != nil {
		return manifest, nil, err
	}
	if err := validatePalette(colors); err != nil {
		return manifest, nil, err
	}
	files, err := compileCollectionFiles(collection, colors)
	if err != nil {
		return manifest, nil, err
	}
	var compiled []Area
	if err := json.Unmarshal(files["areas.json"], &compiled); err != nil {
		return manifest, nil, err
	}
	byName := make(map[string]Area, len(compiled))
	for _, area := range compiled {
		byName[area.Name] = area
	}
	if err := validateManifest(manifest, true); err != nil {
		return manifest, nil, err
	}
	if err := validateWorldRules(manifest, byName); err != nil {
		return manifest, nil, err
	}
	return manifest, files, nil
}

type zombloopPreviewScores struct {
	mu      sync.Mutex
	players map[string]PlayerRecord
}

func (p *zombloopPreviewScores) save(player *Player) {
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := statsRecordFromPlayerStats(&player.PlayerStats)
	existing := p.players[player.username]
	if existing.Stats.MaxWave > stats.MaxWave {
		stats.MaxWave = existing.Stats.MaxWave
	}
	if existing.Stats.PeakWealth > stats.PeakWealth {
		stats.PeakWealth = existing.Stats.PeakWealth
	}
	if existing.Stats.PeakKillStreak > stats.PeakKillStreak {
		stats.PeakKillStreak = existing.Stats.PeakKillStreak
	}
	p.players[player.username] = PlayerRecord{Username: player.username, Stats: stats}
}

func (p *zombloopPreviewScores) getTopNPlayersByFieldForWorld(_ string, field string, n int) ([]PlayerRecord, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	metric := scoreMetrics[strings.TrimPrefix(field, "stats.")]
	var records []PlayerRecord
	for _, record := range p.players {
		records = append(records, record)
	}
	slices.SortFunc(records, func(a, b PlayerRecord) int {
		if comparison := cmp.Compare(metric.value(b.Stats), metric.value(a.Stats)); comparison != 0 {
			return comparison
		}
		return cmp.Compare(a.Username, b.Username)
	})
	return records[:min(n, len(records))], nil
}

func runZombloopPreview() error {
	manifest, files, err := loadLocalZombloopSeed()
	if err != nil {
		return err
	}
	if err := json.Unmarshal(files["areas.json"], &areas); err != nil {
		return err
	}
	config := &Configuration{worldID: "zombloop-preview", manifest: manifest}
	if err := json.Unmarshal(files["maps.json"], &config.mapAreas); err != nil {
		return err
	}
	world := createGameWorld(nil, config)
	if world.zombloop == nil {
		return fmt.Errorf("seed does not enable Zombloop")
	}
	board := &zombloopPreviewScores{players: map[string]PlayerRecord{}}
	world.previewScores = board
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	store = sessions.NewCookieStore(secret)
	store.Options = &sessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	mux := http.NewServeMux()
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("./assets"))))
	mux.HandleFunc("/assets/colors.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write(files["colors.css"])
	})
	mux.HandleFunc("/images/", func(w http.ResponseWriter, r *http.Request) {
		image, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(image)
	})
	mux.HandleFunc("/screen", world.NewSocketConnection)
	mux.HandleFunc("/zombloop/watch", world.zombloopWatch)
	mux.HandleFunc("/zombloop/watch/screen", world.zombloopWatch)
	scores := &Highscores{db: board}
	mux.HandleFunc("GET /highscore", func(w http.ResponseWriter, r *http.Request) {
		scores.serve(w, r, config.worldID, manifest, "/highscore")
	})
	var players atomic.Int64
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		session, err := store.Get(r, "user-session")
		if err != nil {
			session, _ = store.New(r, "user-session")
		}
		name, _ := session.Values["identifier"].(string)
		if name == "" {
			name = fmt.Sprintf("Survivor %d", players.Add(1))
			session.Values["identifier"] = name
			if err := session.Save(r, w); err != nil {
				http.Error(w, "Preview session failed", 500)
				return
			}
		}
		record := world.initialPlayerRecord(name, name)
		board.mu.Lock()
		record.Stats = board.players[name].Stats
		board.mu.Unlock()
		login := world.initiateLogin(record, name)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, `<!doctype html><html lang="en">`)
		tmpl.ExecuteTemplate(w, "page-header", nil)
		fmt.Fprint(w, "<body>")
		tmpl.ExecuteTemplate(w, "player-page", login)
		fmt.Fprint(w, `<div id="sound-trigger" class="invisible"></div></body></html>`)
	})
	port := os.Getenv("OPENWORLD_PREVIEW_PORT")
	if port == "" {
		port = "4445"
	}
	address := net.JoinHostPort("127.0.0.1", port)
	fmt.Printf("Zombloop preview: http://%s\n", address)
	return (&http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe()
}
