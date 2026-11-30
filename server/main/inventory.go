package main

import (
	"errors"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
)

// A world pickup: a unique ID, an item and a quantity on one tile. Rule-owned
// pickups expire with their spawn rule; drops expire through world.drops.
type Pickup struct {
	id       string
	item     string
	color    string
	quantity int
	owner    string
}

const maxWorldDrops = 2000

func (world *World) newPickup(item StoryItem, quantity int, owner string) *Pickup {
	return &Pickup{id: "p-" + strconv.FormatInt(world.pickupSeq.Add(1), 10), item: item.ID, color: item.Color, quantity: quantity, owner: owner}
}

////////////////////////////////////////////////////////////
// Collection

// collectPickupsLocked moves what fits from the tile into the active bag.
// The caller holds tile.itemMutex; partial stacks remain as the same pickup.
func (p *Player) collectPickupsLocked(tile *Tile) (collected []ItemStack, full bool) {
	story := storyOf(p.world)
	if story == nil || len(tile.pickups) == 0 || p.dying.Load() {
		return nil, false
	}
	now := time.Now().UTC()
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	p.ensureProfileLocked(locationOf(tile))
	active := p.profile.active()
	remaining := tile.pickups[:0]
	for _, pickup := range tile.pickups {
		item, ok := story.item(pickup.item)
		if !ok {
			continue // removed from the world's item list
		}
		accepted := pickup.quantity
		if item.Protected {
			if !p.profile.acquire(active, item.ID, now) {
				accepted = 0 // a body never carries two of a quest item
			} else {
				accepted = 1
			}
		} else {
			active.Bag, accepted = addToBag(active.Bag, item, pickup.quantity, story.bagSlots())
		}
		if accepted > 0 {
			collected = append(collected, ItemStack{Item: item.ID, Quantity: accepted})
		}
		if pickup.quantity -= accepted; pickup.quantity > 0 {
			remaining = append(remaining, pickup)
			full = full || !item.Protected
		}
	}
	tile.pickups = remaining
	return collected, full
}

// noticeCollection commits the collection immediately, then tells the player.
// Collection usually runs during movement with the player's tileLock held, so
// the HUD refresh (which reads the player's tile) must run afterwards.
func (p *Player) noticeCollection(tile *Tile, collected []ItemStack, full bool) {
	if len(collected) > 0 {
		p.persist(tile)
		story := storyOf(p.world)
		parts := make([]string, 0, len(collected))
		for _, stack := range collected {
			item, _ := story.item(stack.Item)
			parts = append(parts, fmt.Sprintf("+%d %s", stack.Quantity, item.Name))
		}
		go notifyIfTangible(p, strings.Join(parts, " · "), true)
	}
	if full {
		now := time.Now().UnixNano()
		last := p.bagNoticeAt.Load()
		if now-last > int64(3*time.Second) && p.bagNoticeAt.CompareAndSwap(last, now) {
			go notifyIfTangible(p, "Bag full · drop or sell something to carry more.", false)
		}
	}
}

// Logout clears tangible under this lock before the update channel closes.
func notifyIfTangible(p *Player, text string, hud bool) {
	p.tangibilityLock.Lock()
	defer p.tangibilityLock.Unlock()
	if !p.tangible {
		return
	}
	p.updateBottomText(text)
	if hud {
		p.updatePlayerHud()
	}
}

// offerToOccupants evaluates collection for players already standing where a
// pickup appears, through the same path as walking onto the tile.
func offerToOccupants(tile *Tile, exclude string) {
	for _, character := range tile.copyOfCharacters() {
		if p, ok := character.(*Player); ok && p.id != exclude && p.getTileSync() == tile {
			if tile.collectItemsForPlayer(p) {
				tile.updateAll(svgFromTile(tile))
			}
		}
	}
}

////////////////////////////////////////////////////////////
// Drops

func dropStacks(world *World, tile *Tile, stacks []ItemStack, exclude string) {
	story := storyOf(world)
	if story == nil || len(stacks) == 0 {
		return
	}
	placed := []*Pickup{}
	tile.itemMutex.Lock()
	for _, stack := range stacks {
		if item, ok := story.item(stack.Item); ok && !item.Protected && stack.Quantity > 0 {
			pickup := world.newPickup(item, stack.Quantity, "")
			tile.pickups = append(tile.pickups, pickup)
			placed = append(placed, pickup)
		}
	}
	tile.itemMutex.Unlock()
	if len(placed) == 0 {
		return
	}
	expires := time.Duration(story.dropLifetimeSeconds()) * time.Second
	for _, pickup := range placed {
		world.registerDrop(pickup, tile, expires)
	}
	tile.updateAll(svgFromTile(tile))
	offerToOccupants(tile, exclude)
}

type dropRef struct {
	tile    *Tile
	expires time.Time
}

func (world *World) registerDrop(pickup *Pickup, tile *Tile, lifetime time.Duration) {
	world.dropMu.Lock()
	defer world.dropMu.Unlock()
	if world.dropRefs == nil {
		world.dropRefs = map[string]dropRef{}
	}
	world.dropRefs[pickup.id] = dropRef{tile: tile, expires: time.Now().Add(lifetime)}
	for len(world.dropRefs) > maxWorldDrops {
		oldest := ""
		for id, ref := range world.dropRefs {
			if oldest == "" || ref.expires.Before(world.dropRefs[oldest].expires) {
				oldest = id
			}
		}
		world.dropRefs[oldest] = dropRef{tile: world.dropRefs[oldest].tile} // expires now
		break
	}
}

// expireDrops removes expired drops by pickup ID only; other items on the
// same tile, including rule pickups and fresher drops, are untouched.
func (world *World) expireDrops(now time.Time) {
	world.dropMu.Lock()
	expired := map[string]*Tile{}
	for id, ref := range world.dropRefs {
		if !now.Before(ref.expires) {
			expired[id] = ref.tile
			delete(world.dropRefs, id)
		}
	}
	world.dropMu.Unlock()
	for id, tile := range expired {
		if tile.removePickup(id) {
			tile.updateAll(svgFromTile(tile))
		}
	}
}

func (tile *Tile) removePickup(id string) bool {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()
	for i, pickup := range tile.pickups {
		if pickup.id == id {
			tile.pickups = append(tile.pickups[:i], tile.pickups[i+1:]...)
			return true
		}
	}
	return false
}

func (p *Player) dropFromBag(itemID string, quantity int) int {
	story := storyOf(p.world)
	item, ok := story.item(itemID)
	if !ok || item.Protected || quantity < 1 || p.dying.Load() {
		return 0
	}
	tile := p.getTileSync()
	if tile == nil || !p.isTangible() {
		return 0
	}
	tile.itemMutex.Lock()
	p.profileMu.Lock()
	p.ensureProfileLocked(locationOf(tile))
	active := p.profile.active()
	var removed int
	active.Bag, removed = removeFromBag(active.Bag, itemID, quantity)
	p.profileMu.Unlock()
	var pickup *Pickup
	if removed > 0 {
		pickup = p.world.newPickup(item, removed, "")
		tile.pickups = append(tile.pickups, pickup)
	}
	tile.itemMutex.Unlock()
	if pickup == nil {
		return 0
	}
	p.world.registerDrop(pickup, tile, time.Duration(story.dropLifetimeSeconds())*time.Second)
	tile.updateAll(svgFromTile(tile))
	offerToOccupants(tile, p.id)
	p.persist(tile)
	p.updatePlayerHud()
	return removed
}

func (p *Player) isTangible() bool {
	p.tangibilityLock.Lock()
	defer p.tangibilityLock.Unlock()
	return p.tangible
}

////////////////////////////////////////////////////////////
// Services: sale, reward claims and respawn selection

var (
	errInsufficientFunds = errors.New("insufficient credits")
	errInvalidService    = errors.New("unavailable destination")
	errAlreadySelected   = errors.New("already selected")
)

type saleResult struct {
	sold   int
	earned int64
	bonus  *StoryReward
}

// sellItem converts carried items into credits in one profile change, so a
// retried or repeated sale can only sell what is still carried. A buyer's
// reward is claimed once per profile, whichever bloop makes the sale.
func (p *Player) sellItem(itemID string, quantity int, point StoryServicePoint) saleResult {
	story := storyOf(p.world)
	item, ok := story.item(itemID)
	if !ok || item.Protected || item.Price < 1 || quantity < 1 {
		return saleResult{}
	}
	now := time.Now().UTC()
	tile := p.getTileSync()
	p.profileMu.Lock()
	p.ensureProfileLocked(locationOf(tile))
	active := p.profile.active()
	var result saleResult
	active.Bag, result.sold = removeFromBag(active.Bag, itemID, quantity)
	if result.sold == 0 {
		p.profileMu.Unlock()
		return result
	}
	result.earned = int64(result.sold * item.Price)
	if reward, ok := story.reward(point.Reward); ok && p.profile.claim(reward.ID, now) {
		result.bonus = &reward
		result.earned += int64(reward.Credits)
		if reward.Keepsake != "" {
			p.profile.acquire(active, reward.Keepsake, now)
		}
	}
	p.profile.checkpoint("first-payout", now)
	total := p.money.Add(result.earned)
	p.profileMu.Unlock()
	p.afterCredit(total)
	p.persist(tile)
	p.updatePlayerHud()
	return result
}

func serviceAllowed(service StoryService, team string) bool {
	return len(service.Teams) == 0 || containsString(service.Teams, team)
}

// purchaseFallback commits payment and destination together. Insufficient
// credits, an unknown or removed destination, or the current selection
// change nothing.
func (p *Player) purchaseFallback(serviceID string) (StoryService, error) {
	story := storyOf(p.world)
	service, ok := story.service(serviceID)
	team := p.getTeamNameSync()
	if !ok || !p.world.validLocation(service.Location) || !serviceAllowed(service, team) {
		return StoryService{}, errInvalidService
	}
	p.profileMu.Lock()
	if p.currentFallbackLocked(story, team) == service.ID {
		p.profileMu.Unlock()
		return service, errAlreadySelected
	}
	for {
		credits := p.money.Load()
		if credits < int64(service.Price) {
			p.profileMu.Unlock()
			return service, errInsufficientFunds
		}
		if p.money.CompareAndSwap(credits, credits-int64(service.Price)) {
			break
		}
	}
	p.profile.Fallback = service.ID
	p.profileMu.Unlock()
	updateOne(spanMoney(p.money.Load()), p)
	p.persist(p.getTileSync())
	return service, nil
}

func (p *Player) currentFallbackLocked(story *StoryConfig, team string) string {
	if _, ok := story.service(p.profile.Fallback); ok {
		return p.profile.Fallback
	}
	service, _ := story.teamService(team)
	return service.ID
}

////////////////////////////////////////////////////////////
// Service points

func indexServicePoints(config *Configuration) map[WorldLocation]StoryServicePoint {
	out := map[WorldLocation]StoryServicePoint{}
	if config == nil || config.manifest.Story == nil || !config.manifest.Story.Enabled {
		return out
	}
	for _, point := range config.manifest.Story.ServicePoints {
		out[WorldLocation{Stage: point.Stage, Y: point.Y, X: point.X}] = point
	}
	return out
}

func (world *World) servicePointAt(tile *Tile) (StoryServicePoint, bool) {
	if world == nil || tile == nil || tile.stage == nil {
		return StoryServicePoint{}, false
	}
	point, ok := world.servicePoints[locationOf(tile)]
	return point, ok
}

func atServicePoint(point StoryServicePoint) func(*Player) bool {
	return func(p *Player) bool {
		current, ok := p.world.servicePointAt(p.getTileSync())
		return ok && current.ID == point.ID
	}
}

// Runs asynchronously after a tile entry; holding the tangibility lock across
// the send keeps a concurrent logout from closing the update channel first.
func openServicePoint(p *Player, point StoryServicePoint) {
	p.tangibilityLock.Lock()
	defer p.tangibilityLock.Unlock()
	if !p.tangible {
		return
	}
	switch point.Kind {
	case serviceRespawn:
		sendDynamicMenu(p, respawnDeskMenu(p, point, ""))
	case serviceBuyer:
		sendDynamicMenu(p, buyerMenu(p, point, ""))
	case serviceDeparture:
		sendDynamicMenu(p, departureMenu(p, point, ""))
	case serviceBoard:
		sendDynamicMenu(p, boardMenu(p, point))
	case serviceStep:
		sendDynamicMenu(p, stepMenu(p, point, ""))
	case serviceTransfer:
		sendDynamicMenu(p, transferMenu(p, point, ""))
	case serviceJob:
		sendDynamicMenu(p, jobMenu(p, point, ""))
	}
}

func sendDynamicMenu(p *Player, menu Menu) {
	p.setMenu(menu.Name, menu)
	sendMenu(p, menu)
}

func respawnDeskMenu(p *Player, point StoryServicePoint, notice string) Menu {
	story := storyOf(p.world)
	team := p.getTeamNameSync()
	p.profileMu.Lock()
	current := p.currentFallbackLocked(story, team)
	p.profileMu.Unlock()
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2><p>Choose where you are reprinted if you die. Paying changes only the destination.</p>`, template.HTMLEscapeString(point.Label))
	if notice != "" {
		fmt.Fprintf(&info, `<p role="status"><strong>%s</strong></p>`, template.HTMLEscapeString(notice))
	}
	info.WriteString(`<table class="service-table"><tr><th>Service area</th><th>Fee</th></tr>`)
	links := []MenuLink{}
	for _, service := range story.Services {
		if !p.world.validLocation(service.Location) || !serviceAllowed(service, team) {
			continue
		}
		mark := ""
		if service.ID == current {
			mark = " · current"
		} else {
			id := service.ID
			links = append(links, MenuLink{Text: fmt.Sprintf("Reprint at %s · $%d", service.Label, service.Price), auth: atServicePoint(point), eventHandler: func(p *Player) {
				chosen, err := p.purchaseFallback(id)
				message := "Reprint destination set: " + chosen.Label + "."
				switch err {
				case errInsufficientFunds:
					message = fmt.Sprintf("Not enough credits for %s ($%d).", chosen.Label, chosen.Price)
				case errInvalidService:
					message = "That destination is unavailable."
				case errAlreadySelected:
					message = chosen.Label + " is already your destination."
				}
				sendDynamicMenu(p, respawnDeskMenu(p, point, message))
			}})
		}
		fmt.Fprintf(&info, `<tr><td>%s%s</td><td>$%d</td></tr>`, template.HTMLEscapeString(service.Label), mark, service.Price)
	}
	fmt.Fprintf(&info, `</table><p>Your credits: $%d</p>`, p.money.Load())
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}

func buyerMenu(p *Player, point StoryServicePoint, notice string) Menu {
	story := storyOf(p.world)
	bag := p.bagCopy()
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>%s</h2>`, template.HTMLEscapeString(point.Label))
	if notice != "" {
		fmt.Fprintf(&info, `<p role="status"><strong>%s</strong></p>`, template.HTMLEscapeString(notice))
	}
	info.WriteString(`<table class="service-table"><tr><th>Buying</th><th>Each</th><th>You carry</th></tr>`)
	links := []MenuLink{}
	for _, item := range story.Items {
		if item.Protected || item.Price < 1 {
			continue
		}
		carried := bagQuantity(bag, item.ID)
		fmt.Fprintf(&info, `<tr><td>%s</td><td>$%d</td><td>%d</td></tr>`, template.HTMLEscapeString(item.Name), item.Price, carried)
		if carried == 0 {
			continue
		}
		id := item.ID
		sell := func(quantity int) func(*Player) {
			return func(p *Player) {
				result := p.sellItem(id, quantity, point)
				message := "Nothing sold."
				if result.sold > 0 {
					item, _ := story.item(id)
					message = fmt.Sprintf("Sold %d %s for $%d.", result.sold, item.Name, result.sold*item.Price)
					if result.bonus != nil {
						message += fmt.Sprintf(" %s: +$%d.", result.bonus.Label, result.bonus.Credits)
					}
				}
				sendDynamicMenu(p, buyerMenu(p, point, message))
			}
		}
		links = append(links,
			MenuLink{Text: fmt.Sprintf("Sell 1 %s · $%d", item.Name, item.Price), auth: atServicePoint(point), eventHandler: sell(1)},
			MenuLink{Text: fmt.Sprintf("Sell all %s ×%d · $%d", item.Name, carried, carried*item.Price), auth: atServicePoint(point), eventHandler: sell(carried)})
	}
	fmt.Fprintf(&info, `</table><p>Your credits: $%d</p>`, p.money.Load())
	links = append(links, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "service", InfoHtml: template.HTML(info.String()), Links: links}
}

////////////////////////////////////////////////////////////
// Bag menu

func (p *Player) bagCopy() []ItemStack {
	p.profileMu.Lock()
	defer p.profileMu.Unlock()
	if active := p.profile.active(); active != nil {
		return append([]ItemStack(nil), active.Bag...)
	}
	return nil
}

func (p *Player) bagSummary() string {
	story := storyOf(p.world)
	if story == nil {
		return ""
	}
	return fmt.Sprintf("%d/%d", bagSlotsUsed(p.bagCopy()), story.bagSlots())
}

func openBagMenu(p *Player) {
	if storyOf(p.world) == nil {
		return
	}
	sendDynamicMenu(p, bagMenu(p, ""))
}

func bagMenu(p *Player, notice string) Menu {
	story := storyOf(p.world)
	p.profileMu.Lock()
	var bag []ItemStack
	var keepsakes []string
	if active := p.profile.active(); active != nil {
		bag, keepsakes = append(bag, active.Bag...), append(keepsakes, active.Keepsakes...)
	}
	p.profileMu.Unlock()
	var info strings.Builder
	fmt.Fprintf(&info, `<h2>Bag · %d/%d slots</h2>`, bagSlotsUsed(bag), story.bagSlots())
	if notice != "" {
		fmt.Fprintf(&info, `<p role="status"><strong>%s</strong></p>`, template.HTMLEscapeString(notice))
	}
	links := []MenuLink{}
	if len(bag) == 0 {
		info.WriteString(`<p>Empty. Walk over resources to collect them.</p>`)
	} else {
		info.WriteString(`<ul class="bag-list">`)
	}
	listed := map[string]bool{}
	for _, stack := range bag {
		item, _ := story.item(stack.Item)
		fmt.Fprintf(&info, `<li>%s ×%d</li>`, template.HTMLEscapeString(item.Name), stack.Quantity)
		if listed[stack.Item] {
			continue
		}
		listed[stack.Item] = true
		id, total := stack.Item, bagQuantity(bag, stack.Item)
		drop := func(quantity int) func(*Player) {
			return func(p *Player) {
				dropped := p.dropFromBag(id, quantity)
				sendDynamicMenu(p, bagMenu(p, fmt.Sprintf("Dropped %d %s.", dropped, item.Name)))
			}
		}
		links = append(links, MenuLink{Text: "Drop 1 " + item.Name, eventHandler: drop(1)})
		if total > 1 {
			links = append(links, MenuLink{Text: fmt.Sprintf("Drop all %s ×%d", item.Name, total), eventHandler: drop(total)})
		}
	}
	if len(bag) > 0 {
		info.WriteString(`</ul>`)
	}
	if len(keepsakes) > 0 {
		names := make([]string, 0, len(keepsakes))
		for _, id := range keepsakes {
			item, _ := story.item(id)
			names = append(names, template.HTMLEscapeString(item.Name))
		}
		fmt.Fprintf(&info, `<p>Quest items: %s<br><small>They take no bag space and cannot be sold or dropped. They are lost if this bloop dies.</small></p>`, strings.Join(names, ", "))
	}
	fmt.Fprintf(&info, `<p>Credits: $%d · Sell at a buyer in any shelter.</p>`, p.money.Load())
	links = append(links, MenuLink{Text: "Back", eventHandler: openPauseMenu}, MenuLink{Text: "Close", eventHandler: turnMenuOff})
	return Menu{Name: "bag", InfoHtml: template.HTML(info.String()), Links: links}
}
