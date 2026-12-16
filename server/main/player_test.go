package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayerInformationUsesPrintablePowerSpacing(t *testing.T) {
	player := &Player{username: "Ada", actions: createDefaultActions()}
	player.health.Store(100)

	info := playerInformation(player)
	if strings.Contains(info, "&#20") {
		t.Fatalf("player HUD contains a control-character entity: %q", info)
	}
	if !strings.Contains(info, "&nbsp;") {
		t.Fatalf("player HUD is missing power spacing: %q", info)
	}
}

func TestMoveNorthBoostWithValidNorthernNeighbor(t *testing.T) {
	loadFromJson()
	world, shutDown := createWorldForTesting()
	defer shutDown()
	player := createTestingPlayer(world, "")
	defer close(player.updates)

	testStage := createStageByName("hallway")
	player.placeOnStage(testStage, 1, 4)

	// Act
	player.addBoostsAndUpdate(5)
	player.moveNorthBoost()

	if player.getTileSync().stage.name != "hallway2" {
		t.Error("player.stage.name should be hallway2")
	}

	if player.getTileSync().y != 7 || player.getTileSync().x != 4 {
		t.Error("Player should be at y:7 x:4")

	}
}

func TestClassicRespawnStageForEachTeam(t *testing.T) {
	cases := []struct {
		team string
		want string
	}{
		{team: "", want: "clinic"},
		{team: "green", want: "clinic"},
		{team: "sky-blue", want: "infirmary-flattened:0-0"},
		{team: "fuchsia", want: "infirmary-flattened:0-0"},
	}

	for _, tc := range cases {
		player := &Player{team: tc.team}
		if got := player.respawnLocation().Stage; got != tc.want {
			t.Fatalf("team %q routed to %q, want %q", tc.team, got, tc.want)
		}
	}
}

func TestHostedBloopRespawnPreservesTutorialEntry(t *testing.T) {
	root := seedRootFromEnvironment()
	collection, err := loadSeedCollection(root, "bloop")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := firstSeedLocation(collection)
	if err != nil {
		t.Fatal(err)
	}
	if entry != (WorldLocation{Stage: "tutorial1:0-0", Y: 3, X: 3}) {
		t.Fatalf("Bloop entry = %+v, want the tutorial", entry)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(root), "colors", "colors.json"))
	if err != nil {
		t.Fatal(err)
	}
	palette, err := decodeWorldPalette(data)
	if err != nil {
		t.Fatal(err)
	}
	files, err := compileCollectionFiles(collection, palette)
	if err != nil {
		t.Fatal(err)
	}
	world := &World{App: App{config: &Configuration{worldID: "hosted-bloop", manifest: WorldManifest{
		Entry: entry,
		Teams: []WorldTeam{{ID: "sky-blue", Spawn: entry}, {ID: "fuchsia", Spawn: entry}},
	}}}}
	if err := json.Unmarshal(files["areas.json"], &world.areas); err != nil {
		t.Fatal(err)
	}

	for i, team := range world.config.manifest.Teams {
		player := &Player{world: world, team: team.ID}
		if start, ok := player.worldSpawn(); !ok || start != entry {
			t.Fatalf("%s entry = %+v, want %+v", team.ID, start, entry)
		}
		respawn := player.respawnLocation()
		wantY := []int{50, 2}[i]
		if respawn.Stage != "infirmary-flattened:0-0" || respawn.Y != wantY || respawn.X < 2 || respawn.X > 50 || respawn.X%16 != 2 {
			t.Fatalf("%s respawn = %+v, want an infirmary pad on row %d", team.ID, respawn, wantY)
		}
	}
	player := &Player{world: world, team: "sky-blue"}
	custom := WorldLocation{Stage: entry.Stage, Y: 3, X: 4}
	world.config.manifest.Teams[0].Spawn = custom
	if respawn := player.respawnLocation(); respawn != custom {
		t.Fatalf("respawn = %+v, want explicitly configured location %+v", respawn, custom)
	}
	world.config.manifest.Teams[0].Spawn = entry
	world.areas = nil
	if respawn := player.respawnLocation(); respawn != entry {
		t.Fatalf("respawn = %+v without an infirmary, want %+v", respawn, entry)
	}
}

func (p *Player) placeOnStage(stage *Stage, y, x int) {
	placePlayerOnStageAt(p, stage, y, x)
}

// Utilities
func createTestingPlayer(world *World, user string) *Player {
	updatesForPlayer := make(chan []byte)
	go drainChannel(updatesForPlayer)

	id := "tp" + user
	tp := &Player{
		id:           id,
		username:     user,
		actions:      createDefaultActions(),
		updates:      updatesForPlayer,
		tangible:     true,
		playerStages: map[string]*Stage{},
		world:        world,
		camera:       newCamera(updatesForPlayer),
	}
	tp.health.Store(100)
	world.worldPlayers[id] = tp
	return tp
}

func (player *Player) getKillStreakSync() int {
	return int(player.killstreak.Load())
}
