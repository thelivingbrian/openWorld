package main

import (
	"fmt"
	"html"
	"time"
)

// Public places should feel busy at any population. Ambient NPCs only walk
// and wait: they may appear in safe stages, never collect pickups, never take
// damage and never pay a reward, so crowds can be neither trap nor farm.
// Announcements rotate through authored messages for occupied stages.

type announcementKey struct {
	stage *Stage
	index int
}

type announcementState struct {
	last time.Time
	next int
}

func announce(world *World, stage *Stage, now time.Time) {
	story := storyOf(world)
	if story == nil {
		return
	}
	for i, a := range story.Announcements {
		if !containsString(a.Stages, stage.name) {
			continue
		}
		key := announcementKey{stage, i}
		world.announcementMu.Lock()
		if world.announcements == nil {
			world.announcements = map[announcementKey]announcementState{}
		}
		state := world.announcements[key]
		due := state.last.IsZero() || now.Sub(state.last) >= time.Duration(a.IntervalSeconds)*time.Second
		if due {
			world.announcements[key] = announcementState{last: now, next: state.next + 1}
		}
		world.announcementMu.Unlock()
		if due {
			stage.updateAll(fmt.Sprintf(`<div id="frontier-event" role="status">%s</div>`, html.EscapeString(a.Messages[state.next%len(a.Messages)])))
		}
	}
}

func (world *World) npcDefinition(id string) (NPCDefinition, bool) {
	if world == nil || world.config == nil {
		return NPCDefinition{}, false
	}
	for _, definition := range world.config.manifest.NPCs {
		if definition.ID == id {
			return definition, true
		}
	}
	return NPCDefinition{}, false
}
