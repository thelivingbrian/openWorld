package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// A loopback-only world using the real compiler, websocket gameplay,
// templates and renderer. It never publishes a release. Profiles live in
// memory, or with --mongo in a separate local database (OPENWORLD_PREVIEW_DB,
// default bloopdb-preview) so reconnects, restarts and migrations exercise
// the real store without touching development data.
func runLocalPreview(useMongo bool) error {
	collection, err := loadSeedCollection("../../tools/main/data/collections", "bloop-story")
	if err != nil {
		return err
	}
	data, err := os.ReadFile("../../tools/main/data/collections/bloop-story/colors.json")
	if err != nil {
		return err
	}
	palette, err := decodeWorldPalette(data)
	if err != nil {
		return err
	}
	files, err := compileCollectionFiles(collection, palette)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(files["areas.json"], &areas); err != nil {
		return err
	}
	data, err = os.ReadFile("../../tools/main/data/collections/bloop-story/manifest.json")
	if err != nil {
		return err
	}
	config := &Configuration{serverName: "Bloopworld · Preview", worldID: "local-preview"}
	if err := json.Unmarshal(data, &config.manifest); err != nil {
		return err
	}
	if err := json.Unmarshal(files["maps.json"], &config.mapAreas); err != nil {
		return err
	}
	if err := validatePreviewWorld(config.manifest); err != nil {
		return err
	}
	world := createGameWorld(nil, config)
	// Named testers (?player=name) keep their bloop across reloads: in memory
	// for the life of the process, or in the preview database with --mongo.
	profiles, storeName, err := previewProfileStore(useMongo, config.worldID)
	if err != nil {
		return err
	}
	world.profiles = profiles
	var visitors atomic.Int64
	visitors.Store(time.Now().Unix() % 10000 * 100) // fresh wanderer names across restarts
	mux := http.NewServeMux()
	mux.HandleFunc("/assets/colors.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write(files["colors.css"])
	})
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir("./assets"))))
	mux.HandleFunc("/images/", func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	})
	mux.HandleFunc("/screen", world.NewSocketConnection)
	mux.HandleFunc("/review", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, previewReviewPage)
	})
	mux.HandleFunc("/review/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(populationStatus(world))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/play" {
			http.NotFound(w, r)
			return
		}
		team := r.URL.Query().Get("team")
		if team != "fuchsia" {
			team = "sky-blue"
		}
		spawn := config.manifest.Entry
		for _, t := range config.manifest.Teams {
			if t.ID == team {
				spawn = t.Spawn
			}
		}
		// A new profile (a wanderer, or a named tester's first visit) may start
		// anywhere (?at=) with any credits (?credits=); returning testers resume.
		name := r.URL.Query().Get("player")
		if !validUsername(name) {
			name = fmt.Sprintf("Wanderer %d", visitors.Add(1))
		}
		record := PlayerRecord{Username: name, Team: team, Health: 150, Money: 32, StageName: spawn.Stage, Y: spawn.Y, X: spawn.X}
		if storyEnabled(world) {
			record = world.initialPlayerRecord(name, name)
			record.Team = team
			if start, ok := world.teamStart(team); ok {
				record.StageName, record.Y, record.X = start.Stage, start.Y, start.X
			}
		}
		if at, ok := previewArrival(r.URL.Query().Get("at")); ok {
			record.StageName, record.Y, record.X = at.Stage, at.Y, at.X
		}
		if credits, err := strconv.Atoi(r.URL.Query().Get("credits")); err == nil && credits >= 0 && credits <= 100000 {
			record.Money = int64(credits)
		}
		profiles.Insert(record)
		if stored, ok := profiles.Load(name); ok {
			record = stored
		}
		login := world.initiateLogin(record)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/play" {
			tmpl.ExecuteTemplate(w, "player-page", login)
			return
		}
		fmt.Fprint(w, "<!doctype html><html lang=\"en\"><title>Bloopworld · Preview</title>")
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
	fmt.Printf("Bloopworld preview: http://%s (profiles: %s; nothing is published)\n", address, storeName)
	return (&http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe()
}

type previewProfiles interface {
	ProfileStore
	Insert(PlayerRecord) bool
}

func previewProfileStore(useMongo bool, worldID string) (previewProfiles, string, error) {
	if !useMongo {
		return newMemoryProfileStore(), "memory until restart", nil
	}
	uri, name := os.Getenv("OPENWORLD_PREVIEW_MONGO"), os.Getenv("OPENWORLD_PREVIEW_DB")
	if uri == "" {
		uri = "mongodb://127.0.0.1:27017"
	}
	if name == "" {
		name = "bloopdb-preview"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err == nil {
		err = client.Ping(ctx, nil)
	}
	if err != nil {
		return nil, "", fmt.Errorf("preview database %s unavailable (start it with docker compose up -d mongodb): %w", uri, err)
	}
	return newMongoProfileStore(client.Database(name).Collection("players"), worldID), "mongo " + name, nil
}

// previewArrival lets a reviewer start on any stage (?at=stage-name, on the
// walkable tile nearest its centre) or tile (?at=stage-name:y:x). Preview only.
func previewArrival(at string) (WorldLocation, bool) {
	stage := at
	if parts := strings.Split(at, ":"); len(parts) == 4 {
		y, errY := strconv.Atoi(parts[2])
		x, errX := strconv.Atoi(parts[3])
		location := WorldLocation{Stage: parts[0] + ":" + parts[1], Y: y, X: x}
		for _, area := range areas {
			if area.Name == location.Stage && errY == nil && errX == nil && y >= 0 && y < len(area.Tiles) && x >= 0 && x < len(area.Tiles[y]) && area.Tiles[y][x].Walkable {
				return location, true
			}
		}
		return WorldLocation{}, false
	}
	for _, area := range areas {
		if area.Name != stage || len(area.Tiles) == 0 {
			continue
		}
		cy, cx := len(area.Tiles)/2, len(area.Tiles[0])/2
		best, found := WorldLocation{}, false
		for y, row := range area.Tiles {
			for x, tile := range row {
				if tile.Walkable && (!found || absInt(y-cy)+absInt(x-cx) < absInt(best.Y-cy)+absInt(best.X-cx)) {
					best, found = WorldLocation{Stage: stage, Y: y, X: x}, true
				}
			}
		}
		return best, found
	}
	return WorldLocation{}, false
}

func validatePreviewWorld(manifest WorldManifest) error {
	byName := map[string]Area{}
	for _, a := range areas {
		byName[a.Name] = a
	}
	return validateWorldRules(manifest, byName)
}

const previewReviewPage = `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Bloopworld review</title><style>body{margin:30px auto;padding:0 20px;max-width:1100px;background:#142822;color:#e6efda;font:16px/1.5 system-ui}a{color:#a8dadc}nav{display:flex;gap:10px 24px;flex-wrap:wrap;margin:8px 0 18px}h2{font-size:16px;color:#eedcb2;margin:18px 0 0}pre{background:#203c35;padding:20px;border-radius:12px;overflow:auto;font-size:13px}h1{color:#eedcb2}p{color:#b7ccba}</style>
<h1>Bloopworld · Local review</h1>
<h2>Play</h2><nav><a href="/?team=sky-blue" target="_blank">Sky Blue (mines)</a><a href="/?team=fuchsia" target="_blank">Fuchsia (woods)</a><a href="/?team=sky-blue&player=miner" target="_blank">Persistent miner</a><a href="/?team=fuchsia&player=woodsworker" target="_blank">Persistent woods worker</a></nav>
<h2>Jump in (new wanderers; credits for reviewing travel)</h2><nav><a href="/?at=transit-central:0-0:16:21&credits=200" target="_blank">Central Station</a><a href="/?at=transit-terminal:0-0:18:10&credits=200" target="_blank">Homeworld Terminal</a><a href="/?at=mines-field:0-0:23:48" target="_blank">Mines plaza</a><a href="/?at=mines-caverns:0-0:16:3" target="_blank">East caverns (cart &amp; cave gas)</a><a href="/?at=woods-field:0-0:22:44" target="_blank">Woods clearing</a><a href="/?at=woods-trident:0-0:24:3" target="_blank">Woods trident (prowlers &amp; relic)</a><a href="/?at=depths-field:0-0:21:3" target="_blank">Underwater (playable)</a></nav>
<h2>Underwater silhouettes (review only)</h2><nav><a href="/?at=depths-field:0-0" target="_blank">Dome (playable)</a><a href="/?at=depths-proto-tower:0-0" target="_blank">Tower</a><a href="/?at=depths-proto-wings:0-0" target="_blank">Wings</a></nav>
<h2>Template</h2><nav><a href="/?at=willow-reach:0-0:24:17" target="_blank">Willow Reach (not linked from the story)</a><a href="/review/status">Population JSON</a></nav>
<p>Sessions are new wanderers unless <code>?player=name</code> is given: that profile persists (memory until restart, or the preview database with <code>--preview --mongo</code>) and resumes where it left off. <code>?at=stage:y:x</code> and <code>?credits=N</code> apply to new profiles only. Spawn countdowns advance only while a stage is occupied.</p><pre id="population" role="status">Loading…</pre><script>async function refresh(){try{const r=await fetch('/review/status');document.getElementById('population').textContent=JSON.stringify(await r.json(),null,2)}catch(e){document.getElementById('population').textContent='Preview disconnected.'}}refresh();setInterval(refresh,2000)</script></html>`
