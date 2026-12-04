package main

import "fmt"

// A play shell is the presentation layer around the shared game client: page
// layout, HUD markup, touch controls and canvas sizing. Shells share the
// websocket protocol, stage model, renderer and every server rule, so adding or
// retiring one never changes gameplay.
//
// Worlds choose a shell in their manifest. Publishing rejects unknown names, but
// at runtime an unknown or retired name falls back to the default, so old
// releases keep working after a shell is removed.
type PlayShell string

const (
	ShellClassic    PlayShell = "classic"
	ShellResponsive PlayShell = "responsive"

	DefaultPlayShell = ShellClassic
)

var playShells = []PlayShell{ShellClassic, ShellResponsive}

type WorldClientSettings struct {
	Shell string `json:"shell,omitempty"`
}

func resolvePlayShell(name string) PlayShell {
	for _, shell := range playShells {
		if PlayShell(name) == shell {
			return shell
		}
	}
	return DefaultPlayShell
}

func validatePlayShell(name string) error {
	if name == "" || resolvePlayShell(name) == PlayShell(name) {
		return nil
	}
	return fmt.Errorf("unknown play shell %q (expected one of %v)", name, playShells)
}

// Only the responsive shell sizes the camera to the device; classic keeps the
// fixed 16x16 view so it matches the original client.
func (shell PlayShell) negotiatesViewport() bool { return shell == ShellResponsive }

func (shell PlayShell) hudTemplate() string {
	if shell == ShellResponsive {
		return "player-hud"
	}
	return "player-hud-classic"
}

func (world *World) playShell() PlayShell {
	if world == nil || world.config == nil {
		return DefaultPlayShell
	}
	return resolvePlayShell(world.config.manifest.Client.Shell)
}
