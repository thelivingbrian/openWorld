package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func zombloopFixture(t *testing.T) *World {
	t.Helper()
	manifest, files, err := loadLocalZombloopSeed()
	if err != nil {
		t.Fatal(err)
	}
	var compiled []Area
	if err := json.Unmarshal(files["areas.json"], &compiled); err != nil {
		t.Fatal(err)
	}
	world := &World{App: App{config: &Configuration{worldID: "zombloop-test", manifest: manifest}}, areas: compiled, worldStages: map[string]*Stage{}, leaderBoard: createLeaderBoard()}
	world.leaderBoard.mostDangerous.incoming = make(chan PlayerStreakRecord, 100)
	world.zombloop = createZombloop(world)
	if world.zombloop == nil {
		t.Fatal("seed did not enable Zombloop")
	}
	return world
}

func TestZombloopPublishesItsOwnArtAndBoards(t *testing.T) {
	root := seedRootFromEnvironment()
	seed, err := loadSeedCollection(root, "zombloop")
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(root, "zombloop", name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	release, err := compileWorldResources([]WorldResource{
		{Kind: "collection", Key: "source", Content: mustJSON(t, seed)},
		{Kind: "manifest", Key: "world", Content: read("manifest.json")},
		{Kind: "palette", Key: "colors", Content: read("colors.json")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := extractReleaseArchive(release.Artifact, directory); err != nil {
		t.Fatal(err)
	}
	manifest := loadWorldManifest(directory)
	if manifest.Zombloop == nil || manifest.Zombloop.LockWave != 10 || len(visibleLeaderboards("zombloop-test", manifest)) != 3 {
		t.Fatalf("release lost Zombloop mode or leaderboards: %+v", manifest)
	}
}

func TestZombloopFillsFourSeatsLocksAndRemembersEliminatedPlayers(t *testing.T) {
	world := zombloopFixture(t)
	m := world.zombloop
	add := func(id, preferred string) (*Player, *zombloopRun, string) {
		p := &Player{userID: id, zombloopPreferred: preferred}
		run, color, _ := m.admit(p, time.Now())
		p.zombloopRun = run
		return p, run, color
	}
	first, run, blue := add("first", "")
	_, same, pink := add("second", "sky-blue")
	_, third, orange := add("third", "orange")
	fourth, last, green := add("fourth", "")
	_, overflow, _ := add("fifth", "")
	if same != run || third != run || last != run || overflow == run || blue != "sky-blue" || pink != "fuchsia" || orange != "orange" || green != "green" {
		t.Fatal("did not fill four seats with unique colors before creating another party")
	}
	m.leave(first, true)
	if m.watchableRun(first.userID, run.number) != run || m.watchableRun("fifth", run.number) != nil {
		t.Fatal("spectator authorization did not follow elimination")
	}
	_, newRun, _ := add(first.userID, "")
	if newRun == run {
		t.Fatal("eliminated player rejoined a run with an open seat")
	}
	run.wave = m.rules.LockWave
	m.leave(fourth, false)
	_, locked, _ := add("sixth", "")
	if locked == run {
		t.Fatal("a new player entered a locked run")
	}
}

func TestZombloopBlastWaveProgressionAndElimination(t *testing.T) {
	world := zombloopFixture(t)
	m := world.zombloop
	makePlayer := func(name string) *Player {
		p := world.newPlayerFromRecord(PlayerRecord{Username: name, Team: "survivors", Health: 150}, name)
		p.updates = make(chan []byte, 4096)
		p.camera = newCamera(p.updates)
		p.zombloopRun, _, _ = m.admit(p, time.Now())
		spot := m.rules.Spawn
		placePlayerOnStageAt(p, p.zombloopRun.stage, spot.Y, spot.X)
		return p
	}
	p := makePlayer("first")
	ally := makePlayer("second")
	run := p.zombloopRun
	now := time.Now().Add(2 * zombloopIntermission)
	run.step(now)
	if run.wave != 1 || p.maxWave.Load() != 1 || len(run.zombies) != 6 {
		t.Fatalf("first wave=%d, player record=%d, zombies=%d", run.wave, p.maxWave.Load(), len(run.zombies))
	}
	origin := p.getTileSync()
	for _, npc := range run.zombies {
		npc.transferBetween(npc.getTileSync(), origin.stage.tiles[origin.y][origin.x+1])
	}
	p.zombloopPulse()
	if p.killstreak.Load() != 6 || ally.health.Load() != 150 {
		t.Fatalf("blast updated wrong targets: streak=%d ally health=%d", p.killstreak.Load(), ally.health.Load())
	}
	moveEast(p)
	if p.peakWealth.Load() == 0 {
		t.Fatal("player did not collect the zombies' money")
	}
	run.step(now.Add(zombloopTick))
	run.step(now.Add(2 * zombloopTick))
	run.step(now.Add(2*zombloopTick + zombloopIntermission))
	if run.wave != 2 || p.maxWave.Load() != 2 {
		t.Fatalf("clearing the wave did not advance the run: %d / %d", run.wave, p.maxWave.Load())
	}
	handleDeath(p)
	if p.getTileSync().stage.name != world.config.manifest.Entry.Stage || p.zombloopRun != nil || m.watchableRun(p.username, run.number) != run {
		t.Fatal("elimination did not return the player to the lobby and grant spectator access")
	}
	snapshot := playerSnapshotUpdate(p, createPlayerSnapShot(p, p.getTileSync()))
	peaks := snapshot["$max"].(bson.M)
	if peaks["stats.maxWave"] != int64(2) || peaks["stats.peakKillStreak"] != int64(6) || peaks["stats.peakWealth"] != p.peakWealth.Load() || p.money.Load() != 0 {
		t.Fatalf("attempt reset corrupted the persistent highscores: %v, money=%d", peaks, p.money.Load())
	}
	m.leave(ally, false)
	select {
	case <-run.done:
	default:
		t.Fatal("empty arena remained open")
	}
}
