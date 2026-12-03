package main

import (
	"fmt"
	"testing"
	"time"
)

func TestDamageAfterLogoutDoesNotSendOnClosedChannel(t *testing.T) {
	stage := createStageFromArea(Area{Name: "damage-after-logout", Tiles: [][]Material{{{Walkable: true}}}})
	player := &Player{
		actions: createDefaultActions(),
		tile:    stage.tiles[0][0],
		updates: make(chan []byte),
	}
	player.health.Store(100)
	close(player.updates)

	damagePlayerAndHandleDeath(player, 1)
	if player.health.Load() != 99 {
		t.Fatalf("damage was not applied: got %d", player.health.Load())
	}
}

func TestDamageABunchOfPlayers(t *testing.T) {
	// Settings
	movementDelay := 200
	activationDelay := 1000
	playerCount := 500

	// Arrange
	loadFromJson()
	world, shutDown := createWorldForTesting()
	defer shutDown()
	CAPACITY_PER_TEAM = playerCount // Prevent player cap from preventing world.Join()

	testStage := loadStageByName(world, "test-walls-interactable")
	testStage.spawn = []SpawnAction{{always, onCurrentStage(addBoostsAt(11, 13))}}
	if len(world.worldStages) != 1 {
		t.Error("Should have two stages")
	}
	clinic := loadStageByName(world, "clinic")
	clinic.tiles[12][12].teleport = nil
	if len(world.worldStages) != 2 {
		t.Error("Should have one stage")
	}

	//
	//   . | p p b
	//   p | p . p
	//   . | . . p <- 13,13
	//
	testStage.tiles[13][13].addPowerUpAndNotifyAll(grid9x9)
	testStage.tiles[12][13].addPowerUpAndNotifyAll(grid9x9)
	// 11,13 should have boosts
	testStage.tiles[11][12].addPowerUpAndNotifyAll(grid9x9)
	testStage.tiles[11][11].addPowerUpAndNotifyAll(grid9x9)
	testStage.tiles[12][11].addPowerUpAndNotifyAll(grid9x9)
	testStage.tiles[12][9].addPowerUpAndNotifyAll(grid9x9)

	// Join initial player
	record := PlayerRecord{Username: "test1", Team: "imaginary-test-team", Y: 13, X: 13, StageName: testStage.name}
	req := createLoginRequest(record)
	world.addIncoming(req)
	p := world.join(req, &MockConn{})

	// Get in position
	p.moveEastBoost() // should do nothing
	if p.tile != testStage.tiles[13][13] {
		t.Error("Player should not have moved")
	}
	// collect all of the power ups
	moveNorth(p)
	moveNorth(p)
	moveWest(p)
	moveWest(p)
	moveSouth(p)

	// Spawn all of the clone players
	clones := make([]*Player, playerCount)
	for i := range clones {
		clone, cancel := spawnNewPlayerWithRandomMovement(p, movementDelay)
		clones[i] = clone
		defer cancel()
	}
	if len(p.world.worldPlayers) != playerCount+1 {
		t.Errorf("Player count should be %d but is: %d", playerCount+1, len(p.world.worldPlayers))
	}

	// Escape the box
	p.moveWestBoost()
	if p.tile != testStage.tiles[12][9] {
		t.Error("Player should have moved")
	}

	stopEarly := false
	current := p.getKillStreakSync()
	fmt.Println("Starting killstreak: ", current, " / 500")
	for count := 0; count < 7; count++ {
		stopEarly = current == 500

		// Activate every collected power
		// hit once after stopearly to ensure no overflow
		p.activatePower()
		time.Sleep(time.Duration(activationDelay) * time.Millisecond)

		current = p.getKillStreakSync()
		fmt.Println("current ks: ", current, " / 500")
		if stopEarly {
			break
		}
	}

	// check each clone is in clinic
	for i := range clones {
		if clones[i].getTileSync().stage.name != "clinic" {
			t.Errorf("Clone#%d should be on clinic but is on: %s", i, clones[i].getTileSync().stage.name)
		}
	}

	// check original box is empty of clones
	for dy := 0; dy < 3; dy++ {
		for dx := 0; dx < 3; dx++ {
			yPos, xPos, playerCount := 11+dy, 11+dx, len(testStage.tiles[11+dy][11+dx].characterMap)
			if playerCount != 0 {
				t.Errorf("Tile(y:%d x:%d) should have 0 players but has: %d", yPos, xPos, playerCount)
			}
		}
	}

	// check player
	if p.getTileSync().stage != testStage {
		t.Error("Player should be on the test stage")
	}
	if p.getKillStreakSync() != playerCount {
		t.Errorf("Killstreak should be exactly %d", playerCount)
	}
	if p.peakKillStreak.Load() != int64(playerCount) {
		t.Errorf("Peak Killstreak should be exactly %d", playerCount)
	}
	if p.world.leaderBoard.mostDangerous.Peek().id != p.id {
		t.Error("Player should be most dangerous")
	}
	// For laptop:
	time.Sleep(2000 * time.Millisecond) // slow computer can have trailing kills flowing in

	// respawn using menu
	menu := p.menues["respawn"]
	menu.attemptClick(p, PlayerSocketEvent{Arg0: "0"})
	if p.getTileSync().stage.name != "clinic" {
		t.Error("Player should be in the clinic")
	}
	if p.getKillStreakSync() != 0 {
		t.Error("Killstreak should have reset to 0")
	}
}
