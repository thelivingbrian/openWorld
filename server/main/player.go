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
	arrivalProtection        atomic.Int64
	id                       string
	userID                   string
	username                 string
	team                     string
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

	profileMu      sync.Mutex
	profile        ProfileRecord // every body; the active body's live values are the atomics above
	revision       int64
	placedBody     string
	dying          atomic.Bool
	traveling      atomic.Bool
	bagNoticeAt    atomic.Int64
	hazardCooldown atomic.Int64
}

type PlayerStats struct {
	killCount      atomic.Int64
	killCountNpc   atomic.Int64
	deathCount     atomic.Int64
	goalsScored    atomic.Int64
	peakKillStreak atomic.Int64
	peakWealth     atomic.Int64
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
	if inPuzzle(player) {
		move(player, yOffset, xOffset)
		return
	}
	if player.useBoost() {
		move(player, 2*yOffset, 2*xOffset)
	} else {
		move(player, yOffset, xOffset)
	}
}

func (player *Player) applyTeleport(teleport *Teleport) {
	if !applyTeleport(player, teleport) {
		return
	}
	if teleport.countTeleport || teleport.countDeath {
		player.recordTeleportReturn(teleport)
		updateHudIfTangible(player)
	}
	sendSoundToPlayer(player, "teleport")
}

///////////////////////////////////////////////////////////////////////
// Death

func handleDeath(player *Player) {
	if !player.dying.CompareAndSwap(false, true) {
		return // a concurrent death of this body is already being resolved
	}
	defer player.dying.Store(false)
	tile := player.getTileSync()
	removeFromTileAndStage(player) // After this should be impossible for any transfer to succeed
	result := player.resolveDeath(time.Now().UTC(), locationOf(tile))
	dropDeathLoot(player, tile, result)
	player.incrementDeathCount()
	player.zeroKillStreak()
	player.setHat("")
	player.setIcon()
	player.actions.reset()

	// The HUD (including money) refreshes inside respawnOnStage, which skips a
	// player whose logout has closed the update channel.
	stage, y, x := player.placementFor(result.Continuation.Location)
	player.persist(nil)
	respawnOnStage(player, stage, y, x, deathMessage(result))
}

func dropDeathLoot(player *Player, tile *Tile, result deathResult) {
	if tile == nil {
		return
	}
	if result.dropCredits > 0 {
		tile.addMoneyAndNotifyAll(result.dropCredits)
	}
	dropStacks(player.world, tile, result.dropped, "")
	tile.updateAll(soundTriggerByName("pop-death"))
}

func respawnOnStage(player *Player, stage *Stage, y, x int, message string) {
	player.tangibilityLock.Lock()
	defer player.tangibilityLock.Unlock()
	if !player.tangible {
		return
	}

	placePlayerOnStageAt(player, stage, y, x)
	player.markPlaced()

	player.updatePlayerHud()
	player.updateBottomText(message)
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

func legacyInfirmary(team string) WorldLocation {
	if team != "sky-blue" && team != "fuchsia" {
		return WorldLocation{Stage: "clinic", Y: 2, X: 2}
	}
	y := 2 // team is "fuchsia" if not "sky-blue"
	if team == "sky-blue" {
		y = 50 // ( 3 * 16 ) + 2
	}
	return WorldLocation{Stage: "infirmary-flattened:0-0", Y: y, X: rand.IntN(4)*16 + 2}
}

func infirmaryStagenameForPlayer(player *Player) string {
	if spawn, ok := player.worldSpawn(); ok {
		return spawn.Stage
	}
	team := player.getTeamNameSync()
	if team != "sky-blue" && team != "fuchsia" {
		return "clinic"
	}

	return "infirmary-flattened:0-0"
}

func infirmaryCoordsForPlayer(player *Player) (int, int) {
	if spawn, ok := player.worldSpawn(); ok {
		return spawn.Y, spawn.X
	}
	team := player.getTeamNameSync()
	if team != "sky-blue" && team != "fuchsia" {
		return 2, 2
	}
	y := 2 // team is "fuchsia" if not "sky-blue"
	if team == "sky-blue" {
		y = 50 // ( 3 * 16 ) + 2
	}
	longitude := rand.IntN(4)
	x := (longitude * 16) + 2
	return y, x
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
	updateOne(`<div id="frontier-event" role="status"></div>`, p)
	p.updatePlayerHud()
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
	player.persist(player.getTileSync())
}

func (player *Player) updateRecordOnLogin() {
	if player.world.db == nil {
		return
	}
	go player.world.db.updateLoginForPlayer(player)
}

func (player *Player) updateRecordOnLogout() {
	player.persistLogout(player.getTileSync())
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
	if player.health.Load() <= 50 {
		player.icon = "dim-" + player.team + " " + player.hat + " r0"
		return player.icon
	} else {
		player.icon = player.team + " " + player.hat + " r0"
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
	player.afterCredit(player.money.Add(int64(n)))
}

func (player *Player) afterCredit(totalMoney int64) {
	defer player.checkWorldAchievements("")
	if SetMaxAtomic64IfGreater(&player.peakWealth, totalMoney) {
		checkMoneyAccomplishments(player, int(totalMoney))
	}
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
