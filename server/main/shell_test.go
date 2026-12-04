package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPlayShellResolutionFallsBackAndValidationRejectsUnknown(t *testing.T) {
	if got := resolvePlayShell("responsive"); got != ShellResponsive {
		t.Fatalf("resolve responsive = %q", got)
	}
	for _, name := range []string{"", "retired-shell"} {
		if got := resolvePlayShell(name); got != DefaultPlayShell {
			t.Fatalf("resolve %q = %q, want default", name, got)
		}
	}
	if err := validatePlayShell(""); err != nil {
		t.Fatalf("empty shell should be valid: %v", err)
	}
	if err := validatePlayShell("retired-shell"); err == nil {
		t.Fatal("publishing an unknown shell should fail")
	}
	if (&World{}).playShell() != DefaultPlayShell || (*World)(nil).playShell() != DefaultPlayShell {
		t.Fatal("worlds without configuration use the default shell")
	}
}

func TestPlayerPageRendersOneShellsHudAndControls(t *testing.T) {
	for _, c := range []struct {
		shell          PlayShell
		want, unwanted string
	}{
		{ShellClassic, `class="classic-page"`, `play-hud`},
		{ShellResponsive, `class="play-page"`, `<div id="info">`},
	} {
		var out bytes.Buffer
		receipt := &LoginReceipt{LoginRequest: &LoginRequest{}, Shell: c.shell}
		if err := tmpl.ExecuteTemplate(&out, "player-page", receipt); err != nil {
			t.Fatal(err)
		}
		page := out.String()
		if !strings.Contains(page, c.want) || strings.Contains(page, c.unwanted) {
			t.Fatalf("%s page: want %s without %s", c.shell, c.want, c.unwanted)
		}
		if strings.Count(page, `id="but-w"`) != 1 || !strings.Contains(page, `data-shell="`+string(c.shell)+`"`) {
			t.Fatalf("%s page should render exactly one touch control set", c.shell)
		}
	}
}

// Cameras must receive updates for every tile they draw, including the scenery
// margin, wherever their top-left corner falls relative to zone boundaries.
func TestCameraZonesCoverViewAndSceneryMargin(t *testing.T) {
	const size = 80
	tiles := make([][]Material, size)
	for y := range tiles {
		tiles[y] = make([]Material, size)
		for x := range tiles[y] {
			tiles[y][x] = Material{Walkable: true}
		}
	}
	stage := createStageFromArea(Area{Name: "zones", Tiles: tiles})
	for _, dims := range [][2]int{{16, 16}, {14, 31}, {32, 32}} {
		for _, focus := range [][2]int{{0, 0}, {17, 17}, {20, 36}, {40, 40}, {79, 79}} {
			updates := make(chan []byte, 4096)
			camera := &Camera{height: dims[0], width: dims[1], outgoing: updates}
			camera.setView(focus[0], focus[1], stage)
			top, left := camera.topLeft.y, camera.topLeft.x
			for y := max(0, top-SCENERY_MARGIN); y <= min(size-1, top+dims[0]-1+SCENERY_MARGIN); y++ {
				for x := max(0, left-SCENERY_MARGIN); x <= min(size-1, left+dims[1]-1+SCENERY_MARGIN); x++ {
					zone := stage.tiles[y][x].primaryZone
					zone.camerasLock.RLock()
					_, ok := zone.activeCameras[camera]
					zone.camerasLock.RUnlock()
					if !ok {
						t.Fatalf("view %v at %v misses tile %d,%d", dims, focus, y, x)
					}
				}
			}
			if len(camera.zones) > 9 && dims[0] <= 16 {
				t.Fatalf("16x16 view joined %d zones", len(camera.zones))
			}
			camera.drop()
			for _, row := range stage.cameraZones {
				for _, zone := range row {
					if _, ok := zone.activeCameras[camera]; ok {
						t.Fatal("drop left the camera registered")
					}
				}
			}
		}
	}
}

func TestTouchInputIsAResponsiveShellOption(t *testing.T) {
	valid := []WorldClientSettings{{}, {Touch: "buttons"}, {Shell: "responsive", Touch: "gestures"}}
	for _, client := range valid {
		if err := validateClientSettings(client); err != nil {
			t.Fatalf("%+v should be valid: %v", client, err)
		}
	}
	invalid := []WorldClientSettings{{Touch: "gestures"}, {Shell: "classic", Touch: "gestures"}, {Shell: "responsive", Touch: "telepathy"}}
	for _, client := range invalid {
		if err := validateClientSettings(client); err == nil {
			t.Fatalf("%+v should be rejected at publish", client)
		}
	}
	if resolveTouchInput(ShellClassic, "gestures") != TouchButtons || resolveTouchInput(ShellResponsive, "retired") != TouchButtons {
		t.Fatal("runtime falls back to buttons")
	}
	world := &World{App: App{config: &Configuration{manifest: WorldManifest{Client: WorldClientSettings{Shell: "responsive", Touch: "gestures"}}}}}
	if world.touchInput() != TouchGestures {
		t.Fatal("responsive worlds may opt into gestures")
	}
	var out bytes.Buffer
	if err := tmpl.ExecuteTemplate(&out, "player-page", &LoginReceipt{LoginRequest: &LoginRequest{}, Shell: ShellResponsive, Touch: TouchGestures}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `data-touch="gestures"`) || !strings.Contains(out.String(), `id="but-space"`) {
		t.Fatal("gesture pages keep the hidden buttons whose bindings gestures fire")
	}
}
