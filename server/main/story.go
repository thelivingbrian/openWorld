package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// StoryConfig is the optional story-mode section of manifest.json. Worlds
// without it keep their existing behavior; every number is authored data so
// economy tuning never requires a code release.
type StoryConfig struct {
	Enabled                bool                `json:"enabled"`
	BagSlots               int                 `json:"bagSlots,omitempty"`
	StartingCredits        int64               `json:"startingCredits,omitempty"`
	DeathCreditDropPercent int                 `json:"deathCreditDropPercent,omitempty"`
	DropLifetimeSeconds    int                 `json:"dropLifetimeSeconds,omitempty"`
	FriendlyFire           bool                `json:"friendlyFire,omitempty"`
	Items                  []StoryItem         `json:"items,omitempty"`
	Services               []StoryService      `json:"services,omitempty"`
	ServicePoints          []StoryServicePoint `json:"servicePoints,omitempty"`
	Rewards                []StoryReward       `json:"rewards,omitempty"`
	Fares                  []StoryFare         `json:"fares,omitempty"`
	Regions                []StoryRegion       `json:"regions,omitempty"`
	Routes                 []StoryRoute        `json:"routes,omitempty"`
	Jobs                   []StoryJob          `json:"jobs,omitempty"`
	Announcements          []StoryAnnouncement `json:"announcements,omitempty"`
	OfferItems             []string            `json:"offerItems,omitempty"` // quest items one body must hold for the hotel offer
	ShowDeaths             string              `json:"showDeaths,omitempty"` // always | after-hotel (default) | never
}

// A region is a named place on the explored-regions map. It may span several
// stages; its ID stays stable when names or stages change.
type StoryRegion struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Stages      []string `json:"stages"`
	Safety      string   `json:"safety"` // safe | contested | mixed
	Services    []string `json:"services,omitempty"`
	X           int      `json:"x"` // map position, 0–100
	Y           int      `json:"y"`
}

// A route is a bookable teleport between regions. Cheap service consumes the
// original at departure; standard service holds it in a waiting room until the
// arrival is confirmed. Unavailable routes are shown but cannot be booked.
type StoryRoute struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	From        string         `json:"from"`
	To          string         `json:"to"`
	Class       string         `json:"class"` // cheap | standard
	Price       int            `json:"price"`
	Destination WorldLocation  `json:"destination"`
	WaitingRoom *WorldLocation `json:"waitingRoom,omitempty"`
	Operator    string         `json:"operator,omitempty"`
	Requirement string         `json:"requirement,omitempty"`
	Unavailable bool           `json:"unavailable,omitempty"`
}

// A job awards one protected item to a body that does the work at its job
// point: delivering carried items, and/or leaving interactables in place.
type StoryJob struct {
	ID           string           `json:"id"`
	Label        string           `json:"label"`
	Brief        string           `json:"brief"`
	Item         string           `json:"item"`
	Deliver      []ItemStack      `json:"deliver,omitempty"`
	Placed       []JobTile        `json:"placed,omitempty"`
	Reset        []JobTile        `json:"reset,omitempty"` // returned to their authored tile after an award or on request
	Obstructions *JobObstructions `json:"obstructions,omitempty"`
}

type JobObstructions struct {
	Stage string        `json:"stage"`
	Keep  int           `json:"keep"`
	Spots []PuzzlePoint `json:"spots"`
}

type JobTile struct {
	Name  string `json:"name"`
	State string `json:"state,omitempty"`
	Stage string `json:"stage"`
	Y     int    `json:"y"`
	X     int    `json:"x"`
}

type StoryAnnouncement struct {
	Stages          []string `json:"stages"`
	IntervalSeconds int      `json:"intervalSeconds"`
	Messages        []string `json:"messages"`
}

type StoryItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Stack       int    `json:"stack,omitempty"`
	Price       int    `json:"price,omitempty"`
	Protected   bool   `json:"protected,omitempty"`
	Description string `json:"description,omitempty"`
}

// A service is a selectable reprint destination. Teams lists the starting
// roles that use it by default; an empty list means purchase-only.
type StoryService struct {
	ID       string        `json:"id"`
	Label    string        `json:"label"`
	Region   string        `json:"region"`
	Location WorldLocation `json:"location"`
	Price    int           `json:"price"`
	Teams    []string      `json:"teams,omitempty"`
}

type StoryServicePoint struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // respawn | buyer | departure | board | step | transfer | job
	Label    string   `json:"label"`
	Stage    string   `json:"stage"`
	Y        int      `json:"y"`
	X        int      `json:"x"`
	Reward   string   `json:"reward,omitempty"`   // buyer: unique bonus claimed on a profile's first sale
	Routes   []string `json:"routes,omitempty"`   // departure: booked here; board: listed
	Reveals  []string `json:"reveals,omitempty"`  // board, step: regions heard of here
	Text     string   `json:"text,omitempty"`     // board, step: copy; blank lines separate paragraphs
	Action   string   `json:"action,omitempty"`   // step: label of the button recording the step
	Requires []string `json:"requires,omitempty"` // transfer: steps completed during this wait
	Job      string   `json:"job,omitempty"`
}

type StoryReward struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Credits  int    `json:"credits,omitempty"`
	Keepsake string `json:"keepsake,omitempty"`
}

// Fares are displayed so departure costs are a visible promise; booking
// belongs to the station milestone.
type StoryFare struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Price int    `json:"price"`
}

const (
	defaultBagSlots         = 8
	defaultStack            = 20
	defaultDropPercent      = 50
	defaultDropLifetimeSecs = 120
	serviceRespawn          = "respawn"
	serviceBuyer            = "buyer"
	serviceDeparture        = "departure"
	serviceBoard            = "board"
	serviceStep             = "step"
	serviceTransfer         = "transfer"
	serviceJob              = "job"
	routeCheap              = "cheap"
	routeStandard           = "standard"
)

func (s *StoryConfig) bagSlots() int {
	if s == nil || s.BagSlots < 1 {
		return defaultBagSlots
	}
	return s.BagSlots
}

func (s *StoryConfig) dropPercent() int {
	if s == nil || s.DeathCreditDropPercent < 1 {
		return defaultDropPercent
	}
	return min(s.DeathCreditDropPercent, 100)
}

func (s *StoryConfig) dropLifetimeSeconds() int {
	if s == nil || s.DropLifetimeSeconds < 1 {
		return defaultDropLifetimeSecs
	}
	return s.DropLifetimeSeconds
}

func (s *StoryConfig) item(id string) (StoryItem, bool) {
	if s == nil {
		return StoryItem{}, false
	}
	for _, item := range s.Items {
		if item.ID == id {
			if item.Stack < 1 {
				item.Stack = defaultStack
			}
			return item, true
		}
	}
	return StoryItem{}, false
}

func (s *StoryConfig) service(id string) (StoryService, bool) {
	if s == nil {
		return StoryService{}, false
	}
	for _, service := range s.Services {
		if service.ID == id {
			return service, true
		}
	}
	return StoryService{}, false
}

func (s *StoryConfig) teamService(team string) (StoryService, bool) {
	if s == nil {
		return StoryService{}, false
	}
	for _, service := range s.Services {
		for _, candidate := range service.Teams {
			if candidate == team {
				return service, true
			}
		}
	}
	return StoryService{}, false
}

func (s *StoryConfig) reward(id string) (StoryReward, bool) {
	if s == nil {
		return StoryReward{}, false
	}
	for _, reward := range s.Rewards {
		if reward.ID == id {
			return reward, true
		}
	}
	return StoryReward{}, false
}

func (s *StoryConfig) route(id string) (StoryRoute, bool) {
	if s == nil {
		return StoryRoute{}, false
	}
	for _, route := range s.Routes {
		if route.ID == id {
			return route, true
		}
	}
	return StoryRoute{}, false
}

func (s *StoryConfig) region(id string) (StoryRegion, bool) {
	if s == nil {
		return StoryRegion{}, false
	}
	for _, region := range s.Regions {
		if region.ID == id {
			return region, true
		}
	}
	return StoryRegion{}, false
}

func (s *StoryConfig) job(id string) (StoryJob, bool) {
	if s == nil {
		return StoryJob{}, false
	}
	for _, job := range s.Jobs {
		if job.ID == id {
			return job, true
		}
	}
	return StoryJob{}, false
}

func (s *StoryConfig) servicePoint(id string) (StoryServicePoint, bool) {
	if s == nil {
		return StoryServicePoint{}, false
	}
	for _, point := range s.ServicePoints {
		if point.ID == id {
			return point, true
		}
	}
	return StoryServicePoint{}, false
}

// regionOf names the region containing a stage, or "" when it is unmapped.
func (s *StoryConfig) regionOf(stage string) string {
	if s == nil {
		return ""
	}
	for _, region := range s.Regions {
		for _, candidate := range region.Stages {
			if candidate == stage {
				return region.ID
			}
		}
	}
	return ""
}

func (s *StoryConfig) deathsVisible(checkpoints map[string]time.Time) bool {
	switch s.ShowDeaths {
	case "always":
		return true
	case "never":
		return false
	}
	_, ok := checkpoints["hotel-arrival"]
	return ok
}

func storyEnabled(world *World) bool {
	return world != nil && world.config != nil && world.config.manifest.Story != nil && world.config.manifest.Story.Enabled
}

func storyOf(world *World) *StoryConfig {
	if !storyEnabled(world) {
		return nil
	}
	return world.config.manifest.Story
}

func validateStory(manifest WorldManifest, areas map[string]Area) error {
	story := manifest.Story
	if story == nil {
		for _, rule := range manifest.Spawns {
			if rule.Kind == "item" {
				return fmt.Errorf("spawn %q: item spawns require story items", rule.ID)
			}
		}
		return nil
	}
	if story.BagSlots < 0 || story.BagSlots > 32 || story.StartingCredits < 0 || story.StartingCredits > 1000000 ||
		story.DeathCreditDropPercent < 0 || story.DeathCreditDropPercent > 100 || story.DropLifetimeSeconds < 0 || story.DropLifetimeSeconds > 3600 {
		return fmt.Errorf("story: bag slots 0–32, starting credits 0–1000000, drop percent 0–100 and drop lifetime 0–3600 required")
	}
	if story.ShowDeaths != "" && story.ShowDeaths != "always" && story.ShowDeaths != "after-hotel" && story.ShowDeaths != "never" {
		return fmt.Errorf("story: showDeaths must be always, after-hotel or never")
	}
	if len(story.Items) > 64 || len(story.Services) > 32 || len(story.ServicePoints) > 128 || len(story.Rewards) > 64 || len(story.Fares) > 16 ||
		len(story.Regions) > 64 || len(story.Routes) > 128 || len(story.Jobs) > 64 || len(story.Announcements) > 32 || len(story.OfferItems) > 8 {
		return fmt.Errorf("story: too many items, services, service points, rewards, fares, regions, routes, jobs, announcements or offer items")
	}
	seen := map[string]bool{}
	checkID := func(kind, id string) error {
		if !paletteNamePattern.MatchString(id) || seen[kind+id] {
			return fmt.Errorf("story: invalid or duplicate %s ID %q", kind, id)
		}
		seen[kind+id] = true
		return nil
	}
	label := func(kind, id, value string) error {
		if strings.TrimSpace(value) == "" || len(value) > 80 {
			return fmt.Errorf("story: %s %q needs a label of at most 80 characters", kind, id)
		}
		return nil
	}
	for _, item := range story.Items {
		if err := checkID("item", item.ID); err != nil {
			return err
		}
		if err := label("item", item.ID, item.Name); err != nil {
			return err
		}
		if !paletteNamePattern.MatchString(item.Color) || item.Stack < 0 || item.Stack > 999 || item.Price < 0 || item.Price > 100000 || len(item.Description) > 300 {
			return fmt.Errorf("story: item %q needs a palette color, stack 0–999 and price 0–100000", item.ID)
		}
		if item.Protected && item.Price != 0 {
			return fmt.Errorf("story: protected item %q cannot be sold", item.ID)
		}
	}
	teams := map[string]bool{}
	for _, team := range manifest.Teams {
		teams[team.ID] = true
	}
	defaults := map[string]string{}
	for _, service := range story.Services {
		if err := checkID("service", service.ID); err != nil {
			return err
		}
		if err := label("service", service.ID, service.Label); err != nil {
			return err
		}
		if err := validateWorldLocation(service.Location, areas); err != nil {
			return fmt.Errorf("story: service %q: %w", service.ID, err)
		}
		if service.Price < 0 || service.Price > 100000 || len(service.Region) > 40 {
			return fmt.Errorf("story: service %q price 0–100000 and region of at most 40 characters", service.ID)
		}
		for _, team := range service.Teams {
			if !teams[team] {
				return fmt.Errorf("story: service %q references unknown team %q", service.ID, team)
			}
			if previous, ok := defaults[team]; ok {
				return fmt.Errorf("story: team %q starts at both %q and %q", team, previous, service.ID)
			}
			defaults[team] = service.ID
		}
	}
	if story.Enabled {
		for team := range teams {
			if defaults[team] == "" {
				return fmt.Errorf("story: team %q has no default service", team)
			}
		}
	}
	for _, reward := range story.Rewards {
		if err := checkID("reward", reward.ID); err != nil {
			return err
		}
		if err := label("reward", reward.ID, reward.Label); err != nil {
			return err
		}
		if reward.Credits < 0 || reward.Credits > 100000 {
			return fmt.Errorf("story: reward %q credits 0–100000", reward.ID)
		}
		if reward.Keepsake != "" {
			if item, ok := story.item(reward.Keepsake); !ok || !item.Protected {
				return fmt.Errorf("story: reward %q keepsake must be a protected item", reward.ID)
			}
		}
	}
	if err := validateStoryPlaces(story, areas, checkID, label); err != nil {
		return err
	}
	occupied := map[WorldLocation]bool{}
	steps := map[string]string{} // step point → stage
	for _, point := range story.ServicePoints {
		if point.Kind == serviceStep {
			steps[point.ID] = point.Stage
		}
	}
	for _, point := range story.ServicePoints {
		if err := checkID("service point", point.ID); err != nil {
			return err
		}
		if err := label("service point", point.ID, point.Label); err != nil {
			return err
		}
		location := WorldLocation{Stage: point.Stage, Y: point.Y, X: point.X}
		if err := validateWorldLocation(location, areas); err != nil {
			return fmt.Errorf("story: service point %q: %w", point.ID, err)
		}
		area := areas[point.Stage]
		if !area.Safe && point.Kind != serviceJob {
			return fmt.Errorf("story: service point %q must be in a safe stage", point.ID)
		}
		for _, transport := range area.Transports {
			if transport.SourceY == point.Y && transport.SourceX == point.X {
				return fmt.Errorf("story: service point %q overlaps a transport", point.ID)
			}
		}
		if occupied[location] {
			return fmt.Errorf("story: service point %q overlaps another service point", point.ID)
		}
		occupied[location] = true
		if len(point.Text) > 1200 || len(point.Action) > 60 || len(point.Routes) > 16 || len(point.Reveals) > 16 || len(point.Requires) > 8 {
			return fmt.Errorf("story: service point %q text, action, routes, reveals or requirements too long", point.ID)
		}
		if point.Reward != "" {
			if _, ok := story.reward(point.Reward); !ok || point.Kind != serviceBuyer {
				return fmt.Errorf("story: service point %q reward must reference a reward on a buyer", point.ID)
			}
		}
		for _, id := range point.Reveals {
			if _, ok := story.region(id); !ok {
				return fmt.Errorf("story: service point %q reveals unknown region %q", point.ID, id)
			}
		}
		here := story.regionOf(point.Stage)
		switch point.Kind {
		case serviceRespawn, serviceBuyer:
		case serviceDeparture, serviceBoard:
			for _, id := range point.Routes {
				route, ok := story.route(id)
				if !ok {
					return fmt.Errorf("story: service point %q lists unknown route %q", point.ID, id)
				}
				if point.Kind == serviceDeparture && route.From != here {
					return fmt.Errorf("story: departure %q offers route %q that does not leave its region", point.ID, id)
				}
			}
			if point.Kind == serviceDeparture && len(point.Routes) == 0 {
				return fmt.Errorf("story: departure %q needs routes", point.ID)
			}
		case serviceStep:
			if strings.TrimSpace(point.Text) == "" {
				return fmt.Errorf("story: step %q needs text", point.ID)
			}
		case serviceTransfer:
			waits := false
			for _, route := range story.Routes {
				waits = waits || (route.WaitingRoom != nil && route.WaitingRoom.Stage == point.Stage)
			}
			if !waits {
				return fmt.Errorf("story: transfer %q is not in a waiting room", point.ID)
			}
			for _, id := range point.Requires {
				if steps[id] != point.Stage {
					return fmt.Errorf("story: transfer %q requires %q, which is not a step in its waiting room", point.ID, id)
				}
			}
		case serviceJob:
			if _, ok := story.job(point.Job); !ok {
				return fmt.Errorf("story: job point %q references unknown job %q", point.ID, point.Job)
			}
		default:
			return fmt.Errorf("story: service point %q has unknown kind %q", point.ID, point.Kind)
		}
	}
	for _, fare := range story.Fares {
		if err := checkID("fare", fare.ID); err != nil {
			return err
		}
		if err := label("fare", fare.ID, fare.Label); err != nil {
			return err
		}
		if fare.Price < 0 || fare.Price > 10000000 {
			return fmt.Errorf("story: fare %q price 0–10000000", fare.ID)
		}
	}
	for _, rule := range manifest.Spawns {
		if rule.Kind != "item" {
			continue
		}
		item, ok := story.item(rule.Item)
		if !ok {
			return fmt.Errorf("spawn %q: unknown item %q", rule.ID, rule.Item)
		}
		if rule.Amount < 1 || rule.Amount > item.Stack {
			return fmt.Errorf("spawn %q: item quantity must be 1–%d", rule.ID, item.Stack)
		}
	}
	return nil
}

// validateStoryPlaces checks the map, travel, jobs and announcements.
func validateStoryPlaces(story *StoryConfig, areas map[string]Area, checkID func(kind, id string) error, label func(kind, id, value string) error) error {
	claimed := map[string]string{}
	for _, region := range story.Regions {
		if err := checkID("region", region.ID); err != nil {
			return err
		}
		if err := label("region", region.ID, region.Name); err != nil {
			return err
		}
		if region.Safety != "safe" && region.Safety != "contested" && region.Safety != "mixed" {
			return fmt.Errorf("story: region %q safety must be safe, contested or mixed", region.ID)
		}
		if len(region.Description) > 300 || len(region.Services) > 8 || len(region.Stages) > 32 || region.X < 0 || region.X > 100 || region.Y < 0 || region.Y > 100 {
			return fmt.Errorf("story: region %q description, services, stages or position out of range", region.ID)
		}
		for _, stage := range region.Stages {
			if _, ok := areas[stage]; !ok {
				return fmt.Errorf("story: region %q has unknown stage %q", region.ID, stage)
			}
			if other, taken := claimed[stage]; taken {
				return fmt.Errorf("story: stage %q is in regions %q and %q", stage, other, region.ID)
			}
			claimed[stage] = region.ID
		}
	}
	for _, route := range story.Routes {
		if err := checkID("route", route.ID); err != nil {
			return err
		}
		if err := label("route", route.ID, route.Label); err != nil {
			return err
		}
		_, from := story.region(route.From)
		_, to := story.region(route.To)
		if !from || !to || route.From == route.To {
			return fmt.Errorf("story: route %q must join two known regions", route.ID)
		}
		if route.Class != routeCheap && route.Class != routeStandard {
			return fmt.Errorf("story: route %q class must be cheap or standard", route.ID)
		}
		if route.Price < 0 || route.Price > 10000000 || len(route.Operator) > 60 || len(route.Requirement) > 120 {
			return fmt.Errorf("story: route %q price 0–10000000, operator and requirement text limited", route.ID)
		}
		if route.Unavailable {
			continue
		}
		if err := validateWorldLocation(route.Destination, areas); err != nil {
			return fmt.Errorf("story: route %q destination: %w", route.ID, err)
		}
		if story.regionOf(route.Destination.Stage) != route.To {
			return fmt.Errorf("story: route %q destination is outside region %q", route.ID, route.To)
		}
		if (route.Class == routeStandard) != (route.WaitingRoom != nil) {
			return fmt.Errorf("story: route %q: standard service, and only standard service, needs a waiting room", route.ID)
		}
		if route.WaitingRoom != nil {
			if err := validateWorldLocation(*route.WaitingRoom, areas); err != nil {
				return fmt.Errorf("story: route %q waiting room: %w", route.ID, err)
			}
			if !areas[route.WaitingRoom.Stage].Safe {
				return fmt.Errorf("story: route %q waiting room must be safe", route.ID)
			}
		}
	}
	for _, job := range story.Jobs {
		if err := checkID("job", job.ID); err != nil {
			return err
		}
		if err := label("job", job.ID, job.Label); err != nil {
			return err
		}
		if item, ok := story.item(job.Item); !ok || !item.Protected {
			return fmt.Errorf("story: job %q must award a protected item", job.ID)
		}
		if len(job.Brief) > 600 || len(job.Deliver) > 8 || len(job.Placed) > 8 || len(job.Reset) > 8 {
			return fmt.Errorf("story: job %q needs a brief of at most 600 characters and at most 8 deliveries, placements or resets", job.ID)
		}
		for _, stack := range job.Deliver {
			if item, ok := story.item(stack.Item); !ok || item.Protected || stack.Quantity < 1 || stack.Quantity > item.Stack*story.bagSlots() {
				return fmt.Errorf("story: job %q delivery of %q must be an ordinary item that fits in a bag", job.ID, stack.Item)
			}
		}
		for _, list := range [][]JobTile{job.Placed, job.Reset} {
			for _, t := range list {
				area, ok := areas[t.Stage]
				if !ok || t.Y < 0 || t.Y >= len(area.Tiles) || t.X < 0 || t.X >= len(area.Tiles[t.Y]) || t.Name == "" {
					return fmt.Errorf("story: job %q tile %s (%d, %d) is invalid", job.ID, t.Stage, t.X, t.Y)
				}
			}
		}
		for _, t := range job.Reset {
			area := areas[t.Stage]
			if t.Y >= len(area.Interactables) || t.X >= len(area.Interactables[t.Y]) || area.Interactables[t.Y][t.X] == nil || area.Interactables[t.Y][t.X].Name != t.Name {
				return fmt.Errorf("story: job %q resets %q, which is not authored at %s (%d, %d)", job.ID, t.Name, t.Stage, t.X, t.Y)
			}
		}
		if obs := job.Obstructions; obs != nil {
			area, ok := areas[obs.Stage]
			if !ok || obs.Keep < 0 || obs.Keep > len(obs.Spots) || len(obs.Spots) > 32 {
				return fmt.Errorf("story: job %q obstructions invalid", job.ID)
			}
			for _, spot := range obs.Spots {
				if spot.Y < 0 || spot.Y >= len(area.Tiles) || spot.X < 0 || spot.X >= len(area.Tiles[spot.Y]) {
					return fmt.Errorf("story: job %q obstruction (%d, %d) out of bounds", job.ID, spot.X, spot.Y)
				}
			}
		}
	}
	for _, a := range story.Announcements {
		if len(a.Stages) == 0 || len(a.Stages) > 16 || a.IntervalSeconds < 15 || a.IntervalSeconds > 3600 || len(a.Messages) == 0 || len(a.Messages) > 16 {
			return fmt.Errorf("story: announcements need 1–16 stages and messages, every 15–3600 seconds")
		}
		for _, stage := range a.Stages {
			if _, ok := areas[stage]; !ok {
				return fmt.Errorf("story: announcement stage %q is unknown", stage)
			}
		}
		for _, message := range a.Messages {
			if strings.TrimSpace(message) == "" || len(message) > 160 {
				return fmt.Errorf("story: announcements must be 1–160 characters")
			}
		}
	}
	for i, id := range story.OfferItems {
		if item, ok := story.item(id); !ok || !item.Protected || slices.Contains(story.OfferItems[i+1:], id) {
			return fmt.Errorf("story: offer item %q must be a distinct protected item", id)
		}
	}
	return nil
}
