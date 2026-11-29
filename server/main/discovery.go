package main

import (
	"fmt"
	"html/template"
	"sort"
	"strings"
)

// Explored regions. Discovery belongs to the profile, so every bloop shares
// it; each bloop keeps its own location. Regions and routes are heard of
// (boards, desks, signage) or visited (entered, travelled). Unknown places are
// never named or drawn. The map only inspects; travel always uses a real
// entrance or desk.

// discoverStage marks the region containing a stage as visited.
func (p *Player) discoverStage(stage string) {
	story := storyOf(p.world)
	region := story.regionOf(stage)
	if region == "" {
		return
	}
	p.profileMu.Lock()
	changed := p.profile.discover(false, region, discoveryVisited)
	p.profileMu.Unlock()
	if changed {
		p.persist(nil)
	}
}

// learnRoutes records routes (and their destinations) and regions as heard of.
func (p *Player) learnRoutes(routes, regions []string) {
	story := storyOf(p.world)
	changed := false
	p.profileMu.Lock()
	for _, id := range routes {
		if route, ok := story.route(id); ok {
			changed = p.profile.discover(true, id, discoveryHeard) || changed
			changed = p.profile.discover(false, route.From, discoveryHeard) || changed
			changed = p.profile.discover(false, route.To, discoveryHeard) || changed
		}
	}
	for _, id := range regions {
		changed = p.profile.discover(false, id, discoveryHeard) || changed
	}
	p.profileMu.Unlock()
	if changed {
		p.persist(nil)
	}
}

type mapView struct {
	regions   map[string]string // known regions → state
	routes    map[string]string
	here      string
	elsewhere []string // other living bloops' regions, only after the lineup unlock
}

func (p *Player) mapView() mapView {
	story := storyOf(p.world)
	view := mapView{regions: map[string]string{}, routes: map[string]string{}}
	if tile := p.getTileSync(); tile != nil && tile.stage != nil {
		view.here = story.regionOf(tile.stage.name)
	}
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	for id, state := range p.profile.Story.Regions {
		if _, ok := story.region(id); ok { // removed IDs stay recorded but are not shown
			view.regions[id] = state
		}
	}
	for id, state := range p.profile.Story.Routes {
		if route, ok := story.route(id); ok && view.regions[route.From] != "" && view.regions[route.To] != "" {
			view.routes[id] = state
		}
	}
	if p.profile.Story.LineupUnlocked {
		for _, b := range p.profile.Bloops {
			if b.ID != p.profile.ActiveBloop && living(b.Status) {
				view.elsewhere = append(view.elsewhere, story.regionOf(b.Location.Stage))
			}
		}
	}
	return view
}

func openMapMenu(p *Player) {
	if storyEnabled(p.world) {
		sendDynamicMenu(p, storyMapMenu(p, ""))
		return
	}
	openImageMapMenu(p)
}

func storyMapMenu(p *Player, inspect string) Menu {
	story := storyOf(p.world)
	view := p.mapView()
	var info strings.Builder
	info.WriteString(`<h2>Explored regions</h2>`)
	if region, ok := story.region(inspect); ok && view.regions[inspect] != "" {
		writeRegionDetail(&info, story, view, region)
	}
	info.WriteString(storyMapSVG(story, view))
	ids := make([]string, 0, len(view.regions))
	for id := range view.regions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] == view.here || (ids[j] != view.here && ids[i] < ids[j]) })
	info.WriteString(`<ul class="map-list" aria-label="Known regions">`)
	links := []MenuLink{}
	for _, id := range ids {
		region, _ := story.region(id)
		state := "heard of"
		if view.regions[id] == discoveryVisited {
			state = "visited · " + region.Safety
		}
		here := ""
		if id == view.here {
			here = " · <strong>you are here</strong>"
		}
		fmt.Fprintf(&info, `<li><strong>%s</strong> — %s%s</li>`, template.HTMLEscapeString(region.Name), state, here)
		regionID := id
		links = append(links, MenuLink{Text: "Inspect " + region.Name, eventHandler: func(p *Player) { sendDynamicMenu(p, storyMapMenu(p, regionID)) }})
	}
	info.WriteString(`</ul>`)
	links = append(links, MenuLink{Text: "Back", eventHandler: openPauseMenu}, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "map", InfoHtml: template.HTML(info.String()), Links: links}
}

func writeRegionDetail(info *strings.Builder, story *StoryConfig, view mapView, region StoryRegion) {
	visited := view.regions[region.ID] == discoveryVisited
	fmt.Fprintf(info, `<section class="map-detail" aria-label="%s"><h3>%s</h3>`, template.HTMLEscapeString(region.Name), template.HTMLEscapeString(region.Name))
	if visited {
		writeParagraphs(info, region.Description)
		fmt.Fprintf(info, `<p>Safety: %s</p>`, region.Safety)
		if len(region.Services) > 0 {
			fmt.Fprintf(info, `<p>Services: %s</p>`, template.HTMLEscapeString(strings.Join(region.Services, ", ")))
		}
	} else {
		info.WriteString(`<p>Heard of, not yet visited.</p>`)
	}
	connections := []string{}
	for _, route := range story.Routes {
		if view.routes[route.ID] == "" || (route.From != region.ID && route.To != region.ID) {
			continue
		}
		other, _ := story.region(route.To)
		direction := "to"
		if route.To == region.ID {
			other, _ = story.region(route.From)
			direction = "from"
		}
		detail := fmt.Sprintf("%s %s · %s · $%d", direction, other.Name, route.Class, route.Price)
		if route.Unavailable && route.Requirement != "" {
			detail += " · " + route.Requirement
		}
		connections = append(connections, template.HTMLEscapeString(detail))
	}
	if len(connections) > 0 {
		fmt.Fprintf(info, `<p>Known routes: %s</p>`, strings.Join(connections, "; "))
	}
	info.WriteString(`<p><small>Travel from a departure desk.</small></p></section>`)
}

// storyMapSVG draws known regions and routes only. Visited regions are filled
// by safety; heard-of regions are dashed outlines.
func storyMapSVG(story *StoryConfig, view mapView) string {
	var svg strings.Builder
	svg.WriteString(`<svg class="story-map" viewBox="-12 -10 124 120" role="img" aria-label="Map of explored regions">`)
	drawn := map[string]bool{}
	for _, route := range story.Routes {
		state := view.routes[route.ID]
		pair := route.From + "|" + route.To
		if route.To < route.From {
			pair = route.To + "|" + route.From
		}
		if state == "" || drawn[pair+state] {
			continue
		}
		drawn[pair+state] = true
		from, _ := story.region(route.From)
		to, _ := story.region(route.To)
		class := "map-route"
		if state != discoveryVisited {
			class += " heard"
		}
		fmt.Fprintf(&svg, `<line class="%s" x1="%d" y1="%d" x2="%d" y2="%d"/>`, class, from.X, from.Y, to.X, to.Y)
	}
	for _, region := range story.Regions {
		state := view.regions[region.ID]
		if state == "" {
			continue
		}
		class := "map-region " + region.Safety
		if state != discoveryVisited {
			class = "map-region heard"
		}
		fmt.Fprintf(&svg, `<g class="%s"><circle cx="%d" cy="%d" r="6"/><text x="%d" y="%d">%s</text></g>`, class, region.X, region.Y, region.X, region.Y+11, template.HTMLEscapeString(region.Name))
		for _, other := range view.elsewhere {
			if other == region.ID {
				fmt.Fprintf(&svg, `<circle class="map-bloop other" cx="%d" cy="%d" r="2"/>`, region.X+5, region.Y-5)
			}
		}
		if region.ID == view.here {
			fmt.Fprintf(&svg, `<circle class="map-here" cx="%d" cy="%d" r="9"/><circle class="map-bloop" cx="%d" cy="%d" r="2.4"/>`, region.X, region.Y, region.X, region.Y)
		}
	}
	svg.WriteString(`</svg>`)
	return svg.String()
}
