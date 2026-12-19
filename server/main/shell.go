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
	Touch string `json:"touch,omitempty"`
}

// Touch input is a shell option: only the responsive shell offers gestures,
// and every other combination resolves to on-screen buttons.
type TouchInput string

const (
	TouchButtons  TouchInput = "buttons"
	TouchGestures TouchInput = "gestures"
)

func resolveTouchInput(shell PlayShell, name string) TouchInput {
	if shell == ShellResponsive && TouchInput(name) == TouchGestures {
		return TouchGestures
	}
	return TouchButtons
}

func validateClientSettings(client WorldClientSettings) error {
	if err := validatePlayShell(client.Shell); err != nil {
		return err
	}
	switch TouchInput(client.Touch) {
	case "", TouchButtons:
		return nil
	case TouchGestures:
		if resolvePlayShell(client.Shell) != ShellResponsive {
			return fmt.Errorf("gesture touch input requires the %q shell", ShellResponsive)
		}
		return nil
	}
	return fmt.Errorf("unknown touch input %q (expected %q or %q)", client.Touch, TouchButtons, TouchGestures)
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

func (world *World) touchInput() TouchInput {
	if world == nil || world.config == nil {
		return TouchButtons
	}
	return resolveTouchInput(world.playShell(), world.config.manifest.Client.Touch)
}

func (world *World) playShell() PlayShell {
	if world == nil || world.config == nil {
		return DefaultPlayShell
	}
	return resolvePlayShell(world.config.manifest.Client.Shell)
}
