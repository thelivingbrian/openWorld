package main

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Tile struct {
	material          Material
	characterMap      map[string]Character
	CharacterMutex    sync.Mutex
	interactable      *Interactable
	interactableMutex sync.Mutex
	stage             *Stage
	teleport          *Teleport // Should/could be interactable? - questionable
	y                 int
	x                 int
	eventsInFlight    atomic.Int32
	itemMutex         sync.Mutex
	gateMode          atomic.Int32
	spawnOwner        string
	powerUp           *PowerUp
	money             int
	boosts            int
	pickups           []*Pickup
	quickSwapTemplate string
	bottomText        string
	primaryZone       *CameraZone   // Zone tile belongs to (Can see tile by defalt)
	adjacentZones     []*CameraZone // Cameras in these zones only can also see this tile
}

type Teleport struct {
	destStage          string
	destY              int
	destX              int
	sourceStage        string
	confirmation       bool
	rejectInteractable bool
	allowedTeams       []string
	deniedMessage      string
	countTeleport      bool
	countDeath         bool
}

func newTile(mat Material, y int, x int) *Tile {
	return &Tile{
		material:          mat,
		characterMap:      make(map[string]Character),
		CharacterMutex:    sync.Mutex{},
		stage:             nil,
		teleport:          nil,
		y:                 y,
		x:                 x,
		eventsInFlight:    atomic.Int32{},
		itemMutex:         sync.Mutex{},
		powerUp:           nil,
		boosts:            0,
		money:             0,
		quickSwapTemplate: makeQuickSwapTemplate(mat, y, x),
		bottomText:        mat.DisplayText, // Pre-process needed *String to have option of null?
	}
}

////////////////////////////////////////////////
// Quickswaps

func makeQuickSwapTemplate(mat Material, y, x int) string {
	// weird pattern here
	placeHold := "%s" // later becomes player, interactable, svg, weather, and highlight boxes

	out := ""
	out += swapToken(y, x, "Lg1", "g1", mat.Ground1Css)
	out += swapToken(y, x, "Lg2", "g2", mat.Ground2Css)
	out += swapToken(y, x, "Lf1", "f1", mat.Floor1Css)
	out += swapToken(y, x, "Lf2", "f2", mat.Floor2Css)
	out += placeHold
	out += placeHold
	out += placeHold
	out += swapToken(y, x, "Lc1", "c1", mat.Ceiling1Css)
	out += swapToken(y, x, "Lc2", "c2", mat.Ceiling2Css)
	out += placeHold
	out += placeHold

	return out
}

func swapToken(y, x int, prefix, _, color string) string {
	return fmt.Sprintf(`[~ id="%s" y="%d" x="%d" class="%s"]`, prefix, y, x, color)
}

////////////////////////////////////////////////////////////
// Add Character

// Player

func (tile *Tile) addPlayerAndNotifyAll(player *Player) {
	player.tileLock.Lock()
	defer player.tileLock.Unlock()
	tile.addLockedPlayerToTile(player)
	tile.updateAll(characterBox(tile))
}

func (tile *Tile) addLockedPlayerToTile(player *Player) {
	tile.CharacterMutex.Lock()
	defer tile.CharacterMutex.Unlock()

	// technically can race, e.g. with interactable reaction
	if tile.bottomText != "" {
		player.updateBottomText(tile.bottomText)
	}

	if tile.collectItemsForPlayer(player) {
		sendSoundToPlayer(player, "money")
		tile.updateAll(svgFromTile(tile))
	}

	// player's tile lock should be held
	tile.characterMap[player.id] = player
	player.tile = tile

	for _, ch := range tile.characterMap {
		if npc, ok := ch.(*NonPlayer); ok && npc.hazard && npc.hazardDamage > 0 {
			go applyHazardContact(player, tile, npc, npc.hazardDamage)
			break
		}
	}

	if point, ok := player.world.servicePointAt(tile); ok {
		go openServicePoint(player, point)
	}

	if tile.teleport != nil {
		if tile.teleport.confirmation {
			if teleportAllowed(player, tile.teleport) {
				player.setMenu("teleport", continueTeleporting(tile.teleport))
				turnMenuOnByName(player, "teleport")
			} else {
				msg := tile.teleport.deniedMessage
				if msg == "" {
					msg = "Crew only."
				}
				go notifyIfTangible(player, msg, false)
			}
		} else {
			// new routine prevents deadlock
			go player.applyTeleport(tile.teleport)
		}
	}
}

func (tile *Tile) collectItemsForPlayer(player *Player) bool {
	collected, full, itemChange := tile.collectLocked(player)
	player.noticeCollection(tile, collected, full)
	return itemChange
}

func (tile *Tile) collectLocked(player *Player) ([]ItemStack, bool, bool) {
	itemChange := false

	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	collected, full := player.collectPickupsLocked(tile)
	itemChange = len(collected) > 0
	if tile.powerUp != nil {
		tile.spawnOwner = ""
		powerUp := tile.powerUp
		tile.powerUp = nil
		addPowerToStack(player, powerUp)
		itemChange = true
	}
	if tile.money != 0 {
		player.addMoneyAndUpdate(tile.money)
		tile.money = 0
		tile.spawnOwner = ""
		itemChange = true
	}
	if tile.boosts > 0 {
		player.addBoostsAndUpdate(tile.boosts)
		tile.boosts = 0
		tile.spawnOwner = ""
		itemChange = true
	}
	return collected, full, itemChange
}

// npc

func addNPCAndNotifyOthers(npc *NonPlayer, tile *Tile) {
	npc.tileLock.Lock()
	defer npc.tileLock.Unlock()
	addLockedNPCToTile(npc, tile)
	tile.updateAll(characterBox(tile))
}

func addLockedNPCToTile(npc *NonPlayer, tile *Tile) {
	tile.CharacterMutex.Lock()
	defer tile.CharacterMutex.Unlock()
	if collectItemNPC(tile, npc) {
		tile.updateAll(svgFromTile(tile))
	}
	tile.characterMap[npc.id] = npc
	npc.tile = tile
	// No teleport for npc currently
}

func collectItemNPC(tile *Tile, npc *NonPlayer) bool {
	itemChange := false
	if npc.ambient || npc.hazard {
		return false
	}

	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	if tile.powerUp != nil {
		tile.powerUp = nil
		// Activate power
		itemChange = true
	}
	if tile.money != 0 {
		npc.money.Add(int64(tile.money))
		tile.money = 0
		tile.spawnOwner = ""
		itemChange = true
	}
	if tile.boosts > 0 {
		npc.boosts.Add(int64(tile.boosts))
		tile.boosts = 0
		tile.spawnOwner = ""
		itemChange = true
	}
	if itemChange {
		tile.spawnOwner = ""
	}
	return itemChange
}

func (tile *Tile) removePlayerAndNotifyOthers(player *Player) (success bool) {
	success = tryRemoveCharacterById(tile, player.id)
	if success {
		tile.updateAll(characterBox(tile))
	} else {
		// Possible under what circumstance :
		//   Handle death can race with logout to produce this (harmlessly?)
		logger.Warn().Msg("WARN : FAILED TO REMOVE PLAYER :(")
	}
	return success
}

func tryRemoveCharacterById(tile *Tile, id string) bool {
	tile.CharacterMutex.Lock()
	defer tile.CharacterMutex.Unlock()

	_, foundOnTile := tile.characterMap[id]
	if !foundOnTile {
		return false
	}

	delete(tile.characterMap, id)
	return true
}

func (tile *Tile) getACharacter() Character {
	tile.CharacterMutex.Lock()
	defer tile.CharacterMutex.Unlock()
	for _, player := range tile.characterMap {
		return player
	}
	return nil
}

/////////////////////////////////////////////////////////////////////
// Updates

func (tile *Tile) updateAll(update string) {
	// Send to zone containing this tile and neighboring zones (Only cameras in these zones can see this tile)
	tile.primaryZone.updateAll(update)
	for _, section := range tile.adjacentZones {
		section.updateAll(update)
	}
}

func (tile *Tile) updateAllWithSound(soundName string) {
	tile.updateAll(soundTriggerByName(soundName))
}

/////////////////////////////////////////////////////////////////////
// Damage

func damageAndIndicate(tiles []*Tile, initiator Character, damage int) int {
	fatalities := 0
	color := randomFieryColor()
	for _, tile := range tiles {
		fatalities += tile.damageAll(damage, initiator)
		destroyFragileInteractable(tile, initiator)
		tile.eventsInFlight.Add(1)
		tile.updateAll(weatherBox(tile, color) + soundTriggerByName("explosion"))
		go tile.tryToNotifyAfter(100)
	}
	return fatalities
}

func (tile *Tile) damageAll(dmg int, initiator Character) int {
	fatalities := 0
	for _, character := range tile.copyOfCharacters() {
		fatal := character.takeDamageFrom(initiator, dmg)
		if fatal {
			fatalities++
		}
	}
	tile.updateAll(characterBox(tile))
	return fatalities
}

func (tile *Tile) copyOfCharacters() []Character {
	players := make([]Character, 0)
	tile.CharacterMutex.Lock()
	for _, player := range tile.characterMap {
		players = append(players, player)
	}
	tile.CharacterMutex.Unlock()
	return players
}

func damagePlayerAndHandleDeath(player *Player, dmg int) bool {
	if player.dying.Load() {
		return false
	}
	flashBackgroundColorIfTangible(player, "twilight")
	fatal := reduceHealthAndCheckFatal(player, dmg)
	if fatal {
		handleDeath(player)
	} else if !player.dying.Load() && player.health.Load() > 0 {
		updateHudIfTangible(player)
	}
	return fatal
}

// Damage arrives from other goroutines (NPCs, rivals). A target whose logout
// has closed its update channel must not be sent a HUD: that send panicked
// and took down the world process. Like the streak update, skip the cosmetic
// refresh when the tangibility lock is busy.
func updateHudIfTangible(player *Player) {
	if !player.tangibilityLock.TryLock() {
		return
	}
	defer player.tangibilityLock.Unlock()
	if player.tangible {
		player.updatePlayerHud()
	}
}

func reduceHealthAndCheckFatal(player *Player, dmg int) bool {
	for {
		oldHealth := player.health.Load()
		if oldHealth <= 0 {
			return false
		}
		newHealth := oldHealth - int64(dmg)
		if player.health.CompareAndSwap(oldHealth, newHealth) {
			return newHealth <= 0
		}
	}
}

func hazardDamageRegion(tiles []*Tile, initiator *NonPlayer, damage int) {
	if damage <= 0 || len(tiles) == 0 {
		return
	}
	for _, tile := range tiles {
		if tile == nil || safeFromDamage(tile) {
			continue
		}
		hit := false
		for _, ch := range tile.copyOfCharacters() {
			p, ok := ch.(*Player)
			if !ok {
				continue
			}
			if tryDamageHazardPlayer(p, initiator, damage) {
				hit = true
			}
		}
		if hit {
			tile.updateAll(characterBox(tile))
		}
		tile.eventsInFlight.Add(1)
		tile.updateAll(weatherBox(tile, "cave-gas trsp40"))
		go tile.tryToNotifyAfter(140)
	}
}

func applyHazardContact(player *Player, tile *Tile, initiator *NonPlayer, damage int) {
	if player == nil || tile == nil || player.getTileSync() != tile || safeFromDamage(tile) {
		return
	}
	if tryDamageHazardPlayer(player, initiator, damage) {
		tile.updateAll(characterBox(tile))
	}
}

func tryDamageHazardPlayer(player *Player, initiator *NonPlayer, damage int) bool {
	if player.dying.Load() || time.Now().UnixNano() < player.arrivalProtection.Load() {
		return false
	}
	now := time.Now().UnixNano()
	cooldownUntil := player.hazardCooldown.Load()
	if now < cooldownUntil || !player.hazardCooldown.CompareAndSwap(cooldownUntil, now+int64(450*time.Millisecond)) {
		return false
	}
	return player.takeDamageFrom(initiator, damage)
}

func updateStreakIfTangible(player *Player) {
	ownLock := player.tangibilityLock.TryLock()
	if !ownLock {
		return
	}
	defer player.tangibilityLock.Unlock()
	if !player.tangible {
		return
	}

	html := spanStreak(player.killstreak.Load())
	updateOne(html, player)
}

func safeFromDamage(tile *Tile) bool {
	if tile == nil {
		return true
	}
	if tile.stage.safe {
		return true
	}
	stagename := tile.stage.name
	if stagename == "clinic" {
		return true
	}
	if strings.HasPrefix(stagename, "infirmary") {
		return true
	}
	return false
}

////////////////////////////////////////////////////////////////////////
//  Notify

func (tile *Tile) tryToNotifyAfter(delay int) {
	time.Sleep(time.Millisecond * time.Duration(delay))
	if tile.eventsInFlight.Add(-1) == 0 {
		// blue trsp20 for gloom
		tile.updateAll(weatherBox(tile, tile.stage.weather))
	}
}

//////////////////////////////////////////////////////////////////////
// Interactables

func replaceNilInteractable(tile *Tile, incoming *Interactable) bool {
	if incoming == nil {
		return true
	}
	if tile.groundWalkable() { // Prevents lock contention from using Walkable()
		if !incoming.walkable && hasCharacters(tile) {
			return false
		}
		setLockedInteractableAndUpdate(tile, incoming)
		return true
	}

	return false
}

func setLockedInteractableAndUpdate(tile *Tile, incoming *Interactable) {
	tile.interactable = incoming
	tile.updateAll(interactableBoxSpecific(tile.y, tile.x, tile.interactable))
}

func destroyInteractable(tile *Tile, _ *Player) {
	// *Player is a placeholder for initiator/destroyer in future
	tile.interactableMutex.Lock()
	defer tile.interactableMutex.Unlock()
	if tile.interactable != nil {
		tile.interactable = nil
		tile.updateAll(interactableBoxSpecific(tile.y, tile.x, tile.interactable))
	}
}

func destroyFragileInteractable(tile *Tile, _ Character) {
	// *Player is a placeholder for initiator/destroyer in future
	tile.interactableMutex.Lock()
	defer tile.interactableMutex.Unlock()
	if tile.interactable != nil && tile.interactable.fragile {
		tile.interactable = nil
		tile.updateAll(interactableBoxSpecific(tile.y, tile.x, tile.interactable))
	}
}

func trySetInteractable(tile *Tile, i *Interactable) bool {
	ownLock := tile.interactableMutex.TryLock()
	if !ownLock {
		return false
	}
	defer tile.interactableMutex.Unlock()
	if tile.interactable != nil {
		return false
	}
	tile.interactable = i
	return true
}

func tryGetInteractable(tile *Tile) *Interactable {
	ownLock := tile.interactableMutex.TryLock()
	if !ownLock {
		return nil
	}
	defer tile.interactableMutex.Unlock()
	return tile.interactable
}

/////////////////////////////////////////////////////////////
// Utilities

func walkable(tile *Tile) bool {
	if tile == nil {
		return false
	}
	if !tile.groundWalkable() {
		return false
	}
	tile.interactableMutex.Lock()
	defer tile.interactableMutex.Unlock()
	if tile.interactable != nil {
		return tile.interactable.walkable

	}
	return true
}

func hasCharacters(tile *Tile) bool {
	if tile == nil {
		return false
	}
	tile.CharacterMutex.Lock()
	defer tile.CharacterMutex.Unlock()
	return len(tile.characterMap) > 0
}

func hasTeleport(tile *Tile) bool {
	if tile == nil || tile.teleport == nil {
		return false
	}
	return true
}

func mapOfTileToArray(m map[*Tile]bool) []*Tile {
	out := make([]*Tile, 0)
	for tile := range m {
		out = append(out, tile)
	}
	return out
}

func sliceOfTileToHighlightBoxes(tiles []*Tile, cssClass string) string {
	html := ``
	for _, tile := range tiles {
		html += oobHighlightBox(tile, cssClass)
	}
	return html
}

func everyOtherTileOnStage(tile *Tile) []*Tile {
	out := make([]*Tile, 0)
	for i := range tile.stage.tiles {
		for j := range tile.stage.tiles[i] {
			if tile != tile.stage.tiles[i][j] {
				out = append(out, tile.stage.tiles[i][j])
			}
		}
	}
	return out
}

// use for airlock?
func getVanNeumannNeighborsOfTile(tile *Tile) []*Tile {
	out := make([]*Tile, 0)
	for _, yOff := range []int{-1, 1} {
		y := tile.y + yOff
		x := tile.x
		if y >= 0 && y < len(tile.stage.tiles) && x >= 0 && x < len(tile.stage.tiles[y]) {
			out = append(out, tile.stage.tiles[y][x])
		}
	}
	for _, xOff := range []int{-1, 1} {
		y := tile.y
		x := tile.x + xOff
		if y >= 0 && y < len(tile.stage.tiles) && x >= 0 && x < len(tile.stage.tiles[y]) {
			out = append(out, tile.stage.tiles[y][x])
		}
	}
	return out
}

func getTilesInRadius(tile *Tile, r int) []*Tile {
	out := make([]*Tile, 0)
	for i := -r; i <= r; i++ {
		for j := -r; j <= r; j++ {
			y := tile.y + i
			x := tile.x + j
			if y >= 0 && y < len(tile.stage.tiles) && x >= 0 && x < len(tile.stage.tiles[y]) {
				out = append(out, tile.stage.tiles[y][x])
			}
		}
	}
	return out
}

/////////////////////////////////////////////////////////////////
// Observers / Item state

func (tile *Tile) addPowerUpAndNotifyAll(shape [][2]int) {
	tile.addPowerUp(shape)
	tile.updateAll(svgFromTile(tile))
}

func (tile *Tile) addPowerUp(shape [][2]int) {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	tile.powerUp = &PowerUp{shape}
}

func (tile *Tile) addBoostsAndNotifyAll() {
	tile.addBoosts(10)
	tile.updateAll(svgFromTile(tile))
}

func (tile *Tile) addBoosts(amount int) {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	tile.boosts += amount
}

func (tile *Tile) addMoneyAndNotifyAll(amount int) {
	tile.addMoney(amount)
	tile.updateAll(svgFromTile(tile))
}

func (tile *Tile) addMoney(amount int) {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	tile.money += amount
}

func (tile *Tile) groundWalkable() bool {
	mode := tile.gateMode.Load()
	return mode == 2 || (mode == 0 && tile.material.Walkable)
}
