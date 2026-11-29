package main

import (
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// Regional jobs award one protected quest item to the body that finishes the
// work at its job point. A body holds at most one of each; quest items are
// lost when that body dies, so a job can be repeated by a later body. One
// award decision runs at a time per world, so a single placed cart or valve
// can never pay twice.

var (
	errJobAlreadyHeld = errors.New("already carried")
	errJobUnfinished  = errors.New("work unfinished")
)

func (p *Player) finishJob(job StoryJob) error {
	p.world.jobMu.Lock()
	defer p.world.jobMu.Unlock()
	if len(p.world.missingPlacements(p, job)) > 0 || p.dying.Load() {
		return errJobUnfinished
	}
	now := time.Now().UTC()
	tile := p.getTileSync()
	p.profileMu.Lock()
	p.ensureProfileLocked(locationOf(tile))
	active := p.profile.active()
	if containsString(active.Keepsakes, job.Item) {
		p.profileMu.Unlock()
		return errJobAlreadyHeld
	}
	for _, stack := range job.Deliver {
		if bagQuantity(active.Bag, stack.Item) < stack.Quantity {
			p.profileMu.Unlock()
			return errJobUnfinished
		}
	}
	for _, stack := range job.Deliver {
		active.Bag, _ = removeFromBag(active.Bag, stack.Item, stack.Quantity)
	}
	p.profile.acquire(active, job.Item, now)
	p.profile.checkpoint("job-"+job.ID, now)
	p.profileMu.Unlock()
	p.persist(tile)
	p.world.resetJobTiles(p, job)
	return nil
}

// missingPlacements lists placed tiles that do not hold their interactable.
func (world *World) missingPlacements(p *Player, job StoryJob) []JobTile {
	missing := []JobTile{}
	for _, want := range job.Placed {
		stage := p.fetchStageSync(want.Stage)
		if !validCoordinate(want.Y, want.X, stage) {
			missing = append(missing, want)
			continue
		}
		tile := stage.tiles[want.Y][want.X]
		tile.interactableMutex.Lock()
		ok := tile.interactable != nil && tile.interactable.name == want.Name
		tile.interactableMutex.Unlock()
		if !ok {
			missing = append(missing, want)
		}
	}
	return missing
}

// resetJobTiles returns each reset interactable to its authored tile: copies
// elsewhere on the stage are removed and a fresh one is built from the
// description. A home tile that is occupied is left for the next reset.
func (world *World) resetJobTiles(p *Player, job StoryJob) {
	for _, home := range job.Reset {
		stage := p.fetchStageSync(home.Stage)
		area, ok := world.areaFromName(home.Stage)
		if stage == nil || !ok || !validCoordinate(home.Y, home.X, stage) {
			continue
		}
		target := stage.tiles[home.Y][home.X]
		target.interactableMutex.Lock()
		atHome := target.interactable != nil && target.interactable.name == home.Name
		target.interactableMutex.Unlock()
		if atHome || hasCharacters(target) {
			continue
		}
		for _, row := range stage.tiles {
			for _, tile := range row {
				tile.interactableMutex.Lock()
				if tile.interactable != nil && tile.interactable.name == home.Name {
					setLockedInteractableAndUpdate(tile, nil)
				}
				tile.interactableMutex.Unlock()
			}
		}
		target.interactableMutex.Lock()
		if target.interactable == nil {
			setLockedInteractableAndUpdate(target, interactableFromDescription(area.Interactables[home.Y][home.X]))
		}
		target.interactableMutex.Unlock()
	}
}

func jobMenu(p *Player, point StoryServicePoint, notice string) Menu {
	story := storyOf(p.world)
	job, _ := story.job(point.Job)
	item, _ := story.item(job.Item)
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(job.Label))
	writeNotice(&info, notice)
	writeParagraphs(&info, job.Brief)
	bag := p.bagCopy()
	info.WriteString(`<ul class="bag-list">`)
	for _, stack := range job.Deliver {
		delivery, _ := story.item(stack.Item)
		mark := "◻"
		if bagQuantity(bag, stack.Item) >= stack.Quantity {
			mark = "✓"
		}
		fmt.Fprintf(&info, `<li>%s Bring %d %s (you carry %d)</li>`, mark, stack.Quantity, template.HTMLEscapeString(delivery.Name), bagQuantity(bag, stack.Item))
	}
	missing := p.world.missingPlacements(p, job)
	for _, want := range job.Placed {
		mark := "✓"
		for _, gap := range missing {
			if gap == want {
				mark = "◻"
			}
		}
		fmt.Fprintf(&info, `<li>%s %s in place</li>`, mark, template.HTMLEscapeString(strings.ReplaceAll(want.Name, "-", " ")))
	}
	fmt.Fprintf(&info, `</ul><p>Reward: <strong>%s</strong>. %s</p>`, template.HTMLEscapeString(item.Name), template.HTMLEscapeString(item.Description))
	links := []MenuLink{{Text: "Finish the job", auth: atServicePoint(point), eventHandler: func(p *Player) {
		message := fmt.Sprintf("Job done · You received the %s. Keep this bloop alive: it is lost if you die.", item.Name)
		switch p.finishJob(job) {
		case errJobAlreadyHeld:
			message = "You already carry a " + item.Name + "."
		case errJobUnfinished:
			message = "The work is not finished yet."
		default:
			p.updatePlayerHud()
		}
		sendDynamicMenu(p, jobMenu(p, point, message))
	}}}
	if len(job.Reset) > 0 {
		links = append(links, MenuLink{Text: "Reset the equipment", auth: atServicePoint(point), eventHandler: func(p *Player) {
			p.world.jobMu.Lock()
			p.world.resetJobTiles(p, job)
			p.world.jobMu.Unlock()
			sendDynamicMenu(p, jobMenu(p, point, "Equipment returned to its starting place (unless someone is standing there)."))
		}})
	}
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}
