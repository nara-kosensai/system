#!/usr/bin/env python3
"""
公開範囲（来場者が入れる範囲）の輪郭を、地図の画面に赤線を描いた画像から取り出す。
  python3 scripts/map/public_area.py 画像.raw 幅 高さ campusMap.json 出力.json
画像は ffmpeg -i 画像.png -f rawvideo -pix_fmt rgb24 画像.raw で作る。赤線は (230, 27, 27)。
1. 画像の位置を地図の座標に合わせる: 画面の紫の模擬店と、campusMap.json の模擬店の位置を重ね、拡大率と平行移動を求める。
2. 赤線の内側を塗りつぶし、粗い格子に落として、東西南北の直線だけの輪郭にする。角は丸める。
出力は [[経度, 緯度], ...] の閉じた輪郭。
"""
import json, math, sys

RAW, W, H, MAP, OUT = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4], sys.argv[5]
d = open(RAW, 'rb').read()
at = lambda x, y: d[(y * W + x) * 3:(y * W + x) * 3 + 3]
near = lambda c, t, tol: all(abs(a - b) <= tol for a, b in zip(c, t))
data = json.load(open(MAP))
K = math.cos(math.radians(34.6478)) * 111320
LAT = 111320


def blobs(color, tol, minimum):
    mask = [[near(at(x, y), color, tol) for x in range(W)] for y in range(H)]
    seen = [[False] * W for _ in range(H)]
    out = []
    for y in range(H):
        for x in range(W):
            if mask[y][x] and not seen[y][x]:
                stack, comp = [(x, y)], []
                seen[y][x] = True
                while stack:
                    a, b = stack.pop()
                    comp.append((a, b))
                    for n in ((a + 1, b), (a - 1, b), (a, b + 1), (a, b - 1)):
                        if 0 <= n[0] < W and 0 <= n[1] < H and mask[n[1]][n[0]] and not seen[n[1]][n[0]]:
                            seen[n[1]][n[0]] = True
                            stack.append(n)
                if len(comp) >= minimum:
                    out.append((sum(p[0] for p in comp) / len(comp), sum(p[1] for p in comp) / len(comp)))
    return out


# 1. 画像 → 地図
purple = blobs((195, 67, 211), 14, 15)
stalls = []
for f in data['stalls']['features']:
    xs = [p[0] for p in f['geometry']['coordinates'][0]]
    ys = [p[1] for p in f['geometry']['coordinates'][0]]
    stalls.append(((min(xs) + max(xs)) / 2 * K, (min(ys) + max(ys)) / 2 * LAT))
best = None
for si in range(100, 1000, 2):
    s = si / 100  # px / m
    for bx, by in purple:
        for gx, gy in stalls:
            tx, ty = bx - s * gx, by + s * gy
            score = sum(any((tx + s * a - cx) ** 2 + (ty - s * b - cy) ** 2 < 9 for cx, cy in purple) for a, b in stalls)
            if best is None or score > best[0]:
                best = (score, s, tx, ty)
score, s, tx, ty = best
print('模擬店の一致', score, '/', len(stalls), '拡大率', s, 'px/m')
to_geo = lambda x, y: ((x - tx) / s / K, -(y - ty) / s / LAT)

# 2. 赤線の内側を塗る（赤線を 2 px 太らせて、すき間から外が入り込まないようにする）
red = [[near(at(x, y), (230, 27, 27), 8) for x in range(W)] for y in range(H)]
thick = [[any(red[j][i] for j in range(max(0, y - 2), min(H, y + 3)) for i in range(max(0, x - 2), min(W, x + 3)))
          for x in range(W)] for y in range(H)]
outside = [[False] * W for _ in range(H)]
stack = [(x, y) for x in range(W) for y in (0, H - 1)] + [(x, y) for y in range(H) for x in (0, W - 1)]
for x, y in stack:
    outside[y][x] = not thick[y][x]
stack = [p for p in stack if outside[p[1]][p[0]]]
while stack:
    a, b = stack.pop()
    for n in ((a + 1, b), (a - 1, b), (a, b + 1), (a, b - 1)):
        if 0 <= n[0] < W and 0 <= n[1] < H and not outside[n[1]][n[0]] and not thick[n[1]][n[0]]:
            outside[n[1]][n[0]] = True
            stack.append(n)
inside = [[not outside[y][x] for x in range(W)] for y in range(H)]
# 線の太さの半分だけ縮めて、線の中心を通す
for _ in range(3):
    inside = [[inside[y][x] and all(0 <= x + a < W and 0 <= y + b < H and inside[y + b][x + a]
                                    for a, b in ((1, 0), (-1, 0), (0, 1), (0, -1))) for x in range(W)] for y in range(H)]

# 粗い格子（CELL px）に落として、東西南北だけの輪郭にする。格子の中で半分以上が内側なら内側のセル
CELL, ROUND = 30, 26  # 格子の大きさ、角丸の半径（どちらも px。2.24 px = 1 m）
gw, gh = W // CELL + 2, H // CELL + 2
cells = [[sum(inside[y][x] for y in range(j * CELL, min(H, (j + 1) * CELL)) for x in range(i * CELL, min(W, (i + 1) * CELL)))
          * 2 >= CELL * CELL for i in range(gw)] for j in range(gh)]
has = lambda i, j: 0 <= i < gw and 0 <= j < gh and cells[j][i]
# セルの境界のうち、内側が左手に来る向きの辺を集めて、つないで輪にする
edges = {}
for j in range(gh):
    for i in range(gw):
        if not cells[j][i]:
            continue
        if not has(i, j - 1):
            edges[(i, j)] = (i + 1, j)
        if not has(i + 1, j):
            edges[(i + 1, j)] = (i + 1, j + 1)
        if not has(i, j + 1):
            edges[(i + 1, j + 1)] = (i, j + 1)
        if not has(i - 1, j):
            edges[(i, j + 1)] = (i, j)
loops, used = [], set()
for st in list(edges):
    if st in used:
        continue
    loop, cur = [], st
    while cur not in used:
        used.add(cur)
        loop.append(cur)
        cur = edges[cur]
    loops.append(loop)
loop = max(loops, key=len)  # いちばん大きい輪（外周）
# 一直線に並ぶ点を落とす
corners = [p for k, p in enumerate(loop)
           if (p[0] - loop[k - 1][0], p[1] - loop[k - 1][1]) != (loop[(k + 1) % len(loop)][0] - p[0], loop[(k + 1) % len(loop)][1] - p[1])]
corners = [(x * CELL, y * CELL) for x, y in corners]


def rounded(pts, radius, n=8):
    """直角の角を、辺の半分を超えない半径の 2 次ベジェで丸める"""
    out = []
    for k, v in enumerate(pts):
        a, b = pts[k - 1], pts[(k + 1) % len(pts)]
        la, lb = math.hypot(a[0] - v[0], a[1] - v[1]), math.hypot(b[0] - v[0], b[1] - v[1])
        r = min(radius, la / 2, lb / 2)
        p0 = (v[0] + (a[0] - v[0]) / la * r, v[1] + (a[1] - v[1]) / la * r)
        p1 = (v[0] + (b[0] - v[0]) / lb * r, v[1] + (b[1] - v[1]) / lb * r)
        for t in [i / n for i in range(n + 1)]:
            out.append(((1 - t) ** 2 * p0[0] + 2 * (1 - t) * t * v[0] + t * t * p1[0],
                        (1 - t) ** 2 * p0[1] + 2 * (1 - t) * t * v[1] + t * t * p1[1]))
    return out


smooth = rounded(corners, ROUND)
geo = [[round(v, 7) for v in to_geo(x, y)] for x, y in smooth]
geo.append(geo[0])
json.dump(geo, open(OUT, 'w'))
print('角', len(corners), '→ 角丸', len(geo))
