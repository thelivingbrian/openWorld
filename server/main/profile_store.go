package main

import (
	"context"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Durable update boundary for player state.
//
// The live *Player is authoritative while connected. Every change that moves
// value (death, pickup, drop, sale, respawn purchase, reward claim, journey)
// mutates the in-memory profile under Player.profileMu and then saves one
// snapshot of the whole profile. Snapshots carry a revision that increases per
// session, and the store writes them as a single-document update guarded by
// `revision < snapshot.revision`. MongoDB applies single-document updates
// atomically even without a replica set, so a crash leaves either the previous
// or the next complete state: never assets in two places, never half a sale.
//
// Writes for one user are coalesced and serialized (the newest snapshot wins);
// Load flushes pending writes first, so a reconnect reads what the previous
// session last committed. World pickups are in memory only: a crash after
// collection but before the write loses the item rather than duplicating it.
type ProfileStore interface {
	Load(username string) (PlayerRecord, bool)
	Save(snapshot ProfileSnapshot)
	Flush(username string)
}

type ProfileSnapshot struct {
	Username string
	Revision int64
	Location WorldLocation
	Health   int64
	Money    int64
	Stats    PlayerStatsRecord
	Profile  ProfileRecord
	Logout   *time.Time
}

func (s ProfileSnapshot) fields() bson.M {
	fields := bson.M{
		"stagename":      s.Location.Stage,
		"y":              s.Location.Y,
		"x":              s.Location.X,
		"health":         s.Health,
		"money":          s.Money,
		"stats":          s.Stats,
		"profile":        s.Profile,
		"profileVersion": profileSchemaVersion,
		"revision":       s.Revision,
	}
	if s.Logout != nil {
		fields["lastLogout"] = *s.Logout
	}
	return fields
}

func (s ProfileSnapshot) applyTo(record *PlayerRecord) {
	record.StageName, record.Y, record.X = s.Location.Stage, s.Location.Y, s.Location.X
	record.Health, record.Money, record.Stats = s.Health, s.Money, s.Stats
	profile := cloneProfile(s.Profile)
	record.Profile, record.ProfileVersion, record.Revision = &profile, profileSchemaVersion, s.Revision
	if s.Logout != nil {
		record.LastLogout = *s.Logout
	}
}

////////////////////////////////////////////////////////////
// MongoDB

type mongoProfileStore struct {
	players *mongo.Collection
	worldID string
	mu      sync.Mutex
	pending map[string]ProfileSnapshot
	drains  map[string]chan struct{}
}

func newMongoProfileStore(players *mongo.Collection, worldID string) *mongoProfileStore {
	return &mongoProfileStore{players: players, worldID: worldID, pending: map[string]ProfileSnapshot{}, drains: map[string]chan struct{}{}}
}

func (s *mongoProfileStore) Save(snapshot ProfileSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.pending[snapshot.Username]; !ok || current.Revision < snapshot.Revision {
		s.pending[snapshot.Username] = snapshot
	}
	if _, running := s.drains[snapshot.Username]; !running {
		done := make(chan struct{})
		s.drains[snapshot.Username] = done
		go s.drain(snapshot.Username, done)
	}
}

func (s *mongoProfileStore) drain(username string, done chan struct{}) {
	for {
		s.mu.Lock()
		snapshot, ok := s.pending[username]
		if !ok {
			delete(s.drains, username)
			close(done)
			s.mu.Unlock()
			return
		}
		delete(s.pending, username)
		s.mu.Unlock()
		s.write(snapshot)
	}
}

func (s *mongoProfileStore) write(snapshot ProfileSnapshot) {
	filter := bson.M{"$and": bson.A{
		worldPlayerFilter(s.worldID, snapshot.Username),
		bson.M{"$or": bson.A{bson.M{"revision": bson.M{"$lt": snapshot.Revision}}, bson.M{"revision": bson.M{"$exists": false}}}},
	}}
	update := bson.M{"$set": snapshot.fields()}
	for attempt, backoff := 0, 100*time.Millisecond; attempt < 3; attempt, backoff = attempt+1, backoff*4 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		result, err := s.players.UpdateOne(ctx, filter, update)
		cancel()
		if err == nil {
			if result.MatchedCount == 0 {
				logger.Warn().Str("player", snapshot.Username).Int64("revision", snapshot.Revision).Msg("Stale profile snapshot rejected")
			}
			return
		}
		logger.Warn().Err(err).Str("player", snapshot.Username).Msg("Profile write failed; retrying")
		time.Sleep(backoff)
	}
	logger.Error().Str("player", snapshot.Username).Int64("revision", snapshot.Revision).Msg("Profile write abandoned")
}

func (s *mongoProfileStore) Flush(username string) {
	s.mu.Lock()
	done := s.drains[username]
	s.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		logger.Error().Str("player", username).Msg("Profile flush timed out")
	}
}

func (s *mongoProfileStore) Load(username string) (PlayerRecord, bool) {
	s.Flush(username)
	var record PlayerRecord
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.players.FindOne(ctx, worldPlayerFilter(s.worldID, username)).Decode(&record); err != nil {
		if err != mongo.ErrNoDocuments {
			logger.Error().Err(err).Str("player", username).Msg("Profile load failed")
		}
		return PlayerRecord{}, false
	}
	return record, true
}

// Insert creates the record only if this world has none for the username.
func (s *mongoProfileStore) Insert(record PlayerRecord) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record.WorldID = s.worldID
	result, err := s.players.UpdateOne(ctx, worldPlayerFilter(s.worldID, record.Username), bson.M{"$setOnInsert": record}, options.Update().SetUpsert(true))
	return err == nil && result.UpsertedCount == 1
}

// migrateWorldProfiles converts every unmigrated record in a world. Each
// conversion is conditional on the record still being unmigrated and body IDs
// are deterministic, so concurrent or repeated runs are harmless.
func migrateWorldProfiles(players *mongo.Collection, worldID string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	filter := bson.M{"profileVersion": bson.M{"$exists": false}}
	if worldID == legacyWorldID {
		filter["$or"] = bson.A{bson.M{"worldId": legacyWorldID}, bson.M{"worldId": bson.M{"$exists": false}}}
	} else {
		filter["worldId"] = worldID
	}
	cursor, err := players.Find(ctx, filter)
	if err != nil {
		return 0, err
	}
	defer cursor.Close(ctx)
	migrated := 0
	for cursor.Next(ctx) {
		var row struct {
			ID           any `bson:"_id"`
			PlayerRecord `bson:",inline"`
		}
		if err := cursor.Decode(&row); err != nil {
			return migrated, err
		}
		record, changed := migrateRecord(row.PlayerRecord, worldID, time.Now().UTC())
		if !changed {
			continue
		}
		result, err := players.UpdateOne(ctx,
			bson.M{"_id": row.ID, "profileVersion": bson.M{"$exists": false}},
			bson.M{"$set": bson.M{"profile": record.Profile, "profileVersion": record.ProfileVersion}})
		if err != nil {
			return migrated, err
		}
		migrated += int(result.ModifiedCount)
	}
	return migrated, cursor.Err()
}

// Admin edits to an offline profile update the active bloop alongside the
// legacy mirror fields so the change survives the next load.
func (db *DB) adminUpdateProfileRecord(worldID, username, activeBloop string, updates bson.M) error {
	set := bson.M{}
	for k, v := range updates {
		set[k] = v
	}
	opts := options.Update()
	if activeBloop != "" {
		for field, source := range map[string]string{"credits": "money", "health": "health"} {
			if v, ok := updates[source]; ok {
				set["profile.bloops.$[active]."+field] = v
			}
		}
		if stage, ok := updates["stagename"]; ok {
			set["profile.bloops.$[active].location"] = bson.M{"stage": stage, "y": updates["y"], "x": updates["x"]}
		}
		opts.SetArrayFilters(options.ArrayFilters{Filters: []any{bson.M{"active.id": activeBloop}}})
	}
	_, err := db.playerRecords.UpdateOne(context.TODO(), worldPlayerFilter(worldID, username), bson.M{"$set": set}, opts)
	return err
}

////////////////////////////////////////////////////////////
// Memory (local preview and tests)

type memoryProfileStore struct {
	mu      sync.Mutex
	records map[string]PlayerRecord
}

func newMemoryProfileStore() *memoryProfileStore {
	return &memoryProfileStore{records: map[string]PlayerRecord{}}
}

func (s *memoryProfileStore) Save(snapshot ProfileSnapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[snapshot.Username]
	if !ok || record.Revision >= snapshot.Revision {
		return
	}
	snapshot.applyTo(&record)
	s.records[snapshot.Username] = record
}

func (s *memoryProfileStore) Flush(string) {}

func (s *memoryProfileStore) Load(username string) (PlayerRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[username]
	if ok && record.Profile != nil {
		profile := cloneProfile(*record.Profile)
		record.Profile = &profile
	}
	return record, ok
}

func (s *memoryProfileStore) Insert(record PlayerRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.records[record.Username]; exists {
		return false
	}
	s.records[record.Username] = record
	return true
}
