package main

import (
	"strings"
	"testing"
)

func TestResponsiveViewportIncludesSceneryAndReceivesFarEdgeUpdates(t *testing.T) {
	stage := makeSpectatorTestStage(64, 64)
	updates := make(chan []byte, 32)
	player := &Player{tile: stage.tiles[30][30], actions: createDefaultActions(), updates: updates, camera: newCamera(updates)}
	player.camera.setView(30, 30, stage)
	<-updates
	player.resizeViewport(12, 28)
	snapshot := string(<-updates)
	if !strings.Contains(snapshot, `id="view" y="12" x="28" class="64,64"`) {
		t.Fatal("missing rectangular viewport dimensions")
	}
	// The visible window is (24,16)..(35,43); scenery anchored just below it
	// must be present so tall objects do not pop into view at camera boundaries.
	if !strings.Contains(snapshot, `y="39" x="30"`) {
		t.Fatal("missing scenery margin")
	}
	<-updates // highlights
	stage.tiles[30][43].updateAll("far-edge")
	select {
	case data := <-updates:
		if string(data) != "far-edge" {
			t.Fatalf("unexpected update: %s", data)
		}
	default:
		t.Fatal("wide view missed a live update across a camera zone")
	}
	for _, dimensions := range [][2]int{{0, 16}, {16, 1000}, {-1, 16}, {16, 7}} {
		player.resizeViewport(dimensions[0], dimensions[1])
	}
	if player.camera.height != 12 || player.camera.width != 28 {
		t.Fatal("invalid viewport accepted")
	}
	player.camera.drop()
}

func TestShortViewportCameraDoesNotOscillate(t *testing.T) {
	boundary := axisAdjust(20, 16, 8, 48, 5)
	for i := 0; i < 10; i++ {
		next := axisAdjust(20, boundary, 8, 48, 5)
		if next != boundary {
			t.Fatal("stationary camera oscillates with short viewport")
		}
		boundary = next
	}
	if axisAdjust(47, 30, 12, 48, 5) != 36 {
		t.Fatal("camera must stop at world edge")
	}
}

func TestWillowRuntimePreservesAuthoredDoorsAndManifest(t *testing.T) {
	fixture, areasByName := frontierFixture(t)
	manifest := fixture.config.manifest
	if err := validateManifest(manifest, true); err != nil {
		t.Fatal(err)
	}
	if err := validateWorldLocation(manifest.Entry, areasByName); err != nil {
		t.Fatal(err)
	}
	stage := createStageFromArea(areasByName["willow-reach:0-0"])
	for _, door := range [][2]int{{19, 13}, {13, 23}, {35, 39}} {
		tile := stage.tiles[door[0]][door[1]]
		if tile.teleport == nil || !tile.material.Walkable {
			t.Fatal("cottage entrance is not usable")
		}
		if !strings.Contains(tile.quickSwapTemplate, "scenery-cottage") {
			t.Fatal("transport marker erased authored cottage")
		}
	}
	// The story world is closed: from the entry, doors and bookable routes only
	// reach mapped story regions, never the Willow template or legacy content.
	story := manifest.Story
	reached, pending := map[string]bool{manifest.Entry.Stage: true}, []string{manifest.Entry.Stage}
	for _, service := range story.Services {
		pending = append(pending, service.Location.Stage)
	}
	for len(pending) > 0 {
		stage := pending[0]
		pending = pending[1:]
		reached[stage] = true
		next := []string{}
		for _, door := range areasByName[stage].Transports {
			next = append(next, door.DestStage)
		}
		for _, route := range story.Routes {
			if !route.Unavailable && route.From == story.regionOf(stage) {
				next = append(next, route.Destination.Stage)
				if route.WaitingRoom != nil {
					next = append(next, route.WaitingRoom.Stage)
				}
			}
		}
		for _, n := range next {
			if !reached[n] {
				reached[n] = true
				pending = append(pending, n)
			}
		}
	}
	for stage := range reached {
		if story.regionOf(stage) == "" {
			t.Fatalf("the story reaches unmapped stage %s", stage)
		}
	}
	if stage.safe || !areasByName["willow-refuge:0-0"].Safe {
		t.Fatal("frontier/refuge safety inverted")
	}

}

func TestHUDRefreshKeepsCompactControlsAndEscapesName(t *testing.T) {
	p := &Player{username: "<b>unsafe</b>", actions: createDefaultActions()}
	p.health.Store(150)
	hud := divPlayerInformation(p)
	for _, part := range []string{`class="play-hud"`, `id="fullscreen-toggle"`, `id="hud-menu"`, `id="hearts"`, `&lt;b&gt;unsafe&lt;/b&gt;`} {
		if !strings.Contains(hud, part) {
			t.Fatalf("HUD refresh omitted %s", part)
		}
	}
}

func TestViewerFocusIsPrivateAndStageWatchingHasNoFocus(t *testing.T) {
	stage := makeSpectatorTestStage(32, 32)
	updates := make(chan []byte, 10)
	camera := newCamera(updates)
	camera.setView(10, 11, stage)
	if snapshot := string(<-updates); !strings.Contains(snapshot, `id="focus" y="10" x="11"`) {
		t.Fatal("initial screen omitted viewer focus")
	}
	observerUpdates := make(chan []byte, 10)
	observer := &Camera{height: 16, width: 16, outgoing: observerUpdates}
	observer.setView(10, 11, stage)
	if snapshot := string(<-observerUpdates); strings.Contains(snapshot, `id="focus"`) {
		t.Fatal("stage observer was assigned a player focus")
	}
	stage.tiles[10][11].updateAll(playerBoxSpecifc(10, 11, "fuchsia"))
	if update := string(<-observerUpdates); strings.Contains(update, `id="focus"`) {
		t.Fatal("viewer metadata leaked through a stage broadcast")
	}
	p := &Player{tile: stage.tiles[12][11]}
	camera.track(p)
	if update := string(<-updates); strings.Contains(update, `id="focus"`) {
		t.Fatal("broadcast included focus")
	}
	if update := string(<-updates); !strings.Contains(update, `id="focus" y="12" x="11"`) {
		t.Fatal("movement did not update viewer focus")
	}
	camera.drop()
	observer.drop()
}
