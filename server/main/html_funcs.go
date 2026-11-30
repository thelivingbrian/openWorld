package main

import (
	"bytes"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
)

////////////////////////////////////////////////////////////
// Quickswaps / screen

func emptyScreenBySize(height, width int) []byte {
	var buf bytes.Buffer
	err := tmpl.ExecuteTemplate(&buf, "player-screen", nil)
	if err != nil {
		panic(err)
	}

	return buf.Bytes()
}

func entireScreenAsSwaps(player *Player) []byte {
	currentTile := player.getTileSync()
	return swapsForTilesWithHighlights(currentTile.stage.tiles, duplicateMapOfHighlights(player))
}

func swapsForTilesWithHighlights(tiles [][]*Tile, highlights map[*Tile]bool) []byte {
	var buf bytes.Buffer
	for y := range tiles {
		for x := range tiles[y] {
			highlightColor := ""
			_, found := highlights[tiles[y][x]]
			if found {
				highlightColor = spaceHighlighter()
			}
			tileSwaps := swapsForTileWithHighlight(tiles[y][x], highlightColor)
			buf.WriteString(tileSwaps)
		}
	}
	return buf.Bytes()
}

func swapsForTileWithHighlight(tile *Tile, highlight string) string {
	svgtag := svgFromTile(tile)
	return fmt.Sprintf(tile.quickSwapTemplate, characterBox(tile), interactableBox(tile), svgtag, emptyWeatherBox(tile.y, tile.x, tile.stage.weather), oobHighlightBox(tile, highlight)) + gateSwap(tile)
}

func swapsForTileNoHighlight(tile *Tile) string {
	svgtag := svgFromTile(tile)
	return fmt.Sprintf(tile.quickSwapTemplate, characterBox(tile), interactableBox(tile), svgtag, emptyWeatherBox(tile.y, tile.x, tile.stage.weather), "") + gateSwap(tile)
}

////////////////////////////////////////////////////////////
// Player Information

type PlayerHUD struct {
	Username, Hearts string
	Team, Zone       string
	Health           int64
	Streak, Money    int64
	Boosts, Power    int
	Bag              string
}

func (receipt *LoginReceipt) HUD() PlayerHUD {
	record := receipt.LoginRequest.Record
	zone := "FRONTIER"
	if strings.Contains(record.StageName, "refuge") || strings.Contains(record.StageName, "cottage") {
		zone = "SAFE"
	}
	if strings.Contains(record.StageName, "annex") || strings.Contains(record.StageName, "solo") || strings.Contains(record.StageName, "duo") {
		zone = "PUZZLE"
	}
	return PlayerHUD{Username: record.Username, Hearts: record.HeartsFromRecord(), Money: record.Money, Health: record.Health, Team: teamLabel(record.Team), Zone: zone}
}

func divPlayerInformation(player *Player) string {
	var out bytes.Buffer
	hud := PlayerHUD{Username: player.username, Hearts: getHeartsFromHealth(player.health.Load()), Streak: player.killstreak.Load(), Money: player.money.Load(), Boosts: player.getBoostCountSync(), Power: player.actions.spaceStack.count(), Health: player.health.Load(), Team: teamLabel(player.getTeamNameSync()), Zone: zoneLabel(player), Bag: player.bagSummary()}
	if err := tmpl.ExecuteTemplate(&out, "player-hud", hud); err != nil {
		return ""
	}
	return out.String()
}

func playerInformation(player *Player) string {
	hearts := getHeartsFromHealth(player.health.Load())
	return fmt.Sprintf(`%s %s<br />%s | %s | %s&nbsp;%s`, player.username, hearts, spanStreak(player.killstreak.Load()), spanBoosts(player.getBoostCountSync()), spanMoney(player.money.Load()), spanPower(player.actions.spaceStack.count()))
}

func spanPower(quantity int) string {
	if quantity == 0 {
		return `<span id="power"></span>`
	} else {
		return fmt.Sprintf(`<span id="power"> 🗡️x%d</span>`, quantity)
	}
}

func spanStreak(quantity int64) string {
	return fmt.Sprintf(`<span id="streak" class="red">Streak %d</span>`, quantity)
}
func spanBoosts(quantity int) string {
	return fmt.Sprintf(`<span id="boosts" class="blue" title="Boosts">⚡ %d</span>`, quantity)
}
func spanMoney(quantity int64) string {
	return fmt.Sprintf(`<span id="money" class="dark-green">$ %d</span>`, quantity)
}

func getHeartsFromHealth(i int64) string {
	if i <= 0 {
		return ""
	}
	full := i / 50
	partial := i%50 > 0
	if full > 3 {
		if partial {
			return fmt.Sprintf("❤️x%d💔", full)
		}
		return fmt.Sprintf("❤️x%d", full)
	}
	out := strings.Repeat("❤️", int(full))
	if partial {
		out += "💔"
	}
	return out
}

/////////////////////////////////////////////
// Bottom Text

var (
	// Regular expression for *[color]
	wordRegex = regexp.MustCompile(`\*\[(.+?)\]`)

	// Regular expression for @[phrase|color]
	phraseColorRegex = regexp.MustCompile(`@\[(.+?)\|(.+?)\]`)

	// Regular expression for @[phrase|---]
	teamColorWildRegex = regexp.MustCompile(`@\[(.*?)\|---\]`)
)

func processStringForColors(input string) string {
	input = wordRegex.ReplaceAllString(input, `<strong class="$1-t">$1</strong>`)
	input = phraseColorRegex.ReplaceAllString(input, `<strong class="$2-t">$1</strong>`)
	return input
}

func divBottomInvalid(s string) string {
	return `
	<div id="bottom_text" hx-swap-oob="true">
		<p style='color:red'>	
			` + s + `  
		</p>
	</div>`
}

/////////////////////////////////////////////////////
// Boxes

func playerBoxSpecifc(y, x int, icon string) string {
	return fmt.Sprintf(`[~ id="Lp1" y="%d" x="%d" class="%s"]`, y, x, icon)
}

// Viewer-only position metadata; never broadcast with a tile's character art.
func focusBox(tile *Tile) string {
	return swapToken(tile.y, tile.x, "focus", "", "")
}

func characterBox(tile *Tile) string {
	characterIndicator := ""
	if ch := tile.getACharacter(); ch != nil {
		characterIndicator = ch.getIconSync()
	}
	return playerBoxSpecifc(tile.y, tile.x, characterIndicator)
}

func interactableBoxSpecific(y, x int, interactable *Interactable) string {
	indicator := ""
	if interactable != nil {
		indicator = interactable.cssClass
	}
	return fmt.Sprintf(`[~ id="Li1" y="%d" x="%d" class="%s"]`, y, x, indicator)
}

func interactableBox(tile *Tile) string {
	tile.interactableMutex.Lock()
	defer tile.interactableMutex.Unlock()
	indicator := ""
	if tile.interactable != nil {
		indicator = tile.interactable.cssClass
	}
	return fmt.Sprintf(`[~ id="Li1" y="%d" x="%d" class="%s"]`, tile.y, tile.x, indicator)
}

func emptyWeatherBox(y, x int, weather string) string {
	//  blue trsp20 for gloom
	return fmt.Sprintf(`[~ id="Lw1" y="%d" x="%d" class="%s"]`, y, x, weather)
}

// Return []byte
func highlightBoxesForPlayer(player *Player, tiles []*Tile) []byte {
	highlights := ""

	playerHighlightCopy := duplicateMapOfHighlights(player)
	for _, tile := range tiles {
		if tile == nil {
			continue
		}
		if tile.stage != player.getTileSync().stage {
			continue
		}

		_, shouldBeHighlighted := playerHighlightCopy[tile]
		if shouldBeHighlighted {
			highlights += oobHighlightBox(tile, spaceHighlighter())
			continue
		}

		highlights += oobHighlightBox(tile, "")
	}

	return []byte(highlights)
}

func duplicateMapOfHighlights(player *Player) map[*Tile]bool {
	player.actions.spaceHighlightMutex.Lock()
	defer player.actions.spaceHighlightMutex.Unlock()
	original := player.actions.spaceHighlights
	duplicate := make(map[*Tile]bool, len(original))
	for key, value := range original {
		duplicate[key] = value
	}
	return duplicate
}

func oobHighlightBox(tile *Tile, cssClass string) string {
	template := `[~ id="Lt1" y="%d" x="%d" class="%s"]`
	return fmt.Sprintf(template, tile.y, tile.x, cssClass)
}

func weatherBox(tile *Tile, cssClass string) string {
	template := `[~ id="Lw1" y="%d" x="%d" class="%s"]`
	return fmt.Sprintf(template, tile.y, tile.x, cssClass)
}

func svgFromTile(tile *Tile) string {
	tile.itemMutex.Lock()
	defer tile.itemMutex.Unlock()

	template := `[~ id="Ls1" y="%d" x="%d" class="%s"]`

	classes := ""
	if tile.powerUp != nil {
		classes += "svgRed "
	}
	if tile.money != 0 {
		classes += "svgGreen "
	}
	if tile.boosts != 0 {
		classes += "svgBlue "
	}
	shown := map[string]bool{}
	for _, pickup := range tile.pickups {
		if !shown[pickup.color] && len(shown) < 2 {
			shown[pickup.color] = true
			classes += "item-" + pickup.color + " "
		}
	}

	return fmt.Sprintf(template, tile.y, tile.x, classes)
}

///////////////////////////////////////////
// Colors

func spaceHighlighter() string {
	// constant instead.
	return "trsp50 salmon"
}

func randomFieryColor() string {
	randN := rand.Intn(4)
	if randN < 1 {
		return "yellow"
	}
	if randN < 2 {
		return "orange"
	}
	return "red"
}

///////////////////////////////////////////////////////////
// Divs

func divModalDisabled() string {
	return `
	<div id="modal_background">
		
	</div>
	`
}

func divInput() string {
	// uses ws bypass to function
	return `[~ id="dpad" y="" x="" class="container"][~ id="dpad-shift" y="" x="" class="container hidden"]`
}

func divInputShift() string {
	// uses ws bypass to function
	return `[~ id="dpad" y="" x="" class="container hidden"][~ id="dpad-shift" y="" x="" class="container"]`
}

func divInputDisabled() string {
	return `
	<div id="input">

	</div>
`
}

func divLogOutResume(text, domain string) []byte {
	var buf bytes.Buffer
	data := struct {
		Text   string
		Domain string
	}{
		Text:   text,
		Domain: domain,
	}
	tmpl.ExecuteTemplate(&buf, "log-out", data)
	return buf.Bytes()
}
