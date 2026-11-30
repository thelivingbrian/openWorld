package main

import (
	"time"

	"github.com/google/uuid"
)

// Player-side profile operations. Lock order: player.tileLock →
// tile.CharacterMutex → tile.itemMutex → player.profileMu. Code holding
// profileMu never takes another lock or sends on a channel.

func newBloopID() string {
	return "b-" + uuid.NewString()
}

func locationOf(tile *Tile) WorldLocation {
	if tile == nil || tile.stage == nil {
		return WorldLocation{}
	}
	return WorldLocation{Stage: tile.stage.name, Y: tile.y, X: tile.x}
}

// prepareRecord migrates a single-bloop record and repairs an uncontrollable
// active body before the record becomes a live player.
func (world *World) prepareRecord(record PlayerRecord) PlayerRecord {
	now := time.Now().UTC()
	record, _ = migrateRecord(record, world.worldID(), now)
	fallback, _ := world.fallbackFor(record.Team, record.Profile.Fallback)
	record.Profile.recoverActive(now, fallback, world.startingCredits(), newBloopID)
	return record
}

// startingCredits is what a fresh print carries: a story world's authored
// grant. Nothing a dead body carried is inherited.
func (world *World) startingCredits() int64 {
	if story := storyOf(world); story != nil {
		return story.StartingCredits
	}
	return 0
}

func (world *World) worldID() string {
	if world.config == nil {
		return ""
	}
	return world.config.worldID
}

// fallbackFor resolves the reprint destination: the chosen service when it
// still exists, the team's starting service, then the world's team spawn or
// entry, then the legacy infirmary.
func (world *World) fallbackFor(team, serviceID string) (WorldLocation, string) {
	if story := storyOf(world); story != nil {
		if service, ok := story.service(serviceID); ok && world.validLocation(service.Location) {
			return service.Location, service.Label
		}
		if service, ok := story.teamService(team); ok && world.validLocation(service.Location) {
			return service.Location, service.Label
		}
	}
	if world.config != nil && world.config.manifest.Entry.Stage != "" {
		for _, t := range world.config.manifest.Teams {
			if t.ID == team {
				return t.Spawn, ""
			}
		}
		return world.config.manifest.Entry, ""
	}
	return legacyInfirmary(team), ""
}

func (world *World) validLocation(location WorldLocation) bool {
	area, ok := world.areaFromName(location.Stage)
	return ok && location.Y >= 0 && location.Y < len(area.Tiles) && location.X >= 0 && location.X < len(area.Tiles[location.Y]) && area.Tiles[location.Y][location.X].Walkable
}

// ensureProfileLocked gives players constructed without a record (fixtures,
// bots) the same single-body profile a migrated record would have.
func (p *Player) ensureProfileLocked(here WorldLocation) {
	if p.profile.active() != nil {
		return
	}
	id := migratedBloopID(p.world.worldID(), p.username)
	p.profile.Bloops = append(p.profile.Bloops, BloopRecord{ID: id, Status: bloopAlive, Created: time.Now().UTC(), Location: here, Health: p.health.Load(), Credits: p.money.Load()})
	p.profile.ActiveBloop, p.placedBody = id, id
}

func (p *Player) loadProfile(record PlayerRecord) {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.profile = cloneProfile(*record.Profile)
	p.revision = record.Revision
	active := p.profile.active()
	if active.Health <= 0 {
		active.Health = reprintHealth
	}
	p.health.Store(active.Health)
	p.money.Store(active.Credits)
}

func (p *Player) activeLocation() WorldLocation {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	if active := p.profile.active(); active != nil {
		return active.Location
	}
	return WorldLocation{}
}

// markPlaced records which body the player's current tile belongs to, so a
// snapshot never writes one body's position into another.
func (p *Player) markPlaced() {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.placedBody = p.profile.ActiveBloop
}

func (p *Player) snapshot(tile *Tile) ProfileSnapshot {
	here := locationOf(tile)
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.ensureProfileLocked(here)
	active := p.profile.active()
	if tile != nil && p.placedBody == active.ID {
		active.Location = here
	}
	active.Health, active.Credits = p.health.Load(), p.money.Load()
	p.revision++
	return ProfileSnapshot{
		Username: p.username, Revision: p.revision, Location: active.Location,
		Health: active.Health, Money: active.Credits,
		Stats: statsRecordFromPlayerStats(&p.PlayerStats), Profile: cloneProfile(p.profile),
	}
}

func (p *Player) persist(tile *Tile) {
	if p.world == nil || p.world.profiles == nil {
		return
	}
	p.world.profiles.Save(p.snapshot(tile))
}

func (p *Player) persistLogout(tile *Tile) {
	if p.world == nil || p.world.profiles == nil {
		return
	}
	snapshot := p.snapshot(tile)
	now := time.Now()
	snapshot.Logout = &now
	p.world.profiles.Save(snapshot)
}

type deathResult struct {
	DeathOutcome
	dropCredits int
	dropped     []ItemStack
	label       string
}

// resolveDeath commits the death of the active body and its continuation in
// one profile change. In story worlds the body loses everything: ordinary
// items and a share of credits above the starting grant drop where it died,
// quest items vanish, and a reprint starts over with the grant. The grant is
// never dropped, so dying cannot mint credits. Legacy worlds keep their rule:
// keep half, drop half (at least 10).
func (p *Player) resolveDeath(now time.Time, here WorldLocation) deathResult {
	story := storyOf(p.world)
	team := p.getTeamNameSync()
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.ensureProfileLocked(here)
	fallback, label := p.world.fallbackFor(team, p.profile.Fallback)
	active := p.profile.active()
	if !living(active.Status) {
		kind, _ := p.profile.recoverActive(now, fallback, p.world.startingCredits(), newBloopID)
		cont := *p.profile.active()
		p.money.Store(cont.Credits)
		p.health.Store(cont.Health)
		return deathResult{DeathOutcome: DeathOutcome{Kind: kind, Continuation: cont}, label: label}
	}
	if here.Stage != "" && p.placedBody == active.ID {
		active.Location = here
	}
	credits := p.money.Load()
	var drop, reprintCredits int64
	if story != nil {
		reprintCredits = story.StartingCredits
		drop = max64(credits-reprintCredits, 0) * int64(story.dropPercent()) / 100
	} else {
		reprintCredits = credits / 2
		drop = max64(reprintCredits, 10)
	}
	dropped := active.Bag
	outcome, _ := p.profile.resolveDeath(active.ID, now, fallback, reprintCredits, newBloopID)
	p.money.Store(outcome.Continuation.Credits)
	p.health.Store(outcome.Continuation.Health)
	return deathResult{DeathOutcome: outcome, dropCredits: int(drop), dropped: dropped, label: label}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (p *Player) placementFor(location WorldLocation) (*Stage, int, int) {
	if stage := p.fetchStageSync(location.Stage); validCoordinate(location.Y, location.X, stage) {
		return stage, location.Y, location.X
	}
	p.profileMu.Lock()
	service := p.profile.Fallback
	p.profileMu.Unlock()
	fallback, _ := p.world.fallbackFor(p.getTeamNameSync(), service)
	if stage := p.fetchStageSync(fallback.Stage); validCoordinate(fallback.Y, fallback.X, stage) {
		return stage, fallback.Y, fallback.X
	}
	stage := getStageByNameOrGetDefault(p, location.Stage)
	return stage, 2, 2
}

func (p *Player) recordTeleportReturn(teleport *Teleport) {
	if teleport == nil {
		return
	}
	now := time.Now().UTC()
	tile := p.getTileSync()
	here := locationOf(tile)
	p.profileMu.Lock()
	p.ensureProfileLocked(here)
	if teleport.countTeleport {
		p.profile.Teleports++
	}
	if teleport.countDeath {
		p.profile.Deaths++
		activeID := p.profile.ActiveBloop
		p.profile.DeathLog = append(p.profile.DeathLog, DeathEvent{At: now, Bloop: activeID, Location: here, Continuation: sourceConsumed})
		if extra := len(p.profile.DeathLog) - keepDeathEvents; extra > 0 {
			p.profile.DeathLog = p.profile.DeathLog[extra:]
		}
	}
	p.profileMu.Unlock()
	if teleport.countDeath {
		p.incrementDeathCount()
	}
	p.persist(tile)
}

func deathMessage(result deathResult) string {
	switch result.Kind {
	case continueQueued:
		return "You have died. Your arrival is completing…"
	case continueReprint:
		if result.label != "" {
			return "You have died. Reprinted at " + result.label + "."
		}
	}
	return "You have died."
}
