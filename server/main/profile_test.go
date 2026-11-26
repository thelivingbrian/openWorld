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
	// Another living body: continue there; no reprint; recovery is not shared.
	pr := oneBloopProfile()
	pr.Bloops = append(pr.Bloops, BloopRecord{ID: "hotel", Status: bloopAlive, Credits: 7, Health: 60, Location: WorldLocation{Stage: "hotel", Y: 1, X: 1}})
	out, ok := pr.resolveDeath("a", testNow, testFallback, 20, sequentialIDs())
	if !ok || out.Kind != continueLiving || pr.ActiveBloop != "hotel" || out.Continuation.Credits != 7 || pr.Reprints != 0 {
		t.Fatalf("living continuation: %+v", out)
	}
	if dead := pr.bloop("a"); dead.Status != bloopDead || dead.Credits != 0 || dead.Bag != nil || dead.ForfeitedCredits != 20 {
		t.Fatalf("dead body kept assets: %+v", dead)
	}

	// A queued arrival is promoted (oldest first) before any reprint.
	pr = oneBloopProfile()
	pr.Bloops = append(pr.Bloops,
		BloopRecord{ID: "late", Status: bloopQueued, Created: testNow.Add(time.Minute)},
		BloopRecord{ID: "early", Status: bloopQueued, Created: testNow, Credits: 55, Health: 140})
	out, _ = pr.resolveDeath("a", testNow, testFallback, 20, sequentialIDs())
	if out.Kind != continueQueued || pr.ActiveBloop != "early" || pr.bloop("early").Status != bloopAlive || pr.bloop("late").Status != bloopQueued || pr.Reprints != 0 {
		t.Fatalf("queued continuation: %+v", out)
	}

	// Nothing living or queued: exactly one reprint at the fallback with recovery.
	pr = oneBloopProfile()
	pr.Story.Acquired = map[string]time.Time{"mine-badge": testNow}
	out, _ = pr.resolveDeath("a", testNow, testFallback, 20, sequentialIDs())
	reprint := pr.active()
	if out.Kind != continueReprint || pr.Reprints != 1 || reprint.Location != testFallback || reprint.Credits != 20 || reprint.Health != reprintHealth || reprint.RecoveredFrom != "a" {
		t.Fatalf("reprint: %+v", reprint)
	}
	if !reflect.DeepEqual(reprint.Keepsakes, []string{"mine-badge"}) || len(reprint.Bag) != 0 {
		t.Fatal("reprint must keep protected progress and nothing else")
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
	if alive != 1 || pr.Reprints != 1 {
		t.Fatalf("expected one living reprint, got %d living, %d reprints", alive, pr.Reprints)
	}
	// A non-active living body cannot be resolved as "the" death either.
	pr.Bloops = append(pr.Bloops, BloopRecord{ID: "side", Status: bloopAlive})
	if _, ok := pr.resolveDeath("side", testNow, testFallback, 0, ids); ok {
		t.Fatal("inactive body death resolved as active")
	}
}

func TestRecoverActiveOnLoadUsesSamePrecedenceOnce(t *testing.T) {
	pr := ProfileRecord{ActiveBloop: "gone", Bloops: []BloopRecord{{ID: "gone", Status: bloopDead}, {ID: "arrival", Status: bloopQueued}}}
	if kind, changed := pr.recoverActive(testNow, testFallback, sequentialIDs()); !changed || kind != continueQueued || pr.ActiveBloop != "arrival" {
		t.Fatalf("queued recovery: %s %v", kind, changed)
	}
	if _, changed := pr.recoverActive(testNow, testFallback, sequentialIDs()); changed {
		t.Fatal("recovery of a healthy profile changed it")
	}
	pr = ProfileRecord{ActiveBloop: "gone", Bloops: []BloopRecord{{ID: "gone", Status: bloopDead}}}
	pr.recoverActive(testNow, testFallback, sequentialIDs())
	pr.recoverActive(testNow, testFallback, sequentialIDs())
	if pr.Reprints != 1 || pr.active().Location != testFallback || pr.active().Credits != 0 {
		t.Fatalf("load recovery must reprint once without credits: %+v", pr)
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
	pr.Bloops[0].Keepsakes = []string{"mine-badge"}
	ids := sequentialIDs()
	hotel := WorldLocation{Stage: "hotel", Y: 2, X: 2}
	arrival, err := pr.beginJourney("j1", "a", hotel, true, testNow, ids)
	if err != nil || arrival.Status != bloopQueued || arrival.Credits != 40 || bagQuantity(arrival.Bag, "ore") != 4 || arrival.Keepsakes[0] != "mine-badge" || arrival.Divergence != "j1" {
		t.Fatalf("arrival did not receive the assets: %+v", arrival)
	}
	source := pr.bloop("a")
	if source.Status != bloopRetained || source.Credits != 0 || len(source.Bag) != 0 || len(source.Keepsakes) != 0 {
		t.Fatalf("retained source kept copied assets: %+v", source)
	}
	if again, _ := pr.beginJourney("j1", "a", hotel, true, testNow, ids); again.ID != arrival.ID || len(pr.Bloops) != 2 {
		t.Fatal("replayed journey created another arrival")
	}
	if pr.ActiveBloop != "a" {
		t.Fatal("the retained original remains the controlled body")
	}
	if _, counted := pr.completeArrival("j1", testNow); !counted || pr.Teleports != 1 {
		t.Fatal("completed journey not counted")
	}
	if _, counted := pr.completeArrival("j1", testNow); counted || pr.Teleports != 1 {
		t.Fatal("journey counted twice")
	}
	// Ordinary travel: the source is consumed and control follows the arrival.
	pr = oneBloopProfile()
	pr.beginJourney("j2", "a", hotel, false, testNow, ids)
	pr.completeArrival("j2", testNow)
	if pr.bloop("a").Status != bloopInactive || pr.active().Location != hotel || pr.active().Credits != 40 || pr.Teleports != 1 {
		t.Fatalf("ordinary journey: %+v", pr)
	}
	if _, err := pr.beginJourney("j3", "a", hotel, false, testNow, ids); err == nil {
		t.Fatal("an inactive body cannot travel")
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
