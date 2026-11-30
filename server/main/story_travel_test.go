package main

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// Milestone Two: travel, waiting rooms, regional jobs, discovery and crowds,
// all driven through the compiled Bloop seed.

func departureFor(t *testing.T, world *World, routeID string) StoryServicePoint {
	t.Helper()
	for _, point := range storyOf(world).ServicePoints {
		if point.Kind == serviceDeparture && containsString(point.Routes, routeID) {
			return point
		}
	}
	t.Fatalf("no departure desk offers %s", routeID)
	return StoryServicePoint{}
}

func jobPoint(t *testing.T, world *World, jobID string) StoryServicePoint {
	t.Helper()
	for _, point := range storyOf(world).ServicePoints {
		if point.Kind == serviceJob && point.Job == jobID {
			return point
		}
	}
	t.Fatalf("no point for job %s", jobID)
	return StoryServicePoint{}
}

func standAt(p *Player, location WorldLocation) {
	stage := p.fetchStageSync(location.Stage)
	p.transferBetween(p.getTileSync(), stage.tiles[location.Y][location.X])
	p.markPlaced()
}

func pointLocation(point StoryServicePoint) WorldLocation {
	return WorldLocation{Stage: point.Stage, Y: point.Y, X: point.X}
}

func (p *Player) testActive() BloopRecord {
	profile := p.testProfile()
	return *profile.active()
}

func give(p *Player, item string) {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.profile.acquire(p.profile.active(), item, time.Now())
}

func TestCheapTravelCommitsFareJourneyAndArrivalTogether(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	p := storyJoin(t, world, store, "Commuter", "sky-blue")
	route, _ := story.route("mines-central")
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	start := p.getTileSync()

	p.money.Store(int64(route.Price) - 1)
	if _, err := p.bookRoute(route.ID); err != errInsufficientFunds || p.money.Load() != int64(route.Price)-1 || p.getTileSync() != start || len(p.testProfile().Journeys) != 0 {
		t.Fatal("an unaffordable fare changed something")
	}
	if _, err := p.bookRoute("central-woods"); err != errRouteUnavailable || len(p.testProfile().Journeys) != 0 {
		t.Fatal("a route was booked from outside its region")
	}

	p.money.Store(int64(route.Price) + 10)
	setBag(p, ItemStack{Item: "ore", Quantity: 4})
	give(p, "seam-crystal")
	before := p.testProfile()
	if _, err := p.bookRoute(route.ID); err != nil {
		t.Fatal(err)
	}
	after := p.testProfile()
	here := p.getTileSync()
	if locationOf(here) != route.Destination || p.money.Load() != 10 || after.Teleports != before.Teleports+1 {
		t.Fatalf("arrived at %v with $%d", locationOf(here), p.money.Load())
	}
	arrival, source := after.active(), after.bloop(before.ActiveBloop)
	if arrival.ID == source.ID || source.Status != bloopInactive || bagQuantity(arrival.Bag, "ore") != 4 || !containsString(arrival.Keepsakes, "seam-crystal") {
		t.Fatal("possessions must travel with the arrival and the source must be consumed")
	}
	journey := after.Journeys[len(after.Journeys)-1]
	if journey.Route != route.ID || journey.Completed == nil || journey.Disposition != sourceConsumed {
		t.Fatalf("journey not recorded: %+v", journey)
	}
	if after.Story.Routes[route.ID] != discoveryVisited || after.Story.Regions[route.To] != discoveryVisited {
		t.Fatal("travel did not record the route and destination as visited")
	}
	storyLogout(t, world, p)
	p = storyJoin(t, world, store, "Commuter", "sky-blue")
	defer storyLogout(t, world, p)
	if locationOf(p.getTileSync()) != route.Destination || p.testProfile().Teleports != after.Teleports {
		t.Fatal("reconnect lost the arrival or recounted the journey")
	}
}

func TestConcurrentBookingsChargeAndCountOnce(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Clicker", "sky-blue")
	defer storyLogout(t, world, p)
	route, _ := storyOf(world).route("mines-central")
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	p.money.Store(int64(route.Price) * 5)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p.bookRoute(route.ID) }()
	}
	wg.Wait()
	if after := p.testProfile(); after.Teleports != 1 || p.money.Load() != int64(route.Price)*4 || len(after.Journeys) != 1 {
		t.Fatalf("expected one journey and one fare, got %d journeys, $%d", len(after.Journeys), p.money.Load())
	}
}

func TestStandardServiceHoldsTheOriginalUntilConfirmed(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	route, _ := story.route("central-terminal")
	p := storyJoin(t, world, store, "Waiter", "fuchsia")
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	p.money.Store(int64(route.Price) + 25)
	setBag(p, ItemStack{Item: "salvage", Quantity: 3})
	give(p, "relay-tag")
	before := p.testProfile()
	if _, err := p.bookRoute(route.ID); err != nil {
		t.Fatal(err)
	}
	waiting := p.testProfile()
	if locationOf(p.getTileSync()) != *route.WaitingRoom || p.money.Load() != 0 || len(p.testBag()) != 0 || len(waiting.active().Keepsakes) != 0 {
		t.Fatal("the waiting original should be in the lounge with nothing")
	}
	if waiting.ActiveBloop != before.ActiveBloop || waiting.active().Status != bloopRetained || waiting.Teleports != before.Teleports {
		t.Fatal("waiting is not travelling: no arrival or count yet")
	}
	booth := pointOfKind(t, world, route.WaitingRoom.Stage, serviceTransfer)
	if _, err := p.confirmTransfer(booth); err != errStepsMissing || p.testProfile().Teleports != before.Teleports {
		t.Fatal("transfer confirmed before the procedure was complete")
	}

	// Reconnecting mid-wait resumes the procedure in the lounge.
	storyLogout(t, world, p)
	p = storyJoin(t, world, store, "Waiter", "fuchsia")
	if resumed := p.testProfile(); p.getTileSync().stage.name != route.WaitingRoom.Stage || resumed.pendingJourney(waiting.ActiveBloop) == nil {
		t.Fatal("reconnect lost the wait")
	}
	for _, id := range booth.Requires {
		step, _ := story.servicePoint(id)
		if !p.recordStep(step) || p.recordStep(step) {
			t.Fatal("a step must record exactly once")
		}
		p.persist(p.getTileSync())
	}
	storyLogout(t, world, p)
	p = storyJoin(t, world, store, "Waiter", "fuchsia")
	defer storyLogout(t, world, p)

	arrival, err := p.confirmTransfer(booth)
	after := p.testProfile()
	if err != nil || locationOf(p.getTileSync()) != route.Destination || p.money.Load() != 25 || bagQuantity(p.testBag(), "salvage") != 3 || !containsString(after.active().Keepsakes, "relay-tag") {
		t.Fatalf("confirmation did not deliver the arrival with its possessions: %v", err)
	}
	if after.ActiveBloop != arrival.ID || after.Teleports != before.Teleports+1 || after.bloop(before.ActiveBloop).Status != bloopInactive {
		t.Fatal("confirmation must count once and release the original")
	}
	if _, err := p.confirmTransfer(booth); err != errNoTransfer || p.testProfile().Teleports != after.Teleports {
		t.Fatal("a replayed confirmation counted again")
	}
}

func TestDeathInAWaitingRoomContinuesThroughTheQueuedArrival(t *testing.T) {
	world, store := storyWorld(t)
	route, _ := storyOf(world).route("central-terminal")
	p := storyJoin(t, world, store, "Impatient", "sky-blue")
	defer storyLogout(t, world, p)
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	p.money.Store(int64(route.Price) + 7)
	before := p.testProfile()
	if _, err := p.bookRoute(route.ID); err != nil {
		t.Fatal(err)
	}
	handleDeath(p) // Menu → Respawn in the lounge
	after := p.testProfile()
	if locationOf(p.getTileSync()) != route.Destination || after.Reprints != before.Reprints || p.money.Load() != 7 {
		t.Fatal("death must continue through the queued arrival, never a reprint")
	}
	if after.Teleports != before.Teleports+1 || after.Deaths != before.Deaths+1 {
		t.Fatal("the journey completes once and the death counts once")
	}
}

func TestHoistJobPaysOncePerBodyAndQuestItemsDieWithTheBody(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	job, _ := story.job("hoist-load")
	point := jobPoint(t, world, job.ID)
	p := storyJoin(t, world, store, "Hauler", "sky-blue")
	other := storyJoin(t, world, store, "OtherHauler", "sky-blue")
	defer storyLogout(t, world, p)
	defer storyLogout(t, world, other)
	cartHome, blockHome, plate := job.Reset[0], job.Reset[1], job.Placed[0]
	stage := p.fetchStageSync(cartHome.Stage)
	otherStage := other.fetchStageSync(cartHome.Stage)
	if stage == otherStage {
		t.Fatal("caverns must be a Personal stage per player")
	}
	// Personal obstructions along the track should vary across players.
	if job.Obstructions != nil {
		var pMask, oMask int
		for i, spot := range job.Obstructions.Spots {
			if stage.tiles[spot.Y][spot.X].interactable != nil {
				pMask |= 1 << i
			}
			if otherStage.tiles[spot.Y][spot.X].interactable != nil {
				oMask |= 1 << i
			}
		}
		if pMask == 0 || oMask == 0 || pMask == oMask {
			t.Fatalf("expected distinct player track obstructions, got masks %b and %b", pMask, oMask)
		}
	}
	if err := p.finishJob(job); err != errJobUnfinished {
		t.Fatal("job paid without the loaded cart on the hoist")
	}
	// Clear every track obstruction between cart and hoist plate: blast rubble
	// with Power and push boulders off the rail.
	for _, spot := range job.Obstructions.Spots {
		tObj := stage.tiles[spot.Y][spot.X].interactable
		if tObj == nil {
			continue
		}
		if tObj.pushable {
			standAt(p, WorldLocation{Stage: cartHome.Stage, Y: spot.Y + 1, X: spot.X})
			move(p, -1, 0)
		} else {
			p.actions.spaceStack.push(&PowerUp{areaOfInfluence: grid3x3})
			standAt(p, WorldLocation{Stage: cartHome.Stage, Y: spot.Y - 1, X: spot.X})
			p.setSpaceHighlights()
			p.activatePower()
		}
		if stage.tiles[spot.Y][spot.X].interactable != nil {
			t.Fatalf("failed to clear obstruction at (%d,%d)", spot.Y, spot.X)
		}
	}
	// Push fragile block south into empty cart to load it.
	standAt(p, WorldLocation{Stage: blockHome.Stage, Y: blockHome.Y - 1, X: blockHome.X})
	for y := blockHome.Y; y < cartHome.Y; y++ {
		move(p, 1, 0)
	}
	cart := stage.tiles[cartHome.Y][cartHome.X].interactable
	if cart == nil || cart.name != "ore-cart" || cart.state != "loaded" || !cart.fragile {
		t.Fatalf("expected loaded fragile ore-cart at home, got %+v", cart)
	}
	// Roll loaded cart west onto the hoist plate.
	standAt(p, WorldLocation{Stage: cartHome.Stage, Y: cartHome.Y, X: cartHome.X + 1})
	for x := cartHome.X; x > plate.X; x-- {
		move(p, 0, -1)
	}
	if cart = stage.tiles[plate.Y][plate.X].interactable; cart == nil || cart.name != plate.Name || cart.state != "loaded" {
		t.Fatal("the loaded cart did not reach the hoist plate")
	}
	standAt(p, pointLocation(point))
	if err := p.finishJob(job); err != nil {
		t.Fatal(err)
	}
	profile := p.testProfile()
	if !containsString(profile.active().Keepsakes, job.Item) || profile.Story.Acquired[job.Item].IsZero() {
		t.Fatal("the job did not award its quest item")
	}
	if stage.tiles[plate.Y][plate.X].interactable != nil || stage.tiles[cartHome.Y][cartHome.X].interactable == nil || stage.tiles[blockHome.Y][blockHome.X].interactable == nil {
		t.Fatal("the cart and fragile block were not reset to the seam")
	}
	if err := p.finishJob(job); err != errJobUnfinished {
		t.Fatal("an empty hoist paid again")
	}
	// Pushing an empty cart onto the plate does not complete the job.
	emptyCart := *stage.tiles[cartHome.Y][cartHome.X].interactable
	stage.tiles[plate.Y][plate.X].interactable = &emptyCart
	if err := p.finishJob(job); err != errJobUnfinished {
		t.Fatal("an empty cart should not satisfy the loaded cart requirement")
	}
	// Loading/placing a loaded cart while already holding the item refuses cleanly.
	loaded := emptyCart
	loaded.applyState("loaded")
	stage.tiles[plate.Y][plate.X].interactable = &loaded
	if err := p.finishJob(job); err != errJobAlreadyHeld || stage.tiles[plate.Y][plate.X].interactable == nil {
		t.Fatal("a body cannot hold two of a quest item, and a refused job leaves the cart for others")
	}
	// Power blast near a fragile block destroys it, and reset restores it.
	p.actions.spaceStack.push(&PowerUp{areaOfInfluence: grid3x3})
	standAt(p, WorldLocation{Stage: blockHome.Stage, Y: blockHome.Y - 1, X: blockHome.X})
	p.setSpaceHighlights()
	p.activatePower()
	if stage.tiles[blockHome.Y][blockHome.X].interactable != nil {
		t.Fatal("power blast should shatter the fragile block")
	}
	world.jobMu.Lock()
	world.resetJobTiles(p, job)
	world.jobMu.Unlock()
	if stage.tiles[blockHome.Y][blockHome.X].interactable == nil {
		t.Fatal("reset did not restore the fragile block")
	}

	// A quest item on the ground cannot be collected twice either.
	tile := p.getTileSync()
	tile.collectItemsForPlayer(p) // nothing there
	tile.pickups = []*Pickup{world.newPickup(storyItem(t, world, job.Item), 1, "")}
	tile.collectItemsForPlayer(p)
	if total, _ := pickupTotal(tile, job.Item); total != 1 {
		t.Fatal("a second quest item was collected")
	}
	tile.pickups = nil

	handleDeath(p)
	after := p.testProfile()
	if len(after.active().Keepsakes) != 0 || after.Story.Acquired[job.Item].IsZero() {
		t.Fatal("quest items are lost on death; the acquisition record stays")
	}
	// Re-stage loaded cart on plate and claim with new body.
	stage.tiles[plate.Y][plate.X].interactable = &loaded
	standAt(p, pointLocation(point))
	if err := p.finishJob(job); err != nil {
		t.Fatal("a later body can earn the item again")
	}
}

func TestJobDeliveryConsumesItemsAllOrNothing(t *testing.T) {
	world, store := storyWorld(t)
	job := StoryJob{ID: "deliver-test", Label: "Test delivery", Brief: "Deliver 5 salvage.", Item: "relay-tag", Deliver: []ItemStack{{Item: "salvage", Quantity: 5}}}
	p := storyJoin(t, world, store, "Lineman", "fuchsia")
	defer storyLogout(t, world, p)
	setBag(p, ItemStack{Item: "salvage", Quantity: 4})
	if err := p.finishJob(job); err != errJobUnfinished || bagQuantity(p.testBag(), "salvage") != 4 {
		t.Fatal("a short delivery changed the bag or paid")
	}
	setBag(p, ItemStack{Item: "salvage", Quantity: 7})
	if err := p.finishJob(job); err != nil || bagQuantity(p.testBag(), "salvage") != 2 || !containsString(p.testActive().Keepsakes, job.Item) {
		t.Fatal("the delivery was not exchanged for the relay tag")
	}
}

func TestEveryRegionalJobIsEarnableAndTheOfferNeedsAllThree(t *testing.T) {
	world, _ := storyWorld(t)
	story := storyOf(world)
	awarded := map[string]string{}
	for _, job := range story.Jobs {
		point := jobPoint(t, world, job.ID)
		region := story.regionOf(point.Stage)
		if area, _ := world.areaFromName(point.Stage); area.Safe || region == "" {
			t.Fatalf("job %s must be dangerous work inside a region", job.ID)
		}
		awarded[job.Item] = region
	}
	if len(story.OfferItems) != 3 {
		t.Fatal("the hotel offer needs three regional items")
	}
	regions := map[string]bool{}
	for _, item := range story.OfferItems {
		region, ok := awarded[item]
		if !ok || regions[region] {
			t.Fatalf("offer item %s must come from its own region's job", item)
		}
		regions[region] = true
	}
}

func TestMapShowsOnlyWhatThePlayerHasLearned(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	p := storyJoin(t, world, store, "Cartographer", "sky-blue")
	home, _ := story.region(story.regionOf(p.getTileSync().stage.name))
	view := string(storyMapMenu(p, "").InfoHtml)
	for _, region := range story.Regions {
		if strings.Contains(view, region.Name) != (region.ID == home.ID) {
			t.Fatalf("a fresh map must show only %s (checking %s)", home.Name, region.Name)
		}
	}
	// Boards live in the drop-offs and transit halls, not inside team bases.
	board := pointOfKind(t, world, "labor-mines:0-1", serviceBoard)
	boardMenu(p, board)
	central, _ := story.region("central")
	view = string(storyMapMenu(p, "").InfoHtml)
	if !strings.Contains(view, central.Name) || !strings.Contains(view, `class="map-region heard"`) || strings.Contains(view, "Aquatic Hotel Blue") {
		t.Fatal("a board reveals destinations as heard of, and nothing it does not mention")
	}
	before := p.getTileSync()
	inspect := string(storyMapMenu(p, "central").InfoHtml)
	if !strings.Contains(inspect, "Heard of, not yet visited") || p.getTileSync() != before {
		t.Fatal("inspecting a region must describe it without travelling")
	}
	storyLogout(t, world, p)
	p = storyJoin(t, world, store, "Cartographer", "sky-blue")
	defer storyLogout(t, world, p)
	if p.testProfile().Story.Regions["central"] != discoveryHeard {
		t.Fatal("discovery was not persisted")
	}
	route, _ := story.route("mines-central")
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	p.money.Store(int64(route.Price))
	p.bookRoute(route.ID)
	if view = string(storyMapMenu(p, "").InfoHtml); !strings.Contains(view, `class="map-here"`) || p.testProfile().Story.Regions["central"] != discoveryVisited {
		t.Fatal("arriving should upgrade the rumour to a visit and move the marker")
	}
}

func TestAmbientCrowdsAppearInSafeHallsAndCannotBeHarmedOrFarmed(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Watcher", "sky-blue")
	defer storyLogout(t, world, p)
	route, _ := storyOf(world).route("mines-central")
	standAt(p, route.Destination)
	hall := p.getTileSync().stage
	near := WorldLocation{Stage: hall.name, Y: route.Destination.Y - 2, X: route.Destination.X}
	world.config.manifest.Spawns = []WorldSpawnRule{
		{ID: "test-crowd", Stage: hall.name, Kind: "npc", NPC: "queuer", Trigger: "interval", Count: 1, MaxAlive: 1, CooldownSeconds: 1, Y: near.Y, X: near.X},
		{ID: "test-crawler", Stage: hall.name, Kind: "npc", NPC: "rock-crawler", Trigger: "interval", Count: 1, MaxAlive: 1, CooldownSeconds: 1, RandomPosition: true},
	}
	defer func() { world.config.manifest.Spawns = nil }()
	processPopulationStage(world, hall, time.Now(), true)
	crowd, crawlers := hall.ruleState["test-crowd"].npcs, hall.ruleState["test-crawler"].npcs
	if len(crowd) != 1 || len(crawlers) != 0 {
		t.Fatalf("expected one commuter and no crawler in a safe hall, got %d and %d", len(crowd), len(crawlers))
	}
	commuter := crowd[0]
	defer commuter.terminate()
	if commuter.takeDamageFrom(p, 1000) || commuter.health.Load() <= 0 {
		t.Fatal("ambient NPCs cannot be harmed")
	}
	tile := commuter.getTileSync()
	tile.pickups = []*Pickup{world.newPickup(storyItem(t, world, "ore"), 1, "")}
	if collectItemNPC(tile, commuter) || len(tile.pickups) != 1 {
		t.Fatal("ambient NPCs never collect pickups")
	}
	if !walkable(tile) {
		t.Fatal("crowds never block a lane")
	}
}

func TestPressureValvesCanBePushedOntoTheirSockets(t *testing.T) {
	world, store := storyWorld(t)
	job, _ := storyOf(world).job("pressure-restore")
	p := storyJoin(t, world, store, "Diver", "sky-blue")
	defer storyLogout(t, world, p)
	for i, home := range job.Reset {
		socket := job.Placed[i]
		dy, dx := sign(socket.Y-home.Y), sign(socket.X-home.X)
		standAt(p, WorldLocation{Stage: home.Stage, Y: home.Y - dy, X: home.X - dx})
		for step := 0; step < absInt(socket.Y-home.Y)+absInt(socket.X-home.X); step++ {
			move(p, dy, dx)
		}
	}
	if missing := world.missingPlacements(p, job); len(missing) != 0 {
		t.Fatalf("valves not seated: %+v", missing)
	}
	standAt(p, pointLocation(jobPoint(t, world, job.ID)))
	if err := p.finishJob(job); err != nil || !containsString(p.testActive().Keepsakes, job.Item) {
		t.Fatal("restoring pressure did not award the service badge")
	}
	if len(world.missingPlacements(p, job)) != len(job.Placed) {
		t.Fatal("valves were not returned to their chambers")
	}
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

func TestABrokeWorkerIsNeverStrandedAwayFromWork(t *testing.T) {
	world, _ := storyWorld(t)
	story := storyOf(world)
	work := map[string]bool{} // regions where a worker can earn
	for _, point := range story.ServicePoints {
		if point.Kind == serviceBuyer {
			work[story.regionOf(point.Stage)] = true
		}
	}
	for _, start := range story.Routes {
		if start.Unavailable {
			continue
		}
		reached, pending := map[string]bool{start.To: true}, []string{start.To}
		for len(pending) > 0 && !work[pending[0]] {
			here := pending[0]
			pending = pending[1:]
			for _, route := range story.Routes {
				if route.From == here && route.Price == 0 && !route.Unavailable && !reached[route.To] {
					reached[route.To] = true
					pending = append(pending, route.To)
				}
			}
		}
		if len(pending) == 0 {
			t.Fatalf("arriving at %s with no credits leaves no free way back to work", start.To)
		}
	}
}

// A crawler hitting a player whose logout already closed the update channel
// used to panic on the HUD refresh and take down the whole world process.
func TestDamageAfterLogoutNeverSendsOnTheClosedChannel(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Leaver", "sky-blue")
	storyLogout(t, world, p)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("damage after logout panicked: %v", r)
		}
	}()
	damagePlayerAndHandleDeath(p, 10)
}

func TestHeartsNeverShowZeroWhileAliveAndZeroHealthKills(t *testing.T) {
	cases := []struct {
		hp   int64
		want string
	}{
		{150, "❤️❤️❤️"},
		{125, "❤️❤️💔"},
		{100, "❤️❤️"},
		{75, "❤️💔"},
		{50, "❤️"},
		{25, "💔"},
		{1, "💔"},
		{0, ""},
	}
	for _, tc := range cases {
		if got := getHeartsFromHealth(tc.hp); got != tc.want {
			t.Fatalf("getHeartsFromHealth(%d) = %q, want %q", tc.hp, got, tc.want)
		}
	}
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Bruised", "sky-blue")
	defer storyLogout(t, world, p)
	standAt(p, locationOf(contestedTile(t, p, p.getTileSync().stage.name)))
	damagePlayerAndHandleDeath(p, 125)
	if p.health.Load() != 25 || p.deathCount.Load() != 0 {
		t.Fatalf("expected 25 HP alive, got %d HP and %d deaths", p.health.Load(), p.deathCount.Load())
	}
	if !strings.Contains(divPlayerInformation(p), "💔") {
		t.Fatal("living 25 HP player must still render a heart indicator")
	}
	damagePlayerAndHandleDeath(p, 25)
	if p.deathCount.Load() != 1 || p.health.Load() != reprintHealth {
		t.Fatalf("expected death at 0 HP and reprint at 150 HP, got %d deaths and %d HP", p.deathCount.Load(), p.health.Load())
	}
}

func TestTeamExclusiveBasesAndDropOffBuyers(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	miner := storyJoin(t, world, store, "BlueWorker", "sky-blue")
	woods := storyJoin(t, world, store, "PinkWorker", "fuchsia")
	defer storyLogout(t, world, miner)
	defer storyLogout(t, world, woods)

	// Bases have no transit boards; drop-offs have buyers so visiting crews are never stranded.
	for _, base := range []string{"labor-mines:0-0", "labor-woods:0-0", "labor-depths:0-0"} {
		for _, pt := range story.ServicePoints {
			if pt.Stage == base && pt.Kind == serviceBoard {
				t.Fatalf("base %s should not contain transit board %s", base, pt.ID)
			}
		}
	}
	for _, drop := range []string{"labor-mines:0-1", "labor-woods:0-1"} {
		pointOfKind(t, world, drop, serviceBuyer)
	}

	// Sky Blue cannot enter Fuchsia's shelter; Fuchsia cannot enter Sky Blue's shelter.
	woodsField := woods.fetchStageSync("woods-field:0-0")
	var woodsDoor, minesDoor *Teleport
	for _, row := range woodsField.tiles {
		for _, tile := range row {
			if tile.teleport != nil && tile.teleport.destStage == "labor-woods:0-0" {
				woodsDoor = tile.teleport
			}
		}
	}
	minesField := miner.fetchStageSync("mines-field:0-0")
	for _, row := range minesField.tiles {
		for _, tile := range row {
			if tile.teleport != nil && tile.teleport.destStage == "labor-mines:0-0" {
				minesDoor = tile.teleport
			}
		}
	}
	if applyTeleport(miner, woodsDoor) || miner.getTileSync().stage.name == "labor-woods:0-0" {
		t.Fatal("sky-blue entered Fuchsia's exclusive base")
	}
	if applyTeleport(woods, minesDoor) || woods.getTileSync().stage.name == "labor-mines:0-0" {
		t.Fatal("fuchsia entered Sky Blue's exclusive base")
	}
	if !applyTeleport(miner, minesDoor) || miner.getTileSync().stage.name != "labor-mines:0-0" {
		t.Fatal("sky-blue could not enter its own base")
	}
	if !applyTeleport(woods, woodsDoor) || woods.getTileSync().stage.name != "labor-woods:0-0" {
		t.Fatal("fuchsia could not enter its own base")
	}
}

func TestCaveGasHazardWandersDamagesSingleTileWithoutBreakingFragile(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "GasTester", "sky-blue")
	defer storyLogout(t, world, p)
	caverns := p.fetchStageSync("mines-caverns:0-0")
	var gasDef NPCDefinition
	for _, def := range world.config.manifest.NPCs {
		if def.ID == "cave-gas" {
			gasDef = def
		}
	}
	if !gasDef.Hazard || gasDef.IntervalMS > 300 || len(gasDef.Program) == 0 || gasDef.Program[0].Action != "wander" || gasDef.Program[0].Damage <= 0 {
		t.Fatalf("cave-gas NPC must be a fast randomly-walking single-tile hazard: %+v", gasDef)
	}
	gasTile := caverns.tiles[16][22]
	adjTile := caverns.tiles[16][23]
	gas := spawnProgrammedNPC(world, gasTile, gasDef)
	if gas.takeDamageFrom(p, 50) || gas.health.Load() <= 0 {
		gas.terminate()
		t.Fatal("cave gas cannot be killed by combat")
	}
	gasTile.pickups = []*Pickup{world.newPickup(storyItem(t, world, "ore"), 1, "")}
	if collectItemNPC(gasTile, gas) || len(gasTile.pickups) != 1 {
		gas.terminate()
		t.Fatal("cave gas must not collect items")
	}
	gas.terminate() // stop background movement before deterministic tile assertions
	fragileTile := caverns.tiles[13][48]
	standAt(p, locationOf(adjTile))
	p.arrivalProtection.Store(0)
	hazardDamageRegion([]*Tile{gasTile}, gas, 20)
	if p.health.Load() != reprintHealth {
		t.Fatal("cave gas damaged an adjacent tile instead of a single tile")
	}
	p.hazardCooldown.Store(0)
	hazardDamageRegion([]*Tile{adjTile, fragileTile}, gas, 20)
	if p.health.Load() != reprintHealth-20 {
		t.Fatalf("cave gas did not damage player on gas tile: got HP %d", p.health.Load())
	}
	if fragileTile.interactable == nil {
		t.Fatal("cave gas must not break fragile blocks offscreen/on its tile")
	}
	// Contact when walking onto a tile occupied by cave gas also damages (once cooldown clears).
	p.hazardCooldown.Store(0)
	staticGas := &NonPlayer{id: "static-gas", team: "wild", world: world, hazard: true, hazardDamage: 20}
	addNPCAndNotifyOthers(staticGas, gasTile)
	standAt(p, locationOf(gasTile))
	for deadline := time.Now().Add(time.Second); p.health.Load() != reprintHealth-40 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if p.health.Load() != reprintHealth-40 {
		t.Fatalf("walking onto cave gas did not deal contact damage: got HP %d", p.health.Load())
	}
}

func TestCentralStationWorkLinesOfferStandardOptionAndCheckInIssuesTicket(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	p := storyJoin(t, world, store, "Rider", "sky-blue")
	defer storyLogout(t, world, p)
	for _, id := range []string{"central-mines-line", "central-woods-line", "central-underwater-line"} {
		point, ok := story.servicePoint(id)
		if !ok || len(point.Routes) < 2 {
			t.Fatalf("work booth %s should offer both cheap and standard service", id)
		}
	}
	route, _ := story.route("central-mines-standard")
	standAt(p, pointLocation(departureFor(t, world, route.ID)))
	p.money.Store(int64(route.Price) + 10)
	if _, err := p.bookRoute(route.ID); err != nil {
		t.Fatal(err)
	}
	if p.pendingTicket() == "" {
		t.Fatal("check-in should issue a ticket number at the same time items are surrendered")
	}
	booth := pointOfKind(t, world, route.WaitingRoom.Stage, serviceTransfer)
	if len(booth.Requires) != 1 || booth.Requires[0] != "wait1-agreement" {
		t.Fatalf("waiting room 1 should require only signing the agreement, got %+v", booth.Requires)
	}
	step, _ := story.servicePoint("wait1-agreement")
	p.recordStep(step)
	if _, err := p.confirmTransfer(booth); err != nil || locationOf(p.getTileSync()) != route.Destination || p.money.Load() != 10 {
		t.Fatalf("standard work-site arrival failed: %v at %+v with $%d", err, locationOf(p.getTileSync()), p.money.Load())
	}
}

func TestWoodsTridentProwlersAndReturnPads(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	p := storyJoin(t, world, store, "Ranger", "fuchsia")
	defer storyLogout(t, world, p)
	trident := p.fetchStageSync("woods-trident:0-0")
	// Trident has three return teleporters that keep gear while counting tele + death.
	returns := []*Teleport{}
	for _, row := range trident.tiles {
		for _, tile := range row {
			if tile.teleport != nil && tile.teleport.destStage == "woods-trident:0-0" {
				returns = append(returns, tile.teleport)
			}
		}
	}
	if len(returns) != 3 {
		t.Fatalf("expected 3 prong return pads in woods-trident:0-0, got %d", len(returns))
	}
	// Claim the relic at the end of the winning prong, then take a return pad.
	job, _ := story.job("relay-repair")
	standAt(p, pointLocation(jobPoint(t, world, job.ID)))
	if err := p.finishJob(job); err != nil {
		t.Fatal(err)
	}
	before := p.testProfile()
	standAt(p, WorldLocation{Stage: "woods-trident:0-0", Y: 40, X: 59})
	p.applyTeleport(returns[0])
	after := p.testProfile()
	if locationOf(p.getTileSync()) != (WorldLocation{Stage: "woods-trident:0-0", Y: 24, X: 3}) {
		t.Fatalf("return pad landed at %+v", locationOf(p.getTileSync()))
	}
	if !containsString(after.active().Keepsakes, "relay-tag") {
		t.Fatal("return pad must preserve carried quest items")
	}
	if after.Teleports != before.Teleports+1 || after.Deaths != before.Deaths+1 {
		t.Fatalf("return pad must increment both teleports and deaths: before (%d,%d), after (%d,%d)",
			before.Teleports, before.Deaths, after.Teleports, after.Deaths)
	}
}
