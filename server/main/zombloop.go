package main

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	zombloopPartySize    = 4
	zombloopTick         = 600 * time.Millisecond
	zombloopIntermission = 3 * time.Second
	zombloopEnemyTeam    = "zombloop-zombies"
)

var zombloopColors = []struct{ token, label string }{
	{"sky-blue", "Sky blue"}, {"fuchsia", "Fuchsia"}, {"green", "Green"}, {"orange", "Orange"},
}

type ZombloopConfig struct {
	Arena    string        `json:"arena"`
	Spawn    WorldLocation `json:"spawn"`
	LockWave int           `json:"lockWave"`
}

func validateZombloop(manifest WorldManifest, areas map[string]Area) error {
	rules := manifest.Zombloop
	if rules == nil {
		return nil
	}
	if rules.LockWave < 2 || rules.LockWave > 100 || rules.Spawn.Stage != rules.Arena || rules.Arena == manifest.Entry.Stage {
		return fmt.Errorf("Zombloop needs a separate arena and a lock wave from 2 to 100")
	}
	if err := validateWorldLocation(rules.Spawn, areas); err != nil {
		return fmt.Errorf("Zombloop arena spawn: %w", err)
	}
	if err := validateWorldLocation(manifest.Entry, areas); err != nil {
		return fmt.Errorf("Zombloop lobby spawn: %w", err)
	}
	arena, lobby := areas[rules.Arena], areas[manifest.Entry.Stage]
	if arena.Safe || !lobby.Safe || len(manifest.Teams) != 1 || manifest.DefaultTeam == zombloopEnemyTeam {
		return fmt.Errorf("Zombloop requires a safe lobby, a combat arena and one survivor team")
	}
	for _, area := range []Area{arena, lobby} {
		if area.North != "" || area.South != "" || area.East != "" || area.West != "" || len(area.Transports) != 0 || area.LoadStrategy != "" || area.SpawnStrategy != "none" {
			return fmt.Errorf("Zombloop stage %q must use the shared layout without exits or automatic spawns", area.Name)
		}
	}
	for _, spawn := range manifest.Spawns {
		if spawn.Stage == arena.Name || spawn.Stage == lobby.Name {
			return fmt.Errorf("Zombloop manages spawning in %q", spawn.Stage)
		}
	}
	return nil
}

// The matchmaker owns membership, wave numbers and the run registry. It
// releases mu before transferring players, running combat or sending updates.
type zombloopMatchmaker struct {
	mu     sync.Mutex
	world  *World
	rules  ZombloopConfig
	arena  Area
	nextID int
	runs   []*zombloopRun
}

type zombloopRun struct {
	number     int
	matchmaker *zombloopMatchmaker
	stage      *Stage
	members    map[string]zombloopSeat
	eliminated map[string]bool
	wave       int
	readyAt    time.Time
	zombies    []*NonPlayer
	combatMu   sync.Mutex
	start      sync.Once
	done       chan struct{}
}

type zombloopSeat struct {
	player *Player
	color  string
}

func createZombloop(world *World) *zombloopMatchmaker {
	if world.config.manifest.Zombloop == nil {
		return nil
	}
	byName := make(map[string]Area, len(world.areas))
	for _, area := range world.areas {
		byName[area.Name] = area
	}
	if err := validateZombloop(world.config.manifest, byName); err != nil {
		logger.Error().Err(err).Msg("Invalid Zombloop configuration")
		return nil
	}
	rules := *world.config.manifest.Zombloop
	return &zombloopMatchmaker{world: world, rules: rules, arena: byName[rules.Arena]}
}

func (p *Player) zombloopIdentity() string {
	if p.userID != "" {
		return p.userID
	}
	return p.username
}

func (m *zombloopMatchmaker) admit(p *Player, now time.Time) (*zombloopRun, string, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	identity := p.zombloopIdentity()
	var run *zombloopRun
	for _, candidate := range m.runs {
		if _, retired := candidate.eliminated[identity]; !retired && candidate.wave < m.rules.LockWave && len(candidate.members) < zombloopPartySize {
			run = candidate
			break
		}
	}
	if run == nil {
		m.nextID++
		area := m.arena
		area.Name = fmt.Sprintf("%s-run-%d", area.Name, m.nextID)
		run = &zombloopRun{number: m.nextID, matchmaker: m, stage: createStageFromArea(area), members: map[string]zombloopSeat{}, eliminated: map[string]bool{}, readyAt: now.Add(zombloopIntermission), done: make(chan struct{})}
		m.runs = append(m.runs, run)
		m.world.wStageMutex.Lock()
		m.world.worldStages[area.Name] = run.stage
		m.world.wStageMutex.Unlock()
	}
	used := make(map[string]bool, len(run.members))
	for _, seat := range run.members {
		used[seat.color] = true
	}
	color := p.zombloopPreferred
	if color == "" || used[color] {
		for _, choice := range zombloopColors {
			if !used[choice.token] {
				color = choice.token
				break
			}
		}
	}
	run.members[identity] = zombloopSeat{player: p, color: color}
	return run, color, run.wave
}

func (m *zombloopMatchmaker) leave(p *Player, died bool) {
	run := p.zombloopRun
	if run == nil {
		return
	}
	p.zombloopRun = nil
	m.mu.Lock()
	defer m.mu.Unlock()
	identity := p.zombloopIdentity()
	delete(run.members, identity)
	run.eliminated[identity] = died
	if len(run.members) > 0 {
		return
	}
	for i, candidate := range m.runs {
		if candidate == run {
			m.runs = append(m.runs[:i], m.runs[i+1:]...)
			break
		}
	}
	close(run.done)
	m.world.wStageMutex.Lock()
	delete(m.world.worldStages, run.stage.name)
	m.world.wStageMutex.Unlock()
}

func joinZombloop(p *Player) {
	if p.zombloopRun != nil {
		return
	}
	m := p.world.zombloop
	run, color, wave := m.admit(p, time.Now())
	p.zombloopRun = run
	p.setZombloopColor(color)
	p.zombloopNextPulse = time.Time{}
	spawn := m.rules.Spawn
	for _, offset := range zombloopDirections {
		y, x := spawn.Y+offset[0], spawn.X+offset[1]
		if validCoordinate(y, x, run.stage) && run.stage.tiles[y][x].material.Walkable && !hasCharacters(run.stage.tiles[y][x]) {
			spawn.Y, spawn.X = y, x
			break
		}
	}
	removeFromTileAndStage(p)
	placePlayerOnStageAt(p, run.stage, spawn.Y, spawn.X)
	turnMenuOff(p)
	p.noteZombloopWave(wave)
	p.updatePlayerHud()
	p.updateBottomText("Power blasts nearby zombies. Collect the money they drop.")
	run.start.Do(func() { go run.play() })
}

func (p *Player) setZombloopColor(color string) {
	p.viewLock.Lock()
	p.bloopColor = color
	p.viewLock.Unlock()
	p.setIcon()
}

func (p *Player) resetZombloopAttempt() {
	p.resetHealth()
	p.zeroKillStreak()
	p.money.Store(0)
	p.actions.reset()
	p.setIcon()
}

func (p *Player) returnToZombloopLobby(died bool) {
	if p.zombloopRun == nil {
		return
	}
	p.world.zombloop.leave(p, died)
	if died {
		p.incrementDeathCount()
		p.getTileSync().updateAll(soundTriggerByName("pop-death"))
	}
	removeFromTileAndStage(p)
	p.resetZombloopAttempt()
	entry := p.world.config.manifest.Entry
	lobby := p.fetchStageSync(entry.Stage)
	placePlayerOnStageAt(p, lobby, entry.Y, entry.X)
	p.updateRecordOnDeath(lobby.tiles[entry.Y][entry.X])
	updateOne(`<div id="frontier-event" role="status" hx-swap-oob="true"></div>`, p)
	p.updatePlayerHud()
	if died {
		p.updateBottomText("You died. Watch your run or join another from the lobby.")
	}
	openZombloopMenu(p)
}

func openZombloopMenu(p *Player) {
	menu := Menu{Name: "zombloop"}
	if p.zombloopRun != nil {
		menu.Links = []MenuLink{{Text: "Resume", eventHandler: turnMenuOff}, {Text: "Leave run", eventHandler: openZombloopLeaveMenu}, {Text: "Quit", eventHandler: Quit}}
	} else {
		menu.InfoHtml = `<h2>Zombloop</h2><p>Survive together. Use Power to blast nearby zombies.</p>`
		colorLabel := "Choose bloop color"
		for _, choice := range zombloopColors {
			if choice.token == p.zombloopPreferred {
				colorLabel = "Bloop color · " + choice.label
			}
		}
		menu.Links = []MenuLink{{Text: "Join a run", eventHandler: joinZombloop}, {Text: colorLabel, eventHandler: openZombloopColors}, {Text: "Close", eventHandler: turnMenuOff}, {Text: "Quit", eventHandler: Quit}}
		if run := p.world.zombloop.watchableRun(p.zombloopIdentity(), 0); run != nil {
			menu.WatchURL = fmt.Sprintf("%s/zombloop/watch?run=%d", p.world.config.basePath, run.number)
		}
	}
	if len(visibleLeaderboards(p.world.config.worldID, p.world.config.manifest)) > 0 {
		menu.HighscoresURL = p.world.config.basePath + "/highscore"
	}
	p.setMenu(menu.Name, menu)
	sendMenu(p, menu)
}

func openZombloopLeaveMenu(p *Player) {
	menu := Menu{Name: "zombloop-leave", InfoHtml: `<h2>Leave this run?</h2><p>Your seat is forfeited.</p>`, Links: []MenuLink{
		{Text: "Return to lobby", eventHandler: func(p *Player) { p.returnToZombloopLobby(false) }},
		{Text: "Back", eventHandler: openZombloopMenu},
	}}
	p.setMenu(menu.Name, menu)
	sendMenu(p, menu)
}

func openZombloopColors(p *Player) {
	if p.zombloopRun != nil {
		return
	}
	menu := Menu{Name: "zombloop-colors", InfoHtml: `<h2>Choose bloop color</h2><p>If someone in your party already has that color, the run assigns an available color.</p>`}
	for _, choice := range zombloopColors {
		label := choice.label
		if choice.token == p.zombloopPreferred {
			label += " (selected)"
		}
		menu.Links = append(menu.Links, MenuLink{Text: label, eventHandler: func(p *Player) {
			if p.zombloopRun == nil {
				p.zombloopPreferred = choice.token
				p.setZombloopColor(choice.token)
				p.getTileSync().updateAll(characterBox(p.getTileSync()))
				openZombloopMenu(p)
			}
		}})
	}
	menu.Links = append(menu.Links, MenuLink{Text: "Back", eventHandler: openZombloopMenu})
	p.setMenu(menu.Name, menu)
	sendMenu(p, menu)
}

func (p *Player) noteZombloopWave(wave int) {
	if SetMaxAtomic64IfGreater(&p.maxWave, int64(wave)) {
		p.updateRecord()
	}
	message := "The first wave is approaching…"
	if wave > 0 {
		message = fmt.Sprintf("Wave %d", wave)
	}
	updateOne(fmt.Sprintf(`<div id="frontier-event" role="status" hx-swap-oob="true">%s</div>`, message), p)
}

func (run *zombloopRun) play() {
	ticker := time.NewTicker(zombloopTick)
	defer ticker.Stop()
	defer func() {
		for _, npc := range run.zombies {
			npc.terminate()
			removeNpcFromTile(npc)
		}
	}()
	for {
		select {
		case <-run.done:
			return
		case now := <-ticker.C:
			run.step(now)
		}
	}
}

func (run *zombloopRun) step(now time.Time) {
	m := run.matchmaker
	m.mu.Lock()
	members := make([]*Player, 0, len(run.members))
	for _, seat := range run.members {
		members = append(members, seat.player)
	}
	m.mu.Unlock()
	positions := make(map[*Tile][]*Player, len(members))
	for _, p := range members {
		if tile := p.getTileSync(); tile != nil && tile.stage == run.stage && p.health.Load() > 0 {
			positions[tile] = append(positions[tile], p)
		}
	}
	if len(positions) == 0 {
		return
	}
	if len(run.zombies) == 0 {
		if run.readyAt.IsZero() {
			run.readyAt = now.Add(zombloopIntermission)
		}
		if now.Before(run.readyAt) {
			return
		}
		m.mu.Lock()
		run.wave++
		wave := run.wave
		members = members[:0]
		for _, seat := range run.members {
			members = append(members, seat.player)
		}
		m.mu.Unlock()
		run.readyAt = time.Time{}
		for _, p := range members {
			p.zombloopMu.Lock()
			if p.zombloopRun == run {
				p.noteZombloopWave(wave)
			}
			p.zombloopMu.Unlock()
		}
		run.spawnWave(positions, wave, len(members))
		return
	}
	distances := zombloopDistances(run.stage, positions)
	alive := run.zombies[:0]
	for _, zombie := range run.zombies {
		if zombie.health.Load() > 0 {
			run.moveZombie(zombie, positions, distances)
			alive = append(alive, zombie)
		}
	}
	run.zombies = alive
}

var zombloopDirections = [][2]int{{-1, 0}, {0, -1}, {1, 0}, {0, 1}}

func zombloopNeighbor(tile *Tile, direction [2]int) *Tile {
	y, x := tile.y+direction[0], tile.x+direction[1]
	if validCoordinate(y, x, tile.stage) && tile.stage.tiles[y][x].material.Walkable {
		return tile.stage.tiles[y][x]
	}
	return nil
}

func zombloopDistances(stage *Stage, positions map[*Tile][]*Player) map[*Tile]int {
	distances := make(map[*Tile]int, len(stage.tiles)*len(stage.tiles[0]))
	queue := make([]*Tile, 0, len(stage.tiles)*len(stage.tiles[0]))
	for tile := range positions {
		distances[tile] = 0
		queue = append(queue, tile)
	}
	for i := 0; i < len(queue); i++ {
		tile := queue[i]
		for _, direction := range zombloopDirections {
			next := zombloopNeighbor(tile, direction)
			if _, seen := distances[next]; next == nil || seen {
				continue
			}
			distances[next] = distances[tile] + 1
			queue = append(queue, next)
		}
	}
	return distances
}

func (run *zombloopRun) spawnWave(positions map[*Tile][]*Player, wave, players int) {
	var candidates []*Tile
	distances := zombloopDistances(run.stage, positions)
	for tile, distance := range distances {
		if distance >= 5 && !hasCharacters(tile) {
			candidates = append(candidates, tile)
		}
	}
	if len(candidates) == 0 {
		for tile, distance := range distances {
			if distance >= 2 && !hasCharacters(tile) {
				candidates = append(candidates, tile)
			}
		}
	}
	rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	count := min(len(candidates), 24, 2+wave*2+(players-1)*2)
	run.combatMu.Lock()
	defer run.combatMu.Unlock()
	for _, tile := range candidates[:count] {
		npc, _ := createNewNPC(run.matchmaker.world, zombloopEnemyTeam)
		npc.icon, npc.iconLow = "grave-zombie r0", "grave-zombie r0"
		npc.health.Store(int64(min(150, 50+((wave-1)/4)*50)))
		npc.money.Store(int64(5 + min(30, wave)))
		addNPCAndNotifyOthers(npc, tile)
		run.zombies = append(run.zombies, npc)
	}
}

func (run *zombloopRun) moveZombie(npc *NonPlayer, positions map[*Tile][]*Player, distances map[*Tile]int) {
	origin := npc.getTileSync()
	distance, reachable := distances[origin]
	if !reachable {
		return
	}
	if distance <= 1 {
		targets := append([]*Player(nil), positions[origin]...)
		for _, direction := range zombloopDirections {
			targets = append(targets, positions[zombloopNeighbor(origin, direction)]...)
		}
		for _, target := range targets {
			target.zombloopMu.Lock()
			tile := target.getTileSync()
			if target.zombloopRun == run && tile != nil && (tile == origin || absInt(tile.y-origin.y)+absInt(tile.x-origin.x) == 1) && npc.health.Load() > 0 {
				damagePlayerAndHandleDeath(target, min(35, 15+run.wave))
			}
			target.zombloopMu.Unlock()
		}
		return
	}
	run.combatMu.Lock()
	defer run.combatMu.Unlock()
	if npc.health.Load() <= 0 {
		return
	}
	for _, direction := range zombloopDirections {
		next := zombloopNeighbor(origin, direction)
		if nextDistance, ok := distances[next]; ok && nextDistance < distance && !hasCharacters(next) {
			npc.transferBetween(origin, next)
			return
		}
	}
}

func absInt(n int) int {
	return max(n, -n)
}

func (p *Player) zombloopPulse() {
	run := p.zombloopRun
	if run == nil || time.Now().Before(p.zombloopNextPulse) {
		return
	}
	p.zombloopNextPulse = time.Now().Add(850 * time.Millisecond)
	origin := p.getTileSync()
	tiles := getOrderedRegion(origin.stage, origin.y-2, origin.x-2, 5, 5)
	run.combatMu.Lock()
	origin.updateAll(soundTriggerByName("explosion"))
	color := randomFieryColor()
	for _, tile := range tiles {
		tile.damageAll(50, p)
		tile.eventsInFlight.Add(1)
		tile.updateAll(weatherBox(tile, color))
		go tile.tryToNotifyAfter(100)
	}
	run.combatMu.Unlock()
	p.updateRecord()
}

func (m *zombloopMatchmaker) watchableRun(identity string, number int) *zombloopRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.runs) - 1; i >= 0; i-- {
		run := m.runs[i]
		if (number == 0 || run.number == number) && run.eliminated[identity] {
			return run
		}
	}
	return nil
}

func (world *World) zombloopWatch(w http.ResponseWriter, r *http.Request) {
	identity, signedIn := getUserIdFromSession(r)
	number, err := strconv.Atoi(r.URL.Query().Get("run"))
	if r.Method != http.MethodGet || !signedIn || number < 1 || err != nil || world.zombloop == nil {
		http.NotFound(w, r)
		return
	}
	run := world.zombloop.watchableRun(identity, number)
	if run == nil {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/zombloop/watch/screen" {
		watchUpgrader := websocket.Upgrader{}
		conn, err := watchUpgrader.Upgrade(w, r, nil)
		if err == nil {
			defer conn.Close()
			world.watchStageUntil(conn, run.stage, run.done)
		}
		return
	}
	query := url.Values{"run": {fmt.Sprint(number)}}
	data := AdminWatchPageData{Mode: "stage", Target: fmt.Sprintf("Zombloop run %d", number), SocketPath: world.config.basePath + "/zombloop/watch/screen?" + query.Encode(), Spectator: true, PaletteURL: world.config.basePath + "/assets/colors.css"}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "admin-watch", data); err != nil {
		logger.Error().Err(err).Msg("Render Zombloop spectator")
	}
}
