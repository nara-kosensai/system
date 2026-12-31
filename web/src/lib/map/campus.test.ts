import { describe, expect, it } from 'vitest';
import opsJson from '../../../../services/system/internal/app/map_ops.json';
import {
  buildingAt,
  buildingShapes,
  campus,
  type Ops,
  centroid,
  isBlock,
  labelPoint,
  labels,
  markerVisible,
  maxLevels,
  opsPins,
  opsShapes,
  STALL_HEIGHT,
  roomShapes,
} from './campus';

const prop = (f: { properties: Record<string, unknown> | null }, k: string) => f.properties?.[k];

describe('campus データ', () => {
  it('どの棟も階数・高さがあり、図形は閉じている', () => {
    for (const f of campus.buildings.features) {
      expect(f.properties.levels).toBeGreaterThanOrEqual(1);
      expect(f.properties.levelHeight).toBeGreaterThan(0);
      const ring = f.geometry.coordinates[0]!;
      expect(ring[0]).toEqual(ring.at(-1));
    }
  });
  it('伝えられた階数どおり', () => {
    const levels = new Map(
      campus.buildings.features.map((f) => [f.properties.name, f.properties.levels]),
    );
    expect(levels.get('本館')).toBe(3);
    expect(levels.get('電子制御工学科棟')).toBe(4);
    expect(levels.get('電気工学科棟')).toBe(4);
    expect(levels.get('情報工学科棟')).toBe(3);
    expect(levels.get('図書館棟')).toBe(2);
    expect(levels.get('課外活動共用施設')).toBe(1);
    expect(levels.get('斑鳩寮')).toBe(3);
    expect(levels.get('飛鳥寮')).toBe(4);
    expect(levels.get('鳥見寮')).toBe(5);
    expect(maxLevels(campus)).toBe(5); // 鳥見寮
  });
  it('本館は1〜3階の部屋を持ち、全部校内（奈良高専のあたり）にある', () => {
    for (const level of [1, 2, 3])
      expect(
        campus.rooms.features.some(
          (f) => f.properties.level === level && f.properties.kind !== 'floor',
        ),
      ).toBe(true);
    const [[w, s], [e, n]] = campus.bounds;
    expect(w).toBeGreaterThan(135.75);
    expect(e).toBeLessThan(135.77);
    expect(s).toBeGreaterThan(34.64);
    expect(n).toBeLessThan(34.66);
  });
});

describe('階の切り替え', () => {
  it('全階は、すべての棟を屋根の高さまで立てる', () => {
    const { features } = buildingShapes(campus, 'all');
    expect(features).toHaveLength(campus.buildings.features.length);
    const honkan = features.find((f) => prop(f, 'id') === 'honkan')!;
    expect(prop(honkan, 'height')).toBeCloseTo(3 * 3.6);
    expect(roomShapes(campus, 'all').features).toHaveLength(0);
  });
  it('2階を選ぶと、本館は1階分の土台だけ残し、2階は部屋の図形に置き換わる', () => {
    const honkan = buildingShapes(campus, 2).features.filter((f) => prop(f, 'id') === 'honkan');
    expect(honkan).toHaveLength(1);
    expect(prop(honkan[0]!, 'height')).toBeCloseTo(3.6);
    const rooms = roomShapes(campus, 2).features;
    expect(rooms.length).toBeGreaterThan(5);
    expect(rooms.every((f) => (prop(f, 'base') as number) >= 3.6)).toBe(true);
  });
  it('展示のある部屋は、すき間をあけずに高く立つ。展示のない部屋は低い板', () => {
    const rooms = roomShapes(campus, 2).features;
    const blockColors = ['#60a5fa', '#86efac', '#fcd34d'];
    const isBlockRoom = (f: (typeof rooms)[number]) =>
      blockColors.includes(prop(f, 'color') as string);
    const blocks = rooms.filter(isBlockRoom).map((f) => prop(f, 'height') as number);
    const flat = rooms.filter((f) => !isBlockRoom(f)).map((f) => prop(f, 'height') as number);
    expect(blocks.length).toBeGreaterThan(5);
    expect(Math.min(...blocks)).toBeGreaterThan(Math.max(...flat));
    // 縮めない: 元の部屋と同じ図形
    const src = campus.rooms.features.find(
      (f) => f.properties.level === 2 && f.properties.name === '2E',
    )!;
    const shaped = rooms.find((f) => prop(f, 'color') === '#60a5fa')!;
    expect(isBlock(src.properties)).toBe(true);
    expect(shaped.geometry).toEqual(
      roomShapes(campus, 2).features.find((f) => prop(f, 'color') === '#60a5fa')!.geometry,
    );
    const idx = campus.rooms.features
      .filter((f) => f.properties.level === 2)
      .findIndex((f) => f === src);
    expect(rooms[idx]!.geometry).toEqual(src.geometry);
  });
  it('部屋のない棟は、選んだ階の1層だけを白く出す。その階がない棟は灰色で全体を出す', () => {
    const shapes = buildingShapes(campus, 4).features;
    const denki = shapes.filter((f) => prop(f, 'id') === 'denki');
    expect(denki.map((f) => prop(f, 'color'))).toEqual(['#cbd5e1', '#ffffff']);
    expect(prop(denki[1]!, 'base')).toBeCloseTo(3 * 3.6);
    const toshokan = shapes.filter((f) => prop(f, 'id') === 'toshokan');
    expect(toshokan).toHaveLength(1);
    expect(prop(toshokan[0]!, 'color')).toBe('#cbd5e1');
    expect(prop(toshokan[0]!, 'height')).toBeCloseTo(2 * 3.6);
  });
  it('ラベル: 全階は棟の名前。階を選ぶと、展示のある部屋とトイレ・階段だけ', () => {
    expect(labels(campus, 'all').some((l) => l.name === '本館')).toBe(true);
    const l2 = labels(campus, 2);
    expect(l2.find((l) => l.name === '2E')?.exhibitor).toBe('からくり部');
    expect(l2.filter((l) => l.icon === 'male').length).toBeGreaterThanOrEqual(2);
    expect(l2.some((l) => l.icon === 'female')).toBe(true);
    expect(l2.some((l) => l.icon === 'stairs')).toBe(true);
    // 展示のない部屋・EV・廊下の名前は出さない
    for (const name of ['榊原研', '資料室', '物理実験室', 'EV', '廊下'])
      expect(l2.some((l) => l.name === name)).toBe(false);
    expect(labels(campus, 3).find((l) => l.name === '2C')?.exhibitor).toBe('電子制御工学科展');
    expect(labels(campus, 1).every((l) => l.icon)).toBe(true); // 1階は展示がなく、トイレ・階段だけ
  });
});

describe('線の向き', () => {
  it('建物・部屋の辺は、東西か南北にまっすぐ（斜めの辺がない）', () => {
    const slanted = (ring: number[][]) =>
      ring
        .slice(1)
        .filter(
          (p, i) => Math.abs(p[0]! - ring[i]![0]!) > 1e-7 && Math.abs(p[1]! - ring[i]![1]!) > 1e-7,
        );
    for (const f of [...campus.buildings.features, ...campus.rooms.features])
      expect(slanted(f.geometry.coordinates[0]!), JSON.stringify(f.properties)).toHaveLength(0);
  });
});

describe('棟のつながり', () => {
  it('機械工学科棟は本館の縦の棟につながるが、本館には重ならない（本館を優先）', () => {
    const ring = (id: string) =>
      campus.buildings.features.find((f) => f.properties.id === id)!.geometry.coordinates[0]!;
    const inside = (x: number, y: number, r: number[][]) => {
      let ins = false;
      for (let i = 0, j = r.length - 1; i < r.length; j = i++)
        if (
          r[i]![1]! > y !== r[j]![1]! > y &&
          x < ((r[j]![0]! - r[i]![0]!) * (y - r[i]![1]!)) / (r[j]![1]! - r[i]![1]!) + r[i]![0]!
        )
          ins = !ins;
      return ins;
    };
    const kikai = ring('kikai');
    const honkan = ring('honkan');
    const xs = kikai.map((p) => p[0]!);
    const ys = kikai.map((p) => p[1]!);
    const [x0, x1] = [Math.min(...xs), Math.max(...xs)];
    const [y0, y1] = [Math.min(...ys), Math.max(...ys)];
    const step = 1e-6; // 約0.1m
    let overlap = 0;
    let touching = 0;
    let rows = 0;
    for (let k = 1; k < 12; k++) {
      const y = y0 + ((y1 - y0) * k) / 12;
      let east: number | null = null;
      for (let x = x0; x <= x1 + 1e-4; x += step) {
        if (inside(x, y, kikai)) {
          east = x;
          if (inside(x, y, honkan)) overlap++;
        }
      }
      rows++;
      if (east !== null && inside(east + 3 * step, y, honkan)) touching++;
    }
    expect(overlap).toBe(0); // 本館には重ならない
    expect(touching).toBe(rows); // どの高さでも、東隣は本館
  });
  it('共通スペース・トイレは、機械工学科棟の東（本館側）に寄っている', () => {
    const kikai = campus.buildings.features.find((f) => f.properties.id === 'kikai')!.geometry
      .coordinates[0]!;
    const west = Math.min(...kikai.map((p) => p[0]!));
    const east = Math.max(...kikai.map((p) => p[0]!));
    for (const r of campus.rooms.features.filter(
      (f) => f.properties.buildingId === 'kikai' && f.properties.kind !== 'floor',
    )) {
      const xs = r.geometry.coordinates[0]!.map((p) => p[0]!);
      expect(Math.min(...xs)).toBeGreaterThan(west + (east - west) * 0.5);
      expect(Math.max(...xs)).toBeLessThanOrEqual(east + 1e-9);
    }
  });
});

describe('ラベルの位置', () => {
  it('部屋のラベルは部屋の中央（外接矩形の中心）に置く', () => {
    const l = labels(campus, 2).find((x) => x.name === '2E')!;
    const room = campus.rooms.features.find(
      (f) => f.properties.level === 2 && f.properties.name === '2E',
    )!;
    const ring = room.geometry.coordinates[0]!;
    const mid = (k: 0 | 1) =>
      (Math.min(...ring.map((p) => p[k]!)) + Math.max(...ring.map((p) => p[k]!))) / 2;
    expect(l.lng).toBeCloseTo(mid(0), 9);
    expect(l.lat).toBeCloseTo(mid(1), 9);
  });
});

describe('地図の計算', () => {
  it('図形の重心と、地点の棟の判定', () => {
    const [lng, lat] = centroid([
      [0, 0],
      [2, 0],
      [2, 2],
      [0, 2],
      [0, 0],
    ]);
    expect([lng, lat]).toEqual([1, 1]);
    const toshokan = campus.buildings.features.find((f) => f.properties.id === 'toshokan')!;
    const [x, y] = labelPoint(toshokan.geometry.coordinates[0]!);
    expect(buildingAt(campus, x, y)?.id).toBe('toshokan');
    expect(buildingAt(campus, 135.7, 34.6)).toBeNull();
  });
  it('印は、全階では全部、階を選ぶとその階と屋外だけ出す', () => {
    expect(markerVisible({ level: 2 }, 'all')).toBe(true);
    expect(markerVisible({ level: 2 }, 2)).toBe(true);
    expect(markerVisible({ level: 2 }, 3)).toBe(false);
    expect(markerVisible({ level: null }, 3)).toBe(true);
  });
});

const ops = opsJson as unknown as Ops;

describe('運営データのレイヤー', () => {
  it('警備・車両などの運営データは、公開の JS に入るデータに含めない', () => {
    expect('ops' in campus).toBe(false);
  });
  const ids = ops.layers.map((l) => l.id);
  const inside = (lng: number, lat: number) => {
    const [[w, s], [e, n]] = campus.bounds;
    return lng > w - 0.001 && lng < e + 0.001 && lat > s - 0.001 && lat < n + 0.001;
  };

  it('運営用マップのレイヤーがそろっていて、どの図形もどれかのレイヤーに属し、校内にある', () => {
    for (const name of ['駐輪', '模擬店', 'バリケード', 'トイレ', '保健室', '花火'])
      expect(ops.layers.some((l) => l.name === name)).toBe(true);
    for (const f of ops.features.features) {
      expect(ids).toContain(f.properties.layer);
      const g = f.geometry;
      const coords =
        g.type === 'Point'
          ? [g.coordinates]
          : g.type === 'LineString'
            ? g.coordinates
            : g.type === 'Polygon'
              ? g.coordinates[0]!
              : [];
      expect(coords.length).toBeGreaterThan(0);
      for (const c of coords) expect(inside(c[0]!, c[1]!)).toBe(true);
    }
  });
  it('模擬店は M-01〜M-17、バリケードは11か所', () => {
    const stalls = ops.features.features
      .filter((f) => f.properties.layer === 'stall')
      .map((f) => f.properties.name)
      .sort();
    expect(stalls).toEqual(
      Array.from({ length: 17 }, (_, i) => `M-${String(i + 1).padStart(2, '0')}`),
    );
    expect(ops.features.features.filter((f) => f.properties.layer === 'barricade')).toHaveLength(
      11,
    );
  });
  it('レイヤーを消すと、そのレイヤーの図形・印が出ない', () => {
    const all = new Set(ids);
    const noBike = new Set(ids.filter((i) => i !== 'bike'));
    expect(opsShapes(ops, all).features.length).toBeGreaterThan(
      opsShapes(ops, noBike).features.length,
    );
    expect(opsShapes(ops, new Set()).features).toHaveLength(0);
    expect(opsPins(ops, new Set())).toHaveLength(0);
    expect(opsPins(ops, all).some((p) => p.props.layer === 'barricade')).toBe(true);
    expect(opsPins(ops, noBike).some((p) => p.props.layer === 'bike')).toBe(false);
  });
  it('模擬店だけが、3D で高さ2mに立ち上がる', () => {
    expect(STALL_HEIGHT).toBe(2);
    const shapes = opsShapes(ops, new Set(ids)).features;
    const tall = shapes.filter((f) => (f.properties as { height: number }).height > 0);
    expect(tall).toHaveLength(17);
    expect(opsPins(ops, new Set(ids)).find((p) => p.props.name === 'M-01')?.elevation).toBe(2);
  });
});
