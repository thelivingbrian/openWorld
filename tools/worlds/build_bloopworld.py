#!/usr/bin/env python3
"""Rebuild the Bloopworld story seed and its manifest. No running world is changed.

Run from any directory: python3 tools/worlds/build_bloopworld.py
It first rebuilds the Willow Reach template (build_willow_reach.py), then the
story world: three labor regions, Central Station, the Homeworld Terminal and
two waiting rooms. Every price and spawn rate is a playtest parameter.
Set UNDERWATER_SHAPE to choose which hotel-silhouette prototype is playable;
the other two are written as review-only stages (preview: ?at=<stage>).
"""
import math
from pathlib import Path
import random
import runpy

from worldkit import (Kit, add_colors, area, blueprint, curve, ellipse_cells, line_cells,
                      reachable, rect_cells, rounded_ground, space, transport, write)

HERE = Path(__file__).resolve().parent
willow = runpy.run_path(str(HERE / 'build_willow_reach.py'))
UNDERWATER_SHAPE = 'dome'  # dome | tower | wings
rng = random.Random(2611)

COLORS = {
    # Mines: cold rock, dusty drifts, warm shelter light.
    'labor-rock': '#3b444d', 'labor-tunnel': '#8d918b', 'labor-steel': '#7d8a96', 'labor-plate': '#56626d',
    'labor-rail': '#2c353d', 'labor-amber': '#e8a85a', 'labor-warm': '#a8714f', 'labor-ore': '#c98b5a',
    'labor-geode': '#9b7fd1', 'labor-salvage': '#8fb0a4', 'labor-filter': '#7fd3e0', 'labor-seam': '#c6a3ff',
    'labor-crawler': '#b8643c', 'labor-deep': '#24577a', 'labor-glass': '#3f8fb0', 'labor-abyss': '#0d2436',
    'cave-gas': '#a6d854', 'rubble-rock': '#5d534a',
    # Woods: layered greens around sandy trails; relay brass.
    'woods-cabin': '#b68d61', 'woods-plank': '#8f6b47', 'woods-brass': '#d9b45a', 'woods-thorn': '#7a4a6b',
    'woods-bark': '#5b4632', 'woods-lamp': '#f2d38f', 'prowler-red': '#d9483b', 'prowler-trim': '#6b1919',
    'trident-pad': '#7fd9b8',
    # Underwater: blue depths, glowing life, and the hotel's warm windows.
    'depth-sea': '#123247', 'depth-tube': '#3d7f9b', 'depth-glow': '#7fe3d6', 'depth-eel': '#4fb39a',
    'depth-badge': '#58c4f0', 'hotel-shell': '#1c4863', 'hotel-window': '#f3d27a', 'hotel-glass': '#5fa9c6',
    'hotel-crown': '#2f6f8f',
    # Transit: clean public halls, a premium terminal, plain waiting rooms.
    'transit-floor': '#d8d3c6', 'transit-lane': '#b8c3c8', 'transit-wall': '#4a5560', 'transit-trim': '#2f3b45',
    'transit-blue': '#5b8fd6', 'transit-pad': '#9fd0e8', 'transit-coat': '#9c8f7a', 'transit-coat2': '#7f8fa3',
    'transit-coat3': '#a37f8f', 'transit-cargo': '#e0a84a', 'transit-clean': '#7fbf9f',
    'terminal-carpet': '#5c3d58', 'terminal-runner': '#7d5674', 'terminal-gold': '#d8b15a', 'terminal-glass': '#9fc7d6',
    'terminal-suit': '#e9e2d0', 'wait-carpet': '#6f7f8f', 'wait-floor': '#8d9aa6',
}
add_colors(COLORS)

K = Kit('bw-', 'bloopworld')
P = K.proto
T = K.tile

# Story economy. Every number is a playtest parameter, not canon.
START_CREDITS, RESPAWN_FEE, DEPTHS_FEE = 5, 30, 45
CHEAP_FARE, DEPTHS_FARE, STANDARD_WORK_FARE, STANDARD_FARE, HOMEWORLD_FARE = 6, 8, 20, 40, 25000

################################################################
# Prototypes

P('void', color='labor-rail', walkable=False)
P('footprint', walkable=False)
# Shelter and drop-off rooms (explicit colours: no ground paint).
for prefix, floor, wall, void, lamp, rug in [
        ('mine', 'labor-steel', 'labor-plate', 'labor-rail', 'labor-amber', 'labor-warm'),
        ('camp', 'woods-cabin', 'woods-plank', 'woods-bark', 'woods-lamp', 'woods-brass'),
        ('depth', 'labor-deep', 'labor-glass', 'labor-abyss', 'depth-glow', 'depth-tube')]:
    P(f'{prefix}-floor', color=floor)
    P(f'{prefix}-wall', color=wall, floor=f'{void}-b thin no-lr', walkable=False)
    P(f'{prefix}-lamp', color=wall, floor=f'{lamp}-b thin r0', walkable=False)
    P(f'{prefix}-void', color=void, walkable=False)
    P(f'{prefix}-rug', color=rug)
    P(f'{prefix}-pad', color=floor, floor='transit-pad r1 transit-blue-b thin')
    P(f'{prefix}-bench', color=floor, scenery='scenery-bench', walkable=False)
    P(f'{prefix}-crate', color=floor, scenery='scenery-crate', walkable=False)
    P(f'{prefix}-planter', color=floor, scenery='scenery-planter', walkable=False)
    P(f'{prefix}-office', color=floor, scenery='scenery-office', text='RESPAWN OFFICE · Choose where you are reprinted after death.')
    P(f'{prefix}-shop', color=floor, scenery='scenery-shop', text='BUYER · Resources bought here.')
    P(f'{prefix}-board', color=floor, scenery='scenery-board')
    P(f'{prefix}-booth', color=floor, scenery='scenery-booth', text='DEPARTURES · Cheap service to Central Station.')
P('mine-bay', color='labor-plate', floor='labor-rail-b thin r0', text='SORTING BAY · Loose ore from the night shift. Safe work, small pay.')
P('mine-arrival', color='labor-warm', text='COLONY SHELTER · Sort ore in the bay and sell it at the assay shop. The long drift outside leads to the drop-off and the east caverns.')
P('mine-exit', color='labor-steel', floor='labor-amber-b thick r0', text='THE LONG DRIFT · Open ground beyond this door: rival crews and rock crawlers.')
P('mine-drop-arrival', color='labor-steel', floor='transit-pad r1 transit-blue-b thin', text='COLONY DROP-OFF · Welcome to the mines. The east caverns hold the seam crystal; the shelter west is for Sky Blue crew.')
P('mine-drop-exit', color='labor-steel', floor='labor-amber-b thick r0', text='THE PLAZA · Open ground. Mind the crawlers.')
P('camp-bay', color='woods-plank', floor='woods-brass-b thin r0', text='PARTS SHELF · Salvage from old relays. Safe work, small pay.')
P('camp-arrival', color='woods-brass', text='RELAY CAMP · Sort salvage on the shelf and sell it at the buyer. The trail outside winds to the relay hut and the deep thicket.')
P('camp-exit', color='woods-cabin', floor='woods-brass-b thick r0', text='THE WINDING TRAIL · Thornbacks hunt the woods. Rival crews too.')
P('camp-drop-arrival', color='woods-cabin', floor='transit-pad r1 transit-blue-b thin', text='RELAY HUT · Welcome to the woods. The deep thicket is north-east; the camp down the trail is for Fuchsia crew.')
P('camp-drop-exit', color='woods-cabin', floor='woods-brass-b thick r0', text='THE CLEARING · Open ground.')
P('depth-bay', color='labor-deep', floor='labor-filter-b thin r0', text='FILTER BAY · Swap the spent cartridges. Somebody upstairs breathes easier.')
P('depth-arrival', color='labor-deep', text='PRESSURE STATION · Underwater crews keep the deep rooms breathing. Spent filters sell at the exchange.')
P('depth-exit', color='labor-deep', floor='labor-filter-b thick r0', text='SERVICE TUBE · Open water outside. Eels dart through the tubes.')
P('depth-drop-arrival', color='labor-deep', floor='transit-pad r1 transit-blue-b thin', text='MAINTENANCE DOCK · Welcome to the depths. The pressure board is outside the dock.')
P('depth-drop-exit', color='labor-deep', floor='labor-filter-b thick r0', text='THE RING · Open water. Eels.')

# Fields: ground paint (no explicit colours) gives rounded edges between floor
# and wall.
P('floor')
P('wall', walkable=False)
P('crate', scenery='scenery-crate', walkable=False)
P('support', scenery='scenery-support', walkable=False)
P('lantern', scenery='scenery-lantern', walkable=False)
P('rock', scenery='scenery-rock', walkable=False)
P('rail', floor='labor-rail-b thin no-tb')
P('rail-ew', floor='labor-rail-b thin no-lr')
P('hoist-plate', floor='labor-amber-b med r0', text='HOIST PLATE · Push the loaded ore cart onto this plate, then work the hoist.')
P('hoist', scenery='scenery-hoist')
P('depot', scenery='scenery-depot', text='DROP-OFF · Inside: buyer counter and cheap service to Central Station.')
P('shelter-door', floor='labor-amber-b thick r0', text='COLONY SHELTER · Sky Blue crew only.')
P('cavern-door', floor='labor-amber-b thick r0', text='EAST CAVERNS · Cave gas drifts through the east seam. Bring powers to clear the track.')
P('cavern-exit', floor='labor-amber-b thick r0', text='MINING COLONY · Return west to the east drift.')
P('cavern-landing', text='DEEP CAVERNS · Load the fragile block into the mine cart, clear track obstructions, and roll it back onto the hoist plate.')
P('drift-landing', text='THE LONG DRIFT · Contested ground. If you die you lose everything you carry; your next print starts with $%d.' % START_CREDITS)
P('seam-landing', text='NORTH SEAM · Rich ore and geodes. Rock crawlers nest here.')
P('plaza-landing', text='THE PLAZA · The drop-off is in the middle; the east caverns hold the seam crystal.')
P('oak', scenery='scenery-oak', walkable=False)
P('pine', scenery='scenery-pine', walkable=False)
P('birch', scenery='scenery-birch', walkable=False)
P('flower', scenery='scenery-flower')
P('wreck', scenery='scenery-crate', walkable=False)
P('mast', scenery='scenery-mast', text='LOST RELAY MAST · Claim the relay tag and return—on foot, or via the return pad.')
P('camp-door', floor='woods-brass-b thick r0', text='RELAY CAMP · Fuchsia crew only.')
P('trident-door', floor='woods-brass-b thick r0', text='DEEP THICKET · Three overgrown prongs ahead. Dangerous wild bloops patrol inside.')
P('trident-exit', floor='woods-brass-b thick r0', text='RELAY WOODS · Return west to the clearing trail.')
P('trident-landing', text='DEEP THICKET · Three paths branch ahead. One holds the relay relic; each has a return pad at the end.')
P('trident-return-pad', floor='transit-pad r1 woods-brass-b thick', text='RETURN PAD · Instant warp back to the thicket entrance, or walk back.')
P('trail-landing', text='THE WINDING TRAIL · Contested woods. Thornbacks and rival crews. Death costs everything you carry.')
P('clearing-landing', text='THE CLEARING · Relay hut in the middle. Trails wind to the deep thicket (north-east) and the wreck field (south).')
P('kelp', scenery='scenery-kelp', walkable=False)
P('coral', scenery='scenery-coral', walkable=False)
P('shell', color='hotel-shell', walkable=False)
P('window', color='hotel-shell', floor='hotel-window r1 hotel-shell-b thick', walkable=False)
P('crown', color='hotel-crown', floor='hotel-window-b thin r0', walkable=False)
P('glass', color='hotel-glass', floor='depth-glow-b thin r1', walkable=False)
P('socket', floor='depth-glow-b med r0', text='VALVE SOCKET · Push a valve wheel onto this socket.')
P('panel', scenery='scenery-panel')
P('station-door', floor='labor-filter-b thick r0', text='PRESSURE STATION · Safe inside. Respawn office and parts exchange.')
P('tube-landing', text='SERVICE TUBE · Contested water. Eels hunt the tubes. Death costs everything you carry.')
P('hotel-landing', text='AQUATIC HOTEL BLUE · Service level. The lit windows above are guest rooms. Maintenance staff only.')
P('dock-landing', text='MAINTENANCE DOCK · Restore pressure: push both valve wheels onto their sockets, then use the pressure board.')

# Transit halls.
P('t-floor')
P('t-wall', color='transit-wall', floor='transit-trim-b thin no-lr', walkable=False)
P('t-void', color='transit-trim', walkable=False)
P('t-pad', floor='transit-pad r1 transit-blue-b thin')
P('t-seat', scenery='scenery-bench')
P('t-planter', scenery='scenery-planter', walkable=False)
P('t-pillar', scenery='scenery-pillar', walkable=False)
P('t-crate', scenery='scenery-crate', walkable=False)
P('t-cargo', floor='transit-cargo-b thin no-lr')
P('t-booth', scenery='scenery-booth')
P('t-office', scenery='scenery-office')
P('t-board', scenery='scenery-board')
P('t-welcome', text='CENTRAL STATION · Line booths (north) sell cheap and standard service to the work regions. Continuity Transit serves the Homeworld Terminal.')
P('t-glass', color='terminal-glass', floor='terminal-gold-b thin no-lr', walkable=False)
P('t-lounge', color='terminal-runner', walkable=False)
P('t-lounge-seat', color='terminal-runner', scenery='scenery-bench', walkable=False)
P('t-lounge-plant', color='terminal-runner', scenery='scenery-planter', walkable=False)
P('t-lounge-sign', text='HOMEWORLD LOUNGE · Ticketed passengers only. Thank you for your understanding.')
P('t-forecourt', text='TERMINAL FORECOURT · Homeworld passage boards inside. Please do not accept travel offers from unlicensed agents.')
P('t-arrival', floor='transit-pad r1 terminal-gold-b thin', text='HOMEWORLD TERMINAL · Passage to Earth Island and Winter Wonderland boards at the passage desk.')
P('w-floor')
P('w-wall', color='transit-wall', floor='transit-trim-b thin no-lr', walkable=False)
P('w-seat', scenery='scenery-bench')
P('w-kiosk', scenery='scenery-kiosk')
P('w-booth', scenery='scenery-booth')
P('w-door', color='transit-wall', floor='transit-cargo-b thick no-tb', walkable=False)
P('w-door-front-b', text='SERVICE CORRIDOR B · Staff only. The door is locked.')
P('w-door-front-r', text='SERVICE CORRIDOR R · Staff only. The door is locked.')
P('w-entry-1', text='CONTINUITY TRANSIT · Standard service lounge. Your number was issued at check-in and your belongings have gone ahead. Please sign the agreement, then check in at the booth.')
P('w-entry-2', text='MERIDIAN TRANSFER · Return lounge. Please scan in and collect your cohort slip. Your belongings have gone ahead.')


def storefront(tiles, door, proto, width=3, depth=2, footprint='footprint'):
    y, x = door
    for yy in range(y - depth + 1, y + 1):
        for xx in range(x - width // 2, x + width // 2 + 1):
            tiles[yy][xx] = T(footprint)
    tiles[y][x] = T(proto)


def depot(tiles, door):
    storefront(tiles, door, 'depot', width=5, depth=2)


################################################################
# Shelters and drop-offs (16 × 16, safe)

ARRIVAL, ROOM_EXIT, PAD = (10, 8), (13, 8), (9, 8)


def room(prefix):
    r = [[T(f'{prefix}-void') for _ in range(16)] for _ in range(16)]
    for y in range(2, 14):
        for x in range(2, 14):
            r[y][x] = T(f'{prefix}-wall' if y in (2, 13) or x in (2, 13) else f'{prefix}-floor')
    for y, x in [(2, 5), (2, 10), (13, 4), (13, 11)]:
        r[y][x] = T(f'{prefix}-lamp')
    return r


def shelter(prefix):
    r = room(prefix)
    for y in range(7, 12):
        for x in range(3, 6):
            r[y][x] = T(f'{prefix}-bay')
    for y in range(9, 12):
        for x in range(7, 12):
            r[y][x] = T(f'{prefix}-rug')
    storefront(r, (4, 4), f'{prefix}-office')
    storefront(r, (4, 11), f'{prefix}-shop')
    r[12][11] = T(f'{prefix}-bench')
    r[6][12] = T(f'{prefix}-planter')
    r[ARRIVAL[0]][ARRIVAL[1]] = T(f'{prefix}-arrival')
    r[ROOM_EXIT[0]][ROOM_EXIT[1]] = T(f'{prefix}-exit')
    return r


def dropoff(prefix):
    r = room(prefix)
    storefront(r, (4, 8), f'{prefix}-booth')
    storefront(r, (4, 11), f'{prefix}-shop')
    r[PAD[0]][PAD[1]] = T(f'{prefix}-drop-arrival')
    r[6][4] = T(f'{prefix}-board')
    for y, x in [(11, 4), (11, 11)]:
        r[y][x] = T(f'{prefix}-bench')
    for y, x in [(3, 3), (12, 3), (12, 12)]:
        r[y][x] = T(f'{prefix}-crate')
    r[ROOM_EXIT[0]][ROOM_EXIT[1]] = T(f'{prefix}-drop-exit')
    return r


################################################################
# Field helpers

def field_tiles(height, width, floor, floor_proto='floor', wall_proto='wall'):
    floor = {(y, x) for y, x in floor if 1 <= y < height - 1 and 1 <= x < width - 1}
    tiles = [[T(floor_proto if (y, x) in floor else wall_proto) for x in range(width)] for y in range(height)]
    status = [[int((y, x) in floor) for x in range(width)] for y in range(height)]
    return tiles, status, floor


def edge_walls(tiles, floor, distance=1):
    """Wall cells within `distance` of floor (good places for visible decor)."""
    out = []
    for y, row in enumerate(tiles):
        for x, _ in enumerate(row):
            if (y, x) in floor:
                continue
            near = any((y + dy, x + dx) in floor for dy in range(-distance, distance + 1) for dx in range(-distance, distance + 1))
            if near and 0 < y < len(tiles) - 1 and 0 < x < len(row) - 1:
                out.append((y, x))
    return out


def decorate(tiles, cells, protos, chance, spacing, taken):
    placed = []
    for y, x in cells:
        if (y, x) in taken or rng.random() > chance:
            continue
        if any(abs(y - py) < spacing and abs(x - px) < spacing for py, px in placed):
            continue
        tiles[y][x] = T(rng.choice(protos))
        placed.append((y, x))
    return placed


################################################################
# Mining field: "--+". The shelter sits at the west edge; one long dangerous
# drift runs east to a plaza whose centre is the drop-off. The north arm is a
# rich seam, the south arm the geode gallery, and the east tunnel leads into the
# gas-filled caverns that hold the seam crystal.

MH, MW = 40, 64
HUB_X = 48


def drift_y(x):
    return 20 + round(2 * math.sin(x / 6))


mine_floor = line_cells([(drift_y(x), x) for x in range(1, 44)], 1)
MINE_NOOKS = [(15, 14), (26, 27), (15, 39)]
for (cy, cx) in MINE_NOOKS:
    mine_floor |= ellipse_cells((cy, cx), 2, 3) | line_cells([(cy, cx), (drift_y(cx), cx)], 0)
mine_floor |= ellipse_cells((22, HUB_X), 7, 8.5, wobble=0.15, seed=1) | rect_cells(13, HUB_X - 3, 16, HUB_X + 4)
mine_floor |= rect_cells(3, HUB_X - 1, 15, HUB_X + 1) | ellipse_cells((4, HUB_X), 2.5, 4.5)
mine_floor |= line_cells(curve([(28, HUB_X), (31, HUB_X + 2), (33, HUB_X - 2)]), 1) | ellipse_cells((34, HUB_X - 6), 3.5, 7.5, wobble=0.2, seed=2)
mine_floor |= line_cells([(22, HUB_X + 7), (20, 56), (20, 62)], 1) | ellipse_cells((20, 58), 2.5, 3)
mine_tiles, mine_status, mine_floor = field_tiles(MH, MW, mine_floor)
MINE_DOOR, MINE_LANDING = (drift_y(1), 1), (drift_y(3), 3)
CAVERN_DOOR, CAVERN_RETURN = (20, 62), (20, 60)
MINE_DEPOT, MINE_DEPOT_LANDING = (22, HUB_X), (23, HUB_X)
mine_tiles[4][HUB_X] = T('seam-landing')
depot(mine_tiles, MINE_DEPOT)
mine_tiles[MINE_DOOR[0]][MINE_DOOR[1]] = T('shelter-door')
mine_tiles[MINE_LANDING[0]][MINE_LANDING[1]] = T('drift-landing')
mine_tiles[MINE_DEPOT_LANDING[0]][MINE_DEPOT_LANDING[1]] = T('plaza-landing')
mine_tiles[CAVERN_DOOR[0]][CAVERN_DOOR[1]] = T('cavern-door')
mine_reserved = {MINE_DOOR, MINE_LANDING, MINE_DEPOT_LANDING, CAVERN_DOOR, CAVERN_RETURN, (4, HUB_X)}
mine_reserved |= rect_cells(20, HUB_X - 2, 22, HUB_X + 2)
for x in range(6, 42, 7):  # timber supports along the drift's north wall
    y = drift_y(x) - 2
    if (y, x) not in mine_floor:
        mine_tiles[y][x] = T('support')
for y, x in [(15, HUB_X - 4), (15, HUB_X + 5), (29, HUB_X - 7), (29, HUB_X + 7)]:
    if (y, x) not in mine_floor:
        mine_tiles[y][x] = T('lantern')
decorate(mine_tiles, edge_walls(mine_tiles, mine_floor, 1), ['rock', 'crate'], 0.08, 5, mine_reserved)
MINE_SUPPLIES = [(drift_y(20), 20), (drift_y(36), 36), (25, HUB_X - 6), (34, HUB_X - 9), (20, 57)]

################################################################
# Mining caverns (Personal stage): gas-filled caverns east of the colony.
# Load the fragile block south into the empty mine cart, clear player-unique
# track obstructions, and roll the cart west onto the hoist plate.

MCH, MCW = 32, 56
MINES_CAVERNS = 'mines-caverns:0-0'
cavern_floor = rect_cells(15, 1, 17, 10) | rect_cells(12, 5, 20, 10) | rect_cells(13, 10, 19, 51)
cavern_floor |= ellipse_cells((16, 20), 9, 9, wobble=0.15, seed=7)
cavern_floor |= ellipse_cells((16, 33), 9, 9, wobble=0.15, seed=8)
cavern_floor |= ellipse_cells((16, 46), 9, 7, wobble=0.15, seed=9)
cavern_floor |= rect_cells(10, 45, 15, 51)  # room behind fragile block to push south into cart
cavern_tiles, cavern_status, cavern_floor = field_tiles(MCH, MCW, cavern_floor)
CAVERN_EXIT, CAVERN_ENTRY = (16, 1), (16, 2)
CAVERN_HOIST_PLATE, CAVERN_HOIST_JOB = (16, 8), (13, 8)
CAVERN_CART_HOME, CAVERN_BLOCK_HOME = (16, 48), (13, 48)
CAVERN_OBSTRUCTION_XS = [13, 16, 20, 23, 27, 30, 34, 37, 41, 44]
for x in range(CAVERN_HOIST_PLATE[1] + 1, CAVERN_CART_HOME[1] + 1):
    cavern_tiles[16][x] = T('rail-ew')
cavern_tiles[CAVERN_EXIT[0]][CAVERN_EXIT[1]] = T('cavern-exit')
cavern_tiles[16][3] = T('cavern-landing')
cavern_tiles[CAVERN_HOIST_PLATE[0]][CAVERN_HOIST_PLATE[1]] = T('hoist-plate')
cavern_tiles[CAVERN_HOIST_JOB[0]][CAVERN_HOIST_JOB[1]] = T('hoist')
cavern_tiles[CAVERN_CART_HOME[0]][CAVERN_CART_HOME[1]] = T('rail-ew', 'bw-ore-cart')
cavern_tiles[CAVERN_BLOCK_HOME[0]][CAVERN_BLOCK_HOME[1]] = T('floor', 'bw-fragile-block')
for idx, ox in enumerate(CAVERN_OBSTRUCTION_XS):
    kind = 'bw-cavern-rubble' if idx % 2 == 0 else 'bw-cavern-boulder'
    cavern_tiles[16][ox] = T('rail-ew', kind)
cavern_reserved = {CAVERN_EXIT, CAVERN_ENTRY, (16, 3), CAVERN_HOIST_PLATE, CAVERN_HOIST_JOB, CAVERN_CART_HOME, CAVERN_BLOCK_HOME}
cavern_reserved |= {(y, x) for y in range(11, 19) for x in range(46, 51)} | {(16, x) for x in range(8, 49)}
decorate(cavern_tiles, edge_walls(cavern_tiles, cavern_floor, 1), ['rock', 'support', 'lantern'], 0.08, 5, cavern_reserved)
CAVERN_SUPPLIES = [(14, 5), (18, 5), (10, 20), (22, 33)]

################################################################
# Woods field: a long winding trail from the camp (south-west edge) to a
# clearing with the relay hut; curving branches reach the wreck field and the
# entrance to the deep trident thicket.

WH, WW = 46, 64
woods_floor = line_cells(curve([(41, 2), (38, 9), (33, 13), (31, 20), (35, 26), (33, 32), (27, 36), (23, 38), (21, 42)]), 1)
woods_floor |= ellipse_cells((21, 44), 6, 7.5, wobble=0.3, seed=3)
woods_floor |= line_cells(curve([(17, 48), (12, 51), (8, 55), (7, 58)]), 1) | ellipse_cells((6, 58), 3.5, 4.5, wobble=0.25, seed=4)
woods_floor |= line_cells([(6, 58), (6, 61)], 1)
woods_floor |= line_cells(curve([(26, 45), (31, 48), (36, 49), (39, 52)]), 1) | ellipse_cells((40, 53), 4, 6.5, wobble=0.3, seed=5)
woods_floor |= line_cells(curve([(22, 51), (25, 55), (23, 59)]), 1) | ellipse_cells((23, 60), 3, 2.5, wobble=0.2, seed=6)
woods_floor |= line_cells(curve([(31, 20), (24, 16), (15, 19), (12, 26), (17, 32), (27, 36)]), 1)
woods_tiles, woods_status, woods_floor = field_tiles(WH, WW, woods_floor)
WOODS_DOOR, WOODS_LANDING = (41, 1), (41, 3)
WOODS_DEPOT, WOODS_DEPOT_LANDING = (21, 44), (22, 44)
TRIDENT_DOOR, TRIDENT_BACK = (6, 61), (6, 58)
depot(woods_tiles, WOODS_DEPOT)
woods_tiles[WOODS_DOOR[0]][WOODS_DOOR[1]] = T('camp-door')
woods_tiles[WOODS_LANDING[0]][WOODS_LANDING[1]] = T('trail-landing')
woods_tiles[WOODS_DEPOT_LANDING[0]][WOODS_DEPOT_LANDING[1]] = T('clearing-landing')
woods_tiles[TRIDENT_DOOR[0]][TRIDENT_DOOR[1]] = T('trident-door')
woods_reserved = {WOODS_DOOR, WOODS_LANDING, WOODS_DEPOT_LANDING, TRIDENT_DOOR, TRIDENT_BACK} | rect_cells(19, 42, 21, 46)
trees = edge_walls(woods_tiles, woods_floor, 3)
decorate(woods_tiles, trees, ['oak', 'pine', 'birch', 'pine'], 0.55, 2, woods_reserved)
for (y, x) in [(39, 50), (41, 55), (38, 56), (42, 51)]:
    if (y, x) in woods_floor:
        woods_tiles[y][x] = T('wreck')
for (y, x) in [(20, 40), (24, 46), (5, 56), (8, 59), (33, 18)]:
    if (y, x) in woods_floor and (y, x) not in woods_reserved:
        woods_tiles[y][x] = T('flower')
WOODS_SUPPLIES = [(33, 13), (23, 38), (12, 26), (36, 49)]

################################################################
# Woods trident zone (separate dangerous stage): three parallel prongs guarded
# by fast old-Bloopworld style prowlers. One prong holds the relay relic; each
# prong ends with a return teleporter back to the start (or walk back).

WTH, WTW = 48, 64
WOODS_TRIDENT = 'woods-trident:0-0'
trident_floor = rect_cells(22, 1, 26, 16) | ellipse_cells((24, 5), 4, 4)
trident_floor |= rect_cells(6, 13, 42, 17)
for py in (8, 24, 40):
    trident_floor |= rect_cells(py - 2, 15, py + 2, 60) | ellipse_cells((py, 57), 3.5, 4.5)
trident_tiles, trident_status, trident_floor = field_tiles(WTH, WTW, trident_floor)
TRIDENT_EXIT, TRIDENT_ENTRY, TRIDENT_RETURN_LANDING = (24, 1), (24, 2), (24, 3)
MAST_JOB = (40, 57)
TRIDENT_RETURNS = [(8, 60), (24, 60), (40, 60)]
trident_tiles[TRIDENT_EXIT[0]][TRIDENT_EXIT[1]] = T('trident-exit')
trident_tiles[TRIDENT_RETURN_LANDING[0]][TRIDENT_RETURN_LANDING[1]] = T('trident-landing')
trident_tiles[MAST_JOB[0]][MAST_JOB[1]] = T('mast')
for pad in TRIDENT_RETURNS:
    trident_tiles[pad[0]][pad[1]] = T('trident-return-pad')
trident_reserved = {TRIDENT_EXIT, TRIDENT_ENTRY, TRIDENT_RETURN_LANDING, MAST_JOB, *TRIDENT_RETURNS}
decorate(trident_tiles, edge_walls(trident_tiles, trident_floor, 2), ['oak', 'pine', 'birch', 'pine'], 0.6, 2, trident_reserved)
for (y, x) in [(7, 56), (23, 56), (39, 55), (24, 14)]:
    if (y, x) in trident_floor and (y, x) not in trident_reserved:
        trident_tiles[y][x] = T('flower')
TRIDENT_SUPPLIES = [(22, 6), (26, 6), (8, 34), (24, 34), (40, 34)]

################################################################
# Underwater: the work region is the outside of Aquatic Hotel Blue. Service
# tubes trace the hotel's silhouette, so its shape reads from outside: lit
# guest windows line the tube walls. Three silhouettes are prototyped.

DH, DW = 46, 64


def underwater(shape):
    hotel, tube, glass, crown = set(), set(), set(), set()
    if shape == 'dome':
        cy, cx = 21, 34
        for y in range(DH):
            for x in range(DW):
                r = math.hypot(y - cy, (x - cx) * 0.95)
                if r <= 10.5:
                    hotel.add((y, x))
                elif 11.5 <= r <= 14:
                    tube.add((y, x))
        crown = {(y, x) for y, x in hotel if y <= cy - 8}
        approach = line_cells([(21, 1), (21, 21)], 1)
        dock = rect_cells(35, 28, 41, 40)
        valves = [((3, 28), (2, 28), (8, 28)), ((3, 40), (2, 40), (8, 40))]  # home, push-from, socket
        tube |= rect_cells(1, 27, 9, 29) | rect_cells(1, 39, 9, 41)
        door_row = 21
    elif shape == 'tower':
        hotel = rect_cells(3, 26, 35, 37)
        crown = rect_cells(3, 26, 4, 37)
        tube = rect_cells(1, 23, 38, 25) | rect_cells(1, 38, 38, 40) | rect_cells(1, 23, 2, 40) | rect_cells(36, 23, 38, 40)
        approach = line_cells([(20, 1), (20, 23)], 1)
        dock = rect_cells(39, 27, 43, 36)
        tube |= rect_cells(11, 41, 13, 51) | rect_cells(28, 12, 30, 22)
        valves = [((12, 50), (12, 51), (12, 42)), ((29, 13), (29, 12), (29, 21))]
        door_row = 20
    else:  # wings: an H of two guest wings joined by a glass atrium
        hotel = rect_cells(6, 14, 36, 21) | rect_cells(6, 42, 36, 49) | rect_cells(16, 22, 25, 41)
        glass = rect_cells(17, 27, 24, 36)
        crown = rect_cells(6, 14, 7, 21) | rect_cells(6, 42, 7, 49)
        for y in range(DH):
            for x in range(DW):
                if (y, x) in hotel:
                    continue
                d = min((max(abs(y - hy), abs(x - hx)) for hy, hx in hotel if abs(y - hy) <= 3 and abs(x - hx) <= 3), default=9)
                if 1 <= d <= 3:
                    tube.add((y, x))
        tube |= rect_cells(8, 22, 15, 41)
        approach = line_cells([(26, 1), (26, 11)], 1)
        dock = rect_cells(29, 26, 39, 37)
        valves = [((10, 26), (9, 26), (14, 26)), ((10, 37), (9, 37), (14, 37))]
        door_row = 26
    floor = (tube | approach | dock) - hotel
    tiles, status, floor = field_tiles(DH, DW, floor)
    for y, x in hotel:
        rim = any((y + dy, x + dx) not in hotel for dy, dx in [(-1, 0), (1, 0), (0, -1), (0, 1), (-2, 0), (2, 0), (0, -2), (0, 2)])
        lit = rim and (y + x) % 2 == 0 if shape == 'dome' else (y % 3 == 1 and x % 2 == 0)
        tiles[y][x] = T('crown' if (y, x) in crown else 'glass' if (y, x) in glass else 'window' if lit else 'shell')
    dock_door = (max(y for y, _ in dock) - 1, (min(x for _, x in dock) + max(x for _, x in dock)) // 2)
    depot(tiles, dock_door)
    dock_landing = (dock_door[0] + 1, dock_door[1])
    job = (dock_door[0] - 3, dock_door[1] + 3)
    door, landing = (door_row, 1), (door_row, 3)
    tiles[door[0]][door[1]] = T('station-door')
    tiles[landing[0]][landing[1]] = T('tube-landing')
    tiles[dock_landing[0]][dock_landing[1]] = T('dock-landing')
    tiles[job[0]][job[1]] = T('panel')
    reserved = {door, landing, dock_landing, job} | rect_cells(dock_door[0] - 1, dock_door[1] - 2, dock_door[0], dock_door[1] + 2)
    names = ['valve-wheel-west', 'valve-wheel-east']
    for (home, push, socket), name in zip(valves, names):
        tiles[home[0]][home[1]] = T('floor', 'bw-' + name)
        tiles[socket[0]][socket[1]] = T('socket')
        reserved |= {home, push, socket} | set(line_cells([home, socket], 0))
    sign = next((y, x) for y, x in sorted(floor) if y == landing[0] and x > landing[1] + 6)
    tiles[sign[0]][sign[1]] = T('hotel-landing')
    reserved.add(sign)
    decorate(tiles, edge_walls(tiles, floor | hotel, 2), ['kelp', 'coral', 'kelp'], 0.25, 3, reserved | hotel)
    open_cells = sorted(floor - reserved - {v for valve in valves for v in line_cells([valve[1], valve[2]], 0)})
    supplies = sorted(open_cells, key=lambda c: (c[0] * 31 + c[1] * 17) % 97)[:3]
    return {'tiles': tiles, 'status': status, 'floor': floor, 'door': door, 'landing': landing,
            'dock_door': dock_door, 'dock_landing': dock_landing, 'job': job, 'valves': valves,
            'names': names, 'supplies': supplies, 'sign': sign}


depths = {shape: underwater(shape) for shape in ['dome', 'tower', 'wings']}
DEPTHS = depths[UNDERWATER_SHAPE]

################################################################
# Central Station (safe): line booths to the work regions, Continuity
# Transit's standard service, boards, arrivals, seating, cargo and cleaning.

CH, CW = 30, 44
central = [[T('t-void') for _ in range(CW)] for _ in range(CH)]
lanes = rect_cells(13, 4, 16, 39) | rect_cells(6, 7, 24, 9) | rect_cells(6, 15, 24, 17) | rect_cells(6, 23, 24, 25) | rect_cells(6, 33, 24, 35)
central_status = [[0] * CW for _ in range(CH)]
for y in range(2, CH - 2):
    for x in range(2, CW - 2):
        edge = y in (2, CH - 3) or x in (2, CW - 3)
        central[y][x] = T('t-wall' if edge else 't-floor')
        central_status[y][x] = int((y, x) in lanes and not edge)
LINE_BOOTHS = {'mines': (5, 8), 'woods': (5, 16), 'underwater': (5, 24)}
CONTINUITY_DESK, CENTRAL_BOARDS = (5, 34), [(11, 12), (11, 30)]
CENTRAL_PADS = {'mines': (23, 8), 'woods': (23, 16), 'underwater': (23, 24), 'terminal': (23, 34)}
for door in LINE_BOOTHS.values():
    storefront(central, door, 't-booth')
storefront(central, CONTINUITY_DESK, 't-office')
for board in CENTRAL_BOARDS:
    central[board[0]][board[1]] = T('t-board')
for pad in CENTRAL_PADS.values():
    central[pad[0]][pad[1]] = T('t-pad')
CENTRAL_SEATS = [(19, 5), (19, 12), (19, 20), (19, 28), (19, 38), (9, 20)]  # boards stand at (11, 12) and (11, 30)
for seat in CENTRAL_SEATS:
    central[seat[0]][seat[1]] = T('t-seat')
for y, x in [(12, 4), (12, 39), (17, 4), (17, 39)]:
    central[y][x] = T('t-pillar')
for y, x in [(4, 4), (4, 39), (21, 4), (21, 39)]:
    central[y][x] = T('t-planter')
for x in range(4, 40):
    central[25][x] = T('t-cargo')
for y, x in [(26, 4), (26, 5), (26, 38), (26, 39), (24, 39)]:
    central[y][x] = T('t-crate')
central[14][21] = T('t-welcome')
CARGO_START = (25, 6)

################################################################
# Homeworld Terminal (safe): quiet premium space. The passage desk is far
# beyond a worker's budget; the lounge is visible through glass and closed.

TH, TW = 26, 38
terminal = [[T('t-void') for _ in range(TW)] for _ in range(TH)]
terminal_status = [[0] * TW for _ in range(TH)]
runner = rect_cells(7, 4, 9, 20) | rect_cells(10, 9, 22, 11) | rect_cells(17, 4, 19, 33)
for y in range(2, TH - 2):
    for x in range(2, TW - 2):
        edge = y in (2, TH - 3) or x in (2, TW - 3)
        terminal[y][x] = T('t-wall' if edge else 't-floor')
        terminal_status[y][x] = int((y, x) in runner and not edge)
for y in range(3, 13):
    for x in range(22, 35):
        terminal[y][x] = T('t-glass' if x == 22 or y == 12 else 't-lounge')
for y, x in [(5, 25), (5, 29), (8, 27), (8, 31)]:
    terminal[y][x] = T('t-lounge-seat')
for y, x in [(4, 33), (10, 24), (10, 33)]:
    terminal[y][x] = T('t-lounge-plant')
terminal[13][27] = T('t-lounge-sign')
PASSAGE_DESK, MERIDIAN_DESK, TERMINAL_BOARD, TERMINAL_PAD = (5, 10), (5, 16), (10, 5), (18, 10)
storefront(terminal, PASSAGE_DESK, 't-office')
storefront(terminal, MERIDIAN_DESK, 't-booth')
terminal[TERMINAL_BOARD[0]][TERMINAL_BOARD[1]] = T('t-board')
terminal[TERMINAL_PAD[0]][TERMINAL_PAD[1]] = T('t-arrival')
TERMINAL_SEATS = [(15, 5), (15, 14), (21, 24), (21, 30)]
for seat in TERMINAL_SEATS:
    terminal[seat[0]][seat[1]] = T('t-seat')
for y, x in [(20, 4), (20, 20), (14, 20)]:
    terminal[y][x] = T('t-planter')
terminal[21][18] = T('t-forecourt')
for y, x in [(22, 14), (22, 22)]:
    terminal[y][x] = T('lantern')

################################################################
# Waiting rooms (safe): short procedures, a booth, and a locked staff door.

WAIT_ENTRY, WAIT_BOOTH = (12, 8), (4, 8)


def waiting_room(steps, staff_door, front):
    r = [[T('t-void') for _ in range(16)] for _ in range(16)]
    for y in range(2, 14):
        for x in range(2, 14):
            r[y][x] = T('w-wall' if y in (2, 13) or x in (2, 13) else 'w-floor')
    storefront(r, WAIT_BOOTH, 'w-booth')
    for step in steps:
        r[step[0]][step[1]] = T('w-kiosk')
    for y in (8, 10):
        for x in (6, 7, 9, 10):
            r[y][x] = T('w-seat')
    r[staff_door[0]][staff_door[1]] = T('w-door')
    r[front[0]][front[1]] = T(front[2])
    return r


WAIT1_STEPS, WAIT2_STEPS = [(10, 12)], [(9, 4), (9, 12)]
wait1 = waiting_room(WAIT1_STEPS, (6, 13), (6, 12, 'w-door-front-b'))
wait1[10][4] = T('w-seat')
wait1[WAIT_ENTRY[0]][WAIT_ENTRY[1]] = T('w-entry-1')
wait2 = waiting_room(WAIT2_STEPS, (6, 2), (6, 3, 'w-door-front-r'))
wait2[WAIT_ENTRY[0]][WAIT_ENTRY[1]] = T('w-entry-2')
WAIT_SEATS = [(8, 6), (8, 10), (10, 7), (10, 9)]

################################################################
# Areas and spaces

def at(stage, point):
    return {'stage': stage, 'y': point[0], 'x': point[1]}


MINES, WOODS, DEPTH_ROOMS = 'labor-mines', 'labor-woods', 'labor-depths'
MINES_FIELD, WOODS_FIELD, DEPTHS_FIELD = 'mines-field:0-0', 'woods-field:0-0', 'depths-field:0-0'
CENTRAL, TERMINAL, WAIT1, WAIT2 = 'transit-central:0-0', 'transit-terminal:0-0', 'transit-wait:0-0', 'transit-wait:0-1'
area_list = [
    area(f'{MINES}:0-0', blueprint(shelter('mine'), primary='labor-steel'),
         [transport(ROOM_EXIT, MINES_FIELD, MINE_LANDING)]),
    area(f'{MINES}:0-1', blueprint(dropoff('mine'), primary='labor-steel'),
         [transport(ROOM_EXIT, MINES_FIELD, MINE_DEPOT_LANDING)]),
    area(f'{WOODS}:0-0', blueprint(shelter('camp'), primary='woods-cabin'),
         [transport(ROOM_EXIT, WOODS_FIELD, WOODS_LANDING)]),
    area(f'{WOODS}:0-1', blueprint(dropoff('camp'), primary='woods-cabin'),
         [transport(ROOM_EXIT, WOODS_FIELD, WOODS_DEPOT_LANDING)]),
    area(f'{DEPTH_ROOMS}:0-0', blueprint(shelter('depth'), primary='labor-deep'),
         [transport(ROOM_EXIT, DEPTHS_FIELD, DEPTHS['landing'])]),
    area(f'{DEPTH_ROOMS}:0-1', blueprint(dropoff('depth'), primary='labor-deep'),
         [transport(ROOM_EXIT, DEPTHS_FIELD, DEPTHS['dock_landing'])]),
]
mines_field = area(MINES_FIELD, blueprint(mine_tiles, rounded_ground(mine_status), 'labor-rock', 'labor-tunnel'),
                   [transport(MINE_DOOR, f'{MINES}:0-0', (12, 8), allowed_teams=['sky-blue'], denied_message='Colony shelter · Sky Blue crew only.'),
                    transport(MINE_DEPOT, f'{MINES}:0-1', (12, 8)),
                    transport(CAVERN_DOOR, MINES_CAVERNS, CAVERN_ENTRY)], safe=False)
mines_caverns = area(MINES_CAVERNS, blueprint(cavern_tiles, rounded_ground(cavern_status), 'labor-rock', 'labor-tunnel'),
                     [transport(CAVERN_EXIT, MINES_FIELD, CAVERN_RETURN)], safe=False, load_strategy='Personal')
woods_field = area(WOODS_FIELD, blueprint(woods_tiles, rounded_ground(woods_status), 'willow-moss', 'willow-path'),
                   [transport(WOODS_DOOR, f'{WOODS}:0-0', (12, 8), allowed_teams=['fuchsia'], denied_message='Relay camp · Fuchsia crew only.'),
                    transport(WOODS_DEPOT, f'{WOODS}:0-1', (12, 8)),
                    transport(TRIDENT_DOOR, WOODS_TRIDENT, TRIDENT_ENTRY)], safe=False)
woods_trident = area(WOODS_TRIDENT, blueprint(trident_tiles, rounded_ground(trident_status), 'willow-moss', 'willow-path'),
                     [transport(TRIDENT_EXIT, WOODS_FIELD, TRIDENT_BACK)]
                     + [transport(pad, WOODS_TRIDENT, TRIDENT_RETURN_LANDING, confirmation=True, count_teleport=True, count_death=True)
                        for pad in TRIDENT_RETURNS],
                     safe=False)


def depths_area(name, layout):
    return area(name, blueprint(layout['tiles'], rounded_ground(layout['status']), 'depth-sea', 'depth-tube'),
                [transport(layout['door'], f'{DEPTH_ROOMS}:0-0', (12, 8)), transport(layout['dock_door'], f'{DEPTH_ROOMS}:0-1', (12, 8))], safe=False)


depths_field = depths_area(DEPTHS_FIELD, DEPTHS)
prototype_fields = [depths_area(f'depths-proto-{shape}:0-0', layout) for shape, layout in depths.items() if shape != UNDERWATER_SHAPE]
central_area = area(CENTRAL, blueprint(central, rounded_ground(central_status), 'transit-floor', 'transit-lane'))
terminal_area = area(TERMINAL, blueprint(terminal, rounded_ground(terminal_status), 'terminal-carpet', 'terminal-runner'))
wait_areas = [area(WAIT1, blueprint(wait1, primary='wait-carpet')), area(WAIT2, blueprint(wait2, primary='wait-floor'))]
fields = [mines_field, mines_caverns, woods_field, woods_trident, depths_field, *prototype_fields]

################################################################
# Population

def spawn(id, stage, kind, point=(0, 0), *, interval=30, amount=1, **extra):
    rule = {'id': id, 'stage': stage, 'kind': kind, 'trigger': 'interval', 'count': 1,
            'maxAlive': 1, 'cooldownSeconds': interval, 'randomPosition': False,
            'y': point[0], 'x': point[1], 'amount': amount, 'lifetimeSeconds': 120}
    rule.update(extra)
    return rule


def region(y, x, height, width):
    return {'y': y, 'x': x, 'height': height, 'width': width}


def hostile(id, name, appearance, health, interval, radius, damage, attack_radius=1):
    return {'id': id, 'name': name, 'team': 'wild', 'appearance': appearance, 'health': health, 'money': 0,
            'intervalMs': interval, 'lifetimeSeconds': 120,
            'program': [{'action': 'chase', 'ticks': 3, 'condition': 'player-nearby', 'radius': radius},
                        {'action': 'attack', 'ticks': 1, 'condition': 'player-nearby', 'radius': attack_radius, 'damage': damage},
                        {'action': 'wander', 'ticks': 1, 'condition': 'always'}]}


def gas_hazard(id, name, appearance, interval, damage):
    return {'id': id, 'name': name, 'team': 'wild', 'appearance': appearance, 'health': 100, 'money': 0,
            'intervalMs': interval, 'lifetimeSeconds': 60, 'hazard': True,
            'program': [{'action': 'wander', 'ticks': 1, 'condition': 'always', 'damage': damage}]}


def ambient(id, name, appearance, interval, lifetime, program):
    return {'id': id, 'name': name, 'team': 'commuters', 'appearance': appearance, 'health': 100, 'money': 0,
            'intervalMs': interval, 'lifetimeSeconds': lifetime, 'ambient': True,
            'program': [{'action': action, 'ticks': ticks, 'condition': 'always'} for action, ticks in program]}


npcs = [
    willow['WILD_BLOOP'],
    hostile('rock-crawler', 'Rock crawler', 'labor-crawler r0 labor-rail-b thick', 60, 750, 5, 25),
    hostile('thornback', 'Thornback', 'woods-thorn r1 woods-bark-b thick', 50, 600, 6, 20),
    hostile('thicket-prowler', 'Thicket prowler', 'prowler-red r1 prowler-trim-b thick', 100, 280, 8, 50, attack_radius=2),
    hostile('eel', 'Tube eel', 'depth-eel r1 depth-glow-b thin', 35, 380, 6, 15),
    gas_hazard('cave-gas', 'Cave gas', 'cave-gas trsp60 r1', 240, 20),
    ambient('queuer', 'Traveller', 'transit-coat r1 transit-trim-b thin', 850, 60, [('north', 16), ('wait', 5), ('north', 2), ('despawn', 1)]),
    ambient('arrival-mines', 'Arriving traveller', 'transit-coat2 r1 transit-trim-b thin', 750, 60, [('north', 9), ('east', 8), ('north', 9), ('despawn', 1)]),
    ambient('arrival-woods', 'Arriving traveller', 'transit-coat2 r1 transit-trim-b thin', 750, 60, [('north', 9), ('east', 18), ('north', 9), ('despawn', 1)]),
    ambient('arrival-depths', 'Arriving traveller', 'transit-coat2 r1 transit-trim-b thin', 750, 60, [('north', 9), ('west', 16), ('north', 9), ('despawn', 1)]),
    ambient('arrival-terminal', 'Arriving traveller', 'transit-coat2 r1 transit-trim-b thin', 750, 60, [('north', 9), ('west', 10), ('north', 9), ('despawn', 1)]),
    ambient('sitter', 'Waiting traveller', 'transit-coat3 r1 transit-trim-b thin', 2000, 3600, [('wait', 50)]),
    ambient('cargo-drone', 'Cargo drone', 'transit-cargo r0 transit-trim-b med', 700, 3600, [('east', 32), ('wait', 3), ('west', 32), ('wait', 3)]),
    ambient('cleaner', 'Cleaning drone', 'transit-clean r1 transit-trim-b thin', 1300, 3600, [('wander', 1)]),
    ambient('attendant', 'Terminal attendant', 'terminal-suit r1 terminal-gold-b thin', 1500, 3600, [('wander', 1), ('wait', 2)]),
    ambient('patron', 'Homeworld traveller', 'terminal-gold r1 terminal-suit-b med', 900, 60, [('north', 9), ('east', 6), ('north', 4), ('despawn', 1)]),
]

spawns = list(willow['spawns'])
for stage, item, points in [(f'{MINES}:0-0', 'ore', [(8, 4), (10, 3)]),
                            (f'{WOODS}:0-0', 'salvage', [(8, 4), (10, 3)]),
                            (f'{DEPTH_ROOMS}:0-0', 'filter', [(8, 4), (10, 3)])]:
    prefix = stage.split(':')[0]
    spawns += [spawn(f'{prefix}-starter-{item}-{i}', stage, 'item', p, interval=30, item=item) for i, p in enumerate(points)]
    spawns += [spawn(f'{prefix}-starter-power', stage, 'powerup', (7, 8), interval=25),
               spawn(f'{prefix}-starter-boost', stage, 'boost', (7, 9), interval=20, amount=3)]
for stage, label, supplies in [(MINES_FIELD, 'mines', MINE_SUPPLIES), (WOODS_FIELD, 'woods', WOODS_SUPPLIES), (DEPTHS_FIELD, 'depths', DEPTHS['supplies'])]:
    for i, point in enumerate(supplies):
        kind = 'powerup' if i % 2 == 0 else 'boost'
        spawns.append(spawn(f'{label}-supply-{i}', stage, kind, point, interval=35, amount=2))
for i, point in enumerate(CAVERN_SUPPLIES):
    kind = 'boost' if i == 1 else 'powerup'
    spawns.append(spawn(f'caverns-supply-{i}', MINES_CAVERNS, kind, point, interval=16 if kind == 'powerup' else 22, amount=2))
for i, point in enumerate(TRIDENT_SUPPLIES):
    kind = 'boost' if i % 2 == 1 else 'powerup'
    spawns.append(spawn(f'trident-supply-{i}', WOODS_TRIDENT, kind, point, interval=18, amount=2))
spawns += [spawn(f'mines-nook-ore-{i}', MINES_FIELD, 'item', nook, interval=50, amount=2, item='ore') for i, nook in enumerate(MINE_NOOKS)]
spawns += [
    spawn('mines-north-geode', MINES_FIELD, 'item', (4, HUB_X + 2), interval=60, item='geode'),
    spawn('mines-gallery-geodes', MINES_FIELD, 'item', interval=75, item='geode', randomPosition=True, region=region(30, HUB_X - 14, 9, 16), minPlayerDistance=3, maxAlive=2),
    spawn('mines-seam-crawlers', MINES_FIELD, 'npc', interval=20, npc='rock-crawler', randomPosition=True, region=region(1, HUB_X - 4, 13, 9), minPlayerDistance=4, maxAlive=2),
    spawn('mines-drift-crawlers', MINES_FIELD, 'npc', interval=30, npc='rock-crawler', randomPosition=True, region=region(14, 8, 12, 30), minPlayerDistance=5, maxAlive=2),
    spawn('mines-gallery-crawlers', MINES_FIELD, 'npc', interval=30, npc='rock-crawler', randomPosition=True, region=region(29, HUB_X - 14, 10, 18), minPlayerDistance=5, maxAlive=2),
    spawn('caverns-gas-west', MINES_CAVERNS, 'npc', interval=10, npc='cave-gas', randomPosition=True, region=region(8, 13, 17, 11), minPlayerDistance=4, count=2, maxAlive=4, lifetimeSeconds=60),
    spawn('caverns-gas-mid', MINES_CAVERNS, 'npc', interval=10, npc='cave-gas', randomPosition=True, region=region(8, 25, 17, 12), minPlayerDistance=4, count=2, maxAlive=4, lifetimeSeconds=60),
    spawn('caverns-gas-east', MINES_CAVERNS, 'npc', interval=10, npc='cave-gas', randomPosition=True, region=region(8, 38, 17, 12), minPlayerDistance=4, count=2, maxAlive=4, lifetimeSeconds=60),
    spawn('woods-wreck-salvage', WOODS_FIELD, 'item', interval=35, item='salvage', randomPosition=True, region=region(35, 46, 10, 14), minPlayerDistance=3, maxAlive=3),
    spawn('woods-loop-salvage', WOODS_FIELD, 'item', interval=60, item='salvage', randomPosition=True, region=region(11, 10, 22, 10), minPlayerDistance=3, maxAlive=1),
    spawn('woods-trail-thornbacks', WOODS_FIELD, 'npc', interval=28, npc='thornback', randomPosition=True, region=region(24, 8, 20, 36), minPlayerDistance=5, maxAlive=2),
    spawn('woods-wreck-thornbacks', WOODS_FIELD, 'npc', interval=25, npc='thornback', randomPosition=True, region=region(33, 44, 12, 16), minPlayerDistance=5, maxAlive=2),
    spawn('woods-mast-thornbacks', WOODS_FIELD, 'npc', interval=30, npc='thornback', randomPosition=True, region=region(2, 50, 12, 13), minPlayerDistance=4, maxAlive=1),
    spawn('trident-prowlers-north', WOODS_TRIDENT, 'npc', interval=18, npc='thicket-prowler', randomPosition=True, region=region(5, 20, 7, 36), minPlayerDistance=6, count=2, maxAlive=3),
    spawn('trident-prowlers-mid', WOODS_TRIDENT, 'npc', interval=18, npc='thicket-prowler', randomPosition=True, region=region(21, 20, 7, 36), minPlayerDistance=6, count=2, maxAlive=3),
    spawn('trident-prowlers-south', WOODS_TRIDENT, 'npc', interval=18, npc='thicket-prowler', randomPosition=True, region=region(37, 20, 7, 36), minPlayerDistance=6, count=2, maxAlive=3),
    spawn('trident-north-salvage', WOODS_TRIDENT, 'item', (7, 56), interval=45, item='salvage', amount=2),
    spawn('trident-mid-salvage', WOODS_TRIDENT, 'item', (23, 56), interval=45, item='salvage', amount=2),
    spawn('depths-filters', DEPTHS_FIELD, 'item', interval=45, item='filter', randomPosition=True, region=region(1, 1, DH - 2, DW - 2), minPlayerDistance=4, maxAlive=3),
    spawn('depths-eels', DEPTHS_FIELD, 'npc', interval=18, npc='eel', randomPosition=True, region=region(1, 1, DH - 2, DW - 2), minPlayerDistance=5, count=2, maxAlive=4),
]
AMBIENT_WALKERS = [
    (CENTRAL, CENTRAL_PADS['mines'], 'queuer', (5, 8)),
    (CENTRAL, CENTRAL_PADS['woods'], 'queuer', (5, 16)),
    (CENTRAL, CENTRAL_PADS['underwater'], 'queuer', (5, 24)),
    (CENTRAL, CENTRAL_PADS['terminal'], 'queuer', (5, 34)),
    (CENTRAL, CENTRAL_PADS['mines'], 'arrival-mines', (5, 16)),
    (CENTRAL, CENTRAL_PADS['woods'], 'arrival-woods', (5, 34)),
    (CENTRAL, CENTRAL_PADS['underwater'], 'arrival-depths', (5, 8)),
    (CENTRAL, CENTRAL_PADS['terminal'], 'arrival-terminal', (5, 24)),
    (TERMINAL, TERMINAL_PAD, 'patron', (5, 16)),
]
for i, pad in enumerate(CENTRAL_PADS.values()):
    spawns.append(spawn(f'central-queue-{i}', CENTRAL, 'npc', pad, interval=22 + 3 * i, npc='queuer', lifetimeSeconds=60))
for i, (pad, npc_id) in enumerate([(CENTRAL_PADS['mines'], 'arrival-mines'), (CENTRAL_PADS['woods'], 'arrival-woods'),
                                    (CENTRAL_PADS['underwater'], 'arrival-depths'), (CENTRAL_PADS['terminal'], 'arrival-terminal')]):
    spawns.append(spawn(f'central-arrival-{i}', CENTRAL, 'npc', pad, interval=18 + 3 * i, npc=npc_id, lifetimeSeconds=60))
for i, seat in enumerate(CENTRAL_SEATS[:5]):
    spawns.append(spawn(f'central-seat-{i}', CENTRAL, 'npc', seat, interval=60, npc='sitter', lifetimeSeconds=3600))
spawns += [
    spawn('central-cargo', CENTRAL, 'npc', CARGO_START, interval=60, npc='cargo-drone', lifetimeSeconds=3600),
    spawn('central-cleaners', CENTRAL, 'npc', interval=60, npc='cleaner', randomPosition=True, region=region(12, 4, 6, 36), maxAlive=2, lifetimeSeconds=3600),
    spawn('terminal-attendants', TERMINAL, 'npc', interval=60, npc='attendant', randomPosition=True, region=region(6, 4, 15, 16), maxAlive=2, lifetimeSeconds=3600),
    spawn('terminal-patrons', TERMINAL, 'npc', TERMINAL_PAD, interval=24, npc='patron', lifetimeSeconds=60),
]
for i, seat in enumerate(TERMINAL_SEATS[:2]):
    spawns.append(spawn(f'terminal-seat-{i}', TERMINAL, 'npc', seat, interval=60, npc='sitter', lifetimeSeconds=3600))
for stage in [WAIT1, WAIT2]:
    for i, seat in enumerate(WAIT_SEATS[:3]):
        spawns.append(spawn(f'{stage.replace(":", "-")}-seat-{i}', stage, 'npc', seat, interval=60, npc='sitter', lifetimeSeconds=3600))

################################################################
# Story: items, services, travel, regions, jobs

items = [
    {'id': 'ore', 'name': 'Raw ore', 'color': 'labor-ore', 'stack': 20, 'price': 3, 'description': 'Sorted by hand in the colony.'},
    {'id': 'salvage', 'name': 'Relay salvage', 'color': 'labor-salvage', 'stack': 20, 'price': 3, 'description': 'Scrap from woods relays.'},
    {'id': 'filter', 'name': 'Spent filter', 'color': 'labor-filter', 'stack': 20, 'price': 3, 'description': 'Pulled from underwater air lines.'},
    {'id': 'geode', 'name': 'Geode', 'color': 'labor-geode', 'stack': 5, 'price': 18, 'description': 'Found only in the geode gallery.'},
    {'id': 'seam-crystal', 'name': 'Seam crystal', 'color': 'labor-seam', 'protected': True, 'description': 'Chipped from the deep seam and sent up the hoist. Every foreman knows the colour.'},
    {'id': 'relay-tag', 'name': 'Relay tag', 'color': 'woods-brass', 'protected': True, 'description': 'A brass tag for a relay you brought back online.'},
    {'id': 'service-badge', 'name': 'Hotel Blue service badge', 'color': 'depth-badge', 'protected': True, 'description': 'AQUATIC HOTEL BLUE · Maintenance. Staff entrance only.'},
]
MINES_START, WOODS_START = at(f'{MINES}:0-0', ARRIVAL), at(f'{WOODS}:0-0', ARRIVAL)
services = [
    {'id': 'mines', 'label': 'Colony shelter', 'region': 'Mining colony', 'location': MINES_START, 'price': RESPAWN_FEE, 'teams': ['sky-blue']},
    {'id': 'woods', 'label': 'Relay camp', 'region': 'Relay woods', 'location': WOODS_START, 'price': RESPAWN_FEE, 'teams': ['fuchsia']},
    {'id': 'underwater', 'label': 'Pressure station', 'region': 'Pressure depths', 'location': at(f'{DEPTH_ROOMS}:0-0', ARRIVAL), 'price': DEPTHS_FEE},
]


def route(id, label, frm, to, cls, price, dest=None, wait=None, operator='', requirement='', unavailable=False):
    value = {'id': id, 'label': label, 'from': frm, 'to': to, 'class': cls, 'price': price,
             'destination': dest or {'stage': '', 'y': 0, 'x': 0}}
    if wait:
        value['waitingRoom'] = wait
    for key, v in [('operator', operator), ('requirement', requirement)]:
        if v:
            value[key] = v
    if unavailable:
        value['unavailable'] = True
    return value


routes = [
    # Lines into the work regions offer free instant cheap service (no worker is
    # ever stranded at the station) alongside paid standard waiting-room service;
    # leaving work costs a fare.
    route('central-mines', 'Colony line', 'central', 'mines', 'cheap', 0, at(f'{MINES}:0-1', PAD)),
    route('central-mines-standard', 'Colony line · standard service', 'central', 'mines', 'standard', STANDARD_WORK_FARE,
          at(f'{MINES}:0-1', PAD), at(WAIT1, WAIT_ENTRY), operator='Continuity Transit'),
    route('mines-central', 'Colony line to Central', 'mines', 'central', 'cheap', CHEAP_FARE, at(CENTRAL, CENTRAL_PADS['mines'])),
    route('central-woods', 'Relay line', 'central', 'woods', 'cheap', 0, at(f'{WOODS}:0-1', PAD)),
    route('central-woods-standard', 'Relay line · standard service', 'central', 'woods', 'standard', STANDARD_WORK_FARE,
          at(f'{WOODS}:0-1', PAD), at(WAIT1, WAIT_ENTRY), operator='Continuity Transit'),
    route('woods-central', 'Relay line to Central', 'woods', 'central', 'cheap', CHEAP_FARE, at(CENTRAL, CENTRAL_PADS['woods'])),
    route('central-underwater', 'Pressure line', 'central', 'underwater', 'cheap', 0, at(f'{DEPTH_ROOMS}:0-1', PAD)),
    route('central-underwater-standard', 'Pressure line · standard service', 'central', 'underwater', 'standard', STANDARD_WORK_FARE,
          at(f'{DEPTH_ROOMS}:0-1', PAD), at(WAIT1, WAIT_ENTRY), operator='Continuity Transit'),
    route('underwater-central', 'Pressure line to Central', 'underwater', 'central', 'cheap', DEPTHS_FARE, at(CENTRAL, CENTRAL_PADS['underwater'])),
    route('central-terminal', 'Standard service to the Homeworld Terminal', 'central', 'terminal', 'standard', STANDARD_FARE,
          at(TERMINAL, TERMINAL_PAD), at(WAIT1, WAIT_ENTRY), operator='Continuity Transit'),
    route('terminal-central', 'Standard return to Central Station', 'terminal', 'central', 'standard', 0,
          at(CENTRAL, CENTRAL_PADS['terminal']), at(WAIT2, WAIT_ENTRY), operator='Meridian Transfer'),
    route('terminal-paradise', 'Homeworld passage · Earth Island', 'terminal', 'paradise', 'standard', HOMEWORLD_FARE,
          requirement='Boarding by reservation', unavailable=True),
    route('terminal-winter', 'Homeworld passage · Winter Wonderland', 'terminal', 'winter', 'standard', HOMEWORLD_FARE,
          requirement='Boarding by reservation', unavailable=True),
]
regions = [
    {'id': 'mines', 'name': 'Mining colony', 'safety': 'mixed', 'x': 16, 'y': 28,
     'stages': [f'{MINES}:0-0', f'{MINES}:0-1', MINES_FIELD, MINES_CAVERNS],
     'description': 'Cold drifts and warm shelters. The long drift links the colony shelter to the drop-off; gas-filled caverns lie east.',
     'services': ['Respawn office', 'Assay shop', 'Drop-off departures & buyer']},
    {'id': 'woods', 'name': 'Relay woods', 'safety': 'mixed', 'x': 16, 'y': 74,
     'stages': [f'{WOODS}:0-0', f'{WOODS}:0-1', WOODS_FIELD, WOODS_TRIDENT],
     'description': 'Dense woods around winding trails. The deep trident thicket holds the lost relay beyond fierce prowlers.',
     'services': ['Respawn office', 'Salvage buyer', 'Relay hut departures & buyer']},
    {'id': 'underwater', 'name': 'Pressure depths', 'safety': 'mixed', 'x': 46, 'y': 90,
     'stages': [f'{DEPTH_ROOMS}:0-0', f'{DEPTH_ROOMS}:0-1', DEPTHS_FIELD, *[f['name'] for f in prototype_fields]],
     'description': 'Service tubes wrapped around something large and warmly lit. The crews keep its air and pressure right.',
     'services': ['Respawn office (purchase)', 'Parts exchange', 'Maintenance dock departures & buyer']},
    {'id': 'central', 'name': 'Central Station', 'safety': 'safe', 'x': 48, 'y': 56,
     'stages': [CENTRAL, WAIT1],
     'description': 'The busy hub. Line booths offer free cheap service and paid standard service to work regions; Continuity Transit serves the Terminal.',
     'services': ['Cheap & standard service to work regions', 'Standard service to the Homeworld Terminal']},
    {'id': 'terminal', 'name': 'Homeworld Terminal', 'safety': 'safe', 'x': 84, 'y': 38,
     'stages': [TERMINAL, WAIT2],
     'description': 'Quiet carpet, gold trim and a lounge you can only look into. Homeworld passage boards here, by reservation.',
     'services': ['Homeworld passage (by reservation)', 'Standard return to Central Station']},
    {'id': 'hotel', 'name': 'Aquatic Hotel Blue', 'safety': 'safe', 'x': 72, 'y': 92, 'stages': [],
     'description': 'Guests only. Its maintenance contract employs the depth crews.'},
    {'id': 'paradise', 'name': 'Earth Island', 'safety': 'safe', 'x': 96, 'y': 12, 'stages': [],
     'description': 'A homeworld of clear water and private docks.'},
    {'id': 'winter', 'name': 'Winter Wonderland', 'safety': 'safe', 'x': 92, 'y': 66, 'stages': [],
     'description': 'A homeworld of soft snow and heated rooms.'},
]
jobs = [
    {'id': 'hoist-load', 'label': 'Deep cavern hoist', 'item': 'seam-crystal',
     'brief': 'Push the fragile block south into the empty mine cart, clear the track ahead, and roll the loaded cart west onto the hoist plate. Keep blasts clear of the fragile load.',
     'placed': [{'name': 'ore-cart', 'state': 'loaded', 'stage': MINES_CAVERNS, 'y': CAVERN_HOIST_PLATE[0], 'x': CAVERN_HOIST_PLATE[1]}],
     'reset': [{'name': 'ore-cart', 'stage': MINES_CAVERNS, 'y': CAVERN_CART_HOME[0], 'x': CAVERN_CART_HOME[1]},
               {'name': 'fragile-block', 'stage': MINES_CAVERNS, 'y': CAVERN_BLOCK_HOME[0], 'x': CAVERN_BLOCK_HOME[1]}],
     'obstructions': {'stage': MINES_CAVERNS, 'keep': 5, 'spots': [{'y': 16, 'x': x} for x in CAVERN_OBSTRUCTION_XS]}},
    {'id': 'relay-repair', 'label': 'Deep thicket relay', 'item': 'relay-tag',
     'brief': 'You reached the lost relay mast at the end of the thicket prong. Claim the brass tag and return—on foot, or via the return pad.'},
    {'id': 'pressure-restore', 'label': 'Pressure board', 'item': 'service-badge',
     'brief': 'Guest-level pressure is low. Push both valve wheels onto their sockets, then restore pressure from this board. Hotel Blue issues a service badge to crews who do.',
     'placed': [{'name': n, 'stage': DEPTHS_FIELD, 'y': v[2][0], 'x': v[2][1]} for n, v in zip(DEPTHS['names'], DEPTHS['valves'])],
     'reset': [{'name': n, 'stage': DEPTHS_FIELD, 'y': v[0][0], 'x': v[0][1]} for n, v in zip(DEPTHS['names'], DEPTHS['valves'])]},
]


def point(id, kind, label, stage, p, **extra):
    value = {'id': id, 'kind': kind, 'label': label, 'stage': stage, 'y': p[0], 'x': p[1]}
    value.update(extra)
    return value


DROP_BOARD = 'Cheap service reaches Central Station. Standard service, homeworld passage and more depart from there.'
service_points = []
for prefix, stage, buyer, region_id in [('mines', f'{MINES}:0-0', 'Assay shop', 'mines'), ('woods', f'{WOODS}:0-0', 'Salvage buyer', 'woods'), ('depths', f'{DEPTH_ROOMS}:0-0', 'Parts exchange', 'underwater')]:
    service_points += [
        point(f'{prefix}-office', 'respawn', 'Respawn office', stage, (4, 4)),
        point(f'{prefix}-buyer', 'buyer', buyer, stage, (4, 11), reward='first-shift'),
    ]
for prefix, stage, buyer, region_id in [('mines', f'{MINES}:0-1', 'Assay counter', 'mines'), ('woods', f'{WOODS}:0-1', 'Salvage counter', 'woods'), ('depths', f'{DEPTH_ROOMS}:0-1', 'Dock exchange', 'underwater')]:
    departure = next(r['id'] for r in routes if r['from'] == region_id)
    service_points += [
        point(f'{prefix}-departures', 'departure', 'Departures · cheap service', stage, (4, 8), routes=[departure],
              text='Cheap service: instant, no waiting room. Your belongings travel with you.'),
        point(f'{prefix}-drop-buyer', 'buyer', buyer, stage, (4, 11), reward='first-shift'),
        point(f'{prefix}-drop-board', 'board', 'Transit board', stage, (6, 4), routes=[departure, 'central-terminal', 'terminal-paradise'],
              reveals=['central'] + (['hotel'] if region_id == 'underwater' else []),
              text=DROP_BOARD + ('\n\nAQUATIC HOTEL BLUE · Maintenance contract. Crews: keep guest-level pressure steady.' if region_id == 'underwater' else '')),
    ]
service_points += [
    point('mines-hoist', 'job', 'Deep cavern hoist', MINES_CAVERNS, CAVERN_HOIST_JOB, job='hoist-load'),
    point('woods-mast', 'job', 'Lost relay mast', WOODS_TRIDENT, MAST_JOB, job='relay-repair'),
    point('depths-panel', 'job', 'Pressure board', DEPTHS_FIELD, DEPTHS['job'], job='pressure-restore'),
]
for region_id, door in LINE_BOOTHS.items():
    name = {'mines': 'Colony line', 'woods': 'Relay line', 'underwater': 'Pressure line'}[region_id]
    service_points.append(point(f'central-{region_id}-line', 'departure', name, CENTRAL, door,
                                routes=[f'central-{region_id}', f'central-{region_id}-standard'],
                                text='Crew service: cheap instant service is free; standard waiting-room service is $20.'))
service_points += [
    point('central-continuity', 'departure', 'Continuity Transit · Standard service', CENTRAL, CONTINUITY_DESK, routes=['central-terminal'],
          text='Standard service keeps you comfortable in our lounge until your arrival is confirmed. Return transfers from the terminal are complimentary.'),
    point('central-board-west', 'board', 'Departures', CENTRAL, CENTRAL_BOARDS[0], routes=['central-mines', 'central-woods', 'central-underwater', 'central-terminal'], reveals=['mines', 'woods', 'underwater', 'terminal']),
    point('central-board-east', 'board', 'Onward services', CENTRAL, CENTRAL_BOARDS[1], routes=['central-terminal', 'terminal-paradise', 'terminal-winter'], reveals=['terminal'],
          text='Homeworld passage boards at the Homeworld Terminal. Reach the terminal by Continuity Transit standard service.'),
    point('terminal-passage', 'departure', 'Homeworld passage', TERMINAL, PASSAGE_DESK, routes=['terminal-paradise', 'terminal-winter'],
          text='Passage to the homeworlds. Fares are per traveller and include continuity of care.'),
    point('terminal-meridian', 'departure', 'Meridian Transfer · Returns', TERMINAL, MERIDIAN_DESK, routes=['terminal-central'],
          text='Your return to Central Station is included with your standard fare.'),
    point('terminal-board', 'board', 'Homeworld departures', TERMINAL, TERMINAL_BOARD, routes=['terminal-paradise', 'terminal-winter', 'terminal-central'], reveals=['paradise', 'winter']),
    point('wait1-agreement', 'step', 'Standard service agreement', WAIT1, WAIT1_STEPS[0], action='Sign',
          text='Your belongings have been transmitted ahead and await you on arrival.\n\nYou will remain in this lounge until your arrival is confirmed. After confirmation, your lounge session ends in accordance with section 4(b).'),
    point('wait1-booth', 'transfer', 'Transfer booth', WAIT1, WAIT_BOOTH, requires=['wait1-agreement'],
          text='Please confirm once you have signed the agreement.'),
    point('wait2-scanner', 'step', 'Identity scanner', WAIT2, WAIT2_STEPS[0], action='Scan',
          text='Scan accepted. Your transfer has been routed.'),
    point('wait2-cohort', 'step', 'Cohort slips', WAIT2, WAIT2_STEPS[1], action='Collect slip',
          text='COHORT 7-R. Please retain this slip until your arrival is confirmed.\n\nCohort letters are assigned for internal routing. Your outbound cohort was 7-B.'),
    point('wait2-booth', 'transfer', 'Transfer booth', WAIT2, WAIT_BOOTH, requires=['wait2-scanner', 'wait2-cohort'],
          text='Meridian Transfer thanks you for your patience.'),
]
announcements = [
    {'stages': [CENTRAL], 'intervalSeconds': 40, 'messages': [
        'Welcome to Central Station. Line booths are along the north wall.',
        'The Colony line is running on time.',
        'Continuity Transit: standard service, with a lounge for every traveller.',
        'Cleaning in progress on the concourse. Please mind the drones.',
        'Reminder: belongings always travel with their owner.',
        'The Pressure line thanks crews for their work below.']},
    {'stages': [TERMINAL], 'intervalSeconds': 45, 'messages': [
        'Homeworld passage is boarding by reservation only.',
        'Earth Island travellers: your dock preferences are on file.',
        'Winter Wonderland: heated rooms are waiting.',
        'Please do not accept travel offers from unlicensed agents.']},
    {'stages': [WAIT1], 'intervalSeconds': 30, 'messages': [
        'Now serving 0412.', 'Please remain seated until your arrival is confirmed.', 'Continuity Transit: arrive as yourself.']},
    {'stages': [WAIT2], 'intervalSeconds': 30, 'messages': [
        'Cohort 7 to the booth, please.', 'Meridian Transfer: every traveller accounted for.', 'Please retain your cohort slip.']},
]
story = {
    'enabled': True, 'bagSlots': 8, 'startingCredits': START_CREDITS, 'deathCreditDropPercent': 100,
    'dropLifetimeSeconds': 120, 'friendlyFire': False, 'showDeaths': 'after-hotel',
    'items': items, 'services': services, 'servicePoints': service_points,
    'rewards': [{'id': 'first-shift', 'label': 'First shift bonus', 'credits': 15}],
    'regions': regions, 'routes': routes, 'jobs': jobs, 'announcements': announcements,
    'offerItems': ['seam-crystal', 'relay-tag', 'service-badge'],
}
manifest = {
    'name': 'Bloopworld',
    'description': 'Service work in the mines, woods and depths; a busy central station; and fares nobody here can afford.',
    'entry': MINES_START,
    'teams': [{'id': 'sky-blue', 'label': 'Sky Blue', 'color': 'sky-blue', 'spawn': MINES_START},
              {'id': 'fuchsia', 'label': 'Fuchsia', 'color': 'fuchsia', 'spawn': WOODS_START}],
    'defaultTeam': 'sky-blue', 'maxPlayers': 100, 'lifecycle': 'persistent',
    'npcs': npcs, 'spawns': spawns, 'achievements': [], 'puzzles': willow['puzzles'], 'story': story,
}

################################################################
# Validation: reachability, round trips, jobs, travel and spawn sites.

all_areas = [*area_list, *fields, central_area, terminal_area, *wait_areas]
by_stage = {a['name']: a for a in all_areas}
by_stage.update({a['name']: a for a in willow['all_areas']})
walk = K.walkable


def cell(stage, p):
    return by_stage[stage]['blueprint']['tiles'][p[0]][p[1]]


def open_from(stage, start):
    return reachable(by_stage[stage]['blueprint']['tiles'], walk, start)


for a in all_areas:
    for exit in a['transports']:
        dest = (exit['destY'], exit['destX'])
        assert exit['destStage'] in by_stage and walk(cell(exit['destStage'], dest)), f'Bad transport {exit}'
        assert not any((t['sourceY'], t['sourceX']) == dest for t in by_stage[exit['destStage']]['transports']), f'Teleport loop {exit}'
        assert not exit['destStage'].startswith('willow-'), 'The story never links to the Willow template'
    starts = [(t['destY'], t['destX']) for b in all_areas for t in b['transports'] if t['destStage'] == a['name']]
    starts += [(r['destination']['y'], r['destination']['x']) for r in routes if r['destination']['stage'] == a['name']]
    starts += [(r['waitingRoom']['y'], r['waitingRoom']['x']) for r in routes if r.get('waitingRoom', {}).get('stage') == a['name']]
    if not starts and a['name'].startswith('depths-proto-'):
        starts = [(t['sourceY'], t['sourceX'] + 2) for t in a['transports'][:1]]
    if a['name'] in (MINES_START['stage'], WOODS_START['stage']):
        starts.append(ARRIVAL)
    assert starts, f'Unreachable stage {a["name"]}'
    seen = open_from(a['name'], starts[0])
    for s in starts:
        assert s in seen, f'{a["name"]}: entry {s} is cut off from {starts[0]}'
    for t in a['transports']:
        assert (t['sourceY'], t['sourceX']) in seen, f'{a["name"]}: exit {t} unreachable'
    for p in service_points:
        if p['stage'] == a['name']:
            assert (p['y'], p['x']) in seen and not any((t['sourceY'], t['sourceX']) == (p['y'], p['x']) for t in a['transports']), f'Service point {p["id"]}'
    for rule in spawns:
        if rule['stage'] != a['name']:
            continue
        if rule['randomPosition']:
            b = rule['region']
            eligible = {(y, x) for y in range(b['y'], b['y'] + b['height']) for x in range(b['x'], b['x'] + b['width'])
                        if walk(a['blueprint']['tiles'][y][x])} & seen
            assert len(eligible) > rule['maxAlive'], f'Spawn region {rule["id"]} has too few reachable tiles'
        else:
            assert (rule['y'], rule['x']) in seen, f'Spawn {rule["id"]} unreachable'
assert {team for s in services for team in s.get('teams', [])} == {'sky-blue', 'fuchsia'}
assert not next(s for s in services if s['id'] == 'underwater').get('teams'), 'Underwater is never a default start'
assert all(not by_stage[p['stage']]['safe'] for p in service_points if p['kind'] == 'job'), 'Jobs are dangerous work'
# The cart travels straight west along the cavern track from home to hoist plate,
# and the fragile block can be pushed south from behind its home into the cart.
for x in range(CAVERN_HOIST_PLATE[1], CAVERN_CART_HOME[1] + 1):
    assert walk(cavern_tiles[16][x]), f'Cavern cart track blocked at x={x}'
for y in range(CAVERN_BLOCK_HOME[0] - 1, CAVERN_CART_HOME[0] + 1):
    assert walk(cavern_tiles[y][CAVERN_BLOCK_HOME[1]]), f'Block loading lane blocked at y={y}'
for y in (14, 15, 17, 18):
    for x in range(10, 51):
        assert walk(cavern_tiles[y][x]), f'Cavern bypass corridor blocked at ({y},{x})'
# Verify every ambient walker walks strictly walkable tiles and despawns on a door.
npc_by_id = {n['id']: n for n in npcs}
deltas = {'north': (-1, 0), 'south': (1, 0), 'east': (0, 1), 'west': (0, -1)}
for stage_name, start, npc_id, door in AMBIENT_WALKERS:
    y, x = start
    assert walk(cell(stage_name, (y, x))), f'Walker {npc_id} starts on blocked tile {(y, x)}'
    prog = npc_by_id[npc_id]['program']
    assert prog[-1]['action'] == 'despawn', f'Walker {npc_id} must end by despawning'
    for step in prog:
        if step['action'] in deltas:
            dy, dx = deltas[step['action']]
            for _ in range(step['ticks']):
                y += dy
                x += dx
                assert walk(cell(stage_name, (y, x))), f'Walker {npc_id} hit obstacle at {(y, x)} in {stage_name}'
    assert (y, x) == door, f'Walker {npc_id} ended at {(y, x)}, expected door {door}'
for layout in depths.values():
    seen = reachable(layout['tiles'], walk, layout['landing'])
    assert layout['dock_landing'] in seen and layout['job'] in seen
    for home, push, socket in layout['valves']:
        line = line_cells([push, socket], 0)
        assert all(walk(layout['tiles'][y][x]) for y, x in line) and push in seen, f'Valve route {home}->{socket}'
for r in routes:
    if r.get('unavailable'):
        continue
    for loc in [r['destination'], r.get('waitingRoom')]:
        if loc:
            assert not any((p['stage'], p['y'], p['x']) == (loc['stage'], loc['y'], loc['x']) for p in service_points), f'Route {r["id"]} lands on a service point'
item_ids = {i['id'] for i in items}
assert all(r['item'] in item_ids for r in spawns if r['kind'] == 'item')
assert sum(r['maxAlive'] for r in spawns if r['kind'] == 'npc') <= 500

################################################################
# Write

write('prototypes/bloopworld.json', K.prototypes)
write('spaces/labor-mines.json', space(MINES, area_list[0:2], 16))
write('spaces/labor-woods.json', space(WOODS, area_list[2:4], 16))
write('spaces/labor-depths.json', space(DEPTH_ROOMS, area_list[4:6], 16))
write('spaces/mines-field.json', space('mines-field', [mines_field], MH, MW, 'plane'))
write('spaces/mines-caverns.json', space('mines-caverns', [mines_caverns], MCH, MCW, 'plane'))
write('spaces/woods-field.json', space('woods-field', [woods_field], WH, WW, 'plane'))
write('spaces/woods-trident.json', space('woods-trident', [woods_trident], WTH, WTW, 'plane'))
write('spaces/depths-field.json', space('depths-field', [depths_field], DH, DW, 'plane'))
for f in prototype_fields:
    write(f'spaces/{f["name"].split(":")[0]}.json', space(f['name'].split(':')[0], [f], DH, DW, 'plane'))
write('spaces/transit-central.json', space('transit-central', [central_area], CH, CW, 'plane'))
write('spaces/transit-terminal.json', space('transit-terminal', [terminal_area], TH, TW, 'plane'))
write('spaces/transit-wait.json', space('transit-wait', wait_areas, 16))
write('interactables/bloopworld.json', [
    {'id': 'bw-ore-cart', 'name': 'ore-cart', 'setName': 'bloopworld',
     'state': 'empty', 'defaultState': 'empty',
     'states': {
         'empty': {'cssClass': 'labor-plate r0 labor-rail-b thick', 'pushable': True, 'walkable': False, 'fragile': False,
                   'reactionRules': [{'reactsWith': 'interactableHasName', 'reactsWithArgs': ['fragile-block'], 'reaction': 'loadOreCart'}]},
         'loaded': {'cssClass': 'labor-seam r0 labor-rail-b thick', 'pushable': True, 'walkable': False, 'fragile': True},
     },
     'cssClass': 'labor-plate r0 labor-rail-b thick',
     'pushable': True, 'walkable': False, 'fragile': False, 'reactions': ''},
    {'id': 'bw-fragile-block', 'name': 'fragile-block', 'setName': 'bloopworld', 'cssClass': 'labor-seam r1 labor-amber-b thick',
     'pushable': True, 'walkable': False, 'fragile': True, 'reactions': ''},
    {'id': 'bw-cavern-rubble', 'name': 'cavern-rubble', 'setName': 'bloopworld', 'cssClass': 'rubble-rock r0 labor-rail-b thick',
     'pushable': False, 'walkable': False, 'fragile': True, 'reactions': ''},
    {'id': 'bw-cavern-boulder', 'name': 'cavern-boulder', 'setName': 'bloopworld', 'cssClass': 'labor-rock r1 labor-rail-b med',
     'pushable': True, 'walkable': False, 'fragile': True, 'reactions': ''},
    {'id': 'bw-valve-wheel-west', 'name': 'valve-wheel-west', 'setName': 'bloopworld', 'cssClass': 'depth-glow r1 depth-badge-b thick',
     'pushable': True, 'walkable': False, 'fragile': False, 'reactions': ''},
    {'id': 'bw-valve-wheel-east', 'name': 'valve-wheel-east', 'setName': 'bloopworld', 'cssClass': 'depth-glow r1 depth-badge-b thick',
     'pushable': True, 'walkable': False, 'fragile': False, 'reactions': ''},
])
write('manifest.json', manifest)
print(f'Bloopworld: {len(all_areas)} story stages ({UNDERWATER_SHAPE} underwater, prototypes: {", ".join(f["name"] for f in prototype_fields)}), '
      f'{len(K.prototypes)} prototypes, {len(service_points)} service points, {len(routes)} routes, {len(spawns)} spawn rules.')
