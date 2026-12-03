package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type Player struct {
	id                       string
	userID                   string
	username                 string
	team                     string
	bloopColor               string
	icon                     string
	hat                      string
	viewLock                 sync.Mutex
	world                    *World
	tile                     *Tile
	tileLock                 sync.Mutex
	updates                  chan []byte
	sessionTimeOutViolations atomic.Int32
	textUpdatesInFlight      atomic.Int32
	conn                     WebsocketConnection
	connLock                 sync.RWMutex // Never RLocks?
	tangible                 bool
	tangibilityLock          sync.Mutex
	actions                  *Actions
	playerStages             map[string]*Stage
	pStageMutex              sync.Mutex
	accomplishments          SyncAccomplishmentList
	health                   atomic.Int64
	money                    atomic.Int64
	killstreak               atomic.Int64
	logoutInitiated          atomic.Bool
	logoutCompleted          atomic.Bool
	watchersMutex            sync.RWMutex
	watchers                 map[*playerWatcher]struct{}
	watchMenuMutex           sync.RWMutex
	watchMenuSnapshot        []byte
	PlayerStats
	SyncMenuList
	camera *Camera

	// Serializes Zombloop input, enemy damage and match transitions.
	zombloopMu        sync.Mutex
	zombloopRun       *zombloopRun
	zombloopPreferred string
	zombloopNextPulse time.Time
}

type PlayerStats struct {
	killCount      atomic.Int64
	killCountNpc   atomic.Int64
	deathCount     atomic.Int64
	goalsScored    atomic.Int64
	peakKillStreak atomic.Int64
	peakWealth     atomic.Int64
	maxWave        atomic.Int64
}

////////////////////////////////////////////////////////////
//  Special Movement

func (player *Player) moveNorthBoost() {
	player.moveBoost(-1, 0)
}

func (player *Player) moveSouthBoost() {
	player.moveBoost(1, 0)
}

func (player *Player) moveEastBoost() {
	player.moveBoost(0, 1)
}

func (player *Player) moveWestBoost() {
	player.moveBoost(0, -1)
}

func (player *Player) moveBoost(yOffset int, xOffset int) {
	if player.useBoost() {
		move(player, 2*yOffset, 2*xOffset)
	} else {
		move(player, yOffset, xOffset)
	}
}

func (player *Player) applyTeleport(teleport *Teleport) {
	applyTeleport(player, teleport)
	sendSoundToPlayer(player, "teleport")
}

///////////////////////////////////////////////////////////////////////
// Death

func handleDeath(player *Player) {
	if player.world.zombloop != nil {
		player.returnToZombloopLobby(true)
		return
	}
	popAndDropMoney(player)
	removeFromTileAndStage(player) // After this should be impossible for any transfer to succeed
	player.incrementDeathCount()
	player.resetHealth()
	player.zeroKillStreak()
	player.setHat("")
	player.setIcon()
	player.actions.reset()

	spawn := player.respawnLocation()
	stage := player.fetchStageSync(spawn.Stage)
	player.updateRecordOnDeath(stage.tiles[spawn.Y][spawn.X])
	respawnOnStage(player, stage, spawn.Y, spawn.X)
}

func popAndDropMoney(player *Player) {
	tile := player.getTileSync()

	playerLostMoney := halveMoneyOf(player)
	moneyToAdd := max(playerLostMoney, 10)
	tile.addMoneyAndNotifyAll(moneyToAdd)

	pop := soundTriggerByName("pop-death")
	tile.updateAll(pop)
}

func halveMoneyOf(player *Player) int {
	lost := player.halveMoney()
	updateOne(spanMoney(player.money.Load()), player)
	return int(lost)
}

func respawnOnStage(player *Player, stage *Stage, y, x int) {
	player.tangibilityLock.Lock()
	defer player.tangibilityLock.Unlock()
	if !player.tangible {
		return
	}

	placePlayerOnStageAt(player, stage, y, x)

	player.updatePlayerHud()
	player.updateBottomText("You have died.")
}

func removeFromTileAndStage(player *Player) {
	player.tileLock.Lock()
	defer player.tileLock.Unlock()
	if player.tile == nil {
		return
	}
	player.tile.removePlayerAndNotifyOthers(player)
	player.tile.stage.removeLockedPlayerById(player.id)

	player.camera.drop()
}

func (player *Player) respawnLocation() WorldLocation {
	spawn, configured := player.worldSpawn()
	team := player.getTeamNameSync()
	if team != "sky-blue" && team != "fuchsia" {
		if configured {
			return spawn
		}
		return WorldLocation{Stage: "clinic", Y: 2, X: 2}
	}

	const infirmary = "infirmary-flattened:0-0"
	y := 2
	if team == "sky-blue" {
		y = 50
	}
	columns := []int{2, 18, 34, 50}
	if configured {
		// The hosted Bloop seed originally copied the tutorial entry into both team spawns.
		tutorial := WorldLocation{Stage: "tutorial1:0-0", Y: 3, X: 3}
		if spawn != tutorial || player.world.config.manifest.Entry != tutorial {
			return spawn
		}
		area, ok := player.world.areaFromName(infirmary)
		if !ok || !area.Safe || y >= len(area.Tiles) {
			return spawn
		}
		walkable := columns[:0]
		for _, x := range columns {
			if x < len(area.Tiles[y]) && area.Tiles[y][x].Walkable {
				walkable = append(walkable, x)
			}
		}
		if len(walkable) == 0 {
			return spawn
		}
		columns = walkable
	}
	return WorldLocation{Stage: infirmary, Y: y, X: columns[rand.IntN(len(columns))]}
}

func (player *Player) worldSpawn() (WorldLocation, bool) {
	if player.world == nil || player.world.config == nil {
		return WorldLocation{}, false
	}
	manifest := player.world.config.manifest
	if manifest.Entry.Stage == "" {
		return WorldLocation{}, false
	}
	for _, team := range manifest.Teams {
		if team.ID == player.getTeamNameSync() {
			return team.Spawn, true
		}
	}
	return manifest.Entry, true
}

////////////////////////////////////////////////////////////
//	Updates

func (player *Player) sendUpdates() {
	var buffer bytes.Buffer
	const maxBufferSize = 10 * 256 * 1024

	shouldSendUpdates := true
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case update, ok := <-player.updates:
			if !ok {
				logger.Info().Msg("Player:" + player.username + "- update channel closed")
				return
			}
			player.publishWatchUpdate(update)
			if !shouldSendUpdates {
				continue
			}

			if buffer.Len()+len(update) < maxBufferSize {
				// Accumulate the update in the buffer.
				buffer.Write(update)
			} else {
				logger.Warn().Msg(fmt.Sprintf("Player: %s - buffer exceeded %d bytes, wiping buffer\n", player.username, maxBufferSize))
				buffer.Reset()
			}
		case <-ticker.C:
			if !shouldSendUpdates || buffer.Len() == 0 {
				continue
			}
			// Every 25ms, if there's anything in the buffer, send it.
			err := writePlayerUpdate(player, buffer.Bytes())
			if err != nil {
				//logger.Warn().Err(err).Msg("Error - Stopping furture sends: ")
				shouldSendUpdates = false
				player.closeConnectionSync()
			}

			buffer.Reset()
		}
	}
}

func sendUpdate(player *Player, update []byte) error {
	player.publishWatchUpdate(update)
	return writePlayerUpdate(player, update)
}

func writePlayerUpdate(player *Player, update []byte) error {
	player.connLock.Lock()
	defer player.connLock.Unlock()
	if player.conn == nil {
		return errors.New("Connection is expired for: " + player.username)
	}

	err := player.conn.SetWriteDeadline(time.Now().Add(2000 * time.Millisecond))
	if err != nil {
		logger.Error().Err(err).Msg("Failed to set write deadline:")
		return err
	}
	err = player.conn.WriteMessage(websocket.TextMessage, update)
	if err != nil {
		// Technically can be any write error
		logger.Debug().Msg("Incrementing websocket session timeout violations for: " + player.username)
		if player.sessionTimeOutViolations.Add(1) >= 2 {
			return err
		}
	}

	return nil
}

// Updates - Enqueue
func updatePlayerHighlights(player *Player) {
	impactedTiles := player.updateSpaceHighlights()
	player.updates <- highlightBoxesForPlayer(player, impactedTiles)
}

func updatePlayerAfterStageChange(p *Player) {
	p.setSpaceHighlights()
	updateEntireExistingScreen(p)
}

func updateEntireExistingScreen(player *Player) {
	player.updates <- entireScreenAsSwaps(player)
}

const bottomTextTemplate = `
<div id="bottom_text">
	&nbsp;&nbsp;> %s
</div>`

const bottomTextEmpty = `
<div id="bottom_text">
</div>`

func (player *Player) updateBottomText(message string) {
	msg := fmt.Sprintf(bottomTextTemplate, processStringForColors(message))
	updateOne(msg, player) // Potential to send on closed ?
	player.textUpdatesInFlight.Add(1)
	go tryClearBottomTextAfter(player, 5000)
}

func tryClearBottomTextAfter(player *Player, delay int) {
	time.Sleep(time.Millisecond * time.Duration(delay))
	if player.textUpdatesInFlight.Add(-1) == 0 {
		ownLock := player.tangibilityLock.TryLock()
		if !ownLock {
			return
		}
		defer player.tangibilityLock.Unlock()
		if !player.tangible {
			return
		}

		updateOne(bottomTextEmpty, player)
	}
}

func (player *Player) updatePlayerHud() {
	player.updatePlayerBox()
	updateOne(divPlayerInformation(player), player)
}

func (player *Player) updatePlayerBox() {
	icon := player.setIcon()
	tile := player.getTileSync()
	updateOne(playerBoxSpecifc(tile.y, tile.x, icon), player)
}

func sendSoundToPlayer(player *Player, soundName string) {
	updateOne(soundTriggerByName(soundName), player)
}

func soundTriggerByName(soundName string) string {
	return fmt.Sprintf(`<div id="sound">%s</div>`, soundName)

}

// chan Update

func updateOne(update string, player *Player) {
	player.updates <- []byte(update)
}

// Database update

func (player *Player) updateRecord() {
	if player.world.previewScores != nil {
		player.world.previewScores.save(player)
	}
	if player.world.db == nil {
		return
	}
	currentTile := player.getTileSync()
	go player.world.db.updateRecordForPlayer(player, currentTile)
}

func (player *Player) updateRecordOnDeath(respawnTile *Tile) {
	if player.world.db == nil {
		return
	}
	// vs just incrementing death count?
	go player.world.db.updateRecordForPlayer(player, respawnTile)
}

func (player *Player) updateRecordOnLogin() {
	if player.world.db == nil {
		return
	}
	go player.world.db.updateLoginForPlayer(player)
}
func (player *Player) updateRecordOnLogout() {
	currentTile := player.getTileSync()
	if player.world == nil || player.world.db == nil || currentTile == nil {
		return
	}
	go player.world.db.updatePlayerRecordOnLogout(player, currentTile)
}

/////////////////////////////////////////////////////////////
// Stages

func getStageByNameOrGetDefault(player *Player, stagename string) *Stage {
	// Never returns nil - Used on login as protection against old records with nonexistant locations
	stage := player.fetchStageSync(stagename)
	if stage == nil {
		logger.Warn().Msg("WARNING: Fetching default stage instead of: " + stagename)
		if spawn, ok := player.worldSpawn(); ok {
			return player.fetchStageSync(spawn.Stage)
		}
		stage = player.fetchStageSync("clinic")
		if stage == nil {
			panic("Default stage not found")
		}
	}
	return stage
}

/////////////////////////////////////////////////////////////
//  Hats

func (player *Player) setHatByName(hatName string) {
	hat, ok := HAT_NAME_TO_TRIM[hatName]
	if !ok {
		return
	}
	player.setHat(hat)
	updateIconForAllIfTangible(player) // May not originate from click hence check tangible
}

func updateIconForAllIfTangible(player *Player) {
	player.setIcon()
	ownLock := player.tangibilityLock.TryLock()
	if !ownLock {
		return
	}
	defer player.tangibilityLock.Unlock()
	if !player.tangible {
		return
	}
	tile := player.getTileSync()
	tile.updateAll(characterBox(tile))
}

func (player *Player) setHat(hat string) {
	player.viewLock.Lock()
	defer player.viewLock.Unlock()
	player.hat = hat
}

/////////////////////////////////////////////////////////////
//  Accomplishments

func (player *Player) addAccomplishmentByName(accomplishmentName string) {
	acc := player.accomplishments.addByName(accomplishmentName)
	if acc == nil {
		return
	}
	if player.world.db != nil {
		player.world.db.addAccomplishmentToPlayer(player.world.config.worldID, player.username, acc.Name, *acc)
	}
}

/////////////////////////////////////////////////////////////
// Observers

func (player *Player) resetHealth() {
	player.health.Store(150)
}

// Icon Observer, note that health can not be locked
func (player *Player) setIcon() string {
	player.viewLock.Lock()
	defer player.viewLock.Unlock()
	color := player.team
	if player.bloopColor != "" {
		color = player.bloopColor
	}
	if player.health.Load() <= 50 && player.bloopColor == "" {
		player.icon = "dim-" + color + " " + player.hat + " r0"
		return player.icon
	} else {
		player.icon = color + " " + player.hat + " r0"
		return player.icon
	}
}

func (player *Player) getTeamNameSync() string {
	player.viewLock.Lock()
	defer player.viewLock.Unlock()
	return player.team
}

func (player *Player) halveMoney() int64 {
	// Currently lost and remaining money are equal but may want to split into two returns
	// e.g. for factor other than 1/2
	for {
		old := player.money.Load()
		new := old / 2
		if player.money.CompareAndSwap(old, new) {
			return new
		}
	}
}

func (player *Player) addMoneyAndUpdate(n int) {
	defer player.checkWorldAchievements("")
	totalMoney := player.money.Add(int64(n))
	if SetMaxAtomic64IfGreater(&player.peakWealth, totalMoney) {
		checkMoneyAccomplishments(player, int(totalMoney))
	}

	// Track richest?

	updateOne(spanMoney(totalMoney), player)
}

func (player *Player) zeroKillStreak() {
	player.killstreak.Store(0)
	player.world.leaderBoard.mostDangerous.incoming <- PlayerStreakRecord{id: player.id, username: player.username, killstreak: 0, team: player.getTeamNameSync()}
}

func (player *Player) incrementKillStreak() int64 {
	defer player.checkWorldAchievements("")
	currentKs := player.killstreak.Add(1)
	if SetMaxAtomic64IfGreater(&player.peakKillStreak, currentKs) {
		checkStreakAccomplishments(player, int(currentKs))
	}

	// Vs - character.updateHud ?
	updateStreakIfTangible(player) // initiator may not have initiatied via click -> check tangible needed

	player.world.leaderBoard.mostDangerous.incoming <- PlayerStreakRecord{id: player.id, username: player.username, killstreak: currentKs, team: player.getTeamNameSync()}
	return currentKs
}

func (player *Player) incrementKillCount() int64 {
	defer player.checkWorldAchievements("")
	player.addAccomplishmentByName(defeatPlayer)
	return player.killCount.Add(1)
}

func (player *Player) incrementKillCountNpc() int64 {
	defer player.checkWorldAchievements("")
	return player.killCountNpc.Add(1)
}

func (player *Player) incrementDeathCount() int64 {
	defer player.checkWorldAchievements("")
	return player.deathCount.Add(1)
}

func (player *Player) incrementGoalsScored() int64 {
	defer player.checkWorldAchievements("")
	return player.goalsScored.Add(1)
}

// generally will trigger a logout
func (player *Player) closeConnectionSync() error {
	player.connLock.Lock()
	defer player.connLock.Unlock()
	if player.conn == nil {
		return errors.New("player connection nil before attempted close")
	}
	return player.conn.Close()
}
