package main

import (
	"container/heap"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const SESSION_SNAPSHOT_INTERVAL_IN_MIN = 30

// Should be in env file?
var CAPACITY_PER_TEAM = 200 // Is modified by test => not const

type World struct {
	populationContext context.Context
	stopPopulation    context.CancelFunc
	App
	worldPlayers        map[string]*Player
	wPlayerMutex        sync.Mutex
	teamQuantities      map[string]int
	teamPlayerStatus    TeamPlayerStatus
	incomingPlayers     map[string]*LoginRequest
	incomingPlayerMutex sync.Mutex
	playersToLogout     chan *Player
	worldStages         map[string]*Stage
	areas               []Area
	wStageMutex         sync.Mutex
	programmedNPCCount  atomic.Int64
	leaderBoard         *LeaderBoard
	sessionStats        *WorldSessionData
	profiles            ProfileStore
	dropMu              sync.Mutex
	dropRefs            map[string]dropRef // expiring dropped pickups by ID
	pickupSeq           atomic.Int64
	servicePoints       map[WorldLocation]StoryServicePoint
	jobMu               sync.Mutex // one job award decision at a time
	announcementMu      sync.Mutex
	announcements       map[announcementKey]announcementState
}

type TeamPlayerStatus struct {
	sync.Mutex
	lastStatusCheck    time.Time
	fuchsiaPlayerCount int
	skyBluePlayerCount int
}

type LoginRequest struct {
	Token     string
	Record    PlayerRecord
	UserID    string
	timestamp time.Time
}

type WorldSessionData struct {
	sessionStartTime       time.Time
	peakSessionPlayerCount atomic.Int64
	peakSessionKillStreak  atomic.Int64
	peakSessionKiller      string
	TotalSessionLogins     atomic.Int64
	TotalSessionLogouts    atomic.Int64
}

//////////////////////////////////////////////////////////////////
// Create World

func createGameWorld(db *DB, config *Configuration) *World {
	if config.worldID == "" {
		config.worldID = legacyWorldID
	}
	out := &World{
		App: App{
			db:     db,
			config: config,
		},
		worldPlayers:        make(map[string]*Player),
		wPlayerMutex:        sync.Mutex{},
		teamQuantities:      map[string]int{},
		incomingPlayers:     make(map[string]*LoginRequest),
		incomingPlayerMutex: sync.Mutex{},
		playersToLogout:     make(chan *Player),
		worldStages:         make(map[string]*Stage),
		areas:               append([]Area(nil), areas...),
		wStageMutex:         sync.Mutex{},
		leaderBoard:         createLeaderBoard(),
		sessionStats: &WorldSessionData{
			sessionStartTime: time.Now(),
		},
		dropRefs:      map[string]dropRef{},
		servicePoints: indexServicePoints(config),
	}
	if db != nil && db.playerRecords != nil {
		out.profiles = newMongoProfileStore(db.playerRecords, config.worldID)
		if storyEnabled(out) {
			go func() {
				if n, err := migrateWorldProfiles(db.playerRecords, config.worldID); err != nil || n > 0 {
					logger.Info().Err(err).Int("migrated", n).Msg("Story profile migration")
				}
			}()
		}
	}
	out.populationContext, out.stopPopulation = context.WithCancel(context.Background())
	go runWorldPopulation(out, out.populationContext)
	if config.loadPreviousState {
		loadPreviousState(out)
	}
	go processMostDangerous(out, &out.leaderBoard.mostDangerous)
	go processLogouts(out.playersToLogout)
	return out
}

func createLeaderBoard() *LeaderBoard {
	lb := &LeaderBoard{mostDangerous: MaxStreakHeap{items: make([]PlayerStreakRecord, 0), index: make(map[string]int), incoming: make(chan PlayerStreakRecord)}}
	return lb
}

func loadPreviousState(world *World) {
	lastStatus, err := getMostRecentSessionData(context.TODO(), world.db.sessionData, world.config.serverName)
	if err != nil {
		logger.Error().Msg("Error: " + err.Error())
	}
	if lastStatus == nil {
		return
	}
	world.leaderBoard.scoreboard.Import(lastStatus.Scoreboard)
}

///////////////////////////////////////////////////////////////
// World Session State

func periodicSnapshot(world *World) {
	ticker := time.NewTicker(time.Duration(SESSION_SNAPSHOT_INTERVAL_IN_MIN) * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		saveCurrentStatus(world)
	}
}

func periodicRuntimeHeartbeat(world *World) {
	writeRuntimeHeartbeat(world)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		writeRuntimeHeartbeat(world)
	}
}

func writeRuntimeHeartbeat(world *World) {
	world.wPlayerMutex.Lock()
	count := len(world.worldPlayers)
	ownerPresent := false
	for _, player := range world.worldPlayers {
		if player.userID != "" && player.userID == world.config.worldOwnerID {
			ownerPresent = true
			break
		}
	}
	world.wPlayerMutex.Unlock()
	_, err := world.db.runtimeInstances.UpdateByID(context.Background(), world.config.worldID, bson.M{"$set": bson.M{"worldId": world.config.worldID, "playerCount": count, "ownerPresent": ownerPresent, "updatedAt": time.Now().UTC(), "expiresAt": time.Now().UTC().Add(20 * time.Second)}}, options.Update().SetUpsert(true))
	if err != nil {
		logger.Warn().Err(err).Msg("Failed runtime heartbeat")
	}
}

func gracefulWorldShutdown(world *World) {
	if world.stopPopulation != nil {
		world.stopPopulation()
	}
	world.wPlayerMutex.Lock()
	players := make([]*Player, 0, len(world.worldPlayers))
	for _, player := range world.worldPlayers {
		players = append(players, player)
	}
	world.wPlayerMutex.Unlock()
	for _, player := range players {
		sendUpdate(player, divLogOutResume("World is shutting down", "/worlds"))
		player.closeConnectionSync()
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		world.wPlayerMutex.Lock()
		remaining := len(world.worldPlayers)
		world.wPlayerMutex.Unlock()
		if remaining == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func saveCurrentStatus(world *World) {
	status := SessionDataRecord{
		WorldID:                world.config.worldID,
		ServerName:             world.config.serverName,
		Timestamp:              time.Now(),
		SessionStartTime:       world.sessionStats.sessionStartTime,
		PeakSessionPlayerCount: int(world.sessionStats.peakSessionPlayerCount.Load()),
		PeakSessionKillStreak: SessionStreakRecord{
			Streak:     int(world.sessionStats.peakSessionKillStreak.Load()),
			PlayerName: world.sessionStats.peakSessionKiller,
		},
		TotalSessionLogins:     int(world.sessionStats.TotalSessionLogins.Load()),
		TotalSessionLogouts:    int(world.sessionStats.TotalSessionLogouts.Load()),
		CurrentTeamPlayerCount: CopyTeamQuantities(world),
		Scoreboard:             world.leaderBoard.scoreboard.Export(),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := saveGameStatus(ctx, world.db.sessionData, status); err != nil {
		logger.Error().Msg(fmt.Sprintf("failed to save current game status: %v", err))
	}
}

func incrementSessionLogins(w *World) {
	w.sessionStats.TotalSessionLogins.Add(1)
}

func incrementSessionLogouts(w *World) {
	w.sessionStats.TotalSessionLogouts.Add(1)
}

func trySetPeakPlayerCount(w *World, count int) bool {
	return SetMaxAtomic64IfGreater(&w.sessionStats.peakSessionPlayerCount, int64(count))
}

func trySetPeakKillStreak(w *World, streak int64) bool {
	return SetMaxAtomic64IfGreater(&w.sessionStats.peakSessionKillStreak, streak)
}

func SetMaxAtomic64IfGreater(atom *atomic.Int64, newValue int64) bool {
	// CAS loop for atomicity
	for {
		current := atom.Load()
		if current >= newValue {
			return false
		}
		if atom.CompareAndSwap(current, int64(newValue)) {
			return true
		}
	}
}

func CopyTeamQuantities(world *World) map[string]int {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	newMap := make(map[string]int, len(world.teamQuantities))
	for key, value := range world.teamQuantities {
		newMap[key] = value
	}
	return newMap
}

/////////////////////////////////////////////////////
// Add / Remove / Find Players

func (world *World) addPlayer(p *Player) int {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	return world.addLockedPlayer(p)
}

func (world *World) addLockedPlayer(p *Player) int {
	// Update team count
	previousCount := world.teamQuantities[p.team]
	world.teamQuantities[p.team] = previousCount + 1
	// Update world players
	world.worldPlayers[p.id] = p
	return len(world.worldPlayers)
}

func (world *World) admitPlayer(player *Player) (int, string) {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	// Checked under the same lock as insertion: two simultaneous sessions for
	// one profile can never both control it.
	for _, other := range world.worldPlayers {
		if other.username == player.username {
			return 0, "You are already logged in."
		}
	}
	if world.teamQuantities[player.team] >= CAPACITY_PER_TEAM {
		return 0, "This world is at capacity."
	}
	if limit := world.config.manifest.MaxPlayers; limit > 0 && len(world.worldPlayers) >= limit {
		return 0, "This world is at capacity."
	}
	return world.addLockedPlayer(player), ""
}

func (world *World) removePlayer(p *Player) {
	world.wPlayerMutex.Lock()
	delete(world.worldPlayers, p.id)
	previousCount := world.teamQuantities[p.team]
	world.teamQuantities[p.team] = previousCount - 1
	world.wPlayerMutex.Unlock()
}

func (world *World) getPlayerById(id string) *Player {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	player := world.worldPlayers[id]
	return player
}

//////////////////////////////////////////////////
//  Log in

const ACCEPTABLE_LOG_IN_DELAY_SECONDS = 15

func createLoginRequest(record PlayerRecord) *LoginRequest {
	return &LoginRequest{
		Token:     createRandomToken(),
		Record:    record,
		UserID:    record.UserID,
		timestamp: time.Now(),
	}
}

func (world *World) addIncoming(loginRequest *LoginRequest) {
	world.incomingPlayerMutex.Lock()
	defer world.incomingPlayerMutex.Unlock()
	world.incomingPlayers[loginRequest.Token] = loginRequest
}

func (world *World) retreiveIncoming(token string) *LoginRequest {
	world.incomingPlayerMutex.Lock()
	defer world.incomingPlayerMutex.Unlock()

	for key, request := range world.incomingPlayers {
		if isOverNSecondsAgo(request.timestamp, ACCEPTABLE_LOG_IN_DELAY_SECONDS) {
			delete(world.incomingPlayers, key)
			continue
		}
		if key == token {
			delete(world.incomingPlayers, key)
			return request
		}

	}
	return nil
}

func isOverNSecondsAgo(t time.Time, n int) bool {
	return time.Since(t) > time.Duration(n)*time.Second
}

func createRandomToken() string {
	token := make([]byte, 16)
	_, err := rand.Read(token)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(token)
}

func (world *World) join(incoming *LoginRequest, conn WebsocketConnection) *Player {
	// fmt.Println("Joining " + incoming.Record.Username)
	if world.isLoggedInAlready(incoming.Record.Username) {
		sendUnableToJoinMessage(conn, "You are already logged in.")
		logger.Warn().Msg("User attempting to log in but is logged in already: " + incoming.Record.Username)
		return nil
	}

	// Read after flushing the previous session's writes; the record captured
	// at HTTP sign-in may predate that session's logout.
	record := incoming.Record
	if world.profiles != nil {
		if fresh, ok := world.profiles.Load(record.Username); ok {
			record = fresh
		}
	}
	newPlayer := world.newPlayerFromRecord(record, incoming.Token)
	newPlayer.userID = incoming.UserID
	location := newPlayer.activeLocation()
	stage := newPlayer.fetchStageSync(location.Stage)
	y, x := location.Y, location.X
	if !validCoordinate(y, x, stage) {
		if spawn, ok := newPlayer.worldSpawn(); ok {
			stage, y, x = newPlayer.fetchStageSync(spawn.Stage), spawn.Y, spawn.X
		} else {
			stage = getStageByNameOrGetDefault(newPlayer, incoming.Record.StageName)
		}
	}
	if !validCoordinate(y, x, stage) {
		sendUnableToJoinMessage(conn, "Your spawn point is unavailable.")
		return nil
	}

	if world.teamAtCapacity(newPlayer.getTeamNameSync()) {
		sendUnableToJoinMessage(conn, "Your team is at capacity.")
		return nil
	}

	camera := newCamera(newPlayer.updates)
	emptyScreen := emptyScreenBySize(camera.height, camera.width)
	if !sendInitialScreen(conn, emptyScreen) {
		return nil
	}
	newPlayer.camera = camera

	newPlayer.conn = conn
	count, refusal := world.admitPlayer(newPlayer)
	if refusal != "" {
		sendUnableToJoinMessage(conn, refusal)
		return nil
	}
	newPlayer.updateRecordOnLogin()
	go newPlayer.sendUpdates()

	trySetPeakPlayerCount(world, count)

	placePlayerOnStageAt(newPlayer, stage, y, x)
	newPlayer.markPlaced()
	newPlayer.persist(stage.tiles[y][x]) // commits any migration or recovery
	newPlayer.updatePlayerHud()
	return newPlayer
}

func newCamera(playerUpdates chan []byte) *Camera {
	cam := Camera{
		followsPlayer: true,
		height:        VIEW_HEIGHT,
		width:         VIEW_WIDTH,
		padding:       5,
		topLeft:       nil,
		outgoing:      playerUpdates,
	}
	return &cam
}

const unableToJoin = `
<div id="main_view" hx-swap-oob="true">
	<b>
		<span>Unable to join.<br />
		%s</span><br />
		<a href="#" hx-get="/worlds" hx-target="#page"> Try again</a>
	</b>
</div>`

func sendUnableToJoinMessage(conn WebsocketConnection, description string) {
	errorMessage := fmt.Sprintf(unableToJoin, description)
	conn.WriteMessage(websocket.TextMessage, []byte(errorMessage))
}

func sendInitialScreen(conn WebsocketConnection, screen []byte) bool {
	err := conn.SetWriteDeadline(time.Now().Add(4000 * time.Millisecond))
	if err != nil {
		logger.Warn().Msg("Failed to set deadline on join")
		return false
	}
	err = conn.WriteMessage(websocket.TextMessage, screen)
	if err != nil {
		logger.Warn().Msg("Failed to write message on join")
		return false
	}
	return true
}

func (world *World) teamAtCapacity(teamName string) bool {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	count := world.teamQuantities[teamName]
	if world.config != nil && world.config.manifest.MaxPlayers > 0 && len(world.worldPlayers) >= world.config.manifest.MaxPlayers {
		return true
	}
	return count >= CAPACITY_PER_TEAM
}

func (world *World) validTeam(team string) bool {
	if len(world.config.manifest.Teams) == 0 {
		return validTeam(team)
	}
	for _, candidate := range world.config.manifest.Teams {
		if candidate.ID == team {
			return true
		}
	}
	return false
}

func (world *World) newPlayerFromRecord(record PlayerRecord, id string) *Player {
	// probably take this out later...
	if record.Team == "" {
		record.Team = "sky-blue"
	}
	newPlayer := &Player{
		id:                       id,
		username:                 record.Username,
		updates:                  make(chan []byte),
		sessionTimeOutViolations: atomic.Int32{},
		tangible:                 true,
		tangibilityLock:          sync.Mutex{},
		actions:                  createDefaultActions(),
		world:                    world,
		playerStages:             make(map[string]*Stage),
		watchers:                 make(map[*playerWatcher]struct{}),
		team:                     record.Team,
		accomplishments:          SyncAccomplishmentList{Accomplishments: record.Accomplishments},
		SyncMenuList: SyncMenuList{
			menues: map[string]Menu{
				"pause":           pauseMenu,
				"map":             mapMenu,
				"stats":           statsMenu,
				"respawn":         respawnMenu,
				"accomplishments": accomplishmentsMenu,
				"skip":            skipTutorialMenu,
			}, // Break out differently ? Maintenence req / scary
		},
	}
	if newPlayer.accomplishments.Accomplishments == nil {
		newPlayer.accomplishments.Accomplishments = make(map[string]Accomplishment)
	}

	newPlayer.loadProfile(world.prepareRecord(record))
	storePlayerStats(&newPlayer.PlayerStats, record)

	newPlayer.setIcon()
	return newPlayer
}

func storePlayerStats(stats *PlayerStats, record PlayerRecord) {
	stats.deathCount.Store(record.Stats.DeathCount)
	stats.killCount.Store(record.Stats.KillCount)
	stats.killCountNpc.Store(record.Stats.KillCountNpc)
	stats.goalsScored.Store(record.Stats.GoalsScored)
	stats.peakKillStreak.Store(record.Stats.PeakKillStreak)
	stats.peakWealth.Store(record.Stats.PeakWealth)
}

func (world *World) isLoggedInAlready(username string) bool {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	for _, player := range world.worldPlayers {
		if player.username == username {
			return true
		}
	}
	return false
}

//////////////////////////////////////////////////////
//	Logging Out

func processLogouts(players chan *Player) {
	for {
		player, ok := <-players
		if !ok {
			return
		}

		completeLogout(player)
	}
}

func initiateLogout(player *Player) {
	if !player.logoutInitiated.CompareAndSwap(false, true) {
		return
	}

	player.tangibilityLock.Lock()
	defer player.tangibilityLock.Unlock()
	player.tangible = false
	player.notifyWatchersPlayerLoggedOut()

	logger.Info().Msg("initate logout: " + player.username)
	//   Add time delay to prevent rage quit ? - Consequence of intangibility in this window?
	removeFromTileAndStage(player)

	player.world.playersToLogout <- player
}

func completeLogout(player *Player) {
	if !player.logoutCompleted.CompareAndSwap(false, true) {
		return
	}

	player.updateRecordOnLogout() // Should return error

	player.world.leaderBoard.mostDangerous.incoming <- PlayerStreakRecord{id: player.id, username: player.username, killstreak: 0, team: ""}
	player.world.removePlayer(player)
	incrementSessionLogouts(player.world)

	player.closeConnectionSync() // If Read deadline is missed conn may still be open
	close(player.updates)

	logger.Info().Msg("Logout complete: " + player.username)
}

///////////////////////////////////////////////////////////////
// References / Lookup

func getRelativeTile(source *Tile, yOff, xOff int, character Character) *Tile {
	destY := source.y + yOff
	destX := source.x + xOff
	if validCoordinate(destY, destX, source.stage) {
		return source.stage.tiles[destY][destX]
	} else {
		escapesVertically, escapesHorizontally := validityByAxis(destY, destX, source.stage.tiles)
		if escapesVertically && escapesHorizontally {
			// in bloop world cardinal direction travel may be non-communative
			// therefore north-east etc neighbor is not uniquely defined
			// order can probably be uniquely determined when tile.y != tile.x
			return nil
		}
		if escapesVertically {
			var newStage *Stage
			if yOff > 0 {
				newStage = character.fetchStageSync(source.stage.south)
			}
			if yOff < 0 {
				newStage = character.fetchStageSync(source.stage.north)
			}

			if newStage != nil && validCoordinate(mod(destY, len(newStage.tiles)), destX, newStage) {
				return newStage.tiles[mod(destY, len(newStage.tiles))][destX]
			}
		}
		if escapesHorizontally {
			var newStage *Stage
			if xOff > 0 {
				newStage = character.fetchStageSync(source.stage.east)
			}
			if xOff < 0 {
				newStage = character.fetchStageSync(source.stage.west)
			}

			if newStage != nil && validCoordinate(destY, mod(destX, len(newStage.tiles)), newStage) {
				return newStage.tiles[destY][mod(destX, len(newStage.tiles))]
			}
		}

		return nil
	}
}

///////////////////////////////////////////////////////////////
// LeaderBoards

type LeaderBoard struct {
	mostDangerous MaxStreakHeap
	scoreboard    Scoreboard
}

type Scoreboard struct {
	data sync.Map
}

func (s *Scoreboard) Increment(team string) int {
	val, _ := s.data.LoadOrStore(team, &atomic.Int64{})
	score := val.(*atomic.Int64)

	score.Add(1)
	return int(score.Load())
}

func (s *Scoreboard) ResetAll() {
	s.data.Range(func(key, value interface{}) bool {
		if score, ok := value.(*atomic.Int64); ok {
			score.Store(0)
		}
		return true
	})
}

func (s *Scoreboard) GetScore(team string) int {
	val, ok := s.data.Load(team)
	if !ok {
		return 0 // Team does not exist
	}

	score := val.(*atomic.Int64)
	return int(score.Load())
}

func (s *Scoreboard) Export() map[string]int {
	result := make(map[string]int)
	s.data.Range(func(key, value interface{}) bool {
		team, ok := key.(string)
		if !ok {
			return true
		}
		score, ok := value.(*atomic.Int64)
		if !ok {
			return true
		}
		result[team] = int(score.Load())
		return true
	})
	return result
}

func (s *Scoreboard) Import(data map[string]int) {
	// Existing Data is cleared.
	s.data.Range(func(key, _ interface{}) bool {
		s.data.Delete(key)
		return true
	})
	// Import new data.
	for team, score := range data {
		scoreVal := &atomic.Int64{}
		scoreVal.Store(int64(score))
		s.data.Store(team, scoreVal)
	}
}

//////////////////////////////////////////////////////////////////////////
// Most Dangerous Heap

type MaxStreakHeap struct {
	items    []PlayerStreakRecord
	index    map[string]int // Keep track of indices of record by id
	incoming chan PlayerStreakRecord
}

type PlayerStreakRecord struct {
	id         string
	killstreak int64
	username   string
	team       string
}

func (heap *MaxStreakHeap) Len() int {
	return len(heap.items)
}

func (heap *MaxStreakHeap) Less(i, j int) bool {
	return heap.items[i].killstreak > heap.items[j].killstreak
}

func (heap *MaxStreakHeap) Swap(i, j int) {
	heap.items[i], heap.items[j] = heap.items[j], heap.items[i]
	heap.index[heap.items[i].id], heap.index[heap.items[j].id] = i, j
}

func (h *MaxStreakHeap) Push(x interface{}) {
	n := len(h.items)
	item := x.(PlayerStreakRecord)
	h.items = append(h.items, item)
	h.index[h.items[n].id] = n
	heap.Fix(h, n)
}

func (heap *MaxStreakHeap) Pop() interface{} {
	old := heap.items
	n := len(old)
	item := old[n-1]
	heap.items = old[0 : n-1]
	delete(heap.index, item.id)
	return item
}

func (heap *MaxStreakHeap) Peek() PlayerStreakRecord {
	if len(heap.items) == 0 {
		return PlayerStreakRecord{}
	}
	return heap.items[0]
}

//

func processMostDangerous(world *World, h *MaxStreakHeap) {
	for {
		previousMostDangerous := h.Peek()
		event, ok := <-h.incoming
		if !ok {
			logger.Warn().Msg("Stopping Processing for High-KillStreak Heap - incoming closed")
			break
		}
		position, found := h.index[event.id]
		if !found {
			if event.killstreak != 0 {
				heap.Push(h, event)
			}
		} else {
			if event.killstreak != 0 {
				h.items[position] = event
				heap.Fix(h, position)
			} else {
				heap.Remove(h, position)
			}
		}
		currentMostDangerous := h.Peek()

		if trySetPeakKillStreak(world, currentMostDangerous.killstreak) {
			world.sessionStats.peakSessionKiller = currentMostDangerous.username
		}

		func(currentMostDangerous, previousMostDangerous PlayerStreakRecord) {
			if currentMostDangerous.id != previousMostDangerous.id {
				// new routine prevents deadlock from tangible check (removed)
				crownMostDangerousById(world, currentMostDangerous)
				return
			}
			// current and previous are the same
			if currentMostDangerous.killstreak != previousMostDangerous.killstreak {
				update := fmt.Sprintf("@[%s|%s] is still the most dangerous bloop! (Streak: @[%d|red])", currentMostDangerous.username, currentMostDangerous.team, currentMostDangerous.killstreak)
				broadcastBottomText(world, update)
			}
		}(currentMostDangerous, previousMostDangerous)
	}
}

func crownMostDangerousById(world *World, streakEvent PlayerStreakRecord) {
	if streakEvent.id == "" {
		return
	}
	player := world.getPlayerById(streakEvent.id)
	if player == nil {
		return
	}
	player.setHatByName("most-dangerous")
	player.addAccomplishmentByName(becomeMostDangerous)
	player.world.notifyChangeInMostDangerous(streakEvent)
}

////////////////////////////////////////////////////////////
// World Player bottom text updates

func (world *World) notifyChangeInMostDangerous(streakEvent PlayerStreakRecord) {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	for _, p := range world.worldPlayers {
		if p.id == streakEvent.id {
			p.updateBottomText("You are the most dangerous bloop!")
		} else {
			template := "@[%s|%s] has become the most dangerous bloop! (Streak: @[%d|red])"
			update := fmt.Sprintf(template, streakEvent.username, streakEvent.team, streakEvent.killstreak)
			p.updateBottomText(update)
		}
	}
}

func broadcastBottomText(world *World, message string) {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	for _, p := range world.worldPlayers {
		p.updateBottomText(message)
	}
}

func broadcastUpdate(world *World, message string) {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	for _, p := range world.worldPlayers {
		updateOne(message, p)
	}
}

func awardHatByTeam(world *World, team, hatName string) {
	world.wPlayerMutex.Lock()
	defer world.wPlayerMutex.Unlock()
	for _, p := range world.worldPlayers {
		if p.getTeamNameSync() == team {
			p.setHatByName(hatName)
		}
	}
}
