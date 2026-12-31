import type { Feature, FeatureCollection, Geometry, Polygon } from 'geojson';
import data from './campus.json';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.mapCampus;

export type BuildingProps = {
  id: string;
  name: string;
  levels: number;
  levelHeight: number;
  /** 部屋の図形を持つ（階を選ぶと部屋まで見える） */
  detail?: boolean;
  exhibitor?: string;
};
export type RoomKind = 'floor' | 'classroom' | 'room' | 'facility' | 'hq' | 'toilet' | 'stairs';
export type RoomProps = {
  buildingId: string;
  level: number;
  kind: RoomKind;
  name: string;
  exhibitor?: string;
};
/** 運営データ（駐車・駐輪・模擬店・バリケードなど）。運営用マップのレイヤーに対応する */
export type OpsLayer = { id: string; name: string; color: string };
export type OpsProps = {
  layer: string;
  kind: 'area' | 'point' | 'line';
  name: string;
  note?: string;
  count?: string;
  icon?: 'barricade' | 'gate' | 'info' | 'toilet' | 'accessible' | 'aid';
  /** closed: 使用禁止 / hatch: 斜線 */
  style?: 'closed' | 'hatch';
};
/** 運営データの全体。サーバーが /api/app/map/ops で返す（公開の JS には入れない） */
export type Ops = { layers: OpsLayer[]; features: FeatureCollection<Geometry, OpsProps> };
export type Campus = {
  bounds: [[number, number], [number, number]];
  center: [number, number];
  /** 配置図の緑地。その間の隙間が道路になる */
  grounds: FeatureCollection<Polygon>;
  /** 島のふち。内側から 島・岩のふち・雲の濃い部分・雲の薄い部分 */
  island: Record<'island' | 'beach' | 'shallows' | 'sea2', Feature<Polygon>>;
  /** 島のまわりに浮かぶ雲 */
  clouds: FeatureCollection<Polygon, { tint: string }>;
  buildings: FeatureCollection<Polygon, BuildingProps>;
  rooms: FeatureCollection<Polygon, RoomProps>;
};

// scripts/map/build_campus.py が配置図 PDF から作る
export const campus = data as unknown as Campus;

export type Floor = 'all' | number;
export type Poly = Feature<Polygon, Record<string, unknown>>;
type Ring = number[][];

/** 階の選択肢。いちばん高い棟に合わせる */
export const maxLevels = (c: Campus) =>
  Math.max(...c.buildings.features.map((f) => f.properties.levels));

/** 外周の重心（面積の重みつき）。ラベルを置く位置に使う */
export function centroid(ring: Ring): [number, number] {
  let a = 0;
  let cx = 0;
  let cy = 0;
  for (let i = 0; i < ring.length - 1; i++) {
    const [x0, y0] = ring[i]!;
    const [x1, y1] = ring[i + 1]!;
    const k = x0! * y1! - x1! * y0!;
    a += k;
    cx += (x0! + x1!) * k;
    cy += (y0! + y1!) * k;
  }
  if (a === 0) return [ring[0]![0]!, ring[0]![1]!];
  return [cx / (3 * a), cy / (3 * a)];
}

/** 部屋の中央。外接矩形の中心が図形の内側ならそこ、そうでなければ内側でいちばん近い点 */
export function centerOf(ring: Ring): [number, number] {
  const xs = ring.map((p) => p[0]!);
  const ys = ring.map((p) => p[1]!);
  const mid: [number, number] = [
    (Math.min(...xs) + Math.max(...xs)) / 2,
    (Math.min(...ys) + Math.max(...ys)) / 2,
  ];
  return inRing(mid[0], mid[1], ring) ? mid : labelPoint(ring);
}

/** ラベルを置く点。重心が凹んだ部分に落ちるときは、図形の内側でいちばん重心に近い格子点にする */
export function labelPoint(ring: Ring): [number, number] {
  const c = centroid(ring);
  if (inRing(c[0], c[1], ring)) return c;
  const xs = ring.map((p) => p[0]!);
  const ys = ring.map((p) => p[1]!);
  const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
  let best: [number, number] = [ring[0]![0]!, ring[0]![1]!];
  let bestD = Infinity;
  for (let i = 1; i < 20; i++)
    for (let j = 1; j < 20; j++) {
      const p: [number, number] = [x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * j) / 20];
      const d = (p[0] - c[0]) ** 2 + (p[1] - c[1]) ** 2;
      if (d < bestD && inRing(p[0], p[1], ring)) [best, bestD] = [p, d];
    }
  return best;
}

function inRing(lng: number, lat: number, ring: Ring) {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i]!;
    const [xj, yj] = ring[j]!;
    if (yi! > lat !== yj! > lat && lng < ((xj! - xi!) * (lat - yi!)) / (yj! - yi!) + xi!)
      inside = !inside;
  }
  return inside;
}

/** その地点にある棟。屋外なら null */
export function buildingAt(c: Campus, lng: number, lat: number): BuildingProps | null {
  return (
    c.buildings.features.find((f) => inRing(lng, lat, f.geometry.coordinates[0]!))?.properties ??
    null
  );
}

const BUILDING_COLOR = '#ffffff';
const BUILDING_DIM = '#cbd5e1';

const ROOM_COLOR: Record<RoomKind, string> = {
  floor: '#f1f5f9',
  classroom: '#e2e8f0',
  room: '#e2e8f0',
  facility: '#cbd5e1',
  hq: '#fcd34d',
  toilet: '#c7d2fe',
  stairs: '#cbd5e1',
};
const EXHIBIT_COLOR = '#60a5fa';
const REST_COLOR = '#86efac';

/** 展示のある部屋（展示団体がある教室・本部）。ブロックとして立ち上げる */
export const isBlock = (p: RoomProps) =>
  p.kind === 'hq' || (p.kind === 'classroom' && !!p.exhibitor);

const withProps = (f: Feature<Polygon, object>, props: Record<string, unknown>): Poly => ({
  type: 'Feature',
  geometry: f.geometry,
  properties: props,
});

/**
 * 棟の立体。全階なら屋根まで。階を選ぶと、その階までを切り出す
 * （選んだ階の1つ下までは濃い灰色、選んだ階は白。部屋を持つ棟は、選んだ階を部屋の図形に置き換える）。
 * 透けさせない（不透明）。
 */
export function buildingShapes(c: Campus, floor: Floor): FeatureCollection<Polygon> {
  const features: Poly[] = [];
  // 部屋の図形がある（棟, 階）。部屋のない階は、ふつうの棟と同じ1層で出す
  const hasRooms = new Set(
    c.rooms.features.map((r) => `${r.properties.buildingId}:${r.properties.level}`),
  );
  const add = (
    f: Feature<Polygon, object>,
    id: string,
    base: number,
    height: number,
    color: string,
  ) => features.push(withProps(f, { id, base, height, color }));
  for (const f of c.buildings.features) {
    const { id, levels, levelHeight: h, detail } = f.properties;
    if (floor === 'all') {
      add(f, id, 0, levels * h, BUILDING_COLOR);
    } else if (floor > levels) {
      // その階がない棟は、屋根までを灰色で出す
      add(f, id, 0, levels * h, BUILDING_DIM);
    } else {
      if (floor > 1) add(f, id, 0, (floor - 1) * h, BUILDING_DIM);
      if (!detail || !hasRooms.has(`${id}:${floor}`))
        add(f, id, (floor - 1) * h, floor * h, BUILDING_COLOR);
    }
  }
  return { type: 'FeatureCollection', features };
}

/**
 * 選んだ階の部屋。廊下（floor）は薄い床。展示のある部屋は縮めて、すき間なく隣の部屋とつないだブロックにして高く立ち上げる。
 * 展示のない部屋は低い板にとどめる。
 */
export function roomShapes(c: Campus, floor: Floor): FeatureCollection<Polygon> {
  if (floor === 'all') return { type: 'FeatureCollection', features: [] };
  const h = new Map(c.buildings.features.map((f) => [f.properties.id, f.properties.levelHeight]));
  const features = c.rooms.features
    .filter((f) => f.properties.level === floor)
    .map((f) => {
      const lh = h.get(f.properties.buildingId) ?? 3.6;
      const base = (floor - 1) * lh;
      const p = f.properties;
      const block = isBlock(p);
      const color = block
        ? p.kind === 'hq'
          ? ROOM_COLOR.hq
          : p.exhibitor === T.restSpace
            ? REST_COLOR
            : EXHIBIT_COLOR
        : ROOM_COLOR[p.kind];
      const height = block ? base + lh * 0.9 : p.kind === 'floor' ? base + 0.3 : base + 0.7;
      return withProps(
        { type: 'Feature', geometry: f.geometry, properties: {} },
        { base: block ? base + 0.3 : base, height, color, kind: p.kind },
      );
    });
  return { type: 'FeatureCollection', features };
}

export type RoomLabel = {
  lng: number;
  lat: number;
  name: string;
  exhibitor?: string;
  /** トイレ・階段の印 */
  icon?: 'male' | 'female' | 'staff' | 'stairs';
  /** 立ち上がった図形の上面の高さ（m）。3D で斜めから見るとき、ラベルを宙に浮かせるのに使う */
  elevation: number;
};

const toiletIcon = (name: string): RoomLabel['icon'] =>
  name.includes(T.stairs)
    ? 'stairs'
    : name.includes(T.menRestroom)
      ? 'male'
      : name.includes(T.womenRestroom)
        ? 'female'
        : 'staff';

/**
 * 画面に文字で出すもの。全階は棟の名前。階を選ぶと、展示のある部屋（名前と団体名）とトイレ・階段の印だけ。
 * 展示のない部屋の名前は出さない。
 */
export function labels(c: Campus, floor: Floor): RoomLabel[] {
  const lhOf = new Map(
    c.buildings.features.map((f) => [f.properties.id, f.properties.levelHeight]),
  );
  if (floor === 'all')
    return c.buildings.features
      .filter((f) => f.properties.name !== T.building && f.properties.name !== T.smallBuilding)
      .map((f) => {
        const [lng, lat] = centerOf(f.geometry.coordinates[0]!);
        return {
          lng,
          lat,
          name: f.properties.name,
          exhibitor: f.properties.exhibitor,
          elevation: f.properties.levels * f.properties.levelHeight,
        };
      });
  return c.rooms.features
    .filter(
      (f) =>
        f.properties.level === floor &&
        (isBlock(f.properties) || f.properties.kind === 'toilet' || f.properties.kind === 'stairs'),
    )
    .map((f) => {
      const [lng, lat] = centerOf(f.geometry.coordinates[0]!);
      const p = f.properties;
      const lh = lhOf.get(p.buildingId) ?? 3.6;
      const base = (floor - 1) * lh;
      return p.kind === 'toilet' || p.kind === 'stairs'
        ? { lng, lat, name: p.name, icon: toiletIcon(p.name), elevation: base + 0.7 }
        : { lng, lat, name: p.name, exhibitor: p.exhibitor, elevation: base + lh * 0.9 };
    });
}

export const MARKER_KINDS = {
  post: { label: T.markerKindsPost, glyph: T.markerKindsPostGlyph, color: '#2563eb' },
  hq: { label: T.markerKindsHq, glyph: T.markerKindsHqGlyph, color: '#d97706' },
  aid: { label: T.markerKindsAid, glyph: T.markerKindsAidGlyph, color: '#dc2626' },
  facility: { label: T.markerKindsFacility, glyph: T.markerKindsFacilityGlyph, color: '#0d9488' },
  trash: { label: T.markerKindsTrash, glyph: T.markerKindsTrashGlyph, color: '#65a30d' },
  other: { label: T.markerKindsOther, glyph: T.markerKindsOtherGlyph, color: '#6b7280' },
} as const;
export type MarkerKind = keyof typeof MARKER_KINDS;

/** 選んだ階に出す印。屋外の印と、全階表示のときのすべての印 */
export const markerVisible = (m: { level: number | null }, floor: Floor) =>
  floor === 'all' || m.level === null || m.level === floor;

const opsColor = (ops: Ops, id: string) => ops.layers.find((l) => l.id === id)?.color ?? '#64748b';

/** 模擬店の高さ（m）。3D で立ち上げる */
export const STALL_HEIGHT = 2;
/** 見えているレイヤーの、面と線（地図に塗る図形）。色と、使用禁止などの見た目を持たせる */
export function opsShapes(ops: Ops, visible: ReadonlySet<string>): FeatureCollection<Geometry> {
  return {
    type: 'FeatureCollection',
    features: ops.features.features
      .filter((f) => visible.has(f.properties.layer) && f.properties.kind !== 'point')
      .map((f) => ({
        type: 'Feature',
        geometry: f.geometry,
        properties: {
          color: opsColor(ops, f.properties.layer),
          closed: f.properties.style === 'closed',
          hatch: f.properties.style === 'hatch',
          height: f.properties.layer === 'stall' ? STALL_HEIGHT : 0,
        },
      })),
  };
}

export type OpsPin = {
  /** 立ち上がった上面の高さ（m）。3D でラベルを浮かせる */
  elevation: number;
  lng: number;
  lat: number;
  /** 地図に出す短い文字（面は「名前 + 台数」、点は名前） */
  text: string;
  props: OpsProps;
  color: string;
};

/** 見えているレイヤーの、地図に置く印。同じ名前の面は、数を示す1か所だけ（count があるもの） */
export function opsPins(ops: Ops, visible: ReadonlySet<string>): OpsPin[] {
  const pins: OpsPin[] = [];
  for (const f of ops.features.features) {
    const p = f.properties;
    if (!visible.has(p.layer)) continue;
    const color = opsColor(ops, p.layer);
    if (f.geometry.type === 'Point') {
      const [lng, lat] = f.geometry.coordinates as [number, number];
      pins.push({
        lng,
        lat,
        text: p.name,
        props: p,
        color,
        elevation: 0,
      });
    } else if (f.geometry.type === 'Polygon' && (p.count || p.layer === 'stall')) {
      const [lng, lat] = centerOf(f.geometry.coordinates[0]!);
      pins.push({
        lng,
        lat,
        text: p.name,
        props: p,
        color,
        elevation: p.layer === 'stall' ? STALL_HEIGHT : 0,
      });
    }
  }
  return pins;
}
