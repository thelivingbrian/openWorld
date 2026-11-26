package main

import (
	"fmt"
	"strings"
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
	ID     string `json:"id"`
	Kind   string `json:"kind"` // respawn | buyer
	Label  string `json:"label"`
	Stage  string `json:"stage"`
	Y      int    `json:"y"`
	X      int    `json:"x"`
	Reward string `json:"reward,omitempty"` // buyer: unique bonus claimed on a profile's first sale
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
	if len(story.Items) > 64 || len(story.Services) > 32 || len(story.ServicePoints) > 128 || len(story.Rewards) > 64 || len(story.Fares) > 16 {
		return fmt.Errorf("story: too many items, services, service points, rewards or fares")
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
	occupied := map[WorldLocation]bool{}
	for _, point := range story.ServicePoints {
		if err := checkID("service point", point.ID); err != nil {
			return err
		}
		if err := label("service point", point.ID, point.Label); err != nil {
			return err
		}
		if point.Kind != serviceRespawn && point.Kind != serviceBuyer {
			return fmt.Errorf("story: service point %q kind must be respawn or buyer", point.ID)
		}
		location := WorldLocation{Stage: point.Stage, Y: point.Y, X: point.X}
		if err := validateWorldLocation(location, areas); err != nil {
			return fmt.Errorf("story: service point %q: %w", point.ID, err)
		}
		area := areas[point.Stage]
		if !area.Safe {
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
		if point.Reward != "" {
			if _, ok := story.reward(point.Reward); !ok || point.Kind != serviceBuyer {
				return fmt.Errorf("story: service point %q reward must reference a reward on a buyer", point.ID)
			}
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
