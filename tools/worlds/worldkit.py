"""Shared helpers for the Bloop seed generators (Python 3.9+).

Generators own their content: rerunning one replaces only the files it writes.
"""
from collections import deque
import json
import math
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
COLLECTION = ROOT / 'tools/main/data/collections/bloop-story'
PALETTE = COLLECTION / 'colors.json'
BASE_PALETTE = ROOT / 'tools/main/data/colors/colors.json'
CORNERS = [('TopLeft', -1, -1), ('TopRight', -1, 1), ('BottomLeft', 1, -1), ('BottomRight', 1, 1)]


class Kit:
    """A prototype set: every prototype ID carries the kit prefix."""

    def __init__(self, prefix, set_name):
        self.prefix, self.set = prefix, set_name
        self.prototypes, self.by_id = [], {}

    def proto(self, name, *, color='', walkable=True, floor='', scenery='', text='', map_color=''):
        pid = self.prefix + name
        assert pid not in self.by_id, f'duplicate prototype {pid}'
        value = {
            'id': pid, 'commonName': name.replace('-', ' ').title(),
            'setName': self.set, 'cssColor': color, 'walkable': walkable,
            'layer1css': floor, 'layer2css': scenery,
            'ceiling1css': '', 'ceiling2css': '',
            'mapColor': map_color or color, 'editorColor': '',
            'displayText': text,
        }
        self.prototypes.append(value)
        self.by_id[pid] = value
        return name

    def tile(self, name, interactable=None):
        cell = {'prototypeId': self.prefix + name}
        if interactable:
            cell['interactableId'] = interactable
        return cell

    def walkable(self, cell):
        return self.by_id[cell['prototypeId']]['walkable']


def grid(height, width, value):
    return [[dict(value) for _ in range(width)] for _ in range(height)]


def rounded_ground(status):
    """Ground paint: status 1 cells use the secondary colour; convex corners
    between statuses are rounded, the core Bloopworld aesthetic."""
    height, width = len(status), len(status[0])
    at = lambda y, x: status[y][x] if 0 <= y < height and 0 <= x < width else 0
    ground = []
    for y in range(height):
        row = []
        for x in range(width):
            cell = {'Status': status[y][x]}
            for name, dy, dx in CORNERS:
                if at(y + dy, x) != status[y][x] and at(y, x + dx) != status[y][x]:
                    cell[name] = True
            row.append(cell)
        ground.append(row)
    return ground


def blueprint(tiles, ground=None, primary='', secondary=''):
    result = {'tiles': tiles, 'Instructions': [], 'DefaultTileColor': primary, 'DefaultTileColor1': secondary}
    if ground is not None:
        result['Ground'] = ground
    return result


def area(name, bp, transports=None, safe=True, group='bloopworld', load_strategy=''):
    return {'name': name, 'safe': safe, 'blueprint': bp,
            'transports': transports or [], 'loadStrategy': load_strategy,
            'spawnStrategy': 'none', 'mapId': '', 'weather': '',
            'broadcastGroup': group}


def transport(source, stage, dest, *, confirmation=False, allowed_teams=None, denied_message='', count_teleport=False, count_death=False):
    value = {'sourceY': source[0], 'sourceX': source[1], 'destStage': stage,
             'destY': dest[0], 'destX': dest[1],
             'confirmation': confirmation, 'rejectInteractable': True}
    if allowed_teams:
        value['allowedTeams'] = list(allowed_teams)
    if denied_message:
        value['deniedMessage'] = denied_message
    if count_teleport:
        value['countTeleport'] = True
    if count_death:
        value['countDeath'] = True
    return value


def space(name, areas, height, width=None, topology='disconnected'):
    return {'CollectionName': 'bloop-story', 'Name': name, 'Topology': topology,
            'Latitude': 1, 'Longitude': len(areas),
            'AreaHeight': height, 'AreaWidth': width or height, 'Areas': areas}


def write(relative, content):
    path = COLLECTION / relative
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(content, indent=2) + '\n')


def add_colors(colors):
    palette = json.loads((PALETTE if PALETTE.exists() else BASE_PALETTE).read_text())
    for name, color in colors.items():
        entry = {'cssClassName': name, 'R': int(color[1:3], 16), 'G': int(color[3:5], 16), 'B': int(color[5:7], 16), 'A': ''}
        existing = next((c for c in palette if c['cssClassName'] == name), None)
        if existing is None:
            palette.append(entry)
        else:
            existing.update(entry)
    PALETTE.write_text(json.dumps(palette, indent=2) + '\n')


def line_cells(points, radius=1):
    """Cells within `radius` of a polyline through points (y, x)."""
    cells = set()
    for (ay, ax), (by, bx) in zip(points, points[1:]):
        steps = max(int(math.ceil(abs(by - ay))), int(math.ceil(abs(bx - ax))), 1)
        for step in range(steps + 1):
            y = round(ay + (by - ay) * step / steps)
            x = round(ax + (bx - ax) * step / steps)
            for dy in range(-radius, radius + 1):
                for dx in range(-radius, radius + 1):
                    cells.add((y + dy, x + dx))
    return cells


def curve(points, samples=10):
    """A smooth Catmull-Rom curve through control points, as a polyline."""
    if len(points) < 3:
        return points
    padded = [points[0], *points, points[-1]]
    out = []
    for i in range(1, len(padded) - 2):
        p0, p1, p2, p3 = padded[i - 1:i + 3]
        for s in range(samples):
            t = s / samples
            out.append(tuple(0.5 * (2 * p1[k] + (-p0[k] + p2[k]) * t + (2 * p0[k] - 5 * p1[k] + 4 * p2[k] - p3[k]) * t * t
                                    + (-p0[k] + 3 * p1[k] - 3 * p2[k] + p3[k]) * t ** 3) for k in (0, 1)))
    out.append(points[-1])
    return out


def ellipse_cells(center, ry, rx, wobble=0.0, seed=0):
    cy, cx = center
    cells = set()
    for y in range(int(cy - ry - 2), int(cy + ry + 3)):
        for x in range(int(cx - rx - 2), int(cx + rx + 3)):
            angle = math.atan2(y - cy, x - cx)
            r = 1 + wobble * math.sin(3 * angle + seed) * 0.5 + wobble * math.cos(5 * angle + seed * 2) * 0.3
            if ((y - cy) / ry) ** 2 + ((x - cx) / rx) ** 2 <= r * r:
                cells.add((y, x))
    return cells


def rect_cells(y0, x0, y1, x1):
    return {(y, x) for y in range(y0, y1 + 1) for x in range(x0, x1 + 1)}


def reachable(tiles, kit_by_cell, start, blocked=frozenset()):
    """Four-way flood fill over walkable cells. kit_by_cell(cell) → walkable."""
    assert kit_by_cell(tiles[start[0]][start[1]]), f'start {start} is blocked'
    seen, pending = {start}, deque([start])
    while pending:
        y, x = pending.popleft()
        for yy, xx in [(y - 1, x), (y + 1, x), (y, x - 1), (y, x + 1)]:
            if 0 <= yy < len(tiles) and 0 <= xx < len(tiles[yy]) and (yy, xx) not in seen and (yy, xx) not in blocked and kit_by_cell(tiles[yy][xx]):
                seen.add((yy, xx))
                pending.append((yy, xx))
    return seen
