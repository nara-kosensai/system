#!/usr/bin/env python3
"""
来場者向けの校内マップデータを、運営用の campus.json と ops.json から切り出す。
  python3 scripts/map/export_visitor.py web/src/lib/map/campus.json services/system/internal/app/map_ops.json ../../nara-kosensai/2026kosensai/app/frontend/src/data/campusMap.json

載せるもの: 緑地・建物・来場者が入れる部屋（展示教室・本部・休憩スペース・トイレ・階段・EV・玄関）・模擬店の位置・正門。
立ち入り禁止: 配置案内図（屋外・本館の階ごと）の🚫の位置を noEntry に、公開範囲（public_area.json）の外接矩形を accessibleBounds にする（地図を最初に合わせる範囲）（位置は図の座標から、建物・部屋を目印に合わせて変換する）。
載せないもの: 駐車・駐輪・バリケード・搬入ルート・産廃・花火・同窓会・門の警備メモなどの運営データ、教員研究室などの部屋名、島や雲の飾り。
"""
import json, math, os, sys

CAMPUS, OPS, OUT = sys.argv[1:4]
campus = json.load(open(CAMPUS))
ops = json.load(open(OPS))

HIDDEN_NAMES = ('寮',)  # 来場者の行き先ではない建物は名前を出さない
FACILITY_OK = ('玄関', 'EV')
TOILET_NG = ('職員トイレ',)


def keep_room(p):
    k = p['kind']
    if k in ('floor', 'classroom', 'hq', 'stairs'):
        return True
    if k == 'toilet':
        return p['name'] not in TOILET_NG
    if k == 'facility':
        return p['name'] in FACILITY_OK
    return k == 'room'  # 研究室など。形だけ残し、名前は消す


rooms = []
for f in campus['rooms']['features']:
    p = f['properties']
    if not keep_room(p):
        continue
    out = {'buildingId': p['buildingId'], 'level': p['level'], 'kind': p['kind']}
    if p['kind'] not in ('room', 'floor'):
        out['name'] = p['name']
    if p.get('exhibitor'):
        out['exhibitor'] = p['exhibitor']
    rooms.append({'type': 'Feature', 'properties': out, 'geometry': f['geometry']})

buildings = []
for f in campus['buildings']['features']:
    p = f['properties']
    out = {k: p[k] for k in ('id', 'name', 'levels', 'levelHeight') if k in p}
    if any(s in p['name'] for s in HIDDEN_NAMES):
        out['name'] = ''
    if p.get('detail'):
        out['detail'] = True
    if p.get('exhibitor'):
        out['exhibitor'] = p['exhibitor']
    buildings.append({'type': 'Feature', 'properties': out, 'geometry': f['geometry']})

stalls = [{'type': 'Feature', 'properties': {'code': f['properties']['name']}, 'geometry': f['geometry']}
          for f in ops['features']['features'] if f['properties']['layer'] == 'stall']
gates = [{'type': 'Feature', 'properties': {'name': f['properties']['name']}, 'geometry': f['geometry']}
         for f in ops['features']['features'] if f['properties']['name'] == '正門']

# --- 立ち入り禁止 ---
K = math.cos(math.radians(34.6478)) * 111320  # 経度 1 度 = K m
LAT_M = 111320


def center(ring):
    xs, ys = [p[0] for p in ring], [p[1] for p in ring]
    return (min(xs) + max(xs)) / 2, (min(ys) + max(ys)) / 2


def make_transform(anchors):
    """anchors: [(図の px, py, 経度, 緯度)]。拡大縮小と平行移動だけ（回転なし）を最小二乗法で求め、px,py → 経度,緯度 を返す。"""
    us = [a[0] for a in anchors]
    vs = [a[2] * K for a in anchors]
    ps = [-a[1] for a in anchors]
    qs = [a[3] * LAT_M for a in anchors]

    def slope(xs, ys):
        mx, my = sum(xs) / len(xs), sum(ys) / len(ys)
        return sum((x - mx) * (y - my) for x, y in zip(xs, ys)) / sum((x - mx) ** 2 for x in xs)

    s = (slope(us, vs) + slope(ps, qs)) / 2
    tx = sum(v - s * u for u, v in zip(us, vs)) / len(us)
    ty = sum(q - s * p for p, q in zip(ps, qs)) / len(us)
    return lambda px, py: (round((s * px + tx) / K, 7), round((s * -py + ty) / LAT_M, 7))


bcenter = {f['properties']['id']: center(f['geometry']['coordinates'][0]) for f in campus['buildings']['features']}


def rcenter(level, name, building='honkan'):
    for f in campus['rooms']['features']:
        p = f['properties']
        if p['buildingId'] == building and p['level'] == level and p['name'] == name:
            return center(f['geometry']['coordinates'][0])
    raise KeyError((level, name))


def anchor(px, py, lnglat):
    return (px, py, lnglat[0], lnglat[1])


# 屋外の配置案内図（表示 1960 x 1883 px）
outdoor = make_transform([
    anchor(1012, 357, bcenter['monodukuri']), anchor(1020, 1249, bcenter['toshokan']),
    anchor(190, 1308, bcenter['taiikukan']), anchor(1565, 650, bcenter['godo']),
])
# 本館の階ごとの案内図（表示 1904 x 1945 px）。階ごとに位置がずれているので、階ごとに合わせる
floor_tf = {
    1: make_transform([anchor(1039, 332, bcenter['godo']), anchor(292, 149, bcenter['monodukuri']),
                       anchor(749, 892, rcenter(1, '玄関')), anchor(605, 523, rcenter(1, 'EV'))]),
    2: make_transform([anchor(1367, 820, rcenter(2, '2E')), anchor(1367, 1010, rcenter(2, '2I')),
                       anchor(1367, 1198, rcenter(2, '1M')), anchor(831, 1440, rcenter(2, '1C')),
                       anchor(1343, 1450, rcenter(2, '本部（1E）')), anchor(507, 1428, rcenter(2, '地域創生交流室'))]),
    3: make_transform([anchor(1791, 1030, rcenter(3, '化学実験室')), anchor(1817, 1210, rcenter(3, '2M')),
                       anchor(1817, 1420, rcenter(3, '2C')), anchor(1817, 1605, rcenter(3, '2S'))]),
}
NO_ENTRY_OUTDOOR = [(1252, 300), (1346, 466), (1172, 688), (1703, 729), (743, 1061), (313, 1111)]
NO_ENTRY_FLOOR = {1: [(467, 62), (382, 278), (661, 298), (122, 833)], 2: [(1060, 750), (665, 1396)],
                  3: [(1575, 1141), (1628, 1815), (1761, 1815)]}
no_entry = [{'type': 'Feature', 'properties': {'level': None},
             'geometry': {'type': 'Point', 'coordinates': list(outdoor(*xy))}} for xy in NO_ENTRY_OUTDOOR]
for lv, pts in NO_ENTRY_FLOOR.items():
    no_entry += [{'type': 'Feature', 'properties': {'level': lv},
                  'geometry': {'type': 'Point', 'coordinates': list(floor_tf[lv](*xy))}} for xy in pts]

# 屋外で来場者が入れる範囲（公開範囲）。public_area.py が、赤線で囲んだ画像から取り出した輪郭。地図を最初に合わせる範囲に使う
public = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), 'public_area.json')))
accessible_bounds = [[min(p[0] for p in public), min(p[1] for p in public)],
                     [max(p[0] for p in public), max(p[1] for p in public)]]

# 機械工学科棟の各階。hr の部屋データは 2 階の一部だけで位置もずれているので、本館の階別の案内図（表示 2000 x 1410 px）から作り直す。
# 階ごとに、本館の部屋を目印に位置を合わせる。研究室などの名前は載せない（形だけ）
kikai_tf = {
    1: make_transform([anchor(1635, 941, bcenter['godo']), anchor(1473, 1008, rcenter(1, 'EV')),
                       anchor(1520, 1130, rcenter(1, '玄関'))]),
    2: make_transform([anchor(680, 785, rcenter(2, '2E')), anchor(680, 843, rcenter(2, '2I')),
                       anchor(680, 905, rcenter(2, '1M')), anchor(506, 993, rcenter(2, '1C')),
                       anchor(676, 993, rcenter(2, '本部（1E）')), anchor(400, 988, rcenter(2, '地域創生交流室'))]),
    3: make_transform([anchor(1288, 450, rcenter(3, '化学実験室')), anchor(1295, 520, rcenter(3, '2M')),
                       anchor(1295, 583, rcenter(3, '2C')), anchor(1295, 645, rcenter(3, '2S'))]),
}
# 階 → (廊下の長方形, 部屋の仕切りの x と y の範囲, [(種類, 名前, 長方形)])
KIKAI = {
    1: dict(corridor=(1077, 912, 1460, 928), rooms=(928, 993, [1077, 1143, 1190, 1255, 1278, 1303, 1370, 1390, 1415, 1458]),
            extra=[('toilet', '女子トイレ', (1433, 895, 1455, 920)), ('toilet', '男子トイレ', (1457, 895, 1480, 920)),
                   ('stairs', '階段', (1077, 887, 1100, 912))]),
    2: dict(corridor=(243, 722, 645, 740), rooms=(740, 805, [243, 262, 310, 362, 400, 467, 535, 558, 578]),
            extra=[('classroom', '共通スペース', (578, 762, 625, 805)), ('toilet', '女子トイレ', (600, 706, 620, 728)),
                   ('toilet', '男子トイレ', (621, 706, 643, 728)), ('stairs', '階段', (243, 706, 265, 722))]),
    3: dict(corridor=(858, 470, 1240, 485), rooms=(485, 550, [858, 925, 972, 1016, 1085, 1150, 1198, 1215, 1240]),
            extra=[('toilet', '女子トイレ', (1217, 455, 1237, 480)), ('toilet', '男子トイレ', (1238, 455, 1260, 480)),
                   ('stairs', '階段', (858, 447, 882, 470))]),
}
rooms = [r for r in rooms if r['properties']['buildingId'] != 'kikai']


def plan_rect(level, x0, y0, x1, y1):
    tf = kikai_tf[level]
    ring = [list(tf(x, y)) for x, y in ((x0, y0), (x1, y0), (x1, y1), (x0, y1), (x0, y0))]
    return {'type': 'Polygon', 'coordinates': [ring]}


for level, k in KIKAI.items():
    def add(kind, name, geometry, **more):
        props = {'buildingId': 'kikai', 'level': level, 'kind': kind, **({'name': name} if name else {}), **more}
        rooms.append({'type': 'Feature', 'properties': props, 'geometry': geometry})
    add('floor', None, plan_rect(level, *k['corridor']))
    y0, y1, xs = k['rooms']
    for xa, xb in zip(xs, xs[1:]):
        add('room', None, plan_rect(level, xa, y0, xb, y1))
    for kind, name, rect in k['extra']:
        add(kind, name, plan_rect(level, *rect), **({'exhibitor': '機械研究会'} if name == '共通スペース' else {}))

# hr の部屋データにない階段（案内図の位置。表示 px の長方形）
for level, (x0, y0, x1, y1), name in [(2, (650, 1397, 712, 1508), '階段')]:  # 2階 地域創生交流室の前
    ring = [list(floor_tf[level](x, y)) for x, y in ((x0, y0), (x1, y0), (x1, y1), (x0, y1), (x0, y0))]
    rooms.append({'type': 'Feature', 'properties': {'buildingId': 'honkan', 'level': level, 'kind': 'stairs', 'name': name},
                  'geometry': {'type': 'Polygon', 'coordinates': [ring]}})

fc = lambda fs: {'type': 'FeatureCollection', 'features': fs}
json.dump({'bounds': campus['bounds'], 'center': campus['center'], 'grounds': campus['grounds'],
           'buildings': fc(buildings), 'rooms': fc(rooms), 'stalls': fc(stalls), 'gates': fc(gates),
           'noEntry': fc(no_entry), 'accessibleBounds': accessible_bounds},
          open(OUT, 'w'), ensure_ascii=False, separators=(',', ':'))
print(f'rooms {len(rooms)} buildings {len(buildings)} stalls {len(stalls)} gates {len(gates)}')
