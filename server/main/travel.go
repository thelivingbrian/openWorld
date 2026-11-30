package main

import (
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Travel. A departure desk books routes. Cheap service is one profile change:
// fare, capture (the source is consumed), the arrival and its completion; the
// move follows. Standard service captures the source into a waiting room,
// destitute, while its arrival is queued with everything it carried. The
// waiting room's transfer point confirms the arrival and releases the source.
// Either way the journey counts once, on completion.

var (
	errRouteUnavailable = errors.New("route unavailable")
	errTravelBusy       = errors.New("travel in progress")
	errNoTransfer       = errors.New("no transfer booked")
	errStepsMissing     = errors.New("procedure incomplete")
)

func (p *Player) bookRoute(routeID string) (StoryRoute, error) {
	story := storyOf(p.world)
	route, ok := story.route(routeID)
	if !ok || route.Unavailable || !p.world.validLocation(route.Destination) || (route.WaitingRoom != nil && !p.world.validLocation(*route.WaitingRoom)) {
		return route, errRouteUnavailable
	}
	if p.dying.Load() || !p.traveling.CompareAndSwap(false, true) {
		return route, errTravelBusy
	}
	defer p.traveling.Store(false)
	tile := p.getTileSync()
	if tile == nil || story.regionOf(tile.stage.name) != route.From {
		return route, errRouteUnavailable // routes depart from their own region only
	}
	now := time.Now().UTC()
	p.profileMu.Lock()
	p.ensureProfileLocked(locationOf(tile))
	active := p.profile.active()
	if active.Status != bloopAlive || p.profile.pendingJourney(active.ID) != nil {
		p.profileMu.Unlock()
		return route, errTravelBusy
	}
	for {
		credits := p.money.Load()
		if credits < int64(route.Price) {
			p.profileMu.Unlock()
			return route, errInsufficientFunds
		}
		if p.money.CompareAndSwap(credits, credits-int64(route.Price)) {
			break
		}
	}
	// The live values belong to the active body until capture moves them.
	class, place, refund := journeyOrdinary, route.Destination, int64(route.Price)
	active.Credits, active.Health = p.money.Load(), p.health.Load()
	if route.Class == routeStandard {
		class, place = journeyStandard, *route.WaitingRoom
		active.Credits = p.money.Swap(0) // the waiting original carries nothing
		refund += active.Credits
	}
	journeyID := "j-" + uuid.NewString()
	if _, err := p.profile.beginJourney(journeyID, active.ID, route.Destination, class, now, newBloopID); err != nil {
		p.money.Add(refund)
		p.profileMu.Unlock()
		return route, errTravelBusy
	}
	if class == journeyStandard {
		// Commit the original's place in the waiting room with the capture, so
		// an interrupted move still resumes there.
		active = p.profile.active()
		active.Location, p.placedBody = place, ""
	}
	p.profile.journey(journeyID).Route = route.ID
	if class == journeyStandard {
		p.profile.journey(journeyID).Ticket = fmt.Sprintf("%04d", 416+len(p.profile.Journeys))
	}
	p.profile.discover(true, route.ID, discoveryVisited)
	p.profile.discover(false, route.To, discoveryHeard)
	if class == journeyOrdinary {
		p.profile.completeArrival(journeyID, now)
	}
	p.profileMu.Unlock()
	p.persist(tile)
	p.moveTo(place)
	return route, nil
}

// confirmTransfer ends the active body's wait once the waiting room's
// procedure is complete. The released original keeps nothing.
func (p *Player) confirmTransfer(point StoryServicePoint) (BloopRecord, error) {
	if p.dying.Load() || !p.traveling.CompareAndSwap(false, true) {
		return BloopRecord{}, errTravelBusy
	}
	defer p.traveling.Store(false)
	now := time.Now().UTC()
	p.profileMu.Lock()
	active := p.profile.active()
	journey := (*JourneyRecord)(nil)
	if active != nil {
		journey = p.profile.pendingJourney(active.ID)
	}
	if journey == nil {
		p.profileMu.Unlock()
		return BloopRecord{}, errNoTransfer
	}
	for _, step := range point.Requires {
		if !containsString(journey.Steps, step) {
			p.profileMu.Unlock()
			return BloopRecord{}, errStepsMissing
		}
	}
	arrival, _ := p.profile.confirmJourney(journey.ID, now)
	p.money.Store(arrival.Credits)
	p.health.Store(arrival.Health)
	cont := *arrival
	p.profileMu.Unlock()
	p.persist(nil)
	p.moveTo(cont.Location)
	return cont, nil
}

// recordStep notes a waiting-room procedure step on the pending journey.
func (p *Player) recordStep(point StoryServicePoint) bool {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	active := p.profile.active()
	if active == nil {
		return false
	}
	journey := p.profile.pendingJourney(active.ID)
	if journey == nil || containsString(journey.Steps, point.ID) {
		return false
	}
	journey.Steps = append(journey.Steps, point.ID)
	return true
}

func (p *Player) waitingAt(stage string) (*JourneyRecord, bool) {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	active := p.profile.active()
	if active == nil {
		return nil, false
	}
	journey := p.profile.pendingJourney(active.ID)
	if journey == nil {
		return nil, false
	}
	route, _ := storyOf(p.world).route(journey.Route)
	copy := *journey
	return &copy, route.WaitingRoom != nil && route.WaitingRoom.Stage == stage
}

func (p *Player) pendingTicket() string {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	active := p.profile.active()
	if active == nil {
		return ""
	}
	if journey := p.profile.pendingJourney(active.ID); journey != nil {
		return journey.Ticket
	}
	return ""
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// moveTo places the player at a location after a committed profile change.
func (p *Player) moveTo(location WorldLocation) {
	stage := p.fetchStageSync(location.Stage)
	tile := p.getTileSync()
	if tile == nil || !validCoordinate(location.Y, location.X, stage) {
		return
	}
	p.transferBetween(tile, stage.tiles[location.Y][location.X])
	p.markPlaced()
	sendSoundToPlayer(p, "teleport")
}

////////////////////////////////////////////////////////////
// Menus

func departureMenu(p *Player, point StoryServicePoint, notice string) Menu {
	story := storyOf(p.world)
	p.learnRoutes(point.Routes, point.Reveals)
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(point.Label))
	writeNotice(&info, notice)
	writeParagraphs(&info, point.Text)
	info.WriteString(`<table class="service-table"><tr><th>To</th><th>Service</th><th>Fare</th></tr>`)
	links := []MenuLink{}
	for _, id := range point.Routes {
		route, _ := story.route(id)
		to, _ := story.region(route.To)
		service := "Cheap · instant"
		if route.Class == routeStandard {
			service = "Standard · waiting room"
		}
		if route.Operator != "" {
			service += " · " + route.Operator
		}
		fare := fmt.Sprintf("$%d", route.Price)
		if route.Price == 0 {
			fare = "Free"
		}
		if route.Unavailable {
			service = route.Requirement
			if service == "" {
				service = "Not bookable"
			}
		}
		fmt.Fprintf(&info, `<tr><td>%s</td><td>%s</td><td>%s</td></tr>`, template.HTMLEscapeString(to.Name), template.HTMLEscapeString(service), fare)
		if route.Unavailable {
			continue
		}
		routeID := route.ID
		links = append(links, MenuLink{Text: fmt.Sprintf("Travel to %s · %s", to.Name, fare), auth: atServicePoint(point), eventHandler: func(p *Player) {
			chosen, err := p.bookRoute(routeID)
			switch err {
			case nil:
				turnMenuOff(p)
				if chosen.Class == routeStandard {
					msg := "Checked in · standard service. Your belongings have gone ahead with your transfer. Please follow the waiting-room procedure."
					if ticket := p.pendingTicket(); ticket != "" {
						msg = fmt.Sprintf("Checked in · Ticket #%s. Your belongings have gone ahead. Please follow the waiting-room procedure.", ticket)
					}
					p.updateBottomText(msg)
				} else {
					p.updateBottomText("Transmission complete · Mind the gap as you arrive.")
				}
				p.updatePlayerHud()
				return
			case errInsufficientFunds:
				sendDynamicMenu(p, departureMenu(p, point, fmt.Sprintf("Not enough credits for %s ($%d).", chosen.Label, chosen.Price)))
			default:
				sendDynamicMenu(p, departureMenu(p, point, "That service is unavailable right now."))
			}
		}})
	}
	fmt.Fprintf(&info, `</table><p>Your credits: $%d</p>`, p.money.Load())
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}

// Boards change through the day: each listed route cycles through statuses
// so a station looks busy without any player present.
var boardStatuses = []string{"Boarding", "On time", "On time", "Delayed · cleaning", "Now arriving", "On time"}

func boardMenu(p *Player, point StoryServicePoint) Menu {
	story := storyOf(p.world)
	p.learnRoutes(point.Routes, point.Reveals)
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(point.Label))
	writeParagraphs(&info, point.Text)
	if len(point.Routes) > 0 {
		slot := int(time.Now().Unix() / 40)
		info.WriteString(`<table class="service-table"><tr><th>Service</th><th>Fare</th><th>Status</th></tr>`)
		for i, id := range point.Routes {
			route, _ := story.route(id)
			status := boardStatuses[(slot+i*2)%len(boardStatuses)]
			if route.Unavailable {
				status = "By reservation"
			}
			fmt.Fprintf(&info, `<tr><td>%s</td><td>$%d</td><td>%s</td></tr>`, template.HTMLEscapeString(route.Label), route.Price, status)
		}
		info.WriteString(`</table>`)
	}
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: []MenuLink{{Text: "Map", eventHandler: openMapMenu}, {Text: "Close", eventHandler: turnMenuOff}}}
}

func stepMenu(p *Player, point StoryServicePoint, notice string) Menu {
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(point.Label))
	writeNotice(&info, notice)
	writeParagraphs(&info, point.Text)
	p.learnRoutes(nil, point.Reveals)
	links := []MenuLink{}
	if journey, here := p.waitingAt(point.Stage); here && point.Action != "" {
		if containsString(journey.Steps, point.ID) {
			info.WriteString(`<p><strong>✓ Done.</strong></p>`)
		} else {
			links = append(links, MenuLink{Text: point.Action, auth: atServicePoint(point), eventHandler: func(p *Player) {
				if p.recordStep(point) {
					p.persist(p.getTileSync())
				}
				sendDynamicMenu(p, stepMenu(p, point, "Thank you."))
			}})
		}
	}
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}

func transferMenu(p *Player, point StoryServicePoint, notice string) Menu {
	story := storyOf(p.world)
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(point.Label))
	writeNotice(&info, notice)
	writeParagraphs(&info, point.Text)
	links := []MenuLink{}
	journey, here := p.waitingAt(point.Stage)
	if !here {
		info.WriteString(`<p>No transfer is booked for you at this booth.</p>`)
	} else {
		if journey.Ticket != "" && point.Stage == "transit-wait:0-0" {
			fmt.Fprintf(&info, `<p><strong>Now serving #%s.</strong></p>`, template.HTMLEscapeString(journey.Ticket))
		}
		route, _ := story.route(journey.Route)
		to, _ := story.region(route.To)
		fmt.Fprintf(&info, `<p>Transfer to <strong>%s</strong>. Your arrival is being prepared.</p><ul class="bag-list">`, template.HTMLEscapeString(to.Name))
		for _, id := range point.Requires {
			step, _ := story.servicePoint(id)
			mark := "◻"
			if containsString(journey.Steps, id) {
				mark = "✓"
			}
			fmt.Fprintf(&info, `<li>%s %s</li>`, mark, template.HTMLEscapeString(step.Label))
		}
		info.WriteString(`</ul>`)
		links = append(links, MenuLink{Text: "Confirm transfer", auth: atServicePoint(point), eventHandler: func(p *Player) {
			arrival, err := p.confirmTransfer(point)
			switch err {
			case nil:
				turnMenuOff(p)
				region, _ := story.region(story.regionOf(arrival.Location.Stage))
				p.updateBottomText("Transfer confirmed · Welcome to " + region.Name + ". Thank you for choosing standard service.")
				p.updatePlayerHud()
			case errStepsMissing:
				sendDynamicMenu(p, transferMenu(p, point, "Please complete the procedure before your transfer can be confirmed."))
			default:
				sendDynamicMenu(p, transferMenu(p, point, "No transfer is booked for you at this booth."))
			}
		}})
	}
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}

func writeNotice(info *strings.Builder, notice string) {
	if notice != "" {
		fmt.Fprintf(info, `<p role="status"><strong>%s</strong></p>`, template.HTMLEscapeString(notice))
	}
}

func writeParagraphs(info *strings.Builder, text string) {
	for _, paragraph := range strings.Split(text, "\n\n") {
		if paragraph = strings.TrimSpace(paragraph); paragraph != "" {
			fmt.Fprintf(info, `<p>%s</p>`, template.HTMLEscapeString(paragraph))
		}
	}
}
