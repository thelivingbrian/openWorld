package main

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type Character interface {
	getName() string
	getIconSync() string
	getTileSync() *Tile
	getTeamNameSync() string
	fetchStageSync(stagename string) *Stage
	transferBetween(source, dest *Tile)
	push(tile *Tile, incoming *Interactable, yOff, xOff int) bool
	//pushNoReaction(tile *Tile, incoming *Interactable, yOff, xOff int) bool
	takeDamageFrom(initiator Character, dmg int) bool
	incrementKillCount() int64
	incrementKillCountNpc() int64
	incrementKillStreak() int64
	updateRecord()
}

// Move
func moveNorth(character Character) {
	move(character, -1, 0)
}

func moveSouth(character Character) {
	move(character, 1, 0)
}

func moveEast(character Character) {
	move(character, 0, 1)
}

func moveWest(character Character) {
	move(character, 0, -1)
}

func move(character Character, yOffset int, xOffset int) {
	sourceTile := character.getTileSync()
	character.push(sourceTile, nil, yOffset, xOffset)
	destTile := getRelativeTile(sourceTile, yOffset, xOffset, character)
	character.push(destTile, nil, yOffset, xOffset)
	if walkable(destTile) {
		character.transferBetween(sourceTile, destTile)
	}
}

// Push
func pushTeleport(character Character, tile *Tile, incoming *Interactable, yOff, xOff int) bool {
	if tile.teleport.rejectInteractable || !teleportAllowed(character, tile.teleport) {
		return false
	}
	if canBeTeleported(incoming) {
		stage := character.fetchStageSync(tile.teleport.destStage)
		if !validCoordinate(tile.teleport.destY+yOff, tile.teleport.destX+xOff, stage) {
			return false
		}
		return character.push(stage.tiles[tile.teleport.destY+yOff][tile.teleport.destX+xOff], incoming, yOff, xOff)
	}
	return false
}

func canBeTeleported(interactable *Interactable) bool {
	if interactable == nil {
		return false
	}
	return !interactable.rejectTeleport
}

func teleportAllowed(character Character, teleport *Teleport) bool {
	if teleport == nil || len(teleport.allowedTeams) == 0 {
		return true
	}
	team := character.getTeamNameSync()
	for _, allowed := range teleport.allowedTeams {
		if allowed == team {
			return true
		}
	}
	return false
}

// Teleport
func applyTeleport(character Character, teleport *Teleport) bool {
	if !teleportAllowed(character, teleport) {
		if p, ok := character.(*Player); ok {
			msg := teleport.deniedMessage
			if msg == "" {
				msg = "Crew only."
			}
			notifyIfTangible(p, msg, false)
		}
		return false
	}
	stage := character.fetchStageSync(teleport.destStage)
	if !validCoordinate(teleport.destY, teleport.destX, stage) {
		logger.Error().Msg(fmt.Sprint("Fatal: Invalid coords from teleport: ", teleport.destStage, teleport.destY, teleport.destX))
		return false
	}
	// Is using getTileSync a risk with the menu teleport authorizer?
	character.transferBetween(character.getTileSync(), stage.tiles[teleport.destY][teleport.destX])
	return true
}

// Juke
func tryJukeNorth(prev string, character Character) {
	switch prev {
	case "a": // previously heading West - turning north
		jukeRight(0, -1, character)
	case "d": // previously heading East - turning north
		jukeLeft(0, 1, character)
	}
}

func tryJukeSouth(prev string, character Character) {
	switch prev {
	case "d": // previously heading East  - turning South
		jukeRight(0, 1, character)
	case "a": // previously heading West - turning South
		jukeLeft(0, -1, character)
	}
}

func tryJukeWest(prev string, character Character) {
	switch prev {
	case "s": // previously heading South - turning west
		jukeRight(1, 0, character)
	case "w": // previously heading North - turning west
		jukeLeft(-1, 0, character)
	}
}

func tryJukeEast(prev string, character Character) {
	switch prev {
	case "w": // previously heading North - turning east
		jukeRight(-1, 0, character)
	case "s": // previously heading South - turning east
		jukeLeft(1, 0, character)
	}
}

func jukeRight(yOff, xOff int, character Character) {
	rel, rot, current := getRelativeAndRotate(yOff, xOff, character, true)
	if !swapIfEmpty(rel, rot) {
		swapIfEmpty(rel, current)
	}
}
func jukeLeft(yOff, xOff int, character Character) {
	rel, rot, current := getRelativeAndRotate(yOff, xOff, character, false)
	if !swapIfEmpty(rel, rot) {
		swapIfEmpty(rel, current)
	}
}

func getRelativeAndRotate(yOff, xOff int, character Character, clockwise bool) (*Tile, *Tile, *Tile) {
	current := character.getTileSync()
	rel := getRelativeTile(current, yOff, xOff, character) // Tile pushable presumably may be
	y2Off, x2Off := xOff, -yOff
	if !clockwise {
		y2Off, x2Off = -xOff, yOff
	}
	rot := getRelativeTile(current, y2Off, x2Off, character) // Tile Player is about to walk on
	return rel, rot, current
}

/////////////////////////////////////////////////////////////////////
//  Player

func (player *Player) getName() string {
	return player.username
}

func (player *Player) getIconSync() string {
	player.viewLock.Lock()
	defer player.viewLock.Unlock()
	return player.icon
}

func (player *Player) getTileSync() *Tile {
	player.tileLock.Lock()
	defer player.tileLock.Unlock()
	return player.tile
}

func (player *Player) fetchStageSync(stagename string) *Stage {
	player.world.wStageMutex.Lock()
	defer player.world.wStageMutex.Unlock()
	stage, ok := player.world.worldStages[stagename]
	if ok && stage != nil {
		return stage
	}
	teamStageName := stagename + ":" + player.getTeamNameSync()
	stage, ok = player.world.worldStages[teamStageName]
	if ok && stage != nil {
		return stage
	}
	// stagename + prompt for / provide group code

	player.pStageMutex.Lock()
	defer player.pStageMutex.Unlock()
	stage, ok = player.playerStages[stagename]
	if ok && stage != nil {
		return stage
	}

	area, success := player.world.areaFromName(stagename)
	if !success {
		return nil
	}

	stage = createStageFromArea(area) // can create empty stage
	if area.LoadStrategy == "" {
		player.world.worldStages[stagename] = stage
	}
	if area.LoadStrategy == "Team" {
		player.world.worldStages[teamStageName] = stage
	}
	if area.LoadStrategy == "Personal" {
		player.world.preparePersonalStage(player, stage)
		player.playerStages[stagename] = stage
	}
	if area.LoadStrategy == "Individual" {
		// no-op : stage will load fresh each time
	}

	return stage
}

func (p *Player) transferBetween(source, dest *Tile) {
	if source.stage == dest.stage {
		if transferPlayerWithinStage(p, source, dest) {
			updateAllAfterMovement(dest, source)
			updatePlayerHighlights(p)
		}
	} else {
		if transferPlayerAcrossStages(p, source, dest) {
			updateAllAfterMovement(dest, source)
			updatePlayerAfterStageChange(p)
			spawnItemsFor(p, dest.stage)
		}
	}
}
func transferPlayerWithinStage(p *Player, source, dest *Tile) bool {
	p.tileLock.Lock()
	defer p.tileLock.Unlock()

	if !tryRemoveCharacterById(source, p.id) {
		return false
	}

	dest.addLockedPlayerToTile(p)
	return true
}

func transferPlayerAcrossStages(p *Player, source, dest *Tile) bool {
	p.tileLock.Lock()
	defer p.tileLock.Unlock()

	if !tryRemoveCharacterById(source, p.id) {
		return false
	}

	source.stage.removeLockedPlayerById(p.id)
	p.camera.drop()

	if source.stage.safe && !dest.stage.safe {
		p.arrivalProtection.Store(time.Now().Add(1500 * time.Millisecond).UnixNano())
	}
	dest.stage.addLockedPlayer(p)
	p.camera.setView(dest.y, dest.x, dest.stage)

	dest.addLockedPlayerToTile(p)
	return true
}

func updateAllAfterMovement(current, previous *Tile) {
	previous.updateAll(characterBox(previous))
	current.updateAll(characterBox(current))
}

func (p *Player) push(tile *Tile, incoming *Interactable, yOff, xOff int) bool { // Returns if given interacable successfully pushed
	// Do not nil check incoming interactable here.
	// incoming = nil is valid and will continue a push chain
	// e.g. by taking this tile's interactable and pushing it forward
	if tile == nil {
		return false
	}

	if hasTeleport(tile) {
		return pushTeleport(p, tile, incoming, yOff, xOff)
	}

	ownLock := tile.interactableMutex.TryLock()
	if !ownLock {
		return false // Tile is already locked by another operation
	}
	defer tile.interactableMutex.Unlock()

	if tile.interactable == nil {
		return replaceNilInteractable(tile, incoming)
	}

	if tile.interactable.React(incoming, p, tile, yOff, xOff) {
		return true
	}

	if hasStickyGroup(tile.interactable) {
		return pushStickyGroup(p, tile, incoming, yOff, xOff)
	}

	if tile.interactable.pushable {
		nextTile := getRelativeTile(tile, yOff, xOff, p)
		if nextTile != nil {
			if p.push(nextTile, tile.interactable, yOff, xOff) {
				setLockedInteractableAndUpdate(tile, incoming)
				return true
			}
		}
	}

	return false
}

func (target *Player) takeDamageFrom(initiator Character, dmg int) bool {
	if time.Now().UnixNano() < target.arrivalProtection.Load() {
		return false
	}
	location := target.getTileSync()
	if safe(location, target, initiator) {
		return false
	}

	fatal := damagePlayerAndHandleDeath(target, dmg)
	if fatal {
		initiator.incrementKillCount()
		initiator.incrementKillStreak()
		initiator.updateRecord()

		if target.world.db != nil {
			go target.world.db.saveKillEvent(location, initiator, target)
		}
	}
	return fatal
}

func safe(location *Tile, partyA, partyB Character) bool {
	if safeFromDamage(location) || safeFromDamage(partyB.getTileSync()) {
		return true
	}
	if partyA.getTeamNameSync() == partyB.getTeamNameSync() {
		return !friendlyFire(partyA)
	}
	return false
}

func friendlyFire(character Character) bool {
	p, ok := character.(*Player)
	return ok && storyEnabled(p.world) && p.world.config.manifest.Story.FriendlyFire
}

/////////////////////////////////////////////////////////////////////
//  Non-Player

type NonPlayer struct {
	id           string
	terminate    context.CancelFunc
	team         string
	teamLock     sync.Mutex
	icon         string
	iconLow      string
	world        *World
	tile         *Tile
	tileLock     sync.Mutex
	health       atomic.Int64
	money        atomic.Int64
	boosts       atomic.Int64
	killCount    atomic.Int64
	killCountNpc atomic.Int64
	killStreak   atomic.Int64
	ambient      bool // decorative: cannot be harmed and collects nothing
	hazard       bool // environmental hazard: cannot be harmed, collects nothing, single-tile damage
	hazardDamage int
}

func (npc *NonPlayer) getName() string {
	return npc.id
}

func (npc *NonPlayer) getIconSync() string {
	health := npc.health.Load()
	if health <= 50 {
		return npc.iconLow
	}
	return npc.icon
}
func (npc *NonPlayer) getTileSync() *Tile {
	npc.tileLock.Lock()
	defer npc.tileLock.Unlock()
	return npc.tile
}

func (npc *NonPlayer) getTeamNameSync() string {
	npc.teamLock.Lock()
	defer npc.teamLock.Unlock()
	return npc.team
}

func (npc *NonPlayer) fetchStageSync(stagename string) *Stage {
	npc.world.wStageMutex.Lock()
	defer npc.world.wStageMutex.Unlock()
	stage, ok := npc.world.worldStages[stagename]
	if ok && stage != nil {
		return stage
	}

	area, success := npc.world.areaFromName(stagename)
	if !success {
		return nil
	}

	stage = createStageFromArea(area) // can create empty stage
	if area.LoadStrategy == "" {
		npc.world.worldStages[stagename] = stage
	}
	if area.LoadStrategy == "Personal" {
		// npc does not have personal stages
		return nil
	}
	if area.LoadStrategy == "Individual" {
		// npc does not have individual stages
		return nil
	}

	return stage
}

func (npc *NonPlayer) transferBetween(source, dest *Tile) {
	if transferNPCBetweenTiles(npc, source, dest) {
		updateAllAfterMovement(dest, source)
	}
}

func transferNPCBetweenTiles(npc *NonPlayer, source, dest *Tile) bool {
	npc.tileLock.Lock()
	defer npc.tileLock.Unlock()

	if !tryRemoveCharacterById(source, npc.id) {
		return false
	}

	addLockedNPCToTile(npc, dest)
	return true
}
func (npc *NonPlayer) push(tile *Tile, incoming *Interactable, yOff, xOff int) bool {
	if tile == nil { // incoming = nil is valid
		return false
	}

	if hasTeleport(tile) {
		return pushTeleport(npc, tile, incoming, yOff, xOff)
	}

	ownLock := tile.interactableMutex.TryLock()
	if !ownLock {
		return false // Tile is already locked by another operation
	}
	defer tile.interactableMutex.Unlock()

	if tile.interactable == nil {
		return replaceNilInteractable(tile, incoming)
	}

	if tile.interactable.reactions != nil {
		// Reactions are undefined for npc
		return false
	}

	if hasStickyGroup(tile.interactable) {
		return pushStickyGroup(npc, tile, incoming, yOff, xOff)
	}

	if tile.interactable.pushable {
		nextTile := getRelativeTile(tile, yOff, xOff, npc)
		if nextTile != nil {
			if npc.push(nextTile, tile.interactable, yOff, xOff) {
				setLockedInteractableAndUpdate(tile, incoming)
				return true
			}
		}
	}
	return false
}

/////////////////////////////////////////////////////////////////////
// Sticky Group Push (Polyomino)
//
// pushStickyGroup moves an entire connected component of sticky
// interactables as a unit.  The caller MUST already hold
// startTile.interactableMutex (the tile whose sticky interactable is
// being pushed).
//.

func hasStickyGroup(i *Interactable) bool {
	return i != nil && len(i.stickyGroups) > 0
}

func pushStickyGroup(character Character, startTile *Tile, incoming *Interactable, yOff, xOff int) bool {
	return pushConnectedGroup(character, startTile, incoming, yOff, xOff, shouldStickTogether)
}

func shouldStickTogether(source, candidate *Interactable) bool {
	if source == nil || candidate == nil {
		return false
	}
	if len(source.stickyGroups) == 0 || len(candidate.stickyGroups) == 0 {
		return false
	}
	groups := make(map[string]struct{}, len(source.stickyGroups))
	for _, group := range source.stickyGroups {
		groups[group] = struct{}{}
	}
	for _, group := range candidate.stickyGroups {
		if _, ok := groups[group]; ok {
			return true
		}
	}
	return false
}

func pushConnectedGroup(character Character, startTile *Tile, incoming *Interactable, yOff, xOff int, shouldLink func(*Interactable, *Interactable) bool) bool {
	if character == nil || startTile == nil || startTile.stage == nil {
		return false
	}

	// 1. BFS to discover connected sticky group.
	group := []*Tile{startTile}
	inGroup := map[*Tile]bool{startTile: true}
	extraLocks := make([]*Tile, 0) // tiles we TryLocked (excluding startTile)

	queue := []*Tile{startTile}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		for _, offset := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
			neighbor := getRelativeTile(cur, offset[0], offset[1], character)
			if neighbor == nil {
				continue
			}
			if inGroup[neighbor] {
				continue
			}

			ownLock := neighbor.interactableMutex.TryLock()
			if !ownLock {
				// Tile is locked by another operation (likely
				// the push chain
				// that invoked us). Skip – it can't be part of our group.
				continue
			}

			if cur.interactable != nil && neighbor.interactable != nil && shouldLink(cur.interactable, neighbor.interactable) {
				group = append(group, neighbor)
				inGroup[neighbor] = true
				extraLocks = append(extraLocks, neighbor)
				queue = append(queue, neighbor)
			} else {
				neighbor.interactableMutex.Unlock()
			}
		}
	}

	// Ensure all extra group locks are released on return.
	defer func() {
		for _, t := range extraLocks {
			t.interactableMutex.Unlock()
		}
	}()

	// 2. Compute destination for every group member.
	type stickyMove struct {
		src, dest *Tile
		ia        *Interactable
	}
	moves := make([]stickyMove, 0, len(group))
	destLocks := make([]*Tile, 0, len(group))
	defer func() {
		for _, t := range destLocks {
			t.interactableMutex.Unlock()
		}
	}()

	for _, src := range group {
		if src.interactable == nil || !src.interactable.pushable {
			return false
		}

		dest := getRelativeTile(src, yOff, xOff, character)
		if dest == nil {
			return false
		}

		for _, move := range moves {
			if move.dest == dest {
				return false
			}
		}

		if inGroup[dest] {
			// Destination is another group member – it will be vacated.
			moves = append(moves, stickyMove{src: src, dest: dest, ia: src.interactable})
			continue
		}

		if !dest.material.Walkable {
			return false
		}

		if !src.interactable.walkable && hasCharacters(dest) {
			return false
		}

		ownDest := dest.interactableMutex.TryLock()
		if !ownDest {
			return false
		}
		destLocks = append(destLocks, dest)

		result := pushNoReactionLockedTile(character, dest, nil, yOff, xOff)
		if !result {
			return false
		}

		if dest.interactable != nil {
			return false
		}

		moves = append(moves, stickyMove{src: src, dest: dest, ia: src.interactable})
	}

	// 3. Atomic move – all locks are held.
	// Clear sources.
	for _, src := range group {
		src.interactable = nil
	}
	// Place on destinations.
	for _, m := range moves {
		m.dest.interactable = m.ia
	}
	// Place incoming interactable on the push origin tile.
	// For transmit-style pushes incoming can be nil, and startTile may be
	// re-occupied by a moved group member when startTile is interior.
	if incoming != nil {
		startTile.interactable = incoming
	}

	// 4. Broadcast visual updates (unique set of affected tiles).
	updated := make(map[*Tile]bool, len(moves)*2)
	for _, m := range moves {
		if !updated[m.src] {
			updated[m.src] = true
			m.src.updateAll(interactableBoxSpecific(m.src.y, m.src.x, m.src.interactable))
		}
		if !updated[m.dest] {
			updated[m.dest] = true
			m.dest.updateAll(interactableBoxSpecific(m.dest.y, m.dest.x, m.dest.interactable))
		}
	}
	// Also update startTile if incoming was placed there and it wasn't already updated.
	if !updated[startTile] {
		startTile.updateAll(interactableBoxSpecific(startTile.y, startTile.x, startTile.interactable))
	}

	return true
}

// Todo: add group reaction type
func pushNoReactionLockedTile(character Character, tile *Tile, incoming *Interactable, yOff, xOff int) bool {
	if tile == nil {
		return false
	}

	if hasTeleport(tile) {
		return pushTeleport(character, tile, incoming, yOff, xOff)
	}

	if tile.interactable == nil {
		return replaceNilInteractable(tile, incoming)
	}

	if tile.interactable.reactions != nil {
		return false
	}

	if hasStickyGroup(tile.interactable) {
		return pushStickyGroup(character, tile, incoming, yOff, xOff)
	}

	if tile.interactable.pushable {
		nextTile := getRelativeTile(tile, yOff, xOff, character)
		if nextTile != nil {
			if character.push(nextTile, tile.interactable, yOff, xOff) {
				setLockedInteractableAndUpdate(tile, incoming)
				return true
			}
		}
	}

	return false
}

func (npc *NonPlayer) takeDamageFrom(initiator Character, dmg int) bool {
	if npc.ambient || npc.hazard || safe(npc.getTileSync(), npc, initiator) {
		return false
	}
	currentHealth := npc.health.Add(-int64(dmg))
	previousHealth := currentHealth + int64(dmg)
	fatal := currentHealth <= 0 && previousHealth > 0
	if fatal {
		initiator.incrementKillStreak()
		initiator.incrementKillCountNpc()
		handleNPCDeath(npc)
		npc.terminate()
	}
	return fatal
}

func handleNPCDeath(npc *NonPlayer) {
	dropMoneyAndUpdate(npc)
	removeNpcFromTile(npc)
}

func dropMoneyAndUpdate(npc *NonPlayer) {
	tile := npc.getTileSync()
	money := npc.money.Swap(0)
	if money != 0 {
		tile.addMoneyAndNotifyAll(int(money))
	}
	tile.updateAll(soundTriggerByName("clink"))
}

func removeNpcFromTile(npc *NonPlayer) {
	npc.tileLock.Lock()
	defer npc.tileLock.Unlock()
	if !tryRemoveCharacterById(npc.tile, npc.id) {
		//logger.Error().Msg("Error - FAILED TO REMOVE NPC") // Normal if dead already
		return
	}
	npc.tile.updateAll(characterBox(npc.tile))
}

func (npc *NonPlayer) incrementKillCount() int64 {
	return npc.killCount.Add(1)
}

func (npc *NonPlayer) incrementKillCountNpc() int64 {
	return npc.killCountNpc.Add(1)
}

func (npc *NonPlayer) incrementKillStreak() int64 {
	return npc.killStreak.Add(1)
}

func (npc *NonPlayer) updateRecord() {
	// Do Nothing
}

//////////////////////////////////////////////////////////////////////////////
// Spawn NPC

func spawnNewNPCDoingAction(ref *Player, team string, interval, duration int, action func(*NonPlayer), tile *Tile) *NonPlayer {
	npc, ctx := createNewNPC(ref.world, team)
	if tile == nil {
		placeNpcOnSameStage(npc, ref)
	} else {
		addNPCAndNotifyOthers(npc, tile)
	}

	if action != nil {
		go doAtIntervalUntilTermination(npc, ctx, interval, action)
	}

	go removeAfterWaiting(npc, duration) // Remove after 7.5 min

	return npc
}

func createNewNPC(world *World, team string) (*NonPlayer, context.Context) {
	username := uuid.New().String()
	ctx, cancel := context.WithCancel(context.Background())
	npc := &NonPlayer{
		id:        username,
		terminate: cancel,
		world:     world,
		team:      team,
		icon:      "red-b thick r0",
		iconLow:   "dark-red-b thick r0",
	}
	npc.health.Store(int64(100))
	npc.money.Store(int64(20))
	return npc, ctx
}

func placeNpcOnSameStage(npc *NonPlayer, ref *Player) {
	refTile := ref.getTileSync()
	tiles := walkableTiles(refTile.stage.tiles)
	n := rand.Intn(len(tiles))
	startTile := tiles[n]
	addNPCAndNotifyOthers(npc, startTile)
}

func doAtIntervalUntilTermination(npc *NonPlayer, ctx context.Context, interval int, action func(*NonPlayer)) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			time.Sleep(time.Duration(interval) * time.Millisecond)
			action(npc)
		}
	}
}

func removeAfterWaiting(npc *NonPlayer, seconds int) {
	time.Sleep(time.Duration(seconds) * time.Second)

	removeNpcFromTile(npc)
	npc.terminate()
}

func moveRandomlyAndActivatePower(npc *NonPlayer) {
	randn := rand.Intn(5000)
	if randn%4 == 0 {
		moveNorth(npc)
	}
	if randn%4 == 1 {
		moveSouth(npc)
	}
	if randn%4 == 2 {
		moveEast(npc)
	}
	if randn%4 == 3 {
		moveWest(npc)
	}
	if randn%51 == 0 {
		activatePower(npc, shapesNpc)
	}
}

func moveAgressiveNorth(shapes [][][2]int) func(*NonPlayer) {
	return func(npc *NonPlayer) {
		moveAggressively(npc, shapes, 0)
	}
}

func moveAgressiveRand(shapes [][][2]int) func(*NonPlayer) {
	randn := rand.Intn(4)
	return func(npc *NonPlayer) {
		moveAggressively(npc, shapes, randn)
	}
}

func moveAggressively(npc *NonPlayer, shapes [][][2]int, offenceDirection int) {
	randn := rand.Intn(5000)
	direction := randn % 4
	if direction == 0 {
		moveNorth(npc)
	}
	if direction == 1 {
		moveSouth(npc)
	}
	if direction == 2 {
		moveEast(npc)
	}
	if direction == 3 {
		moveWest(npc)
	}
	if direction == offenceDirection {
		activatePower(npc, shapes)
	}
}

func moveRandomly(npc *NonPlayer) {
	randn := rand.Intn(4)
	if randn%4 == 0 {
		moveNorth(npc)
	}
	if randn%4 == 1 {
		moveSouth(npc)
	}
	if randn%4 == 2 {
		moveEast(npc)
	}
	if randn%4 == 3 {
		moveWest(npc)
	}
}

var shapesNpc = [][][2]int{grid7x7, grid5x5, longCross(4), jumpCross()}

func activatePower(npc *NonPlayer, shapes [][][2]int) {
	// list should belong to npc?
	currentTile := npc.getTileSync()
	rand := rand.Intn(len(shapes))
	absCoordinatePairs := applyRelativeDistance(currentTile.y, currentTile.x, shapes[rand])
	tiles := make([]*Tile, 0)
	for _, pair := range absCoordinatePairs {
		if validCoordinate(pair[0], pair[1], currentTile.stage) {
			tile := currentTile.stage.tiles[pair[0]][pair[1]]
			tiles = append(tiles, tile)
		}
	}
	damageAndIndicate(tiles, npc, 50)
}

//////////////////////////////////////////////////////////////////////
// Rotation

func rotate(character Character, orientClockwise bool) {
	sourceTile := character.getTileSync()
	n := getRelativeTile(sourceTile, -1, 0, character)
	s := getRelativeTile(sourceTile, 1, 0, character)
	e := getRelativeTile(sourceTile, 0, 1, character)
	w := getRelativeTile(sourceTile, 0, -1, character)
	var path []*Tile
	if orientClockwise {
		path = []*Tile{n, e, s, w}
	} else {
		path = []*Tile{n, w, s, e}
	}

	cycleInteractableList(path)
}

func cycleInteractableList(path []*Tile) {
	for i := 0; i < len(path); i++ {
		if path[i] == nil {
			continue
		}
		ownLock := path[i].interactableMutex.TryLock()
		if !ownLock {
			continue
		}

		ok, last, depth := cycleForward(path, i, 0)
		if ok {
			setLockedInteractableAndUpdate(path[i], last)

		}
		path[i].interactableMutex.Unlock() // cannot defer
		i += depth
	}
}

func cycleForward(path []*Tile, index, depth int) (bool, *Interactable, int) {
	final := depth == len(path)-1
	if final {
		return true, path[index].interactable, depth + 1
	}

	if !(path[index].interactable == nil) && !path[index].interactable.pushable {
		return false, nil, depth
	}

	next := mod(index+1, len(path))
	if path[next] == nil {
		return false, nil, depth + 1
	}

	ownTarget := path[next].interactableMutex.TryLock()
	if !ownTarget {
		return false, nil, depth + 1
	}
	defer path[next].interactableMutex.Unlock()

	if path[next].interactable == nil {
		ok := replaceNilInteractable(path[next], path[index].interactable)
		return ok, nil, depth + 1
	}
	if !path[next].interactable.pushable {
		return false, nil, depth + 1
	}

	ok, out, newDepth := cycleForward(path, index+1, depth+1)
	if ok {
		setLockedInteractableAndUpdate(path[next], path[index].interactable)
	}
	return ok, out, newDepth
}

func swapIfEmpty(source, target *Tile) bool {
	if source == nil || target == nil {
		return false
	}
	ownSource := source.interactableMutex.TryLock()
	if !ownSource {
		return false
	}
	defer source.interactableMutex.Unlock()
	if source.interactable == nil || !source.interactable.pushable {
		return false
	}
	// Too agressive, only stickies that are actively in a group should be blocked
	if hasStickyGroup(source.interactable) {
		return false
	}
	ownTarget := target.interactableMutex.TryLock()
	if !ownTarget {
		return false
	}
	defer target.interactableMutex.Unlock()
	if target.interactable != nil {
		return false
	}
	if replaceNilInteractable(target, source.interactable) {
		setLockedInteractableAndUpdate(source, nil)
		return true
	}
	return false
}
