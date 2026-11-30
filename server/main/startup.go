package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/gorilla/sessions"
	"github.com/joho/godotenv"
	"github.com/rs/zerolog"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

///////////////////////////////////////////////////
//Database

type DB struct {
	database         *mongo.Database
	users            *mongo.Collection
	playerRecords    *mongo.Collection
	events           *mongo.Collection
	sessionData      *mongo.Collection
	adminActions     *mongo.Collection
	worlds           *mongo.Collection
	worldResources   *mongo.Collection
	worldReleases    *mongo.Collection
	runtimeInstances *mongo.Collection
}

func createDbConnection(config *Configuration) *DB {
	mongodb := mongoClient(config).Database("bloopdb")
	return &DB{
		database:         mongodb,
		users:            mongodb.Collection("users"),
		playerRecords:    mongodb.Collection("players"),
		events:           mongodb.Collection("events"),
		sessionData:      mongodb.Collection("sessionData"),
		adminActions:     mongodb.Collection("adminActions"),
		worlds:           mongodb.Collection("worlds"),
		worldResources:   mongodb.Collection("worldResources"),
		worldReleases:    mongodb.Collection("worldReleases"),
		runtimeInstances: mongodb.Collection("runtimeInstances"),
	}
}

func mongoClient(config *Configuration) *mongo.Client {
	clientOptions := options.Client().ApplyURI(config.getMongoURI())

	client, err := mongo.Connect(context.TODO(), clientOptions)
	if err != nil {
		log.Fatal(err)
	}
	err = client.Ping(context.TODO(), nil)
	if err != nil {
		log.Fatal(err)
	}

	return client
}

////////////////////////////////////////////////////
// Configuration

type Configuration struct {
	envName             string
	logLevel            string
	port                string
	usesTLS             bool
	tlsCertPath         string
	tlsKeyPath          string
	mongoHost           string
	mongoPort           string
	mongoPrefix         string
	mongoUser           string
	mongoPass           string
	hashKey             []byte
	blockKey            []byte
	googleClientId      string
	googleClientSecret  string
	googleCallbackUrl   string
	rootDomain          string // root domain is used for cookie and CORS
	corsPrefix          string // "http" or "https" (may not match usesTLS)
	isHub               bool
	domains             []string
	serverName          string
	domainName          string
	loadPreviousState   bool
	adminIdentifiers    []string
	observerIdentifiers []string
	mode                string
	worldID             string
	worldOwnerID        string
	worldLifecycle      WorldLifecycle
	basePath            string
	contentDir          string
	platformEnabled     bool
	manifest            WorldManifest
	mapAreas            map[string]WorldMapArea
	RuntimeConfiguration
}

type RuntimeConfiguration struct {
	guestsEnabled atomic.Bool
}

func getConfiguration() *Configuration {
	err := godotenv.Load()
	if err != nil {
		logger.Error().Err(err).Msg("Error loading .env file")
	}

	hashKey, blockKey := retrieveKeys()

	config := Configuration{
		envName:             os.Getenv("BLOOP_ENV"),
		logLevel:            os.Getenv("LOG_LEVEL"),
		port:                os.Getenv("BLOOP_PORT"),
		usesTLS:             strings.ToUpper(os.Getenv("USE_TLS")) == "TRUE",
		tlsCertPath:         os.Getenv("BLOOP_TLS_CERT_PATH"),
		tlsKeyPath:          os.Getenv("BLOOP_TLS_KEY_PATH"),
		mongoHost:           os.Getenv("MONGO_HOST"),
		mongoPort:           os.Getenv("MONGO_PORT"),
		mongoPrefix:         os.Getenv("MONGO_PREFIX"),
		mongoUser:           os.Getenv("MONGO_USER"),
		mongoPass:           os.Getenv("MONGO_PASS"),
		hashKey:             hashKey,
		blockKey:            blockKey,
		googleClientId:      os.Getenv("GOOGLE_CLIENT_ID"),
		googleClientSecret:  os.Getenv("GOOGLE_CLIENT_SECRET"),
		googleCallbackUrl:   os.Getenv("GOOGLE_CALLBACK_URL"),
		isHub:               strings.ToUpper(os.Getenv("IS_HUB")) == "TRUE",
		rootDomain:          os.Getenv("ROOT_DOMAIN"),
		domains:             strings.Split(os.Getenv("DOMAINS"), ","),
		serverName:          os.Getenv("SERVER_NAME"),
		domainName:          os.Getenv("DOMAIN_NAME"),
		corsPrefix:          os.Getenv("CORS_PREFIX"),
		loadPreviousState:   strings.ToUpper(os.Getenv("LOAD_PREVIOUS_STATE")) == "TRUE",
		adminIdentifiers:    splitAndTrim(os.Getenv("ADMIN_IDENTIFIERS")),
		observerIdentifiers: splitAndTrim(os.Getenv("OBSERVER_IDENTIFIERS")),
		mode:                strings.ToLower(strings.TrimSpace(os.Getenv("OPENWORLD_MODE"))),
		worldID:             strings.TrimSpace(os.Getenv("WORLD_ID")),
		worldOwnerID:        strings.TrimSpace(os.Getenv("WORLD_OWNER_ID")),
		worldLifecycle:      WorldLifecycle(strings.TrimSpace(os.Getenv("WORLD_LIFECYCLE"))),
		basePath:            strings.TrimSuffix(strings.TrimSpace(os.Getenv("WORLD_BASE_PATH")), "/"),
		contentDir:          strings.TrimSpace(os.Getenv("WORLD_CONTENT_DIR")),
		platformEnabled:     strings.ToUpper(os.Getenv("WORLD_PLATFORM_ENABLED")) == "TRUE",
	}

	// Runtime configuration
	config.guestsEnabled.Store(strings.ToUpper(os.Getenv("GUESTS_ENABLED")) == "TRUE")

	switch config.envName {
	case "prod":
		// Production values are supplied by the systemd EnvironmentFile.
	case "test":
		// Nothing to do
	case "dev":
		// Nothing to do
	default:
		log.Fatal("No Configuration, exiting")
	}

	return &config
}

func (config *Configuration) getMongoCredentialString() string {
	if config.mongoUser != "" && config.mongoPass != "" {
		return config.mongoUser + ":" + config.mongoPass + "@"
	}
	return ""
}

func (config *Configuration) getMongoURI() string {
	return "mongodb" + config.mongoPrefix + "://" + config.getMongoCredentialString() + config.mongoHost + config.mongoPort
}

func (config *Configuration) createCookieStore() *sessions.CookieStore {
	if len(config.hashKey) != 32 || len(config.blockKey) != 32 {
		panic("Invalid key lengths")
	}
	store := sessions.NewCookieStore(config.hashKey, config.blockKey)
	domain := ""
	sameSite := http.SameSiteLaxMode
	if config.mode == "" {
		domain = "." + config.rootDomain
		sameSite = http.SameSiteNoneMode
	}
	store.Options = &sessions.Options{
		Domain:   domain,
		Path:     "/",
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   true,
		SameSite: sameSite,
	}
	return store
}

func (config *Configuration) isServer() bool {
	return config.serverName != "" && config.domainName != ""
}

func (config *Configuration) originForCORS() string {
	return config.corsPrefix + "://" + config.rootDomain
}

func retrieveKeys() (hashKey, blockKey []byte) {
	hashKeyBase64 := os.Getenv("COOKIE_HASH_KEY")
	hashKey, err := base64.StdEncoding.DecodeString(hashKeyBase64)
	if err != nil {
		log.Fatalf("Error decoding Base64 key: %v", err)
	}

	blockKeyBase64 := os.Getenv("COOKIE_BLOCK_KEY")
	blockKey, err = base64.StdEncoding.DecodeString(blockKeyBase64)
	if err != nil {
		log.Fatalf("Error decoding Base64 key: %v", err)
	}
	if len(hashKey) != 32 || len(blockKey) != 32 {
		panic(fmt.Sprintf("Invalid key length for hashkey[%d] or blockKey[%d] expecting 32 bytes.", len(hashKey), len(blockKey)))
	}
	return hashKey, blockKey
}

func splitAndTrim(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	tokens := strings.Split(value, ",")
	result := make([]string, 0, len(tokens))
	for _, token := range tokens {
		trimmed := strings.TrimSpace(token)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func (config *Configuration) isAdminIdentifier(identifier string) bool {
	for _, admin := range config.adminIdentifiers {
		if admin == identifier {
			return true
		}
	}
	return false
}

////////////////////////////////////////////////////
// Load Resources from JSON

type Material struct {
	CommonName  string `json:"commonName"`
	Walkable    bool   `json:"walkable"`
	Ground1Css  string `json:"ground1css"`
	Ground2Css  string `json:"ground2css"`
	Floor1Css   string `json:"layer1css"`
	Floor2Css   string `json:"layer2css"`
	Ceiling1Css string `json:"ceiling1css"`
	Ceiling2Css string `json:"ceiling2css"`
	DisplayText string `json:"displayText"`
}

// add color
type Transport struct {
	SourceY            int      `json:"sourceY"`
	SourceX            int      `json:"sourceX"`
	DestY              int      `json:"destY"`
	DestX              int      `json:"destX"`
	DestStage          string   `json:"destStage"`
	Confirmation       bool     `json:"confirmation"`
	RejectInteractable bool     `json:"rejectInteractable"`
	AllowedTeams       []string `json:"allowedTeams,omitempty"`
	DeniedMessage      string   `json:"deniedMessage,omitempty"`
	CountTeleport      bool     `json:"countTeleport,omitempty"`
	CountDeath         bool     `json:"countDeath,omitempty"`
}

type Area struct {
	Name           string                       `json:"name"`
	Safe           bool                         `json:"safe"`
	Tiles          [][]Material                 `json:"tiles"`
	Transports     []Transport                  `json:"transports"`
	Interactables  [][]*InteractableDescription `json:"interactables"`
	North          string                       `json:"north"`
	South          string                       `json:"south"`
	East           string                       `json:"east"`
	West           string                       `json:"west"`
	MapId          string                       `json:"mapId"`
	LoadStrategy   string                       `json:"loadStrategy,omitempty"`
	SpawnStrategy  string                       `json:"spawnStrategy,omitempty"`
	BroadcastGroup string                       `json:"broadcastGroup,omitempty"`
	Weather        string                       `json:"weather,omitempty"`
}

type ReactionRule struct {
	ReactsWith     string   `json:"reactsWith"`
	ReactsWithArgs []string `json:"reactsWithArgs,omitempty"`
	Reaction       string   `json:"reaction"`
	ReactionArgs   []string `json:"reactionArgs,omitempty"`
}

type InteractableStateDescription struct {
	CssClass       string         `json:"cssClass,omitempty"`
	Pushable       bool           `json:"pushable,omitempty"`
	Walkable       bool           `json:"walkable,omitempty"`
	Fragile        bool           `json:"fragile,omitempty"`
	StickyGroups   []string       `json:"stickyGroups,omitempty"`
	RejectTeleport bool           `json:"rejectTeleport,omitempty"`
	Reactions      string         `json:"reactions,omitempty"`
	ReactionRules  []ReactionRule `json:"reactionRules,omitempty"`
}

type InteractableDescription struct {
	ID             string                                  `json:"id"`
	Name           string                                  `json:"name"`
	SetName        string                                  `json:"setName"`
	State          string                                  `json:"state,omitempty"`
	DefaultState   string                                  `json:"defaultState,omitempty"`
	States         map[string]InteractableStateDescription `json:"states,omitempty"`
	CssClass       string                                  `json:"cssClass"`
	Pushable       bool                                    `json:"pushable"`
	Walkable       bool                                    `json:"walkable"`
	Fragile        bool                                    `json:"fragile"`
	StickyGroups   []string                                `json:"stickyGroups,omitempty"`
	RejectTeleport bool                                    `json:"rejectTeleport,omitempty"`
	Reactions      string                                  `json:"reactions"`
	ReactionRules  []ReactionRule                          `json:"reactionRules,omitempty"`
}

func normalizeStickyGroups(stickyGroups []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)

	add := func(v string) {
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}

	for _, group := range stickyGroups {
		add(group)
	}

	return out
}

var (
	areas []Area
)

func populateStructUsingFileName[T any](ptr *T, filename string) {
	jsonData, err := os.ReadFile(fmt.Sprintf("./data/%s.json", filename))
	if err != nil {
		panic(err)
	}

	if err := json.Unmarshal(jsonData, ptr); err != nil {
		panic(err)
	}
}

// This should return values instead of populating globals
func loadFromJson() {
	loadFromDirectory("./data")
}

func loadFromDirectory(directory string) {
	jsonData, err := os.ReadFile(filepath.Join(directory, "areas.json"))
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(jsonData, &areas); err != nil {
		panic(err)
	}
}

func loadWorldManifest(directory string) WorldManifest {
	data, err := os.ReadFile(filepath.Join(directory, "manifest.json"))
	if err != nil {
		return WorldManifest{}
	}
	var manifest WorldManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		panic(err)
	}
	return manifest
}

func loadWorldMapAreas(directory string) map[string]WorldMapArea {
	data, err := os.ReadFile(filepath.Join(directory, "maps.json"))
	if err != nil {
		return map[string]WorldMapArea{}
	}
	var maps map[string]WorldMapArea
	if err := json.Unmarshal(data, &maps); err != nil {
		panic(err)
	}
	return maps
}

func areaFromName(s string) (area Area, success bool) {
	for _, area := range areas {
		if area.Name == s {
			return area, true
		}
	}
	return Area{}, false
}

func (world *World) areaFromName(name string) (Area, bool) {
	for _, area := range world.areas {
		if area.Name == name {
			return area, true
		}
	}
	return Area{}, false
}

///////////////////////////////////////////////////////////////
// Set global log level

func setGlobalLogLevel(logLevel string) {
	level, err := zerolog.ParseLevel(logLevel)
	if err != nil {
		// in Absence of a default, NoLevel is choosen.
		//    "" is a valid logLevel, it also produces NoLevel
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)
}
