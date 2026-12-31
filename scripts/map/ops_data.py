"""
運営用マップ（0930版）の運営データ。build_campus.py が読み、campus.json の ops にする。

座標は運営用マップの画像（2000 x 1414 px）の上の位置。配置図 PDF（pt）とは PX を掛けると重なる。
バリケードだけは PDF のベクタ図形から取った位置（pt）。
レイヤーは、運営用マップのレイヤー名（Affinity）に合わせている。
建物・自然・道路・ラベルは地図の下地なので、ここには入れない。
"""

PX = 1190.55 / 2000  # px → pt

# id, 名前, 色
LAYERS = [
    ('bike', '駐輪', '#0ea5e9'),
    ('stall', '模擬店', '#c026d3'),
    ('barricade', 'バリケード', '#dc2626'),
    ('toilet', 'トイレ', '#db2777'),
    ('aid', '保健室', '#b91c1c'),
    ('fireworks', '花火', '#e11d48'),
    ('gate', '入場門設営', '#16a34a'),
    ('alumni', '同窓会', '#7c3aed'),
    ('meta', 'メタデータ', '#475569'),
]


def rect(x0, y0, x1, y1):
    return [(x0, y0), (x1, y0), (x1, y1), (x0, y1)]


def area(layer, name, ring, note=None, count=None, style=None):
    p = {'layer': layer, 'kind': 'area', 'name': name}
    if note:
        p['note'] = note
    if count:
        p['count'] = count
    if style:
        p['style'] = style
    return {'props': p, 'px': ring}


def point(layer, name, xy, note=None, icon=None, pt=False):
    p = {'layer': layer, 'kind': 'point', 'name': name}
    if note:
        p['note'] = note
    if icon:
        p['icon'] = icon
    return {'props': p, 'px': [xy], 'pt': pt}


def route(layer, name, pts, note=None):
    p = {'layer': layer, 'kind': 'line', 'name': name}
    if note:
        p['note'] = note
    return {'props': p, 'px': pts}


BIKE = [
    area('bike', '1・3・4・5年・専攻科生駐輪場', rect(1724, 467, 1773, 703), '変更なし', '変更なし'),
    area('bike', '1・3・4・5年・専攻科生駐輪場', rect(1684, 467, 1703, 582), '変更なし'),
    area('bike', '1・3・4・5年・専攻科生駐輪場', rect(1586, 527, 1678, 535), '変更なし'),
    area('bike', '2年臨時駐輪場', rect(1732, 186, 1775, 345), 'アーチェリー場', '2年臨時'),
    area('bike', '2年駐輪場', rect(1724, 852, 1773, 1087), '自転車駐輪不可', None, 'closed'),
]


def _stalls():
    out = []
    # 東の通り（M-05〜M-01）、本館東の列（M-09〜M-06）、本館南（M-13〜M-10）、図書館棟（M-14〜M-17）
    col = [(5, 868, 887), (4, 895, 914), (3, 920, 939), (2, 946, 965), (1, 972, 991)]
    for n, y0, y1 in col:
        out.append((n, rect(1728, y0, 1745, y1)))
    for n, x0 in [(9, 1614), (8, 1636), (7, 1658), (6, 1680)]:
        out.append((n, rect(x0, 890, x0 + 17, 907)))
    for n, x0, x1 in [(13, 1443, 1461), (12, 1465, 1482), (11, 1487, 1503), (10, 1509, 1526)]:
        out.append((n, rect(x0, 891, x1, 909)))
    for n, y0, y1 in [(14, 965, 983), (15, 990, 1009), (16, 1016, 1035), (17, 1042, 1061)]:
        out.append((n, rect(1460, y0, 1476, y1)))
    return [area('stall', f'M-{n:02d}', r) for n, r in sorted(out)]


# バリケード（配置図 PDF の赤い印の位置 pt と、半径 pt）
BARRICADES = [(605.2, 555.1), (618.7, 540.8), (618.2, 612.2), (733.6, 540.8), (1020.4, 440.7),
              (944.4, 399.9), (912.0, 397.8), (830.0, 485.6), (1019.9, 110.6), (1010.2, 273.1),
              (877.0, 285.7)]

# 校内地図（public の 5_校内地図.png）の位置。階ごとの場所は展示地図（5_展示地図.png）による
TOILETS = [
    point('toilet', 'トイレ（ものづくり実験実習棟）', (1402, 539), icon='toilet'),
    point('toilet', 'トイレ（本館 学生玄関）', (1520, 665), '本館1〜3階の北側にある', icon='toilet'),
    point('toilet', '多目的トイレ（本館 学生玄関）', (1500, 665), '本館1〜3階の北側にある', icon='accessible'),
    point('toilet', 'トイレ（本館 正面玄関）', (1547, 790), '本館1階（正面玄関のそば）、2・3階（男子のみ）', icon='toilet'),
    point('toilet', 'トイレ（本館 西端）', (1395, 841), '本館1階', icon='toilet'),
    point('toilet', 'トイレ（福利棟）', (1270, 970), icon='toilet'),
    point('toilet', 'トイレ（図書館棟）', (1437, 1021), icon='toilet'),
    point('toilet', '多目的トイレ（図書館棟）', (1437, 994), icon='accessible'),
    point('toilet', 'トイレ（第一体育館）', (1005, 1013), icon='toilet'),
    point('toilet', '多目的トイレ（第一体育館）', (1005, 984), icon='accessible'),
    point('aid', '保健室', (1505, 688), '本館1階（学生玄関のそば）', icon='aid'),
]

FEATURES = (
    BIKE + _stalls()
    + [point('barricade', 'バリケード', (x, y), icon='barricade', pt=True) for x, y in BARRICADES]
    + [
        *TOILETS,
        point('fireworks', '花火打ち上げ 18:00〜', (875, 668),
              '業者来校 13:30（北門）\n消防来校 16:00（北門）\n放送部設営 17:00', icon='info'),
        point('gate', '入場門（デコレ）', (1698, 1157), '設営・撤去ともに14:30', icon='gate'),
        point('alumni', '同窓会', (1620, 382), '本館北棟 日曜日 11:30〜', icon='info'),
        point('meta', '産廃コンテナ', (1650, 628), '8m³×2（さくら開発）\n金曜12時設置 月曜16時回収\n生ごみ・その他で分別', icon='info'),
        point('meta', '北門', (368, 98), '教職員車両／外注警備（常時）', icon='gate', pt=True),
        point('meta', '東門', (1060, 272), '自転車／学生警備', icon='gate', pt=True),
        point('meta', '正門', (1030, 703), '外注警備（常時）', icon='gate', pt=True),
        point('meta', '寮門', (335, 735), '運送業者・臨時許可車両／外注警備（休憩中は学生警備）', icon='gate', pt=True),
    ]
)
