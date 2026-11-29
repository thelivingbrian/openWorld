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
	defer storyLogout(t, world, p)
	home, plate := job.Reset[0], job.Placed[0]
	stage := p.fetchStageSync(home.Stage)
	if err := p.finishJob(job); err != errJobUnfinished {
		t.Fatal("job paid without the cart on the hoist")
	}
	// Push the cart down the rails with real movement.
	standAt(p, WorldLocation{Stage: home.Stage, Y: home.Y - 1, X: home.X})
	for y := home.Y; y < plate.Y; y++ {
		move(p, 1, 0)
	}
	if cart := stage.tiles[plate.Y][plate.X].interactable; cart == nil || cart.name != plate.Name {
		t.Fatal("the cart did not reach the hoist plate")
	}
	standAt(p, pointLocation(point))
	if err := p.finishJob(job); err != nil {
		t.Fatal(err)
	}
	profile := p.testProfile()
	if !containsString(profile.active().Keepsakes, job.Item) || profile.Story.Acquired[job.Item].IsZero() {
		t.Fatal("the job did not award its quest item")
	}
	if stage.tiles[plate.Y][plate.X].interactable != nil || stage.tiles[home.Y][home.X].interactable == nil {
		t.Fatal("the cart was not returned to the seam")
	}
	if err := p.finishJob(job); err != errJobUnfinished {
		t.Fatal("an empty hoist paid again")
	}
	stage.tiles[plate.Y][plate.X].interactable = interactableFromDescription(&InteractableDescription{Name: plate.Name, Pushable: true})
	if err := p.finishJob(job); err != errJobAlreadyHeld || stage.tiles[plate.Y][plate.X].interactable == nil {
		t.Fatal("a body cannot hold two of a quest item, and a refused job leaves the cart for others")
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
	standAt(p, pointLocation(point))
	if err := p.finishJob(job); err != nil {
		t.Fatal("a later body can earn the item again")
	}
}

func TestRelayRepairConsumesTheDeliveryAllOrNothing(t *testing.T) {
	world, store := storyWorld(t)
	job, _ := storyOf(world).job("relay-repair")
	p := storyJoin(t, world, store, "Lineman", "fuchsia")
	defer storyLogout(t, world, p)
	need := job.Deliver[0]
	setBag(p, ItemStack{Item: need.Item, Quantity: need.Quantity - 1})
	if err := p.finishJob(job); err != errJobUnfinished || bagQuantity(p.testBag(), need.Item) != need.Quantity-1 {
		t.Fatal("a short delivery changed the bag or paid")
	}
	setBag(p, ItemStack{Item: need.Item, Quantity: need.Quantity + 2})
	if err := p.finishJob(job); err != nil || bagQuantity(p.testBag(), need.Item) != 2 || !containsString(p.testActive().Keepsakes, job.Item) {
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
	board := pointOfKind(t, world, p.getTileSync().stage.name, serviceBoard)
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
