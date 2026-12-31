#!/usr/bin/env python3
"""
運営用マップの建物データを、配置図 PDF（map.pdf）から作る。
  python3 scripts/map/build_campus.py map.pdf web/src/lib/map/campus.json services/system/internal/app/map_ops.json
必要なもの: pdftocairo（poppler）。標準ライブラリだけで動く。

1. PDF の 1 ページ目（配置図）から、建物の図形を取り出す。
2. 国土地理院の航空写真（z18）の上で見つけた対応点から、配置図の座標 → 緯度・経度の変換（拡大縮小と平行移動だけ。回転なし）を最小二乗法で求める。
3. 運営データ（駐車・駐輪・模擬店・バリケードなど）は ops_data.py の画像座標から作る。
4. 本館は 2 ページ目（運営用マップ）の 1〜3 階の図形で置き換える。
配置図の中の位置関係を保つため、建物ごとの位置補正はしない（BUILDINGS の最後の (0, 0) は補正の余地）。
緑地は配置図の薄緑の図形、その間の隙間が道路になる。
"""
import json, math, re, subprocess, sys, tempfile, os

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import ops_data

PDF, OUT, OPS_OUT = sys.argv[1], sys.argv[2], sys.argv[3]

# z18 タイルの左上（航空写真を 4x4 枚並べたときの原点）
TILE_X0, TILE_Y0, Z = 229926, 104145, 18

# 配置図(pt) → 航空写真(z18 ピクセル) の対応点
PAIRS = [((632, 85), (427.5, 215)), ((766, 104), (555, 212.5)), ((863, 121), (637.5, 225)),
         ((957, 148), (722.5, 240)), ((813, 328), (596.5, 436.5)), ((815, 427), (606, 517.5)),
         ((569, 610), (368, 687)), ((815, 592), (590, 670)), ((404, 657), (222, 722)),
         ((744, 593), (517.5, 670))]

# 配置図の図形(p1.svg での順番) → 名前・階数・高さ・位置の微調整
# index: (id, name, levels, level_height_m, (dx, dy) z18px)
BUILDINGS = {
    2: ('honkan', '本館', 3, 3.6, (0, 0)),
    3: ('denki', '電気工学科棟', 4, 3.6, (0, 0)),
    4: ('kikai', '機械工学科棟', 3, 3.6, (0, 0)),
    5: ('godo', '合同教室', 1, 4.0, (0, 0)),
    6: ('sogo-joho', '総合情報棟', 1, 4.0, (0, 0)),
    7: ('honkan-kita', '本館北棟', 3, 3.6, (0, 0)),
    8: ('busshitsu', '物質化学工学科棟', 3, 3.6, (0, 0)),
    9: ('joho', '情報工学科棟', 3, 3.6, (0, 0)),
    10: ('denshi', '電子制御工学科棟', 4, 3.6, (0, 0)),
    11: ('senkoka', '専攻科棟', 3, 3.6, (0, 0)),
    12: ('senkoka-minami', '専攻科南棟', 2, 3.6, (0, 0)),
    13: ('senkoka-minami-sub1', '小棟', 1, 3.0, (0, 0)),
    14: ('senkoka-minami-sub2', '小棟', 1, 3.0, (0, 0)),
    15: ('senkoka-minami-2', '専攻科南棟', 2, 3.6, (0, 0)),
    16: ('monodukuri', 'ものづくり実験実習棟', 1, 9.0, (0, 0)),
    17: ('toshokan', '図書館棟', 2, 3.6, (0, 0)),
    18: ('fukuri', '福利棟（凌雲館）', 2, 3.6, (0, 0)),
    19: ('kagai', '課外活動共用施設', 1, 3.6, (0, 0)),
    20: ('taiikukan', '第一体育館', 1, 12.0, (0, 0)),
    21: ('kyudojo', '弓道場', 1, 4.0, (0, 0)),
    22: ('budojo', '武道場', 1, 5.0, (0, 0)),
    23: ('pool', 'プール', 1, 1.0, (0, 0)),
    24: ('b24', '建物', 1, 3.6, (0, 0)),
    25: ('b25', '建物', 1, 3.0, (0, 0)),
    26: ('ryo-4', '飛鳥寮', 4, 3.0, (0, 0)),
    27: ('ryo-3', '斑鳩寮', 3, 3.0, (0, 0)),
    28: ('ryo-5', '鳥見寮', 5, 3.0, (0, 0)),
}
SKIP_FILLS = ('84.04541', '83.92', '100%, 8.28', '100%, 100%')

# 本館の部屋（2 ページ目の図形の外接矩形 → 名前・種類・展示団体）
# 外接矩形は p2.svg の座標。階ごとに同じ寸法で並んでいる
FLOORS = {1: (383, 351), 2: (205, 203), 3: (27, 54)}  # 各階の外形の左上
# 本館3階の教員研究室の帯（別紙の見取り図）。座標は p2 と同じ pt。
# 北側の列（4室。廊下は y 471〜484 をあけておく）・南側の列（8室）・西端の列（4室）に、等間隔で分ける
def _split(x_hi, x_lo, y0, y1, n, name='教員研究室'):
    w = (x_hi - x_lo) / n
    return [((round(x_hi - (i + 1) * w, 1), y0, round(x_hi - i * w, 1), y1), name, 'room', None) for i in range(n)]


STRIP3 = _split(361, 207, 452, 471, 4) + _split(451, 194, 484, 516, 8) + _split(148, 60, 468, 516, 4)

ROOMS = {
    # 3階（左上 27,54）
    3: [((387, 54, 451, 116), '北村研', 'room', None), ((387, 116, 451, 206), '化学実験室', 'classroom', '物質化学工学科展'),
        ((404, 206, 451, 279), '2M', 'classroom', '休憩スペース'), ((404, 279, 451, 351), '2C', 'classroom', '電子制御工学科展'),
        ((404, 351, 451, 423), '2S', 'classroom', 'システム開発研究会'), ((404, 423, 451, 452), '進路指導室', 'room', None),
        ((404, 452, 451, 472), '松井（良）研究室', 'room', None),
        ((27, 452, 60, 516), '一般教科共同研究室', 'room', None),
        ((148, 484, 194, 516), '階段', 'stairs', None),
        *STRIP3,
        ((365, 280, 387, 306), 'EV', 'facility', None),
        ((361, 389, 387, 421), '男子トイレ', 'facility', None),
        ((357, 232, 387, 267), '階段', 'stairs', None), ((361, 421, 387, 452), '階段', 'stairs', None)],
    2: [((565, 203, 629, 265), '榊原研', 'room', None), ((565, 265, 629, 355), '物理実験室', 'classroom', None),
        ((583, 355, 629, 427), '2E', 'classroom', 'からくり部'), ((583, 427, 629, 499), '2I', 'classroom', '美術部'),
        ((583, 499, 629, 571), '1M', 'classroom', '休憩スペース'), ((582, 571, 629, 600), '資料室', 'room', None),
        ((373, 617, 437, 664), '1C', 'classroom', 'クイズ研究会'), ((437, 617, 501, 664), '1I', 'classroom', '高実企画部'),
        ((501, 617, 565, 664), '1S', 'classroom', '高実デコレ部'), ((565, 617, 629, 664), '本部（1E）', 'hq', None),
        ((205, 600, 326, 664), '地域創生交流室', 'classroom', '情報工学科展'), ((544, 428, 565, 455), 'EV', 'facility', None),
        ((539, 538, 565, 569), '男子トイレ', 'facility', None),
        ((539, 570, 565, 601), '階段', 'stairs', None)],
    1: [((760, 351, 807, 478), '事務室（学生課・教務・入試係）', 'room', None), ((760, 478, 807, 503), '第二会議室', 'room', None),
        ((760, 564, 807, 609), 'キャリアデザイン資料室', 'room', None), ((760, 609, 807, 633), '印刷室', 'room', None),
        ((760, 633, 807, 678), '非常勤講師控室', 'room', None), ((760, 678, 807, 720), '職員休養室', 'room', None),
        ((760, 503, 807, 564), '学生玄関', 'facility', None), ((760, 720, 807, 749), '玄関', 'facility', None),
        ((772, 749, 807, 762), '展示室', 'room', None), ((772, 762, 807, 778), '交換機室', 'room', None),
        ((772, 778, 807, 795), '放送室', 'room', None), ((772, 795, 807, 812), '職員更衣室', 'room', None),
        ((742, 749, 772, 812), '機材室（事務用）', 'room', None),
        ((661, 749, 742, 812), '事務室（総務課 総務・人事・企画研究協力係）', 'room', None),
        ((631, 749, 661, 812), '事務部長室', 'room', None), ((601, 749, 631, 812), '応接室', 'room', None),
        ((550, 749, 601, 812), '校長室', 'room', None),
        ((383, 749, 504, 812), '事務室（契約・財務・施設係）', 'room', None),
        ((721, 576, 743, 603), 'EV', 'facility', None), ((717, 672, 743, 703), '女子トイレ', 'facility', None),
        ((717, 640, 743, 672), '職員トイレ', 'facility', None), ((504, 714, 515, 749), '女子トイレ', 'facility', None),
        ((515, 714, 526, 749), '男子トイレ', 'facility', None),
        ((730, 704, 743, 735), '階段', 'stairs', None), ((714, 533, 726, 564), '階段', 'stairs', None)],
}


def flatten(d):
    """パスの文字列 → 折れ線のリスト（曲線は折れ線に近似）"""
    rings, cur, pos = [], [], (0.0, 0.0)
    for cmd, args in re.findall(r'([MLCZ])([^MLCZ]*)', d):
        n = list(map(float, re.findall(r'-?\d+\.?\d*', args)))
        if cmd in 'ML':
            pos = (n[0], n[1])
            if cmd == 'M' and cur:
                rings.append(cur)
                cur = []
            cur.append(pos)
        elif cmd == 'C':
            for i in range(0, len(n), 6):
                (x1, y1), (x2, y2), (x3, y3) = [(n[i + j], n[i + j + 1]) for j in (0, 2, 4)]
                x0, y0 = pos
                for k in range(1, 9):
                    t = k / 8
                    u = 1 - t
                    cur.append((u**3 * x0 + 3 * u * u * t * x1 + 3 * u * t * t * x2 + t**3 * x3,
                                u**3 * y0 + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t**3 * y3))
                pos = (x3, y3)
        elif cmd == 'Z' and cur:
            rings.append(cur)
            cur = []
    if cur:
        rings.append(cur)
    return [r for r in rings if len(r) >= 3]


def inside(pt, ring):
    x, y = pt
    ins = False
    for i in range(len(ring)):
        (xi, yi), (xj, yj) = ring[i], ring[i - 1]
        if (yi > y) != (yj > y) and x < (xj - xi) * (y - yi) / (yj - yi) + xi:
            ins = not ins
    return ins


def svg_of(page):
    with tempfile.TemporaryDirectory() as d:
        out = os.path.join(d, 'p.svg')
        subprocess.run(['pdftocairo', '-svg', '-f', str(page), '-l', str(page), PDF, out], check=True)
        s = open(out).read()
    return s[s.index('</defs>'):]


def paths(body):
    for m in re.finditer(r'<path ([^>]*?)/>', body):
        a = m.group(1)
        d = re.search(r' d="([^"]*)"', a).group(1)
        fill = re.search(r'fill="([^"]*)"', a)
        if 'C' in d:
            continue
        nums = list(map(float, re.findall(r'-?\d+\.?\d*', d)))
        pts = list(zip(nums[0::2], nums[1::2]))
        tr = re.search(r'matrix\(([^)]*)\)', a)
        if tr:
            a_, b_, c_, d_, e_, f_ = map(float, tr.group(1).split(','))
            pts = [(a_ * x + c_ * y + e_, b_ * x + d_ * y + f_) for x, y in pts]
        yield (fill.group(1) if fill else 'none'), pts


def bbox(pts):
    xs, ys = [p[0] for p in pts], [p[1] for p in pts]
    return min(xs), min(ys), max(xs), max(ys)


def solve(A, b):
    n = len(A)
    M = [r[:] + [b[i]] for i, r in enumerate(A)]
    for i in range(n):
        p = max(range(i, n), key=lambda r: abs(M[r][i]))
        M[i], M[p] = M[p], M[i]
        for r in range(n):
            if r != i:
                f = M[r][i] / M[i][i]
                M[r] = [x - f * y for x, y in zip(M[r], M[i])]
    return [M[i][n] / M[i][i] for i in range(n)]


def lsq(rows, ys):
    k = len(rows[0])
    return solve([[sum(r[i] * r[j] for r in rows) for j in range(k)] for i in range(k)],
                 [sum(r[i] * y for r, y in zip(rows, ys)) for i in range(k)])


# 線が傾かないように、回転・せん断はなくして、東西・南北にまっすぐ引く（航空写真から少しずれてもよい）。
# 経度は x だけ、緯度は y だけから決める。
ax = lsq([[x, 1] for (x, _), _ in PAIRS], [q[0] for _, q in PAIRS])
ay = lsq([[y, 1] for (_, y), _ in PAIRS], [q[1] for _, q in PAIRS])
CX = [ax[0], 0.0, ax[1]]
CY = [0.0, ay[0], ay[1]]


def to_lnglat(px, py):
    """z18 ピクセル（タイル原点からの距離）→ [経度, 緯度]"""
    n = 2 ** Z
    tx, ty = TILE_X0 + px / 256, TILE_Y0 + py / 256
    lng = tx / n * 360 - 180
    lat = math.degrees(math.atan(math.sinh(math.pi * (1 - 2 * ty / n))))
    return [round(lng, 7), round(lat, 7)]


def project(x, y, dx=0.0, dy=0.0):
    return to_lnglat(CX[0] * x + CX[1] * y + CX[2] + dx, CY[0] * x + CY[1] * y + CY[2] + dy)


def ring(pts):
    r = [p for i, p in enumerate(pts) if i == 0 or p != pts[i - 1]]
    if r[0] != r[-1]:
        r.append(r[0])
    return [r]


def feature(props, pts_ll):
    return {'type': 'Feature', 'properties': props, 'geometry': {'type': 'Polygon', 'coordinates': ring(pts_ll)}}


GROUND = re.compile(r'fill="rgb\((84\.0|83\.9)')
grounds = []
for m in re.finditer(r'<path ([^>]*?)/>', svg_of(1)):
    a = m.group(1)
    if not GROUND.search(a):
        continue
    rings = flatten(re.search(r' d="([^"]*)"', a).group(1))
    polys = []  # [外周, 穴...]
    for r in sorted(rings, key=lambda r: -abs(sum(r[i][0] * r[i - 1][1] - r[i - 1][0] * r[i][1] for i in range(len(r))))):
        host = next((p for p in polys if inside(r[0], p[0])), None)
        (host.append(r) if host else polys.append([r]))
    for rs in polys:
        grounds.append({'type': 'Feature', 'properties': {},
                        'geometry': {'type': 'Polygon', 'coordinates': [
                            [project(x, y) for x, y in r] + [project(*r[0])] for r in rs]}})

p1 = [(f, p) for f, p in paths(svg_of(1)) if f != 'none' and not any(k in f for k in SKIP_FILLS)]
p2 = list(paths(svg_of(2)))

buildings, rooms = [], []
for i, (fill, pts) in enumerate(p1):
    if i not in BUILDINGS or i == 2:
        continue
    bid, name, levels, h, (dx, dy) = BUILDINGS[i]
    if bid == 'kikai':
        # 機械工学科棟は本館の棟（縦の棟）につながっている。右端を本館の左端まで伸ばす（本館に重ねない）
        hb0 = bbox(p1[2][1])
        # 本館の1階の外形（西側の張り出し）に沿って、右端を階段状にそろえる。本館には重ならない
        hb0 = bbox(p1[2][1])
        sx0, sy0 = (hb0[2] - hb0[0]) / (807 - 383), (hb0[3] - hb0[1]) / (812 - 351)
        out1 = sorted([q for f, q in p2 if f != 'none' and len(q) >= 17], key=lambda q: bbox(q)[0])[2]
        kx0, ky0 = min(x for x, _ in pts), min(y for _, y in pts)
        ky1 = max(y for _, y in pts)
        ya, yb = 351 + (ky0 - hb0[1]) / sy0, 351 + (ky1 - hb0[1]) / sy0
        cuts = sorted({ya, yb} | {v[1] for v in out1 if ya < v[1] < yb})
        steps = []
        for lo, hi in zip(cuts, cuts[1:]):
            mid = (lo + hi) / 2
            xs = [a[0] + (b[0] - a[0]) * (mid - a[1]) / (b[1] - a[1])
                  for a, b in zip(out1, out1[1:] + out1[:1]) if (a[1] > mid) != (b[1] > mid)]
            steps.append((hb0[0] + (min(xs) - 383) * sx0, hb0[1] + (lo - 351) * sy0, hb0[1] + (hi - 351) * sy0))
        pts = [(kx0, ky0)] + [q for x, lo, hi in steps for q in ((x, lo), (x, hi))] + [(kx0, ky1)]
        kikai = (kx0, ky0, min(x for x, _, _ in steps), ky1)
        kikai_poly = pts
    if bid in ('pool', 'b24', 'b25', 'ryo-3', 'ryo-4', 'ryo-5'):
        # 配置図では斜めに描かれている建物は、東西・南北にまっすぐな長方形にそろえる
        x0, y0, x1, y1 = bbox(pts)
        pts = [(x0, y0), (x1, y0), (x1, y1), (x0, y1)]
    props = {'id': bid, 'name': name, 'levels': levels, 'levelHeight': h}
    if bid == 'kikai':
        props['detail'] = True  # 2階だけ部屋を持つ
    buildings.append(feature(props, [project(x, y, dx, dy) for x, y in pts]))

# 本館: 2 ページ目の 1 階の外形を、配置図の本館の外接矩形に合わせて置く
_, hid_name, hlev, hh, (hdx, hdy) = BUILDINGS[2]
hb = bbox(p1[2][1])
outline = {k: pts for k, (f, pts) in zip([1, 2, 3], [(f, p) for f, p in p2 if f != 'none' and len(p) >= 17])}
# 外形は大きさの順ではなく位置で 3 階 / 2 階 / 1 階に振り分ける
outs = sorted([p for f, p in p2 if f != 'none' and len(p) >= 17], key=lambda p: bbox(p)[0])
outline = {3: outs[0], 2: outs[1], 1: outs[2]}
ox, oy = FLOORS[1]
fw, fh = 807 - 383, 812 - 351
sx, sy = (hb[2] - hb[0]) / fw, (hb[3] - hb[1]) / fh


def honkan(x, y, level):
    ox_, oy_ = FLOORS[level]
    return project(hb[0] + (x - ox_) * sx, hb[1] + (y - oy_) * sy, hdx, hdy)


buildings.append(feature({'id': 'honkan', 'name': hid_name, 'levels': hlev, 'levelHeight': hh, 'detail': True},
                         [honkan(x, y, 1) for x, y in outline[1]]))
for level in (1, 2, 3):
    rooms.append(feature({'buildingId': 'honkan', 'level': level, 'kind': 'floor', 'name': ''},
                         [honkan(x, y, level) for x, y in outline[level]]))
    for (x0, y0, x1, y1), name, kind, exhibitor in ROOMS[level]:
        if 'トイレ' in name:
            kind = 'toilet'
        props = {'buildingId': 'honkan', 'level': level, 'kind': kind, 'name': name}
        if exhibitor:
            props['exhibitor'] = exhibitor
        rooms.append(feature(props, [honkan(x, y, level) for x, y in
                                     [(x0, y0), (x1, y0), (x1, y1), (x0, y1)]]))

# 機械工学科棟の2階。Excel の見取り図（本館2階）の、共通スペースから先は機械工学科棟。
# 本館の縦の棟のすぐ西に、トイレ・共通スペース（機械研究会）・階段が並ぶ。見取り図の東西の長さは、本館の縦の棟の幅（92）を基準に、さらに半分に縮めて東（本館側）に寄せる。
kx0, ky0, sl, ky1 = kikai
EXCEL_D, EXCEL_Y = 17 / 92 / 2, (ky1 - ky0) / 157  # 見取り図の1ピクセルあたりの長さ（pt）


def kikai_room(d0, d1, y0, y1):
    return [(sl - d1 * EXCEL_D, ky0 + (y0 - 105) * EXCEL_Y), (sl - d0 * EXCEL_D, ky0 + (y0 - 105) * EXCEL_Y),
            (sl - d0 * EXCEL_D, ky0 + (y1 - 105) * EXCEL_Y), (sl - d1 * EXCEL_D, ky0 + (y1 - 105) * EXCEL_Y)]


rooms.append(feature({'buildingId': 'kikai', 'level': 2, 'kind': 'floor', 'name': ''},
                     [project(x, y) for x, y in kikai_poly]))
for name, kind, exhibitor, d0, d1, y0, y1 in [
        ('男子トイレ', 'toilet', None, 1, 138, 105, 165), ('女子トイレ', 'toilet', None, 138, 276, 105, 165),
        ('階段', 'stairs', None, 1, 91, 202, 262), ('共通スペース', 'classroom', '機械研究会', 91, 276, 202, 262)]:
    props = {'buildingId': 'kikai', 'level': 2, 'kind': kind, 'name': name}
    if exhibitor:
        props['exhibitor'] = exhibitor
    rooms.append(feature(props, [project(x, y) for x, y in kikai_room(d0, d1, y0, y1)]))

# その他の展示（合同教室・ものづくり実験実習棟）は部屋ではなく棟に付ける
for b in buildings:
    if b['properties']['id'] == 'godo':
        b['properties']['exhibitor'] = '電気工学科展'
    if b['properties']['id'] == 'monodukuri':
        b['properties']['exhibitor'] = '機械工学科展（多目的室）'

lngs = [c[0] for b in buildings + grounds for c in b['geometry']['coordinates'][0]]
lats = [c[1] for b in buildings + grounds for c in b['geometry']['coordinates'][0]]
def island_rings():
    """緑地全体を包む凸包を、海岸線のようにゆるく波打たせて広げた輪（内側から 砂浜・浅瀬・沖）"""
    lat0 = sum(c[1] for g in grounds for c in g['geometry']['coordinates'][0]) / sum(
        len(g['geometry']['coordinates'][0]) for g in grounds)
    kx, ky = 111320 * math.cos(math.radians(lat0)), 110540
    pts = sorted({(c[0] * kx, c[1] * ky) for g in grounds for c in g['geometry']['coordinates'][0]})

    def cross(o, a, b):
        return (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0])
    lower, upper = [], []
    for p in pts:
        while len(lower) >= 2 and cross(lower[-2], lower[-1], p) <= 0:
            lower.pop()
        lower.append(p)
    for p in reversed(pts):
        while len(upper) >= 2 and cross(upper[-2], upper[-1], p) <= 0:
            upper.pop()
        upper.append(p)
    hull = lower[:-1] + upper[:-1]  # 反時計回り
    cx = sum(p[0] for p in hull) / len(hull)
    cy = sum(p[1] for p in hull) / len(hull)
    # 周囲を細かくたどり、外向きに広げる
    dense = []
    for i in range(len(hull)):
        a, b = hull[i], hull[(i + 1) % len(hull)]
        n = max(2, int(math.dist(a, b) / 6))
        dense += [(a[0] + (b[0] - a[0]) * k / n, a[1] + (b[1] - a[1]) * k / n) for k in range(n)]

    def ring(offset, wobble):
        out = []
        for i, (x, y) in enumerate(dense):
            ang = math.atan2(y - cy, x - cx)
            d = offset + wobble * (math.sin(3 * ang + 1.3) + 0.6 * math.sin(5 * ang + 0.4) + 0.4 * math.sin(9 * ang))
            r = math.hypot(x - cx, y - cy)
            out.append((cx + (x - cx) * (r + d) / r, cy + (y - cy) * (r + d) / r))
        out.append(out[0])
        return [[round(px / kx, 7), round(py / ky, 7)] for px, py in out]
    names = [('island', 22, 4), ('beach', 34, 6), ('shallows', 90, 14), ('sea2', 210, 30)]
    return {n: {'type': 'Feature', 'properties': {}, 'geometry': {'type': 'Polygon', 'coordinates': [ring(o, w)]}}
            for n, o, w in names}


def clouds():
    """島のまわりに浮かぶ雲のかたまり。小さな円を重ねて、もこもことした形にする（毎回同じ形になる）"""
    import random
    rnd = random.Random(7)
    rim = island_rings()['sea2']['geometry']['coordinates'][0]
    lat0 = sum(c[1] for c in rim) / len(rim)
    lng0 = sum(c[0] for c in rim) / len(rim)
    kx, ky = 111320 * math.cos(math.radians(lat0)), 110540
    out = []
    for _ in range(110):
        ang = rnd.uniform(0, 2 * math.pi)
        dist = rnd.uniform(0.55, 2.4)  # 島の外周に対する倍率
        base = max(math.hypot((c[0] - lng0) * kx, (c[1] - lat0) * ky) for c in rim) * 0.5
        cx, cy = math.cos(ang) * base * dist, math.sin(ang) * base * dist
        tint = rnd.choice(['#ffffff', '#f8fbff', '#eef5fc', '#e4eef9'])
        for _ in range(rnd.randint(4, 7)):
            r = rnd.uniform(28, 75)
            px, py = cx + rnd.uniform(-60, 60), cy + rnd.uniform(-35, 35)
            ring = [[round(lng0 + (px + r * math.cos(t)) / kx, 6), round(lat0 + (py + r * 0.8 * math.sin(t)) / ky, 6)]
                    for t in [i * math.pi / 6 for i in range(13)]]
            out.append({'type': 'Feature', 'properties': {'tint': tint},
                        'geometry': {'type': 'Polygon', 'coordinates': [ring]}})
    return out


def ops():
    """運営データ（駐車・駐輪・模擬店・バリケードなど）。画像の座標 → 配置図の pt → 緯度・経度"""
    feats = []
    for f in ops_data.FEATURES:
        pts = [(x, y) if f.get('pt') else (x * ops_data.PX, y * ops_data.PX) for x, y in f['px']]
        ll = [project(x, y) for x, y in pts]
        kind = f['props']['kind']
        if kind == 'area':
            geom = {'type': 'Polygon', 'coordinates': ring(ll)}
        elif kind == 'line':
            geom = {'type': 'LineString', 'coordinates': ll}
        else:
            geom = {'type': 'Point', 'coordinates': ll[0]}
        feats.append({'type': 'Feature', 'properties': f['props'], 'geometry': geom})
    return {'layers': [{'id': i, 'name': n, 'color': c} for i, n, c in ops_data.LAYERS],
            'features': {'type': 'FeatureCollection', 'features': feats}}

honkan_ring = [c for b in buildings if b['properties']['id'] == 'honkan' for c in b['geometry']['coordinates'][0]]
data = {
    'bounds': [[min(lngs), min(lats)], [max(lngs), max(lats)]],
    # 最初に見せる中心は、運営の中心になる本館のあたり
    'center': [round(sum(c[0] for c in honkan_ring) / len(honkan_ring), 6),
               round(sum(c[1] for c in honkan_ring) / len(honkan_ring), 6)],
    'grounds': {'type': 'FeatureCollection', 'features': grounds},
    'island': island_rings(),
    'clouds': {'type': 'FeatureCollection', 'features': clouds()},
    'buildings': {'type': 'FeatureCollection', 'features': buildings},
    'rooms': {'type': 'FeatureCollection', 'features': rooms},
}
os.makedirs(os.path.dirname(OUT), exist_ok=True)
json.dump(data, open(OUT, 'w'), ensure_ascii=False, separators=(',', ':'))
# 運営データ（警備・車両・日程）は公開の JS に入れず、サーバー側に置いて API で返す
os.makedirs(os.path.dirname(OPS_OUT), exist_ok=True)
json.dump(ops(), open(OPS_OUT, 'w'), ensure_ascii=False, separators=(',', ':'))
print(len(buildings), 'buildings', len(rooms), 'rooms ->', OUT)
