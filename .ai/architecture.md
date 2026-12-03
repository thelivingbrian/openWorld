# Architecture Notes

High-level architecture reference for agents and contributors.

## Components
- `server/main`: Go gameplay server runtime (HTTP/WebSocket, world logic).
- `tools/main`: Go authoring/deployment toolchain with Angular SPA editor.
- `integration/main`: integration runner and scripts.
- `deploy/droplet`: deployment scripts and service definitions.

## Data Flow (high level)
1. World content is authored in `tools/main` collections.
2. Compiled/exported data is consumed by the server runtime.
3. Clients connect via HTTP/WebSocket and render with assets in `server/main/assets`.

## Operational World Platform
- The deployed server starts in `controller` mode. It hosts authentication, `/design/`, world APIs, the public directory, and `/w/{id-or-slug}` reverse proxying.
- Each running world is a child process of the controller and loads exactly one immutable release from a read-only, content-addressed local cache. A world remains the scheduling and failure-isolation unit.
- Editable source is stored as revisioned `worldResources`. Publishing validates a consistent draft, creates one deterministic ZIP containing `areas.json`, `manifest.json`, `maps.json`, per-world CSS, and one base PNG per tiled space, and stores source/artifact bundles in GridFS.
- `worldPlayerProfiles` are represented by player records keyed/indexed with `worldId` and stable `userId`; legacy records are assigned to the reserved `legacy` world during platform initialization.
- Runtime paths are same-origin under `/w/...`; textual runtime responses are base-path rewritten by the controller so existing HTMX/WebSocket/static URLs remain isolated.
- Runtime lifecycle values are `owner-present` (60-second grace), `until-empty`, and admin-only `persistent`. Runtime heartbeats publish player count and owner presence through TTL-indexed Mongo records.
- Repository collections and palettes are packaged as seeds, preserving local/offline authoring while allowing hosted worlds to fork known-good content.
- Hosted design pages, all draft APIs, creation and deployment require an administrator. `/admin/worlds` provides controller-level world navigation; `/w/{id}/admin` remains the live player/stage console. World API writes are audited through `adminActions`.
- `deploymentEnabled` persists explicit launch/shutdown intent; `deployedReleaseId` is independent of the selected `publishedReleaseId`. Persistent restoration uses the deployed version. Runtime start/stop operations are serialized, re-read desired state, and stop restarting once controller shutdown begins.
- Named releases may be saved without selection. Version selection leaves the live process alone until launch. Releases are retained rather than automatically pruned. Draft restoration writes a fresh resource namespace and atomically updates `draftResourceId`; revisions advance past the old generation to reject stale saves. HTTP operations are serialized per world within the single controller.
- `manifest.json` defines player/team spawns, NPC programs, stage-entry spawn rules and world achievements. Publishing validates locations, references and limits. Programmed NPCs execute bounded action sequences with conditions, per-stage spawn capacity, a global cap of 500, and finite lifetimes. Achievement IDs remain stable across display-name changes and awards use the existing world-scoped player profile.
- The editor saves changed resources before publication, keeps failed edits in memory, and separates metadata refresh from draft revision loading. Local authoring persists the same manifest in each collection and exports it with compiled content. The unauthenticated offline tool binds only to loopback.
- Draft palettes drive editor previews and client-generated minimaps. Gameplay and spectator canvas rendering import each world's published CSS palette, including animation colors, and reset palette overrides when switching worlds.

## Operational Notes
- Keep design changes in tools and runtime behavior changes in server aligned.
- Hosted Bloop releases with the original tutorial entry and matching team spawn defaults use their safe infirmary pads for death. First entry continues to use the tutorial.
- Server is used by multiple players concurrently, changes must prioritize stability then performance.
- Gameplay synchronization objects are stable for a player's lifetime: death clears `Actions` in place, interactable state is read under its tile lock, and asynchronous damage skips HUD writes once logout makes the player intangible.
- Prefer focused tests near changed packages before broad test runs.
- Droplet releases are activated by `/opt/openworld/bin/deploy-openworld.sh`, which restarts the configured systemd unit after updating `/opt/openworld/current`; changes to the repository copy must also be installed into `/opt/openworld/bin`.

## Admin Console Notes
- Admin console is server-rendered in `server/main` and exposed via `/admin` on game server instances.
- Admin access is identifier-based (`ADMIN_IDENTIFIERS` env var, comma-separated).
- Admin write actions persist audit records in Mongo collection `adminActions`.
- User bans are stored on user records and enforced at login (`banReason`, `bannedBy`, `banExpiresAt`).

### Live preview
- Admin-only watch pages use `/admin/watch`; differential canvas updates use the authenticated `/admin/watch/screen` WebSocket.
- Player watching mirrors the selected player's canvas viewport and includes highlights.
- HUD and menu forwarding are independently configurable per watch session and default to off.
- When the selected player logs out, the watch session remains open and renders a dark logged-out state with explanatory text.
- Stage watching uses a read-only camera at a random valid viewport on the selected stage.
- A stage camera jumps to another random viewport after 30 seconds without an update visible in its current viewport; a manual Next camera action triggers the same behavior.
- Stage camera jumps stay within the selected stage. Free panning is deferred.
- Spectator camera output is bounded and non-blocking. Queue overflow requests a full viewport resync so a slow spectator cannot block camera-zone gameplay updates.
- Non-admin observer access is deferred; the route-level authorization boundary is the future extension point.

## Rendering Notes
- Hosted compilation preserves a prototype’s explicit `cssColor` over blueprint ground paint, matching the editor and offline compiler. Ground status and corner styling apply only when the prototype has no explicit ground color.
- The editor brand bubble is green when the running release matches the selected `publishedReleaseId`, yellow when another release is running, and gray otherwise.
- Editor palette rules target `.box` with enough specificity to override Angular-scoped tile border defaults; built-in colors remain available when draft palettes are incomplete.
- Bloop and Escape airlocks use explicit door (`closed`/`open`) and close-switch (`disarmed`/`armed`) states with connected-airlock reaction rules. Keep these seed definitions aligned; legacy stateless airlock reactions cannot drive the state transitions. Existing stateless airlocks are not migrated; the proof-of-concept world will use the corrected seeds.
- Canvas rendering lives in `server/main/assets/canvas.js` with per-layer stage buffers and immediate per-tile updates from websocket quick-swap messages. The play surface inherits the homepage background through transparent tiles and viewport margins.
- Weather tint and dynamic weather effects share the `Lw1` layer:
	- Static weather remains class-driven (`blue trsp20`, etc.) via existing color/transparency token parsing.
	- Dynamic weather modes are token-driven extensions in the same weather string (example: `raining`) and rendered client-side by mode-specific frame functions.
	- Current implementation redraws only `Lw1` during weather animation frames to avoid touching gameplay/entity layers.
- Dynamic tile visuals are also class-token driven in `canvas.js` and rendered client-side:
	- Tokens: `cycle(colorA,colorB)`, `cycle-b(colorA,colorB)`, `rainbow`, `rainbow-b`, `water`, `sparkle`.
	- Runtime scans visible tiles for dynamic tokens and redraws only affected visible layers each frame.
	- WebSocket immediate draws now pass world coordinates to tile draw calls so animated phase offsets remain stable on quick-swaps.

## World high scores
- Each release configures ordered `leaderboards` by stable ID, label and supported metric. `hideLeaderboards` hides its links and endpoint. The controller serves `/w/{id-or-slug}/highscore` using the running release or the selected release when the world is stopped. Queries use the stable world ID, including when players arrive through a slug.
- The reserved legacy world defaults to Richest, Deadliest and MVP and retains records without a world ID.

## Zombloop
- The `zombloop` manifest section supplies the graveyard stage, its spawn and the first locked wave. The manifest entry points to a shared safe lobby. Each party uses an ephemeral copy of the arena with a separate stage name, tiles, cameras and enemies. The oldest eligible party gets the next player, with four active seats and one distinct appearance color per seat.
- The world owns one matchmaker. It guards membership and published wave numbers, while each occupied run has a single combat clock and a combat mutex for zombie movement and player blasts. A separate per-player lock serializes input, player damage and transitions. The clock releases the matchmaker lock before updating players. Empty runs unregister their stages and stop the clock.
- Death returns the player to the lobby and bars their identity from that run. Leaving or disconnecting forfeits the seat. The survivor's color is independent of combat allegiance. Only zombies apply player damage, and player blasts have a fixed cooldown.
- Eliminated players can open a read-only view of the run using the admin stage camera machinery through a separate session-authorized endpoint. The admin console keeps its existing authentication. The view ends when the party empties.
- Reaching a wave and setting combat or wealth peaks saves the per-world personal best. Zombloop snapshot updates use MongoDB `$max` for the three best-value fields so delayed writes cannot lower a score. Arena state and current money reset between attempts.
