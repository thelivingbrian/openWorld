package main

import (
	"sync"
	"testing"
)

func TestActivateHighlightWithMovement_NoConcurrentWrite(t *testing.T) {
	loadFromJson()

	world, shutDown := createWorldForTesting()
	defer shutDown()

	testStage := createStageByName("hallway")
	player := createTestingPlayer(world, "")
	player.placeOnStage(testStage, 1, 4)

	powerUp1 := &PowerUp{areaOfInfluence: grid9x9}
	powerUp2 := &PowerUp{areaOfInfluence: grid5x5}
	powerUp3 := &PowerUp{areaOfInfluence: jumpCross()}
	// seems sufficient for roughly 50% trigger rate
	reps := 50
	for i := 0; i < reps; i++ {
		player.actions.spaceStack.push(powerUp1)
		player.actions.spaceStack.push(powerUp2)
		player.actions.spaceStack.push(powerUp3)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < reps; i++ {
			wg.Add(4) // Add 4 waits for each iteration of the loop
			go func() { defer wg.Done(); moveNorth(player) }()
			go func() { defer wg.Done(); moveSouth(player) }()
			go func() { defer wg.Done(); moveEast(player) }()
			go func() { defer wg.Done(); moveWest(player) }()
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < reps*3; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); player.activatePower() }()
		}
	}()

	wg.Wait()

	// No throw indicates success.
}

func TestActionsResetConcurrentAccess(t *testing.T) {
	actions := createDefaultActions()
	power := &PowerUp{areaOfInfluence: grid5x5}

	var wg sync.WaitGroup
	wg.Add(4)
	go func() {
		defer wg.Done()
		for range 500 {
			actions.reset()
		}
	}()
	go func() {
		defer wg.Done()
		for range 500 {
			actions.spaceStack.push(power)
			actions.spaceStack.pop()
		}
	}()
	go func() {
		defer wg.Done()
		for range 500 {
			actions.boostMutex.Lock()
			actions.boostCounter++
			actions.boostMutex.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for range 500 {
			actions.spaceHighlightMutex.Lock()
			actions.spaceHighlights[nil] = true
			actions.spaceHighlightMutex.Unlock()
		}
	}()
	wg.Wait()

	actions.reset()
	if actions.spaceStack.count() != 0 || actions.boostCounter != 0 || len(actions.spaceHighlights) != 0 {
		t.Fatal("reset left action state behind")
	}
}
