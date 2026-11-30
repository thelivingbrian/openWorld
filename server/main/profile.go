package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"time"
)

// A profile is the player's progress in one world. Bloops are the individual
// bodies it can continue through. The profile and every body live in the one
// player document, so each change commits atomically (see profile_store.go).
//
// Nothing here is shown to players: before the lineup unlock the profile is
// indistinguishable from a single bloop.

const (
	bloopAlive    = "alive"    // living, controllable
	bloopRetained = "retained" // living original held at a journey's source
	bloopQueued   = "queued"   // arrival not yet ready to participate
	bloopDead     = "dead"
	bloopInactive = "inactive" // consumed by ordinary travel; never controllable

	continueLiving  = "living"
	continueQueued  = "queued"
	continueReprint = "reprint"

	// Journey classes and what became of the source body.
	journeyOrdinary  = "ordinary" // cheap service: the source ends at capture
	journeyStandard  = "standard" // waiting room: the source waits until confirmation
	sourceConsumed   = "consumed"
	sourceRetained   = "retained"
	sourceReleased   = "released"
	discoveryHeard   = "heard"
	discoveryVisited = "visited"

	profileSchemaVersion = 1
	keepEndedBloops      = 6
	keepJourneys         = 32
	keepDeathEvents      = 32
	reprintHealth        = 150
)

type ProfileRecord struct {
	ActiveBloop string               `bson:"activeBloop"`
	Bloops      []BloopRecord        `bson:"bloops"`
	Fallback    string               `bson:"fallback,omitempty"` // chosen reprint service
	Story       StoryProgress        `bson:"story"`
	Claims      map[string]time.Time `bson:"claims,omitempty"` // unique rewards, once per profile
	Journeys    []JourneyRecord      `bson:"journeys,omitempty"`
	Teleports   int64                `bson:"teleports,omitempty"` // completed journeys
	Reprints    int64                `bson:"reprints,omitempty"`
	Deaths      int64                `bson:"deaths,omitempty"` // explicit death events, never travel or source disposition
	DeathLog    []DeathEvent         `bson:"deathLog,omitempty"`
}

type DeathEvent struct {
	At           time.Time     `bson:"at"`
	Bloop        string        `bson:"bloop"`
	Location     WorldLocation `bson:"location"`
	Continuation string        `bson:"continuation"`
}

type BloopRecord struct {
	ID               string        `bson:"id"`
	Status           string        `bson:"status"`
	Origin           string        `bson:"origin,omitempty"`     // body this one was printed or copied from
	Divergence       string        `bson:"divergence,omitempty"` // divergence event that split it from Origin
	Journey          string        `bson:"journey,omitempty"`    // journey that created this arrival
	RecoveredFrom    string        `bson:"recoveredFrom,omitempty"`
	Created          time.Time     `bson:"created"`
	Ended            *time.Time    `bson:"ended,omitempty"`
	Location         WorldLocation `bson:"location"`
	Health           int64         `bson:"health"`
	Credits          int64         `bson:"credits"`
	ForfeitedCredits int64         `bson:"forfeitedCredits,omitempty"` // Milestone One records only
	Bag              []ItemStack   `bson:"bag,omitempty"`
	Keepsakes        []string      `bson:"keepsakes,omitempty"` // protected quest items held by this body
}

type ItemStack struct {
	Item     string `bson:"item" json:"item"`
	Quantity int    `bson:"quantity" json:"quantity"`
}

type StoryProgress struct {
	Checkpoints    map[string]time.Time `bson:"checkpoints,omitempty"`
	Acquired       map[string]time.Time `bson:"acquired,omitempty"` // first acquisition of each quest item; possession is per body
	LineupUnlocked bool                 `bson:"lineupUnlocked,omitempty"`
	Regions        map[string]string    `bson:"regions,omitempty"` // shared discovery: heard | visited
	Routes         map[string]string    `bson:"routes,omitempty"`  // heard | visited (travelled)
}

// A journey is one teleport: capture, a queued arrival, completion and the
// source's disposition. It counts once, on completion.
type JourneyRecord struct {
	ID          string     `bson:"id"`
	Route       string     `bson:"route,omitempty"`
	Class       string     `bson:"class,omitempty"`
	Ticket      string     `bson:"ticket,omitempty"`
	Source      string     `bson:"source"`
	Destination string     `bson:"destination"`
	Retained    bool       `bson:"retained,omitempty"`
	Disposition string     `bson:"disposition,omitempty"`
	Steps       []string   `bson:"steps,omitempty"` // waiting-room procedure completed so far
	Created     time.Time  `bson:"created"`
	Completed   *time.Time `bson:"completed,omitempty"`
	Disposed    *time.Time `bson:"disposed,omitempty"`
}

func living(status string) bool {
	return status == bloopAlive || status == bloopRetained
}

func (pr *ProfileRecord) bloop(id string) *BloopRecord {
	for i := range pr.Bloops {
		if pr.Bloops[i].ID == id {
			return &pr.Bloops[i]
		}
	}
	return nil
}

func (pr *ProfileRecord) active() *BloopRecord {
	if pr == nil || pr.ActiveBloop == "" {
		return nil
	}
	return pr.bloop(pr.ActiveBloop)
}

// Selection only ever considers this profile's own living bodies.
func (pr *ProfileRecord) selectActive(id string) error {
	b := pr.bloop(id)
	if b == nil {
		return errors.New("unknown bloop")
	}
	if !living(b.Status) {
		return errors.New("bloop cannot be controlled")
	}
	pr.ActiveBloop = id
	return nil
}

// continuation applies recovery precedence: another living body, otherwise
// the oldest queued arrival. It never returns an ended body.
func (pr *ProfileRecord) continuation(excluding string) (*BloopRecord, string) {
	for i := range pr.Bloops {
		if b := &pr.Bloops[i]; b.ID != excluding && living(b.Status) {
			return b, continueLiving
		}
	}
	var queued *BloopRecord
	for i := range pr.Bloops {
		if b := &pr.Bloops[i]; b.Status == bloopQueued && (queued == nil || b.Created.Before(queued.Created)) {
			queued = b
		}
	}
	if queued != nil {
		return queued, continueQueued
	}
	return nil, continueReprint
}

type DeathOutcome struct {
	Kind         string
	Continuation BloopRecord
	Dead         string
}

// resolveDeath ends the active body and selects exactly one continuation. It
// is a no-op for a body that is no longer the living active body, so a
// repeated or racing death can never reprint or count twice. Everything the
// body carried, quest items included, is gone from it; a reprint starts over
// with reprintCredits.
func (pr *ProfileRecord) resolveDeath(deadID string, now time.Time, fallback WorldLocation, reprintCredits int64, newID func() string) (DeathOutcome, bool) {
	dead := pr.bloop(deadID)
	if dead == nil || !living(dead.Status) || pr.ActiveBloop != deadID {
		return DeathOutcome{}, false
	}
	dead.Status, dead.Ended = bloopDead, &now
	dead.Credits, dead.Bag, dead.Keepsakes = 0, nil, nil
	where := dead.Location
	cont, kind := pr.proceed(deadID, now, fallback, reprintCredits, newID)
	pr.Deaths++
	pr.DeathLog = append(pr.DeathLog, DeathEvent{At: now, Bloop: deadID, Location: where, Continuation: kind})
	if extra := len(pr.DeathLog) - keepDeathEvents; extra > 0 {
		pr.DeathLog = slices.Delete(pr.DeathLog, 0, extra)
	}
	out := DeathOutcome{Kind: kind, Continuation: *cont, Dead: deadID}
	pr.prune()
	return out, true
}

// recoverActive repairs a profile whose active body cannot be controlled
// (for example an interrupted session) using the same precedence as death.
func (pr *ProfileRecord) recoverActive(now time.Time, fallback WorldLocation, reprintCredits int64, newID func() string) (string, bool) {
	if b := pr.active(); b != nil && living(b.Status) {
		return "", false
	}
	_, kind := pr.proceed(pr.ActiveBloop, now, fallback, reprintCredits, newID)
	pr.prune()
	return kind, true
}

// proceed makes the continuation active. A promoted queued arrival completes
// its journey, so it counts exactly once however it became playable.
func (pr *ProfileRecord) proceed(previous string, now time.Time, fallback WorldLocation, reprintCredits int64, newID func() string) (*BloopRecord, string) {
	cont, kind := pr.continuation(previous)
	switch kind {
	case continueQueued:
		cont.Status = bloopAlive
		if cont.Journey != "" {
			pr.markCompleted(cont.Journey, now)
		}
	case continueReprint:
		cont = pr.reprint(previous, now, fallback, reprintCredits, newID)
	}
	pr.ActiveBloop = cont.ID
	return pr.bloop(cont.ID), kind
}

func (pr *ProfileRecord) reprint(origin string, now time.Time, fallback WorldLocation, credits int64, newID func() string) *BloopRecord {
	pr.Bloops = append(pr.Bloops, BloopRecord{
		ID: newID(), Status: bloopAlive, Origin: origin, RecoveredFrom: origin, Created: now,
		Location: fallback, Health: reprintHealth, Credits: credits,
	})
	pr.Reprints++
	return &pr.Bloops[len(pr.Bloops)-1]
}

// prune bounds document growth: living, queued and active bodies are kept,
// along with the most recent ended bodies.
func (pr *ProfileRecord) prune() {
	ended := 0
	for i := len(pr.Bloops) - 1; i >= 0; i-- {
		b := pr.Bloops[i]
		if b.Status != bloopDead && b.Status != bloopInactive || b.ID == pr.ActiveBloop {
			continue
		}
		if ended++; ended > keepEndedBloops {
			pr.Bloops = slices.Delete(pr.Bloops, i, i+1)
		}
	}
}

// beginJourney moves the source's assets to a queued destination exactly once.
// A standard (waiting-room) journey retains the source alive and destitute
// until confirmation; an ordinary journey consumes the source at capture.
// Repeating a journey ID returns the original destination unchanged.
func (pr *ProfileRecord) beginJourney(journeyID, sourceID string, destination WorldLocation, class string, now time.Time, newID func() string) (*BloopRecord, error) {
	for _, j := range pr.Journeys {
		if j.ID == journeyID {
			return pr.bloop(j.Destination), nil
		}
	}
	source := pr.bloop(sourceID)
	if source == nil || !living(source.Status) {
		return nil, errors.New("journey source must be a living bloop")
	}
	if pr.pendingJourney(sourceID) != nil {
		return nil, errors.New("journey already in progress")
	}
	arrival := BloopRecord{
		ID: newID(), Status: bloopQueued, Origin: source.ID, Journey: journeyID, Created: now,
		Location: destination, Health: source.Health, Credits: source.Credits,
		Bag: source.Bag, Keepsakes: source.Keepsakes,
	}
	source.Credits, source.Bag, source.Keepsakes = 0, nil, nil
	record := JourneyRecord{ID: journeyID, Class: class, Source: sourceID, Created: now}
	if class == journeyStandard {
		source.Status = bloopRetained
		record.Retained, record.Disposition = true, sourceRetained
	} else {
		source.Status, source.Ended = bloopInactive, &now
		record.Disposition, record.Disposed = sourceConsumed, &now
	}
	pr.Bloops = append(pr.Bloops, arrival)
	record.Destination = arrival.ID
	pr.Journeys = append(pr.Journeys, record)
	if extra := len(pr.Journeys) - keepJourneys; extra > 0 {
		pr.Journeys = slices.Delete(pr.Journeys, 0, extra)
	}
	return &pr.Bloops[len(pr.Bloops)-1], nil
}

func (pr *ProfileRecord) journey(id string) *JourneyRecord {
	for i := range pr.Journeys {
		if pr.Journeys[i].ID == id {
			return &pr.Journeys[i]
		}
	}
	return nil
}

// pendingJourney is the unconfirmed waiting-room journey held by a source.
func (pr *ProfileRecord) pendingJourney(sourceID string) *JourneyRecord {
	for i := range pr.Journeys {
		j := &pr.Journeys[i]
		if j.Source == sourceID && j.Completed == nil && j.Retained && j.Disposition == sourceRetained {
			if arrival := pr.bloop(j.Destination); arrival != nil && arrival.Status == bloopQueued {
				return j
			}
		}
	}
	return nil
}

// completeArrival makes a queued arrival playable and counts one teleport per
// journey, however often completion is replayed.
func (pr *ProfileRecord) completeArrival(journeyID string, now time.Time) (*BloopRecord, bool) {
	j := pr.journey(journeyID)
	if j == nil {
		return nil, false
	}
	arrival := pr.bloop(j.Destination)
	if arrival == nil || !pr.markCompleted(journeyID, now) {
		return arrival, false
	}
	if arrival.Status == bloopQueued {
		arrival.Status = bloopAlive
	}
	if source := pr.bloop(j.Source); pr.ActiveBloop == j.Source && (source == nil || !living(source.Status)) {
		pr.ActiveBloop = arrival.ID
	}
	return arrival, true
}

func (pr *ProfileRecord) markCompleted(journeyID string, now time.Time) bool {
	j := pr.journey(journeyID)
	if j == nil || j.Completed != nil {
		return false
	}
	j.Completed = &now
	pr.Teleports++
	return true
}

// confirmJourney ends a standard wait: the source is released (ends) and the
// arrival continues as the active body. Replays change nothing.
func (pr *ProfileRecord) confirmJourney(journeyID string, now time.Time) (*BloopRecord, bool) {
	j := pr.journey(journeyID)
	if j == nil || j.Completed != nil || j.Disposition != sourceRetained {
		return nil, false
	}
	if source := pr.bloop(j.Source); source != nil && source.Status == bloopRetained {
		source.Status, source.Ended = bloopInactive, &now
	}
	j.Disposition, j.Disposed = sourceReleased, &now
	arrival, counted := pr.completeArrival(journeyID, now)
	pr.prune()
	return arrival, counted
}

func (pr *ProfileRecord) claim(rewardID string, now time.Time) bool {
	if _, ok := pr.Claims[rewardID]; ok {
		return false
	}
	if pr.Claims == nil {
		pr.Claims = map[string]time.Time{}
	}
	pr.Claims[rewardID] = now
	return true
}

func (pr *ProfileRecord) checkpoint(name string, now time.Time) bool {
	if _, ok := pr.Story.Checkpoints[name]; ok {
		return false
	}
	if pr.Story.Checkpoints == nil {
		pr.Story.Checkpoints = map[string]time.Time{}
	}
	pr.Story.Checkpoints[name] = now
	return true
}

// acquire gives body b a protected item (one at most) and records the
// profile's first acquisition. It reports whether b received it.
func (pr *ProfileRecord) acquire(b *BloopRecord, item string, now time.Time) bool {
	if pr.Story.Acquired == nil {
		pr.Story.Acquired = map[string]time.Time{}
	}
	if _, ok := pr.Story.Acquired[item]; !ok {
		pr.Story.Acquired[item] = now
	}
	if slices.Contains(b.Keepsakes, item) {
		return false
	}
	b.Keepsakes = append(b.Keepsakes, item)
	return true
}

// holdsAll reports whether one body carries every listed quest item. Gates use
// possession, never the profile's acquisition history.
func (b *BloopRecord) holdsAll(items []string) bool {
	if b == nil || len(items) == 0 {
		return false
	}
	for _, item := range items {
		if !slices.Contains(b.Keepsakes, item) {
			return false
		}
	}
	return true
}

// discover raises a region or route to state (heard < visited). Discovery is
// shared by every body in the profile and never downgrades.
func (pr *ProfileRecord) discover(routes bool, id, state string) bool {
	known := &pr.Story.Regions
	if routes {
		known = &pr.Story.Routes
	}
	if current := (*known)[id]; current == state || current == discoveryVisited {
		return false
	}
	if *known == nil {
		*known = map[string]string{}
	}
	(*known)[id] = state
	return true
}

////////////////////////////////////////////////////////////
// Bag

func bagSlotsUsed(bag []ItemStack) int {
	return len(bag)
}

// addToBag accepts as much as capacity allows: existing partial stacks fill
// first, then free slots. The remainder is the caller's to leave in place.
func addToBag(bag []ItemStack, item StoryItem, quantity, slots int) ([]ItemStack, int) {
	accepted := 0
	for i := range bag {
		if quantity == 0 {
			break
		}
		if bag[i].Item == item.ID && bag[i].Quantity < item.Stack {
			n := min(item.Stack-bag[i].Quantity, quantity)
			bag[i].Quantity += n
			quantity -= n
			accepted += n
		}
	}
	for quantity > 0 && len(bag) < slots {
		n := min(item.Stack, quantity)
		bag = append(bag, ItemStack{Item: item.ID, Quantity: n})
		quantity -= n
		accepted += n
	}
	return bag, accepted
}

func bagQuantity(bag []ItemStack, item string) int {
	total := 0
	for _, stack := range bag {
		if stack.Item == item {
			total += stack.Quantity
		}
	}
	return total
}

// removeFromBag removes up to quantity, draining the smallest stacks first.
func removeFromBag(bag []ItemStack, item string, quantity int) ([]ItemStack, int) {
	removed := 0
	for i := len(bag) - 1; i >= 0 && removed < quantity; i-- {
		if bag[i].Item != item {
			continue
		}
		n := min(bag[i].Quantity, quantity-removed)
		bag[i].Quantity -= n
		removed += n
		if bag[i].Quantity == 0 {
			bag = slices.Delete(bag, i, i+1)
		}
	}
	return bag, removed
}

////////////////////////////////////////////////////////////
// Migration

// migratedBloopID is deterministic so migrating the same record twice, or in
// two places at once, produces identical bodies.
func migratedBloopID(worldID, username string) string {
	sum := sha256.Sum256([]byte(worldID + "\x00" + username))
	return "b-" + hex.EncodeToString(sum[:8])
}

// migrateRecord converts a single-bloop record into a profile with one living
// body. Possessions, credits, stats and accomplishments are preserved; a stale
// location is repaired by the normal join fallback. Migrated records are
// returned unchanged.
func migrateRecord(record PlayerRecord, worldID string, now time.Time) (PlayerRecord, bool) {
	if record.ProfileVersion >= profileSchemaVersion && record.Profile != nil && len(record.Profile.Bloops) > 0 {
		return record, false
	}
	health := record.Health
	if health <= 0 {
		health = reprintHealth
	}
	id := migratedBloopID(worldID, record.Username)
	created := now
	if record.GuestCreateTime != nil {
		created = *record.GuestCreateTime
	}
	record.Profile = &ProfileRecord{
		ActiveBloop: id,
		Bloops: []BloopRecord{{
			ID: id, Status: bloopAlive, Created: created,
			Location: WorldLocation{Stage: record.StageName, Y: record.Y, X: record.X},
			Health:   health, Credits: record.Money,
		}},
	}
	record.ProfileVersion = profileSchemaVersion
	return record, true
}

func cloneProfile(pr ProfileRecord) ProfileRecord {
	out := pr
	out.Bloops = make([]BloopRecord, len(pr.Bloops))
	for i, b := range pr.Bloops {
		b.Bag = slices.Clone(b.Bag)
		b.Keepsakes = slices.Clone(b.Keepsakes)
		out.Bloops[i] = b
	}
	out.Journeys = slices.Clone(pr.Journeys)
	for i := range out.Journeys {
		out.Journeys[i].Steps = slices.Clone(out.Journeys[i].Steps)
	}
	out.DeathLog = slices.Clone(pr.DeathLog)
	out.Claims = cloneTimes(pr.Claims)
	out.Story.Checkpoints = cloneTimes(pr.Story.Checkpoints)
	out.Story.Acquired = cloneTimes(pr.Story.Acquired)
	out.Story.Regions = maps.Clone(pr.Story.Regions)
	out.Story.Routes = maps.Clone(pr.Story.Routes)
	return out
}

func cloneTimes(m map[string]time.Time) map[string]time.Time {
	if m == nil {
		return nil
	}
	out := make(map[string]time.Time, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
