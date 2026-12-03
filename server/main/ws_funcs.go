package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type WebsocketConnection interface {
	WriteMessage(messageType int, data []byte) error
	ReadMessage() (messageType int, p []byte, err error)
	Close() error
	SetWriteDeadline(t time.Time) error
	SetReadDeadline(t time.Time) error
}

type PlayerSocketEvent struct {
	Token    string `json:"token"`
	Name     string `json:"eventname"`
	MenuName string `json:"menuName"`
	Arg0     string `json:"arg0"`
	Rows     int    `json:"rows"`
	Columns  int    `json:"columns"`
}

var (
	upgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true
		},
	}
)

const MAX_IDLE_IN_SECONDS = 450 * time.Second

func (world *World) NewSocketConnection(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Error().Err(err).Msg("Error:")
		return
	}
	defer conn.Close()

	token, success := getTokenFromFirstMessage(conn)
	if !success {
		logger.Info().Msg("Invalid Connection")
		return
	}

	incoming := world.retreiveIncoming(token)
	if incoming == nil {
		logger.Info().Msg("player not found with token: " + token)
		return
	}

	player := world.join(incoming, conn)
	if player == nil {
		logger.Info().Msg("Failed to join player with token: " + token)
		return
	}

	incrementSessionLogins(world)
	handleNewPlayer(player)
}

func handleNewPlayer(player *Player) {
	defer initiateLogout(player)
	logger.Info().Msg("New Connection from: " + player.username)
	lastRead := time.Unix(0, 0)
	previous := ""
	lastViewport := time.Time{}
	for {
		player.conn.SetReadDeadline(time.Now().Add(MAX_IDLE_IN_SECONDS))
		_, msg, err := player.conn.ReadMessage()
		if err != nil {
			// break will initiate logout:
			logger.Debug().Msg("Inactive logout for player: " + player.username)
			sendUpdate(player, divLogOutResume("Inactive. Logging out", player.world.config.domainName))
			break
		}
		currentRead := time.Now()

		event, success := getKeyPress(msg) // If your press was read it must now complete before logout e.g. player is tangible
		if !success {
			logger.Info().Msg("Invalid input")
			continue
		}

		if player.processSocketInput(event, currentRead, &lastRead, &lastViewport, &previous) {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func (player *Player) processSocketInput(event *PlayerSocketEvent, now time.Time, lastRead, lastViewport *time.Time, previous *string) bool {
	if player.world.zombloop != nil {
		player.zombloopMu.Lock()
		defer player.zombloopMu.Unlock()
	}
	if event.Name == "viewport" {
		if now.Sub(*lastViewport) >= 100*time.Millisecond {
			player.resizeViewport(event.Rows, event.Columns)
			*lastViewport = now
		}
		return false
	}
	if player.handlePressActive(event) {
		*lastRead = now
		return true
	}
	if now.Sub(*lastRead) <= 40*time.Millisecond {
		return false
	}
	*lastRead = now
	wealth := player.peakWealth.Load()
	player.handlePress(event, *previous)
	player.tryTrack()
	if player.world.zombloop != nil && player.peakWealth.Load() != wealth {
		player.updateRecord()
	}
	*previous = event.Name
	return false
}

func getTokenFromFirstMessage(conn *websocket.Conn) (token string, success bool) {
	_, bytes, err := conn.ReadMessage()
	if err != nil {
		logger.Error().Err(err).Msg("Error reading message from Connection: ")
		return "", false
	}

	var msg struct {
		Token string `json:"token"`
	}
	err = json.Unmarshal(bytes, &msg)
	if err != nil {
		logger.Error().Err(err).Msg("Error parsing JSON:")
		return "", false
	}

	return msg.Token, true
}

func getKeyPress(input []byte) (event *PlayerSocketEvent, success bool) {
	event = &PlayerSocketEvent{}
	err := json.Unmarshal(input, event)
	if err != nil {
		logger.Error().Err(err).Msg("Error parsing JSON:")
		return nil, false
	}
	return event, true
}

func (player *Player) handlePressActive(event *PlayerSocketEvent) bool {
	if event.Name == "Space-On" {
		if player.world.zombloop != nil {
			player.zombloopPulse()
		} else if player.actions.spaceStack.hasPower() {
			player.activatePower()
		}
		return true
	}
	return false
}

func (player *Player) handlePress(event *PlayerSocketEvent, previous string) {
	switch event.Name {
	case "w":
		tryJukeNorth(previous, player)
		moveNorth(player)
	case "a":
		tryJukeWest(previous, player)
		moveWest(player)
	case "s":
		tryJukeSouth(previous, player)
		moveSouth(player)
	case "d":
		tryJukeEast(previous, player)
		moveEast(player)
	case "W":
		player.moveNorthBoost()
	case "A":
		player.moveWestBoost()
	case "S":
		player.moveSouthBoost()
	case "D":
		player.moveEastBoost()
	case "f":
		updateEntireExistingScreen(player)
	case "g":
		makeHallucinate(player)
	case "h":
		oldFx(player)
	case "q":
		// unimplemented
	case "e":
		// unimplemented
	case "Shift-On":
		updateOne(divInputShift(), player)
	case "Shift-Off":
		updateOne(divInput(), player)
	case "menuOn":
		openPauseMenu(player)
	case "menuOff":
		turnMenuOff(player)
	case "menuDown":
		menuDown(player, *event)
	case "menuUp":
		menuUp(player, *event)
	case "menuClick":
		if menu, ok := player.getMenu(event.MenuName); ok {
			menu.attemptClick(player, *event)
		}
	default:
		// Unrecognized input
	}
}

/////////////////////////////////////////////////////////////////////////
// NPCs

type MockConn struct{}

func (m *MockConn) WriteMessage(messageType int, data []byte) error {
	return nil
}

func (m *MockConn) ReadMessage() (messageType int, p []byte, err error) {
	return 1, []byte("mock data"), nil
}

func (m *MockConn) Close() error {
	// Adjust so that subsequent reads have error?
	return nil
}

func (m *MockConn) SetWriteDeadline(t time.Time) error {
	return nil
}

func (m *MockConn) SetReadDeadline(t time.Time) error {
	return nil
}

func spawnNewPlayerWithRandomMovement(ref *Player, interval int) (*Player, context.CancelFunc) {
	username := "user-" + uuid.New().String()
	refTile := ref.getTileSync()
	record := PlayerRecord{Username: username, Health: 50, StageName: refTile.stage.name, X: refTile.x, Y: refTile.y, Team: " cinnamon"}
	loginRequest := createLoginRequest(record)
	ref.world.addIncoming(loginRequest)
	newPlayer := ref.world.join(loginRequest, &MockConn{})
	ctx, cancel := context.WithCancel(context.Background())
	go func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			default:
				<-newPlayer.updates
			}
		}
	}(ctx)
	go func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			default:
				time.Sleep(time.Duration(interval) * time.Millisecond)
				randn := rand.Intn(5000)

				if randn%4 == 0 {
					moveNorth(newPlayer)
				}
				if randn%4 == 1 {
					moveSouth(newPlayer)
				}
				if randn%4 == 2 {
					moveEast(newPlayer)
				}
				if randn%4 == 3 {
					moveWest(newPlayer)
				}
			}
		}
	}(ctx)
	return newPlayer, cancel
}
