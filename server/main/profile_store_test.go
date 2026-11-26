package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func TestMemoryStoreAppliesOnlyNewerSnapshots(t *testing.T) {
	store := newMemoryProfileStore()
	record, _ := migrateRecord(PlayerRecord{Username: "ada", Money: 10, StageName: "s"}, "w", testNow)
	store.Insert(record)
	newer := ProfileSnapshot{Username: "ada", Revision: 5, Money: 50, Profile: *record.Profile}
	older := ProfileSnapshot{Username: "ada", Revision: 4, Money: 40, Profile: *record.Profile}
	store.Save(newer)
	store.Save(older)
	got, _ := store.Load("ada")
	if got.Money != 50 || got.Revision != 5 {
		t.Fatalf("stale snapshot applied: %+v", got)
	}
	// Loaded profiles are copies: editing one cannot alter the stored state.
	got.Profile.active().Credits = 999
	if again, _ := store.Load("ada"); again.Profile.active().Credits == 999 {
		t.Fatal("load returned shared profile memory")
	}
}

func testPlayerCollection(t *testing.T) *mongo.Collection {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI("mongodb://localhost:27017").SetServerSelectionTimeout(time.Second))
	if err == nil {
		err = client.Ping(ctx, nil)
	}
	if err != nil {
		t.Skip("MongoDB is not reachable on localhost:27017: " + err.Error())
	}
	collection := client.Database("bloop-TESTdb").Collection("profileStore-" + t.Name())
	collection.Drop(context.Background())
	t.Cleanup(func() { collection.Drop(context.Background()); client.Disconnect(context.Background()) })
	return collection
}

func TestMongoStoreSerializesWritesAndLoadSeesTheLastCommit(t *testing.T) {
	players := testPlayerCollection(t)
	store := newMongoProfileStore(players, "story")
	record, _ := migrateRecord(PlayerRecord{Username: "ada", WorldID: "story", StageName: "s", Money: 1}, "story", testNow)
	if _, err := players.InsertOne(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	// Many sessions-worth of snapshots race; the newest revision must win and
	// an older one arriving last must be rejected.
	var group sync.WaitGroup
	for revision := int64(1); revision <= 40; revision++ {
		group.Add(1)
		go func(revision int64) {
			defer group.Done()
			profile := cloneProfile(*record.Profile)
			profile.active().Credits = revision
			store.Save(ProfileSnapshot{Username: "ada", Revision: revision, Money: revision, Location: WorldLocation{Stage: "s"}, Profile: profile})
		}(revision)
	}
	group.Wait()
	got, ok := store.Load("ada")
	if !ok || got.Revision != 40 || got.Money != 40 || got.Profile.active().Credits != 40 {
		t.Fatalf("expected revision 40 after flush, got %d / %d", got.Revision, got.Money)
	}
	store.Save(ProfileSnapshot{Username: "ada", Revision: 3, Money: 3, Profile: *record.Profile})
	if got, _ = store.Load("ada"); got.Money != 40 {
		t.Fatal("an older snapshot overwrote a newer commit")
	}
	if _, ok := newMongoProfileStore(players, "another-world").Load("ada"); ok {
		t.Fatal("a profile leaked across worlds")
	}
}

func TestMongoMigrationIsRepeatableAndConditional(t *testing.T) {
	players := testPlayerCollection(t)
	for _, name := range []string{"a", "b", "c"} {
		players.InsertOne(context.Background(), PlayerRecord{Username: name, WorldID: "story", StageName: "willow-reach:0-0", Y: 5, X: 5, Money: 30, Health: 80})
	}
	players.InsertOne(context.Background(), PlayerRecord{Username: "other", WorldID: "elsewhere", Money: 1})
	first, err := migrateWorldProfiles(players, "story")
	if err != nil || first != 3 {
		t.Fatalf("migrated %d (%v), want 3", first, err)
	}
	second, err := migrateWorldProfiles(players, "story")
	if err != nil || second != 0 {
		t.Fatalf("second migration changed %d records", second)
	}
	store := newMongoProfileStore(players, "story")
	got, _ := store.Load("a")
	if got.Profile.active().Credits != 30 || got.Profile.ActiveBloop != migratedBloopID("story", "a") {
		t.Fatalf("migration lost credits or changed identity: %+v", got.Profile)
	}
	if other, _ := newMongoProfileStore(players, "elsewhere").Load("other"); other.Profile != nil {
		t.Fatal("migration touched another world")
	}
}

func TestAdminEditOfOfflineProfileUpdatesTheActiveBloop(t *testing.T) {
	players := testPlayerCollection(t)
	record, _ := migrateRecord(PlayerRecord{Username: "ada", WorldID: "story", StageName: "s", Money: 5, Health: 20}, "story", testNow)
	players.InsertOne(context.Background(), record)
	db := &DB{playerRecords: players}
	updates := bson.M{"money": int64(77), "health": int64(140), "stagename": "willow-refuge:0-1", "y": 7, "x": 6}
	if err := db.adminUpdateProfileRecord("story", "ada", record.Profile.ActiveBloop, updates); err != nil {
		t.Fatal(err)
	}
	world := &World{App: App{config: &Configuration{worldID: "story"}}}
	got, _ := newMongoProfileStore(players, "story").Load("ada")
	got = world.prepareRecord(got)
	active := got.Profile.active()
	if active.Credits != 77 || active.Health != 140 || active.Location != (WorldLocation{Stage: "willow-refuge:0-1", Y: 7, X: 6}) {
		t.Fatalf("admin edit ignored by the profile: %+v", active)
	}
}
