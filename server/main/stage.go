package main

import (
	"log"
	"sync"
)

type Stage struct {
	safe               bool
	puzzleMu           sync.Mutex
	puzzleState        *puzzleRuntime
	tiles              [][]*Tile
	playerMap          map[string]*Player // Previously used for updates - Now unused.
	playerMutex        sync.RWMutex
	name               string
	north              string
	south              string
	east               string
	west               string
	mapId              string
	spawn              []SpawnAction
	ruleMu             sync.Mutex
	ruleState          map[string]*spawnRuleState
	broadcastGroupName string
	weather            string
}

type CameraZone struct {
	activeCameras map[*Camera]struct{}
	camerasLock   sync.RWMutex
}

func (zone *CameraZone) updateAll(update string) {
	updateAsBytes := []byte(update)
	zone.camerasLock.RLock()
	defer zone.camerasLock.RUnlock()
	for camera := range zone.activeCameras {
		camera.send(updateAsBytes)
	}
}

func (zone *CameraZone) tryRemoveCamera(camera *Camera) bool {
	zone.camerasLock.Lock()
	defer zone.camerasLock.Unlock()
	_, ok := zone.activeCameras[camera]
	if !ok {
		return false
	}
	delete(camera.topLeft.primaryZone.activeCameras, camera)
	return true
}

func (zone *CameraZone) addCamera(camera *Camera) {
	zone.camerasLock.Lock()
	defer zone.camerasLock.Unlock()
	zone.activeCameras[camera] = struct{}{}
}

////////////////////////////////////////////////////
// Get / Create and Load Stage

func createStageFromArea(area Area) *Stage {
	spawnAction := spawnActions[area.SpawnStrategy]
	outputStage := Stage{
		tiles:              make([][]*Tile, len(area.Tiles)),
		playerMap:          make(map[string]*Player),
		playerMutex:        sync.RWMutex{},
		name:               area.Name,
		safe:               area.Safe,
		north:              area.North,
		south:              area.South,
		east:               area.East,
		west:               area.West,
		mapId:              area.MapId,
		spawn:              spawnAction,
		broadcastGroupName: area.BroadcastGroup,
		weather:            area.Weather,
	}

	// Initialize camera zones
	zones := make([][]*CameraZone, (len(area.Tiles)+MAX_VIEW_SIZE-1)/MAX_VIEW_SIZE)
	for i := range zones {
		zones[i] = make([]*CameraZone, (len(area.Tiles[0])+MAX_VIEW_SIZE-1)/MAX_VIEW_SIZE)
		for j := range zones[i] {
			zones[i][j] = &CameraZone{
				activeCameras: make(map[*Camera]struct{}),
				camerasLock:   sync.RWMutex{},
			}
		}
	}

	for y := range outputStage.tiles {
		outputStage.tiles[y] = make([]*Tile, len(area.Tiles[y]))
		for x := range outputStage.tiles[y] {
			outputStage.tiles[y][x] = newTile(area.Tiles[y][x], y, x)
			outputStage.tiles[y][x].stage = &outputStage

			// Add zones to tile (Missing micro-optimization, certain tiles can only be seen by one or two zones)
			zoneY, zoneX := y/MAX_VIEW_SIZE, x/MAX_VIEW_SIZE
			outputStage.tiles[y][x].primaryZone = zones[zoneY][zoneX]
			if zoneX > 0 {
				outputStage.tiles[y][x].adjacentZones = append(outputStage.tiles[y][x].adjacentZones, zones[zoneY][zoneX-1])
			}
			if zoneY > 0 {
				outputStage.tiles[y][x].adjacentZones = append(outputStage.tiles[y][x].adjacentZones, zones[zoneY-1][zoneX])
			}
			if zoneX > 0 && zoneY > 0 {
				outputStage.tiles[y][x].adjacentZones = append(outputStage.tiles[y][x].adjacentZones, zones[zoneY-1][zoneX-1])
			}

			// setup interactables
			if area.Interactables != nil && y < len(area.Interactables) && x < len(area.Interactables[y]) {
				description := area.Interactables[y][x]
				if description != nil {
					outputStage.tiles[y][x].interactable = interactableFromDescription(description)
				}
			}
		}
	}
	for _, transport := range area.Transports {
		outputStage.tiles[transport.SourceY][transport.SourceX].teleport = &Teleport{
			destStage:          transport.DestStage,
			destY:              transport.DestY,
			destX:              transport.DestX,
			sourceStage:        area.Name,
			confirmation:       transport.Confirmation,
			rejectInteractable: transport.RejectInteractable,
			allowedTeams:       append([]string(nil), transport.AllowedTeams...),
			deniedMessage:      transport.DeniedMessage,
			countTeleport:      transport.CountTeleport,
			countDeath:         transport.CountDeath,
		}

		// Preserve authored entrances and scenery; use the legacy marker only for unstyled transports.
		mat := outputStage.tiles[transport.SourceY][transport.SourceX].material
		if mat.Floor1Css == "" && mat.Floor2Css == "" {
			mat.Floor1Css = "pink"
		}
		outputStage.tiles[transport.SourceY][transport.SourceX].quickSwapTemplate = makeQuickSwapTemplate(mat, transport.SourceY, transport.SourceX)

	}

	outputStage.puzzleState = &puzzleRuntime{original: map[*Tile]*Interactable{}, votes: map[string]bool{}, active: true}
	for _, row := range outputStage.tiles {
		for _, t := range row {
			if t.interactable != nil {
				copy := *t.interactable
				outputStage.puzzleState.original[t] = &copy
			}
		}
	}
	return &outputStage
}

////////////////////////////////////////////////////
// Add / Remove Player

func (stage *Stage) addLockedPlayer(player *Player) {
	stage.playerMutex.Lock()
	defer stage.playerMutex.Unlock()
	stage.playerMap[player.id] = player
}

func (stage *Stage) removeLockedPlayerById(id string) {
	stage.playerMutex.Lock()
	defer stage.playerMutex.Unlock()
	delete(stage.playerMap, id)
}

func placePlayerOnStageAt(p *Player, stage *Stage, y, x int) {
	if !validCoordinate(y, x, stage) {
		// Extreme - Should be impossible - log error and return?
		log.Fatal("Fatal: Invalid coords to place on stage.")
	}

	stage.addLockedPlayer(p)
	stage.tiles[y][x].addPlayerAndNotifyAll(p)
	spawnItemsFor(p, stage)

	p.setSpaceHighlights()

	viewport := p.camera.setView(y, x, stage)
	p.updates <- highlightBoxesForPlayer(p, viewport)
}

///////////////////////////////////////////////////
// Spawn Items

func spawnItemsFor(p *Player, stage *Stage) {
	spawnWorldRules(p, stage)
	p.checkWorldAchievements(stage.name)
	p.discoverStage(stage.name)
	for i := range stage.spawn {
		stage.spawn[i].activateFor(p, stage)
	}
}

/////////////////////////////////////////////////////////////
// Utilities

func validCoordinate(y int, x int, stage *Stage) bool {
	if stage == nil || stage.tiles == nil {
		return false
	}
	if y < 0 || y >= len(stage.tiles) {
		return false
	}
	if x < 0 || x >= len(stage.tiles[y]) {
		return false
	}
	return true
}

func validityByAxis(y int, x int, tiles [][]*Tile) (bool, bool) {
	invalidY, invalidX := false, false
	if y < 0 || y >= len(tiles) {
		invalidY = true
	}
	if x < 0 || x >= len(tiles[0]) { // Not the best, assumes rectangular grid
		invalidX = true
	}
	return invalidY, invalidX
}

func getOrderedRegion(s *Stage, y, x, height, width int) []*Tile {
	if s == nil || len(s.tiles) == 0 || height <= 0 || width <= 0 {
		return nil
	}

	maxY := len(s.tiles) - 1
	maxX := len(s.tiles[0]) - 1

	y0 := max(0, y)
	x0 := max(0, x)
	y1 := min(maxY, y+height-1)
	x1 := min(maxX, x+width-1)

	capHint := (y1 - y0 + 1) * (x1 - x0 + 1)
	region := make([]*Tile, 0, capHint)

	// Tiles returned in row-major (y-then-x) order for safe locking
	for row := y0; row <= y1; row++ {
		tilesRow := s.tiles[row]
		for col := x0; col <= x1; col++ {
			if t := tilesRow[col]; t != nil {
				region = append(region, t)
			}
		}
	}
	return region
}

func (stage *Stage) updateAll(message string) {
	for _, p := range stagePlayers(stage) {
		if p.tangibilityLock.TryLock() {
			if p.tangible {
				updateOne(message, p)
			}
			p.tangibilityLock.Unlock()
		}
	}
}

// interactableFromDescription builds a fresh interactable from its authored
// description; stage loading and job resets share it.
func interactableFromDescription(description *InteractableDescription) *Interactable {
	stickGroups := normalizeStickyGroups(description.StickyGroups)
	var reaction []InteractableReaction
	if len(description.ReactionRules) > 0 {
		reaction = resolveReactionRules(description.ReactionRules)
	} else if description.Reactions != "" {
		reaction = interactableReactions[description.Reactions]
	}
	interactable := &Interactable{
		name:           description.Name,
		state:          description.State,
		defaultState:   description.DefaultState,
		cssClass:       description.CssClass,
		pushable:       description.Pushable,
		walkable:       description.Walkable,
		fragile:        description.Fragile,
		stickyGroups:   stickGroups,
		reactions:      reaction,
		rejectTeleport: description.RejectTeleport,
	}

	if interactable.defaultState == "" {
		interactable.defaultState = "default"
	}

	if len(description.States) > 0 {
		interactable.states = make(map[string]InteractableState, len(description.States))
		for stateName, stateDescription := range description.States {
			stateStickGroups := normalizeStickyGroups(stateDescription.StickyGroups)
			stateReactions := interactableReactions[stateDescription.Reactions]
			if len(stateDescription.ReactionRules) > 0 {
				stateReactions = resolveReactionRules(stateDescription.ReactionRules)
			}
			interactable.states[stateName] = InteractableState{
				cssClass: stateDescription.CssClass,
				pushable: stateDescription.Pushable,
				walkable: stateDescription.Walkable,
				fragile:  stateDescription.Fragile, stickGroups: stateStickGroups, reactions: stateReactions,
				rejectTeleport: stateDescription.RejectTeleport,
			}
		}

		if _, ok := interactable.states[interactable.defaultState]; !ok {
			interactable.states[interactable.defaultState] = InteractableState{
				cssClass:       interactable.cssClass,
				pushable:       interactable.pushable,
				walkable:       interactable.walkable,
				fragile:        interactable.fragile,
				stickGroups:    append([]string(nil), interactable.stickyGroups...),
				reactions:      interactable.reactions,
				rejectTeleport: interactable.rejectTeleport,
			}
		}

		selectedState := interactable.state
		if selectedState == "" {
			selectedState = interactable.defaultState
		}
		if !interactable.applyState(selectedState) {
			interactable.applyState(interactable.defaultState)
		}
	}

	return interactable
}
