package main

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func sequentialIDs() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("b-%d", n) }
}

var (
	testNow      = time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	testFallback = WorldLocation{Stage: "labor-mines:0-0", Y: 10, X: 8}
)

func oneBloopProfile() ProfileRecord {
	return ProfileRecord{ActiveBloop: "a", Bloops: []BloopRecord{{ID: "a", Status: bloopAlive, Credits: 40, Health: 90, Bag: []ItemStack{{Item: "ore", Quantity: 4}}, Location: WorldLocation{Stage: "willow-reach:0-0", Y: 20, X: 20}}}}
}

func TestMigrationPreservesValueAndIsRepeatable(t *testing.T) {
	legacy := PlayerRecord{Username: "ada", Team: "sky-blue", StageName: "willow-reach:0-0", Y: 24, X: 17, Health: 75, Money: 120, Stats: PlayerStatsRecord{DeathCount: 3}}
	first, changed := migrateRecord(legacy, "w1", testNow)
	if !changed || first.ProfileVersion != profileSchemaVersion {
		t.Fatal("legacy record not migrated")
	}
	active := first.Profile.active()
	if active == nil || active.Credits != 120 || active.Health != 75 || active.Location.Stage != "willow-reach:0-0" || first.Stats.DeathCount != 3 {
		t.Fatalf("migration lost value: %+v", active)
	}
	again, changed := migrateRecord(first, "w1", testNow.Add(time.Hour))
	if changed || !reflect.DeepEqual(again, first) {
		t.Fatal("migrated record changed on second migration")
	}
	parallel, _ := migrateRecord(legacy, "w1", testNow.Add(time.Minute))
	if parallel.Profile.ActiveBloop != first.Profile.ActiveBloop {
		t.Fatal("independent migrations disagree on the body ID")
	}
	if other, _ := migrateRecord(legacy, "w2", testNow); other.Profile.ActiveBloop == first.Profile.ActiveBloop {
		t.Fatal("body IDs are not scoped to the world")
	}
	dead, _ := migrateRecord(PlayerRecord{Username: "bo", Health: 0}, "w1", testNow)
	if dead.Profile.active().Health != reprintHealth {
		t.Fatal("a zero-health legacy record must migrate to a living body")
	}
}

func TestDeathPrefersLivingBodyThenQueuedArrivalThenOneReprint(t *testing.T) {
	// Another living body: continue there with its own possessions; no reprint.
	pr := oneBloopProfile()
	pr.Bloops[0].Keepsakes = []string{"seam-crystal"}
	pr.Bloops = append(pr.Bloops, BloopRecord{ID: "hotel", Status: bloopAlive, Credits: 7, Health: 60, Location: WorldLocation{Stage: "hotel", Y: 1, X: 1}})
	out, ok := pr.resolveDeath("a", testNow, testFallback, 5, sequentialIDs())
	if !ok || out.Kind != continueLiving || pr.ActiveBloop != "hotel" || out.Continuation.Credits != 7 || pr.Reprints != 0 {
		t.Fatalf("living continuation: %+v", out)
	}
	if dead := pr.bloop("a"); dead.Status != bloopDead || dead.Credits != 0 || dead.Bag != nil || dead.Keepsakes != nil {
		t.Fatalf("dead body kept assets: %+v", dead)
	}

	// A queued arrival is promoted (oldest first) before any reprint, and its
	// journey completes: one teleport, however the arrival became playable.
	pr = oneBloopProfile()
	pr.Bloops = append(pr.Bloops,
		BloopRecord{ID: "late", Status: bloopQueued, Created: testNow.Add(time.Minute)},
		BloopRecord{ID: "early", Status: bloopQueued, Created: testNow, Credits: 55, Health: 140, Journey: "j-early"})
	pr.Journeys = []JourneyRecord{{ID: "j-early", Source: "a", Destination: "early", Retained: true, Disposition: sourceRetained}}
	out, _ = pr.resolveDeath("a", testNow, testFallback, 5, sequentialIDs())
	if out.Kind != continueQueued || pr.ActiveBloop != "early" || pr.bloop("early").Status != bloopAlive || pr.bloop("late").Status != bloopQueued || pr.Reprints != 0 {
		t.Fatalf("queued continuation: %+v", out)
	}
	if pr.Teleports != 1 || pr.journey("j-early").Completed == nil {
		t.Fatal("promoting a queued arrival must complete its journey once")
	}

	// Nothing living or queued: one reprint that starts over. Quest items are
	// not reissued; the acquisition history stays on the profile.
	pr = oneBloopProfile()
	pr.Bloops[0].Keepsakes = []string{"seam-crystal"}
	pr.Story.Acquired = map[string]time.Time{"seam-crystal": testNow}
	out, _ = pr.resolveDeath("a", testNow, testFallback, 5, sequentialIDs())
	reprint := pr.active()
	if out.Kind != continueReprint || pr.Reprints != 1 || reprint.Location != testFallback || reprint.Credits != 5 || reprint.Health != reprintHealth || reprint.RecoveredFrom != "a" {
		t.Fatalf("reprint: %+v", reprint)
	}
	if len(reprint.Keepsakes) != 0 || len(reprint.Bag) != 0 || pr.Story.Acquired["seam-crystal"].IsZero() {
		t.Fatal("a reprint starts with nothing but the starting grant")
	}
	if pr.Deaths != 1 || len(pr.DeathLog) != 1 || pr.DeathLog[0].Continuation != continueReprint || pr.DeathLog[0].Location.Stage != "willow-reach:0-0" {
		t.Fatalf("death event not recorded: %+v", pr.DeathLog)
	}
}

func TestRepeatedOrStaleDeathNeverReprintsTwice(t *testing.T) {
	pr := oneBloopProfile()
	ids := sequentialIDs()
	if _, ok := pr.resolveDeath("a", testNow, testFallback, 10, ids); !ok {
		t.Fatal("first death rejected")
	}
	if _, ok := pr.resolveDeath("a", testNow, testFallback, 10, ids); ok {
		t.Fatal("second resolution of the same death accepted")
	}
	if _, ok := pr.resolveDeath("someone-else", testNow, testFallback, 10, ids); ok {
		t.Fatal("unknown body resolved")
	}
	alive := 0
	for _, b := range pr.Bloops {
		if living(b.Status) {
			alive++
		}
	}
	if alive != 1 || pr.Reprints != 1 || pr.Deaths != 1 {
		t.Fatalf("expected one living reprint and one death, got %d living, %d reprints, %d deaths", alive, pr.Reprints, pr.Deaths)
	}
	// A non-active living body cannot be resolved as "the" death either.
	pr.Bloops = append(pr.Bloops, BloopRecord{ID: "side", Status: bloopAlive})
	if _, ok := pr.resolveDeath("side", testNow, testFallback, 0, ids); ok {
		t.Fatal("inactive body death resolved as active")
	}
}

func TestRecoverActiveOnLoadUsesSamePrecedenceOnce(t *testing.T) {
	pr := ProfileRecord{ActiveBloop: "gone", Bloops: []BloopRecord{{ID: "gone", Status: bloopDead}, {ID: "arrival", Status: bloopQueued}}}
	if kind, changed := pr.recoverActive(testNow, testFallback, 5, sequentialIDs()); !changed || kind != continueQueued || pr.ActiveBloop != "arrival" {
		t.Fatalf("queued recovery: %s %v", kind, changed)
	}
	if _, changed := pr.recoverActive(testNow, testFallback, 5, sequentialIDs()); changed {
		t.Fatal("recovery of a healthy profile changed it")
	}
	pr = ProfileRecord{ActiveBloop: "gone", Bloops: []BloopRecord{{ID: "gone", Status: bloopDead}}}
	pr.recoverActive(testNow, testFallback, 5, sequentialIDs())
	pr.recoverActive(testNow, testFallback, 5, sequentialIDs())
	if pr.Reprints != 1 || pr.active().Location != testFallback || pr.active().Credits != 5 || pr.Deaths != 0 {
		t.Fatalf("load recovery must reprint once with the starting grant and record no death: %+v", pr)
	}
}

func TestSelectionIsLimitedToOwnLivingBloops(t *testing.T) {
	mine, theirs := oneBloopProfile(), ProfileRecord{ActiveBloop: "x", Bloops: []BloopRecord{{ID: "x", Status: bloopAlive}}}
	if err := mine.selectActive(theirs.ActiveBloop); err == nil || mine.ActiveBloop != "a" {
		t.Fatal("selected another player's bloop")
	}
	mine.Bloops = append(mine.Bloops, BloopRecord{ID: "q", Status: bloopQueued}, BloopRecord{ID: "d", Status: bloopDead})
	for _, id := range []string{"q", "d"} {
		if mine.selectActive(id) == nil {
			t.Fatalf("selected uncontrollable bloop %s", id)
		}
	}
	if cont, kind := mine.continuation("a"); cont.ID != "q" || kind != continueQueued {
		t.Fatal("continuation must never select an ended body")
	}
}

func TestJourneyMovesAssetsOnceAndRetainedSourceIsDestitute(t *testing.T) {
	pr := oneBloopProfile()
	pr.Bloops[0].Keepsakes = []string{"seam-crystal"}
	ids := sequentialIDs()
	terminal := WorldLocation{Stage: "transit-terminal:0-0", Y: 2, X: 2}
	arrival, err := pr.beginJourney("j1", "a", terminal, journeyStandard, testNow, ids)
	if err != nil || arrival.Status != bloopQueued || arrival.Credits != 40 || bagQuantity(arrival.Bag, "ore") != 4 || arrival.Keepsakes[0] != "seam-crystal" {
		t.Fatalf("arrival did not receive the assets: %+v", arrival)
	}
	if arrival.Divergence != "" {
		t.Fatal("waiting in a waiting room is not a divergence")
	}
	source := pr.bloop("a")
	if source.Status != bloopRetained || source.Credits != 0 || len(source.Bag) != 0 || len(source.Keepsakes) != 0 {
		t.Fatalf("waiting source kept copied assets: %+v", source)
	}
	if again, _ := pr.beginJourney("j1", "a", terminal, journeyStandard, testNow, ids); again.ID != arrival.ID || len(pr.Bloops) != 2 {
		t.Fatal("replayed journey created another arrival")
	}
	if _, err := pr.beginJourney("j1b", "a", terminal, journeyStandard, testNow, ids); err == nil {
		t.Fatal("a waiting original cannot book a second journey")
	}
	if pr.ActiveBloop != "a" || pr.pendingJourney("a") == nil {
		t.Fatal("the waiting original remains the controlled body with a pending journey")
	}
	// Confirmation releases the source and counts once.
	if arrived, counted := pr.confirmJourney("j1", testNow); !counted || arrived.ID != arrival.ID || pr.Teleports != 1 || pr.ActiveBloop != arrival.ID {
		t.Fatal("confirmed journey not counted or not in control")
	}
	if j := pr.journey("j1"); j.Disposition != sourceReleased || pr.bloop("a").Status != bloopInactive {
		t.Fatalf("source disposition not recorded: %+v", j)
	}
	if _, counted := pr.confirmJourney("j1", testNow); counted || pr.Teleports != 1 {
		t.Fatal("journey counted twice")
	}
	if _, counted := pr.completeArrival("j1", testNow); counted || pr.Teleports != 1 {
		t.Fatal("completion replay counted again")
	}
	// Ordinary travel: the source is consumed at capture and control follows.
	pr = oneBloopProfile()
	pr.beginJourney("j2", "a", terminal, journeyOrdinary, testNow, ids)
	pr.completeArrival("j2", testNow)
	if pr.bloop("a").Status != bloopInactive || pr.active().Location != terminal || pr.active().Credits != 40 || pr.Teleports != 1 || pr.journey("j2").Disposition != sourceConsumed {
		t.Fatalf("ordinary journey: %+v", pr)
	}
	if _, err := pr.beginJourney("j3", "a", terminal, journeyOrdinary, testNow, ids); err == nil {
		t.Fatal("an inactive body cannot travel")
	}
}

func TestQuestItemsArePerBodyAndGatesNeedOneBodyHoldingAll(t *testing.T) {
	pr := oneBloopProfile()
	body := pr.active()
	offer := []string{"seam-crystal", "relay-tag", "service-badge"}
	if !pr.acquire(body, "seam-crystal", testNow) || pr.acquire(body, "seam-crystal", testNow) {
		t.Fatal("a body holds at most one of each quest item")
	}
	pr.acquire(body, "relay-tag", testNow)
	for _, missing := range offer {
		held := []string{}
		for _, item := range offer {
			if item != missing {
				held = append(held, item)
			}
		}
		if (&BloopRecord{Keepsakes: held}).holdsAll(offer) {
			t.Fatalf("gate passed without %s", missing)
		}
	}
	pr.acquire(body, "service-badge", testNow)
	if !body.holdsAll(offer) {
		t.Fatal("a body holding all three passes the gate")
	}
	other := &BloopRecord{Keepsakes: []string{"seam-crystal"}}
	if other.holdsAll(offer) || (*BloopRecord)(nil).holdsAll(offer) || body.holdsAll(nil) {
		t.Fatal("possession by another body, or an empty gate, never passes")
	}
}

func TestDiscoveryIsSharedAndNeverDowngrades(t *testing.T) {
	pr := oneBloopProfile()
	if !pr.discover(false, "central", discoveryHeard) || pr.discover(false, "central", discoveryHeard) {
		t.Fatal("hearing of a region records it once")
	}
	if !pr.discover(false, "central", discoveryVisited) || pr.discover(false, "central", discoveryHeard) || pr.Story.Regions["central"] != discoveryVisited {
		t.Fatal("a visit upgrades a rumour and is never downgraded")
	}
	pr.discover(true, "central-mines", discoveryHeard)
	copy := cloneProfile(pr)
	copy.Story.Regions["mines"] = discoveryVisited
	if _, leaked := pr.Story.Regions["mines"]; leaked || copy.Story.Routes["central-mines"] != discoveryHeard {
		t.Fatal("profile clones must not share discovery maps")
	}
}

func TestBagAcceptsPartialStacksWithinCapacity(t *testing.T) {
	ore := StoryItem{ID: "ore", Stack: 20}
	geode := StoryItem{ID: "geode", Stack: 5}
	bag, n := addToBag(nil, ore, 45, 2)
	if n != 40 || len(bag) != 2 {
		t.Fatalf("expected two full stacks, accepted %d into %v", n, bag)
	}
	if _, n = addToBag(bag, geode, 1, 2); n != 0 {
		t.Fatal("full bag accepted a new item")
	}
	bag, _ = removeFromBag(bag, "ore", 3)
	if bag, n = addToBag(bag, ore, 10, 2); n != 3 || bagQuantity(bag, "ore") != 40 {
		t.Fatalf("partial stack should accept exactly 3, accepted %d", n)
	}
	bag, removed := removeFromBag(bag, "ore", 100)
	if removed != 40 || len(bag) != 0 {
		t.Fatal("remove must stop at the carried quantity")
	}
}

func TestPruneKeepsLivingQueuedAndRecentHistory(t *testing.T) {
	pr := ProfileRecord{ActiveBloop: "live"}
	for i := 0; i < 20; i++ {
		pr.Bloops = append(pr.Bloops, BloopRecord{ID: fmt.Sprint("dead-", i), Status: bloopDead})
	}
	pr.Bloops = append(pr.Bloops, BloopRecord{ID: "live", Status: bloopAlive}, BloopRecord{ID: "queued", Status: bloopQueued})
	pr.prune()
	if len(pr.Bloops) != keepEndedBloops+2 || pr.bloop("live") == nil || pr.bloop("queued") == nil || pr.bloop("dead-19") == nil || pr.bloop("dead-0") != nil {
		t.Fatalf("prune kept the wrong bodies: %d", len(pr.Bloops))
	}
}
