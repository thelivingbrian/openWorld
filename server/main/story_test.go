package main

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// storyWorld runs the real Bloop seed (compiled areas + manifest) with an
// in-memory profile store. Spawn rules are removed so tests place pickups.
func storyWorld(t *testing.T) (*World, *memoryProfileStore) {
	t.Helper()
	fixture, compiled := frontierFixture(t)
	config := &Configuration{manifest: fixture.config.manifest, worldID: "story-test"}
	config.manifest.Spawns = nil
	world := createGameWorld(nil, config)
	world.stopPopulation()
	world.areas = nil
	for _, area := range compiled {
		world.areas = append(world.areas, area)
	}
	store := newMemoryProfileStore()
	world.profiles = store
	return world, store
}

func storyJoin(t *testing.T, world *World, store *memoryProfileStore, name, team string) *Player {
	t.Helper()
	record := world.initialPlayerRecord(name, name)
	record.Team = team
	start, _ := world.teamStart(team)
	record.StageName, record.Y, record.X = start.Stage, start.Y, start.X
	store.Insert(record)
	p := world.join(createLoginRequest(record), &MockConn{})
	if p == nil {
		t.Fatalf("%s could not join", name)
	}
	return p
}

func storyLogout(t *testing.T, world *World, p *Player) {
	t.Helper()
	initiateLogout(p)
	for deadline := time.Now().Add(2 * time.Second); world.getPlayerByUsername(p.username) != nil; {
		if time.Now().After(deadline) {
			t.Fatal("logout did not complete")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func storyItem(t *testing.T, world *World, id string) StoryItem {
	item, ok := storyOf(world).item(id)
	if !ok {
		t.Fatalf("missing item %s", id)
	}
	return item
}

func (p *Player) testBag() []ItemStack { return p.bagCopy() }

func (p *Player) testProfile() ProfileRecord {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	return cloneProfile(p.profile)
}

func setBag(p *Player, bag ...ItemStack) {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.profile.active().Bag = bag
}

// contestedTile is where a shelter's door lets out: open, dangerous ground.
func contestedTile(t *testing.T, p *Player, shelter string) *Tile {
	t.Helper()
	area, _ := p.world.areaFromName(shelter)
	for _, door := range area.Transports {
		if stage := p.fetchStageSync(door.DestStage); stage != nil && !stage.safe {
			return stage.tiles[door.DestY][door.DestX]
		}
	}
	t.Fatalf("%s has no door to contested ground", shelter)
	return nil
}

func pointOfKind(t *testing.T, world *World, stage, kind string) StoryServicePoint {
	t.Helper()
	for _, point := range storyOf(world).ServicePoints {
		if point.Stage == stage && point.Kind == kind {
			return point
		}
	}
	t.Fatalf("no %s point in %s", kind, stage)
	return StoryServicePoint{}
}

func pickupTotal(tile *Tile, item string) (total, count int) {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	for _, pickup := range tile.pickups {
		if pickup.item == item {
			total += pickup.quantity
			count++
		}
	}
	return
}

func TestStoryStartsTeamsInLaborRegionsAndKeepsUnderwaterPurchaseOnly(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	miner := storyJoin(t, world, store, "Miner", "sky-blue")
	woods := storyJoin(t, world, store, "Woods", "fuchsia")
	defer storyLogout(t, world, miner)
	defer storyLogout(t, world, woods)
	for _, p := range []*Player{miner, woods} {
		start, _ := story.teamService(p.getTeamNameSync())
		if stage := p.getTileSync().stage; stage.name != start.Location.Stage || !stage.safe {
			t.Fatalf("%s starts in %s, not its team's safe service area", p.username, stage.name)
		}
	}
	if story.regionOf(miner.getTileSync().stage.name) == story.regionOf(woods.getTileSync().stage.name) {
		t.Fatal("the two crews should start in different labor regions")
	}
	cheapest := int64(-1)
	for _, service := range story.Services {
		if cheapest < 0 || int64(service.Price) < cheapest {
			cheapest = int64(service.Price)
		}
	}
	if miner.money.Load() >= cheapest {
		t.Fatal("a new worker should start too broke to change their respawn")
	}
	if miner.money.Load() != story.StartingCredits || miner.health.Load() != reprintHealth {
		t.Fatal("new worker should start poor and healthy")
	}
	underwater, _ := story.service("underwater")
	if len(underwater.Teams) != 0 {
		t.Fatal("underwater must not be a default team start")
	}
	for _, team := range world.config.manifest.Teams {
		if service, ok := story.teamService(team.ID); !ok || service.ID == "underwater" {
			t.Fatalf("team %s starts at %q", team.ID, service.ID)
		}
	}
	// Services are in safe rooms; regional jobs are dangerous work.
	for _, point := range story.ServicePoints {
		if area, _ := world.areaFromName(point.Stage); area.Safe == (point.Kind == serviceJob) {
			t.Fatalf("service point %s (%s) has the wrong safety", point.ID, point.Kind)
		}
	}
	if !strings.Contains(divPlayerInformation(miner), "🎒 0/8") {
		t.Fatal("story HUD lacks the bag")
	}
}

func TestSimultaneousCollectorsReceiveOnePickupOnce(t *testing.T) {
	world, store := storyWorld(t)
	for round := 0; round < 50; round++ {
		a := storyJoin(t, world, store, "A", "sky-blue")
		b := storyJoin(t, world, store, "B", "fuchsia")
		tile := a.getTileSync().stage.tiles[8][3]
		tile.pickups = []*Pickup{world.newPickup(storyItem(t, world, "geode"), 3, "")}
		var group sync.WaitGroup
		for _, p := range []*Player{a, b} {
			group.Add(1)
			go func(p *Player) { defer group.Done(); tile.collectItemsForPlayer(p) }(p)
		}
		group.Wait()
		got := bagQuantity(a.testBag(), "geode") + bagQuantity(b.testBag(), "geode")
		if left, _ := pickupTotal(tile, "geode"); got != 3 || left != 0 {
			t.Fatalf("round %d: collected %d, left %d, from one pickup of 3", round, got, left)
		}
		storyLogout(t, world, a)
		storyLogout(t, world, b)
		store.records = map[string]PlayerRecord{}
	}
}

func TestWalkingOntoPickupsCollectsThroughMovement(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Walker", "sky-blue") // colony arrival (10,8)
	stage := p.getTileSync().stage
	stage.tiles[10][7].pickups = []*Pickup{world.newPickup(storyItem(t, world, "ore"), 2, "")}
	done := make(chan struct{})
	go func() { moveWest(p); moveWest(p); close(done) }() // movement holds the player's tile lock
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("collecting during movement deadlocked") // no logout: it would block on the held lock
	}
	defer storyLogout(t, world, p)
	if bagQuantity(p.testBag(), "ore") != 2 || p.getTileSync() != stage.tiles[10][6] {
		t.Fatal("walking over the pickup did not collect it")
	}
	if stored, _ := store.Load("Walker"); bagQuantity(stored.Profile.active().Bag, "ore") != 2 {
		t.Fatal("collection was not committed")
	}
}

func TestFullAndPartialBagsLeaveTheRemainderInPlace(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Hauler", "sky-blue")
	defer storyLogout(t, world, p)
	full := []ItemStack{}
	for i := 0; i < 7; i++ {
		full = append(full, ItemStack{Item: "ore", Quantity: 20})
	}
	setBag(p, append(full, ItemStack{Item: "ore", Quantity: 18})...)
	tile := p.getTileSync().stage.tiles[9][4]
	pickup := world.newPickup(storyItem(t, world, "ore"), 5, "")
	tile.pickups = []*Pickup{pickup}
	tile.collectItemsForPlayer(p)
	if bagQuantity(p.testBag(), "ore") != 160 || len(tile.pickups) != 1 || tile.pickups[0] != pickup || pickup.quantity != 3 {
		t.Fatalf("partial collection should take 2 and leave the same pickup with 3; left %d", pickup.quantity)
	}
	notice := p.bagNoticeAt.Load()
	if notice == 0 {
		t.Fatal("full bag did not notify")
	}
	tile.collectItemsForPlayer(p)
	if p.bagNoticeAt.Load() != notice || pickup.quantity != 3 {
		t.Fatal("bag-full notice must be throttled and the pickup left intact")
	}
}

func TestPickupAppearingUnderStationaryPlayerIsCollected(t *testing.T) {
	world, store := storyWorld(t)
	stander := storyJoin(t, world, store, "Stander", "sky-blue")
	dropper := storyJoin(t, world, store, "Dropper", "sky-blue")
	defer storyLogout(t, world, stander)
	defer storyLogout(t, world, dropper)
	tile := stander.getTileSync()
	moveFixturePlayer(dropper, tile.y, tile.x)
	setBag(dropper, ItemStack{Item: "ore", Quantity: 4})
	if dropper.dropFromBag("ore", 4) != 4 {
		t.Fatal("drop failed")
	}
	if bagQuantity(stander.testBag(), "ore") != 4 || bagQuantity(dropper.testBag(), "ore") != 0 {
		t.Fatal("the stationary player should collect; the dropper must not re-collect instantly")
	}
	if left, _ := pickupTotal(tile, "ore"); left != 0 {
		t.Fatal("collected pickup still on the tile")
	}
}

func TestDeathLosesEverythingOnceAndReprintsFromScratchAtChosenService(t *testing.T) {
	world, store := storyWorld(t)
	story := storyOf(world)
	p := storyJoin(t, world, store, "Diver", "sky-blue")
	defer storyLogout(t, world, p)
	underwater, _ := story.service("underwater")
	p.money.Store(int64(underwater.Price) + 100)
	if _, err := p.purchaseFallback("underwater"); err != nil {
		t.Fatal(err)
	}
	// 100 credits remain after the fee. Die on contested ground carrying items
	// and a quest item.
	deathTile := contestedTile(t, p, p.getTileSync().stage.name)
	p.transferBetween(p.getTileSync(), deathTile)
	setBag(p, ItemStack{Item: "ore", Quantity: 6}, ItemStack{Item: "geode", Quantity: 2})
	p.profileMu.Lock()
	p.profile.acquire(p.profile.active(), "seam-crystal", time.Now())
	p.profileMu.Unlock()
	before := p.testProfile()

	p.dying.Store(true)
	handleDeath(p) // a death already in progress makes a racing call a no-op
	p.dying.Store(false)
	if p.deathCount.Load() != 0 || p.testProfile().Deaths != 0 {
		t.Fatal("racing death call was not ignored")
	}

	handleDeath(p)
	after := p.testProfile()
	ore, oreDrops := pickupTotal(deathTile, "ore")
	geodes, _ := pickupTotal(deathTile, "geode")
	crystals, _ := pickupTotal(deathTile, "seam-crystal")
	grant := story.StartingCredits
	if ore != 6 || geodes != 2 || oreDrops != 1 || crystals != 0 || int64(deathTile.money) != 100-grant {
		t.Fatalf("death should drop every ordinary item and the credits above the grant once: ore %d geode %d crystal %d money %d", ore, geodes, crystals, deathTile.money)
	}
	if p.money.Load() != grant || len(p.testBag()) != 0 || len(after.active().Keepsakes) != 0 || p.health.Load() != reprintHealth {
		t.Fatal("a reprint starts over with the grant and nothing else")
	}
	if tile := p.getTileSync(); tile.stage.name != underwater.Location.Stage || after.Reprints != before.Reprints+1 || after.Deaths != 1 {
		t.Fatalf("reprinted at %s", tile.stage.name)
	}
	if after.bloop(before.ActiveBloop).Status != bloopDead || after.Fallback != "underwater" {
		t.Fatal("dead body or chosen fallback not recorded")
	}
	if stored, _ := store.Load("Diver"); stored.Profile.ActiveBloop != after.ActiveBloop || stored.Money != grant || stored.Profile.Deaths != 1 {
		t.Fatal("death was not committed to the store")
	}
}

func TestDyingWithOnlyTheGrantCannotMintCredits(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Looper", "sky-blue")
	defer storyLogout(t, world, p)
	grant := storyOf(world).StartingCredits
	for i := 0; i < 3; i++ {
		tile := p.getTileSync()
		handleDeath(p) // a reprint lands back in the same shelter
		if tile.money != 0 || p.money.Load() != grant {
			t.Fatalf("death %d minted credits: dropped %d, carrying %d", i, tile.money, p.money.Load())
		}
	}
}

func TestRespawnPurchaseIsAllOrNothingAndSurvivesReconnect(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Saver", "fuchsia")
	p.money.Store(60)
	if _, err := p.purchaseFallback("mines"); err != errInvalidService || p.money.Load() != 60 || p.testProfile().Fallback != "" {
		t.Fatal("team-exclusive shelter respawn should be rejected for another team")
	}
	if _, err := p.purchaseFallback("cyber-city"); err != errInvalidService || p.money.Load() != 60 {
		t.Fatal("invalid destination changed something")
	}
	if _, err := p.purchaseFallback("woods"); err != errAlreadySelected || p.money.Load() != 60 {
		t.Fatal("re-selecting the team default charged")
	}
	p.money.Store(40)
	if _, err := p.purchaseFallback("underwater"); err != errInsufficientFunds || p.money.Load() != 40 || p.testProfile().Fallback != "" {
		t.Fatal("unaffordable purchase changed something")
	}
	underwater, _ := storyOf(world).service("underwater")
	p.money.Store(int64(underwater.Price) + 15)
	if _, err := p.purchaseFallback("underwater"); err != nil || p.money.Load() != 15 || p.testProfile().Fallback != "underwater" {
		t.Fatal("affordable purchase did not commit payment and destination together")
	}
	storyLogout(t, world, p)
	p = storyJoin(t, world, store, "Saver", "fuchsia")
	defer storyLogout(t, world, p)
	if p.testProfile().Fallback != "underwater" || p.money.Load() != 15 {
		t.Fatal("reconnect lost the selection")
	}
	handleDeath(p)
	if p.getTileSync().stage.name != underwater.Location.Stage {
		t.Fatal("fallback ignored the purchased service")
	}
}

func TestSaleCreditsOnceAndFirstShiftBonusIsClaimedOncePerProfile(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Seller", "sky-blue")
	defer storyLogout(t, world, p)
	buyer := pointOfKind(t, world, p.getTileSync().stage.name, serviceBuyer)
	start := p.money.Load()
	setBag(p, ItemStack{Item: "ore", Quantity: 3})
	first := p.sellItem("ore", 3, buyer)
	if first.sold != 3 || first.bonus == nil || p.money.Load() != start+9+15 {
		t.Fatalf("first sale: %+v money %d", first, p.money.Load())
	}
	if retry := p.sellItem("ore", 3, buyer); retry.sold != 0 || p.money.Load() != start+24 {
		t.Fatal("a retried sale credited items no longer carried")
	}
	handleDeath(p) // a new body for the same profile cannot claim the starter bonus again
	setBag(p, ItemStack{Item: "geode", Quantity: 1})
	before := p.money.Load()
	if again := p.sellItem("geode", 1, buyer); again.bonus != nil || p.money.Load() != before+18 {
		t.Fatal("unique reward paid twice")
	}
	if p.sellItem("ore", 1, StoryServicePoint{}).sold != 0 {
		t.Fatal("sold an item that is not carried")
	}
}

func TestServiceActionsRequireStandingAtThatServicePoint(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Visitor", "sky-blue")
	defer storyLogout(t, world, p)
	var desk, assay StoryServicePoint
	for _, point := range storyOf(world).ServicePoints {
		switch point.ID {
		case "mines-desk":
			desk = point
		case "mines-assay":
			assay = point
		}
	}
	setBag(p, ItemStack{Item: "ore", Quantity: 2})
	p.money.Store(100)
	stage := p.getTileSync().stage
	p.transferBetween(p.getTileSync(), stage.tiles[assay.Y][assay.X])
	sale := buyerMenu(p, assay, "")
	p.transferBetween(p.getTileSync(), stage.tiles[desk.Y][desk.X])
	sale.attemptClick(p, PlayerSocketEvent{Arg0: "1"}) // "Sell all", clicked after walking away
	if bagQuantity(p.testBag(), "ore") != 2 || p.money.Load() != 100 {
		t.Fatal("a stale buyer menu sold items away from the buyer")
	}
	respawn := respawnDeskMenu(p, desk, "")
	p.transferBetween(p.getTileSync(), stage.tiles[10][8])
	respawn.attemptClick(p, PlayerSocketEvent{Arg0: "0"})
	if p.testProfile().Fallback != "" || p.money.Load() != 100 {
		t.Fatal("a stale desk menu changed the respawn away from the desk")
	}
	respawn.attemptClick(p, PlayerSocketEvent{Arg0: "99"}) // out of range is ignored, not a panic
}

func TestAsyncNoticesAfterLogoutNeverSendOnTheClosedChannel(t *testing.T) {
	world, _ := storyWorld(t)
	p := &Player{username: "Gone", world: world, actions: createDefaultActions(), updates: make(chan []byte)}
	close(p.updates) // logout has completed: tangible is false and updates are closed
	point := storyOf(world).ServicePoints[0]
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("late notice panicked: %v", r)
		}
	}()
	openServicePoint(p, point)
	notifyIfTangible(p, "late", true)
}

func TestDisconnectIsNotALootEventAndReconnectRestoresTheBag(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Leaver", "sky-blue")
	setBag(p, ItemStack{Item: "geode", Quantity: 2})
	tile := p.getTileSync()
	storyLogout(t, world, p)
	if _, count := pickupTotal(tile, "geode"); count != 0 {
		t.Fatal("disconnect dropped loot")
	}
	p = storyJoin(t, world, store, "Leaver", "sky-blue")
	defer storyLogout(t, world, p)
	if bagQuantity(p.testBag(), "geode") != 2 {
		t.Fatal("reconnect lost the bag")
	}
}

func TestDropExpiryRemovesOnlyTheExpiredPickup(t *testing.T) {
	world, _ := storyWorld(t)
	stage := createStageFromArea(func() Area { a, _ := world.areaFromName("mines-field:0-0"); return a }())
	tile := stage.tiles[storyOf(world).Jobs[0].Reset[0].Y+1][storyOf(world).Jobs[0].Reset[0].X]
	ruleOwned := world.newPickup(storyItem(t, world, "salvage"), 2, "frontier-salvage")
	tile.pickups = []*Pickup{ruleOwned}
	dropStacks(world, tile, []ItemStack{{Item: "ore", Quantity: 5}}, "")
	fresh := world.newPickup(storyItem(t, world, "geode"), 1, "")
	tile.pickups = append(tile.pickups, fresh)
	world.registerDrop(fresh, tile, time.Hour)
	world.expireDrops(time.Now().Add(time.Duration(storyOf(world).dropLifetimeSeconds()+1) * time.Second))
	if ore, _ := pickupTotal(tile, "ore"); ore != 0 || len(tile.pickups) != 2 || tile.pickups[0] != ruleOwned || tile.pickups[1] != fresh {
		t.Fatal("expiry removed the wrong items")
	}
}

func TestOneProfileCannotBeControlledFromTwoSessions(t *testing.T) {
	world, store := storyWorld(t)
	record := world.initialPlayerRecord("Twin", "Twin")
	store.Insert(record)
	results := make(chan *Player, 8)
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func() { defer group.Done(); results <- world.join(createLoginRequest(record), &MockConn{}) }()
	}
	group.Wait()
	close(results)
	joined := []*Player{}
	for p := range results {
		if p != nil {
			joined = append(joined, p)
		}
	}
	if len(joined) != 1 {
		t.Fatalf("%d sessions control one profile", len(joined))
	}
	storyLogout(t, world, joined[0])
}

func TestDeathDuringLogoutKeepsTheContinuationLocation(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Quitter", "sky-blue")
	start := p.getTileSync().stage.name
	p.transferBetween(p.getTileSync(), contestedTile(t, p, start))
	p.tangibilityLock.Lock()
	p.tangible = false // logout has begun: respawn placement is skipped
	p.tangibilityLock.Unlock()
	handleDeath(p)
	p.tangibilityLock.Lock()
	p.tangible = true
	p.tangibilityLock.Unlock()
	storyLogout(t, world, p)
	stored, _ := store.Load("Quitter")
	if active := stored.Profile.active(); active.Location.Stage != start || stored.StageName != start {
		t.Fatalf("the reprint was saved at the dead body's position: %+v", active.Location)
	}
}

func TestStoryStatsShowTeleportsAndHideDeathsUntilHotelArrival(t *testing.T) {
	world, store := storyWorld(t)
	p := storyJoin(t, world, store, "Counter", "sky-blue")
	defer storyLogout(t, world, p)
	handleDeath(p)
	stats := string(createInfoHtmlForPlayer(p))
	if !strings.Contains(stats, "Teleports: 0") || strings.Contains(stats, "Deaths") {
		t.Fatal("early stats must show teleports and hide deaths")
	}
	p.profileMu.Lock()
	p.profile.checkpoint("hotel-arrival", time.Now())
	p.profileMu.Unlock()
	if !strings.Contains(string(createInfoHtmlForPlayer(p)), "Deaths: 1") {
		t.Fatal("deaths should appear after the hotel arrival")
	}
	world.config.manifest.Story.ShowDeaths = "never"
	if strings.Contains(string(createInfoHtmlForPlayer(p)), "Deaths") {
		t.Fatal("death presentation must follow the configuration")
	}
	world.config.manifest.Story.ShowDeaths = ""
	for _, menu := range []Menu{pauseMenu, statsMenu} {
		for _, link := range menu.Links {
			if strings.Contains(strings.ToLower(link.Text), "bloops") || strings.Contains(strings.ToLower(link.Text), "lineup") {
				t.Fatal("menu reveals the lineup")
			}
		}
	}
}

func TestLegacyWorldDeathKeepsHalfAndDropsHalf(t *testing.T) {
	world, _ := storyWorld(t)
	world.config.manifest.Story = nil
	p := world.join(createLoginRequest(PlayerRecord{Username: "Old", Team: "sky-blue", Health: 100, Money: 100, StageName: "willow-reach:0-0", Y: 26, X: 8}), &MockConn{})
	defer storyLogout(t, world, p)
	tile := p.getTileSync()
	handleDeath(p)
	if p.money.Load() != 50 || tile.money != 50 || p.getTileSync().stage.name != world.config.manifest.Entry.Stage {
		t.Fatalf("legacy death rule changed: money %d dropped %d", p.money.Load(), tile.money)
	}
}
