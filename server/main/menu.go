package main

import (
	"bytes"
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"sync"
)

type SyncMenuList struct {
	sync.Mutex
	menues map[string]Menu
}

type Menu struct {
	Name       string
	CssClass   string
	InfoHtml   template.HTML
	Links      []MenuLink
	ScriptHtml string
}

type MenuLink struct {
	Text         string
	eventHandler func(*Player)
	auth         func(*Player) bool
}

/////////////////////////////////////////////////////
// Default menus

var pauseMenu = Menu{
	Name:     "pause",
	CssClass: "",
	InfoHtml: "",
	Links: []MenuLink{
		{Text: "Resume", eventHandler: turnMenuOff, auth: nil},
		{Text: "You", eventHandler: openStatsMenu, auth: nil},
		{Text: "Bag", eventHandler: openBagMenu, auth: hasStory},
		{Text: "How to play", eventHandler: openHelp},
		{Text: "Reset chamber (everyone agrees)", eventHandler: turnMenuOffAnd(requestPuzzleReset), auth: inPuzzle},
		{Text: "Map", eventHandler: openMapMenu, auth: nil},
		{Text: "Respawn", eventHandler: openRespawnMenu, auth: excludeSpecialStages},
		{Text: "Quit", eventHandler: Quit, auth: nil},
	},
}
var mapMenu = Menu{
	Name:     "map",
	CssClass: "",
	InfoHtml: "",
	Links: []MenuLink{
		{Text: "Back", eventHandler: openPauseMenu, auth: nil},
		{Text: "Close", eventHandler: turnMenuOff, auth: nil},
	},
}
var statsMenu = Menu{
	Name:     "stats",
	CssClass: "",
	InfoHtml: `<h2>Stat population error.</h2>`,
	Links: []MenuLink{
		{Text: "Accomplishments", eventHandler: openAccomplishmentsMenu, auth: nil},
		{Text: "Back", eventHandler: openPauseMenu, auth: nil},
		{Text: "Close", eventHandler: turnMenuOff, auth: nil},
	},
}

var respawnMenu = Menu{
	Name:     "respawn",
	CssClass: "",
	InfoHtml: "<h3>Are you sure? (you will die)</h3>",
	Links: []MenuLink{
		{Text: "Yes", eventHandler: turnMenuOffAnd(handleDeath), auth: excludeSpecialStages},
		{Text: "No", eventHandler: openPauseMenu, auth: nil},
	},
}

var accomplishmentsMenu = Menu{
	Name:     "accomplishments",
	CssClass: "",
	InfoHtml: `<h2>Accomplishment population error.</h2>`,
	Links: []MenuLink{
		{Text: "Back", eventHandler: openStatsMenu, auth: nil},
		{Text: "Close", eventHandler: turnMenuOff, auth: nil},
	},
}

var skipTutorialMenu = Menu{
	Name:     "skip",
	CssClass: "",
	InfoHtml: `<h2>Would you like a tutorial?</h2>`,
	Links: []MenuLink{
		{Text: "Yes", eventHandler: turnMenuOffAnd(resendText), auth: nil},
		{Text: "No", eventHandler: skipTutorial, auth: nil},
	},
}

/////////////////////////////////////////////////////
// Player Menues

func (menuList *SyncMenuList) setMenu(name string, menu Menu) {
	menuList.Lock()
	defer menuList.Unlock()
	menuList.menues[name] = menu
}

func (menuList *SyncMenuList) getMenu(name string) (Menu, bool) {
	menuList.Lock()
	defer menuList.Unlock()
	menu, ok := menuList.menues[name]
	return menu, ok
}

//////////////////////////////////////////////////////
// Menu send

func turnMenuOnByName(p *Player, menuName string) {
	menu, ok := p.getMenu(menuName)
	if ok {
		sendMenu(p, menu)
	}
}

func sendMenu(p *Player, menu Menu) {
	var buf bytes.Buffer
	err := tmpl.ExecuteTemplate(&buf, "menu", menu)
	if err != nil {
		logger.Error().Err(err).Msg("sendMenu Error")
	}
	buf.WriteString(divInputDisabled())
	p.updates <- buf.Bytes()
}

/////////////////////////////////////////////////////
// Menu Controls

func (m *Menu) attemptClick(p *Player, e PlayerSocketEvent) {
	i, err := strconv.Atoi(e.Arg0)
	if err != nil {
		logger.Error().Err(err).Msg("attemptClick Error")
		return
	}
	if i < 0 || i >= len(m.Links) {
		logger.Warn().Msg("Invalid index")
		return
	}
	auth := m.Links[i].auth
	handler := m.Links[i].eventHandler
	if handler != nil && (auth == nil || auth(p)) {
		handler(p)
	}
}

func menuUp(p *Player, event PlayerSocketEvent) {
	menu, ok := p.getMenu(event.MenuName)
	if ok {
		updateOne(menu.menuSelectUp(event.Arg0), p)
	}
}

func (menu *Menu) menuSelectUp(index string) string {
	i, err := strconv.Atoi(index)
	if err != nil {
		return ""
	}
	if len(menu.Links) <= 1 {
		return ""
	}
	return menu.unselectedLinkAt(i) + menu.selectedLinkAt(i-1)
}

func menuDown(p *Player, event PlayerSocketEvent) {
	menu, ok := p.getMenu(event.MenuName)
	if ok {
		updateOne(menu.menuSelectDown(event.Arg0), p)
	}
}

func (menu *Menu) menuSelectDown(index string) string {
	i, err := strconv.Atoi(index)
	if err != nil {
		return ""
	}
	if len(menu.Links) <= 1 {
		return ""
	}
	return menu.unselectedLinkAt(i) + menu.selectedLinkAt(i+1)
}

// view updates
func (m *Menu) selectedLinkAt(i int) string {
	index := mod(i, len(m.Links))
	out := `
	<input id="menu_selected_index" type="hidden" name="arg0" value="%d" />
	<a id="menulink_%s_%d" class="selected" href="#"> %s </a><br />`
	return fmt.Sprintf(out, index, m.Name, index, m.Links[index].Text)
}

func (m *Menu) unselectedLinkAt(i int) string {
	index := mod(i, len(m.Links))
	out := `<a id="menulink_%s_%d" href="#"> %s </a><br />`
	return fmt.Sprintf(out, m.Name, index, m.Links[index].Text)
}

func mod(i, n int) int {
	return ((i % n) + n) % n
}

////////////////////////////////////////////////////////////////////////
// Menu Event Handlers

func turnMenuOff(p *Player) {
	var buffer bytes.Buffer
	buffer.Write([]byte(divModalDisabled()))
	tmpl.ExecuteTemplate(&buffer, "input", nil)
	sendUpdate(p, buffer.Bytes())
}
func turnMenuOffAnd(f func(*Player)) func(*Player) {
	return func(p *Player) {
		turnMenuOff(p)
		f(p)
	}
}

func Quit(p *Player) {
	sendUpdate(p, divLogOutResume("Log out success!", p.world.config.domainName))
	p.closeConnectionSync() // This will initiate log out
}

func openImageMapMenu(p *Player) {
	var buf bytes.Buffer
	copy := mapMenu
	mapId := p.getTileSync().stage.mapId
	if mapId != "" {
		mapPath := p.world.config.domainName + "/images/" + mapId
		if area, ok := p.world.config.mapAreas[p.getTileSync().stage.name]; ok {
			copy.InfoHtml = template.HTML(fmt.Sprintf(`<div class="world-map"><img src="%s" width="100%%" alt="map of space" /><span class="world-map-current" style="top:%.4f%%;left:%.4f%%;width:%.4f%%;height:%.4f%%"></span></div>`, mapPath, area.Top, area.Left, area.Width, area.Height))
		} else {
			copy.InfoHtml = template.HTML(`<img src="` + mapPath + `" width="100%" alt="map of space" />`)
		}
	} else {
		copy.InfoHtml = `<h2>unavailable</h2>`

	}
	err := tmpl.ExecuteTemplate(&buf, "menu", copy)
	if err != nil {
		logger.Error().Err(err).Msg("Map Menu Error")
	}

	p.updates <- buf.Bytes()
}

func openPauseMenu(p *Player) {
	turnMenuOnByName(p, "pause")
}

func openStatsMenu(p *Player) {
	menu, _ := p.getMenu("stats")
	menu.InfoHtml = createInfoHtmlForPlayer(p)
	sendMenu(p, menu)
}

func createInfoHtmlForPlayer(p *Player) template.HTML {
	if storyEnabled(p.world) {
		return storyStatsHtml(p)
	}
	htmlContent := fmt.Sprintf(
		`<div class="player-stats">
			<p><strong>  Total  </strong></p>
			<p>&#9656;Goals: %d</p>
			<p>&#9656;Player Kills: %d</p>
			<p>&#9656;NPC Kills: %d</p>
			<p>&#9656;Deaths: %d</p>
			<br />
			<p><strong>  Highest  </strong></p>
			<p>&#9656;Streak: %d</p>
			<p>&#9656;Wealth: %d</p>
			<br />
		</div>`,
		// Total
		p.goalsScored.Load(),
		p.killCount.Load(),
		p.killCountNpc.Load(),
		p.deathCount.Load(),
		// Peak
		p.peakKillStreak.Load(),
		p.peakWealth.Load(),
	)

	return template.HTML(htmlContent)
}

func hasStory(p *Player) bool {
	return storyEnabled(p.world)
}

// Story stats: teleports are visible from the start; the death total follows
// the world's showDeaths setting (by default hidden until the hotel arrival,
// so it cannot hint at retained originals). Deaths are the profile's explicit
// death events, never travel or source disposition.
func storyStatsHtml(p *Player) template.HTML {
	story := storyOf(p.world)
	p.profileMu.Lock()
	teleports, deathTotal := p.profile.Teleports, p.profile.Deaths
	deathsVisible := story.deathsVisible(p.profile.Story.Checkpoints)
	p.profileMu.Unlock()
	deaths := ""
	if deathsVisible {
		deaths = fmt.Sprintf("<p>&#9656;Deaths: %d</p>", deathTotal)
	}
	return template.HTML(fmt.Sprintf(
		`<div class="player-stats">
			<p><strong>  Total  </strong></p>
			<p>&#9656;Teleports: %d</p>
			<p>&#9656;Player Kills: %d</p>
			<p>&#9656;NPC Kills: %d</p>
			%s
			<br />
			<p><strong>  Highest  </strong></p>
			<p>&#9656;Streak: %d</p>
			<p>&#9656;Wealth: %d</p>
			<br />
		</div>`, teleports, p.killCount.Load(), p.killCountNpc.Load(), deaths, p.peakKillStreak.Load(), p.peakWealth.Load()))
}

func openRespawnMenu(p *Player) {
	turnMenuOnByName(p, "respawn")
}

func openAccomplishmentsMenu(p *Player) {
	menu := accomplishmentsMenu
	menu.InfoHtml = createAccomplishmentsHtmlForPlayer(p)
	sendMenu(p, menu)
}

func createAccomplishmentsHtmlForPlayer(p *Player) template.HTML {
	var sb strings.Builder
	sb.WriteString(`<div class="player-accomplishments">`)

	p.accomplishments.Lock()
	defer p.accomplishments.Unlock()

	for _, name := range everyAccomplishment {
		if acc, ok := p.accomplishments.Accomplishments[name]; ok {
			date := acc.AcquiredAt.Format("Jan 2, 2006")
			sb.WriteString(
				fmt.Sprintf(`<p>✔️ %s – <small>%s</small></p>`, name, date),
			)
		} else {
			sb.WriteString(
				fmt.Sprintf(`<p>❌ %s</p>`, name),
			)
		}
	}

	if p.world != nil && p.world.config != nil {
		for _, achievement := range p.world.config.manifest.Achievements {
			mark := "❌"
			if _, ok := p.accomplishments.Accomplishments["world-"+achievement.ID]; ok {
				mark = "✔️"
			}
			fmt.Fprintf(&sb, `<p>%s %s<br><small>%s</small></p>`, mark, template.HTMLEscapeString(achievement.Name), template.HTMLEscapeString(achievement.Description))
		}
	}
	sb.WriteString(`</div>`)
	return template.HTML(sb.String())
}

//////////////////////////////////////////////////////////
// Player Menues

func continueTeleporting(teleport *Teleport) Menu {
	info := "<h2>Continue?</h2>"
	yesLabel := "Yes"
	noLabel := "No"
	if teleport != nil && (teleport.countTeleport || teleport.countDeath) {
		info = "<h2>Return teleporter</h2><p>Instant return to the thicket entrance. Your carried items travel with you.</p>"
		yesLabel = "Use return teleporter"
		noLabel = "Walk back"
	}
	return Menu{
		Name:     "teleport",
		CssClass: "",
		InfoHtml: template.HTML(info),
		Links: []MenuLink{
			{Text: yesLabel, eventHandler: teleportEventHandler(teleport), auth: sourceStageAuthorizerAffirmative(teleport.sourceStage)},
			{Text: noLabel, eventHandler: turnMenuOff, auth: nil},
		},
	}
}

func teleportEventHandler(teleport *Teleport) func(*Player) {
	return func(player *Player) {
		turnMenuOff(player)
		// No need for new routine? - Should test? but I think still needed
		go func() {
			player.applyTeleport(teleport)
		}()
	}
}

func exitTutorial(teleport *Teleport) Menu {
	return Menu{
		Name:     "teleport",
		CssClass: "",
		InfoHtml: "<h2>Finish tutorial?</h2>",
		Links: []MenuLink{
			{Text: "Yes", eventHandler: teleportEventHandler(teleport), auth: currentlyInTutorial},
			{Text: "No", eventHandler: turnMenuOff, auth: nil},
		},
	}
}

func confirmSkipTutorial(teleport *Teleport) Menu {
	return Menu{
		Name:     "teleport",
		CssClass: "",
		InfoHtml: "<h2>Skip Tutorial - Are you sure?</h2>",
		Links: []MenuLink{
			{Text: "Yes - Exit tutorial", eventHandler: teleportEventHandler(teleport), auth: currentlyInTutorial},
			{Text: "No", eventHandler: openNamedMenuAfterDelay("skip", 0), auth: currentlyInTutorial},
		},
	}
}

func skipTutorial(p *Player) {
	teleport := makeHomeTeleport(p)
	if teleport == nil {
		return
	}
	p.setMenu("teleport", confirmSkipTutorial(teleport))
	turnMenuOnByName(p, "teleport")
}

func resendText(player *Player) {
	player.updateBottomText(player.getTileSync().bottomText)
}

func sourceStageAuthorizerAffirmative(source string) func(*Player) bool {
	return func(p *Player) bool {
		return p.getTileSync().stage.name == source
	}
}

func sourceStageAuthorizerExclude(source string) func(*Player) bool {
	return func(p *Player) bool {
		return p.getTileSync().stage.name != source
	}
}

func excludeSpecialStages(p *Player) bool {
	stagename := p.getTileSync().stage.name
	if strings.HasPrefix(stagename, "infirmary") {
		return false
	}
	if strings.HasPrefix(stagename, "tutorial") {
		return false
	}
	return true
}

func currentlyInTutorial(p *Player) bool {
	stagename := p.getTileSync().stage.name
	if len(p.world.config.manifest.OnboardingStages) > 0 {
		for _, stage := range p.world.config.manifest.OnboardingStages {
			if stage == stagename {
				return true
			}
		}
		return false
	}
	return strings.HasPrefix(stagename, "tutorial")
}
