import * as maplibregl from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url';
import 'maplibre-gl/dist/maplibre-gl.css';
import { Check, Layers, Pencil, Plus, Trash2, X } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLoaderData, useSearchParams } from 'react-router';
import {
  toast,
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  cn,
} from '@kosensai/ui';
import { mapApi, type MapMarker, type MapMarkerInput, type Me, type Post } from '../api';
import { useConfirm } from '@/components/ConfirmDialog';
import {
  buildingAt,
  buildingShapes,
  campus,
  labels,
  markerVisible,
  type Ops,
  maxLevels,
  MARKER_KINDS,
  opsPins,
  opsShapes,
  roomShapes,
  type Floor,
  type MarkerKind,
  type OpsPin,
} from '@/lib/map/campus';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.mapView;

type Mode = '2d' | '3d';

export type MapData = { me: Me; markers: MapMarker[]; ops: Ops; posts?: Post[] };

const EMPTY: GeoJSON.FeatureCollection = { type: 'FeatureCollection', features: [] };

// 地図の画像は使わず、配置図から作った図形だけで描く（空 → 雲海 → 島 → 緑地 → 建物）。島は雲海に浮かんでいる
const solid = (
  id: string,
  source: string,
  color: string,
  opacity = 1,
): maplibregl.LayerSpecification => ({
  id,
  type: 'fill',
  source,
  paint: { 'fill-color': color, 'fill-opacity': opacity },
});
const extrusion = (id: string, source: string) =>
  ({
    id,
    type: 'fill-extrusion',
    source,
    paint: {
      'fill-extrusion-color': ['get', 'color'],
      'fill-extrusion-height': ['get', 'height'],
      'fill-extrusion-base': ['get', 'base'],
      // 透けさせない
      'fill-extrusion-opacity': 1,
    },
  }) as maplibregl.LayerSpecification;

const flat = (id: string, source: string): maplibregl.LayerSpecification => ({
  id,
  type: 'fill',
  source,
  paint: { 'fill-color': ['get', 'color'], 'fill-opacity': 1, 'fill-antialias': false },
});
const line = (
  id: string,
  source: string,
  color: string,
  width: number,
): maplibregl.LayerSpecification => ({
  id,
  type: 'line',
  source,
  paint: { 'line-color': color, 'line-width': width },
});
const hidden = (l: maplibregl.LayerSpecification): maplibregl.LayerSpecification => ({
  ...l,
  layout: { visibility: 'none' },
});
const FLAT_LAYERS = ['bld-flat', 'bld-line', 'rooms-flat', 'rooms-line'];
const SOLID_LAYERS = ['bld', 'rooms', 'ops-stall'];

/** 立ち上がった図形の上面は、斜めから見ると地面より上に見える。ラベルを同じだけ浮かせる（ピクセル） */
function lift(map: maplibregl.Map, mode: Mode, elevationM: number): [number, number] {
  if (mode !== '3d') return [0, 0];
  const mpp = (78271.517 * Math.cos((campus.center[1] * Math.PI) / 180)) / 2 ** map.getZoom();
  return [0, -(elevationM / mpp) * Math.sin((map.getPitch() * Math.PI) / 180)];
}

// maplibre-gl 6 系は Worker を別ファイルで持つ。バンドルすると既定の場所が分からなくなるため、Vite で作った Worker の URL を渡す
maplibregl.setWorkerUrl(workerUrl);

const STYLE: maplibregl.StyleSpecification = {
  version: 8,
  light: { anchor: 'map', position: [1.5, 215, 40], color: '#fff8ec', intensity: 0.5 },
  sources: {
    sea2: { type: 'geojson', data: campus.island.sea2 },
    shallows: { type: 'geojson', data: campus.island.shallows },
    beach: { type: 'geojson', data: campus.island.beach },
    clouds: { type: 'geojson', data: campus.clouds },
    island: { type: 'geojson', data: campus.island.island },
    grounds: { type: 'geojson', data: campus.grounds },
    buildings: { type: 'geojson', data: EMPTY },
    rooms: { type: 'geojson', data: EMPTY },
    ops: { type: 'geojson', data: EMPTY },
  },
  layers: [
    { id: 'bg', type: 'background', paint: { 'background-color': '#8cc4f2' } },
    solid('sea2', 'sea2', '#ffffff', 0.35),
    solid('shallows', 'shallows', '#ffffff', 0.6),
    {
      id: 'clouds',
      type: 'fill',
      source: 'clouds',
      paint: { 'fill-color': ['get', 'tint'], 'fill-opacity': 0.95, 'fill-antialias': false },
    },
    // 島のふち（岩）
    solid('beach', 'beach', '#aeb7c2'),
    solid('island', 'island', '#e9ecf1'),
    solid('grounds', 'grounds', '#d5ecd9'),
    // 完全な2D表示用の、平らな図形（3D のときは隠す）
    flat('bld-flat', 'buildings'),
    line('bld-line', 'buildings', '#94a3b8', 0.8),
    flat('rooms-flat', 'rooms'),
    line('rooms-line', 'rooms', '#94a3b8', 0.5),
    // 運営データ（駐車・駐輪・模擬店など）。地面に敷く
    {
      id: 'ops-fill',
      type: 'fill',
      source: 'ops',
      filter: ['==', ['geometry-type'], 'Polygon'],
      paint: {
        'fill-color': ['get', 'color'],
        'fill-opacity': ['case', ['get', 'closed'], 0.28, ['get', 'hatch'], 0.45, 0.55],
      },
    },
    {
      id: 'ops-edge',
      type: 'line',
      source: 'ops',
      filter: ['all', ['==', ['geometry-type'], 'Polygon'], ['!', ['get', 'closed']]],
      paint: { 'line-color': ['get', 'color'], 'line-width': 1.5 },
    },
    {
      id: 'ops-edge-closed',
      type: 'line',
      source: 'ops',
      filter: ['all', ['==', ['geometry-type'], 'Polygon'], ['get', 'closed']],
      paint: { 'line-color': '#dc2626', 'line-width': 1.5, 'line-dasharray': [2, 1.5] },
    },
    {
      id: 'ops-route',
      type: 'line',
      source: 'ops',
      filter: ['==', ['geometry-type'], 'LineString'],
      layout: { 'line-cap': 'round', 'line-join': 'round' },
      paint: { 'line-color': ['get', 'color'], 'line-width': 3.5, 'line-dasharray': [2, 1.5] },
    },
    // 3D 表示用の、立ち上がった図形（2D のときは隠す）
    // 模擬店は 3D のとき高さ2mの箱になる（2D のときは隠す）
    hidden({
      id: 'ops-stall',
      type: 'fill-extrusion',
      source: 'ops',
      filter: ['>', ['get', 'height'], 0],
      paint: {
        'fill-extrusion-color': ['get', 'color'],
        'fill-extrusion-height': ['get', 'height'],
        'fill-extrusion-base': 0,
        'fill-extrusion-opacity': 1,
      },
    }),
    hidden(extrusion('bld', 'buildings')),
    hidden(extrusion('rooms', 'rooms')),
  ],
};

const bounds = campus.bounds;
// 引きすぎないように、島のまわりの狭い範囲に制限する
const PAD = 0.0025;

/** マップで選べる最上階 */
const MAX_SELECTABLE_FLOOR = 3;

/** 地点から、印に保存する棟・階を決める（階を選んでいて、その地点に棟があるとき） */
function placement(lng: number, lat: number, floor: Floor) {
  const b = floor === 'all' ? null : buildingAt(campus, lng, lat);
  return b && typeof floor === 'number' && floor <= b.levels
    ? { buildingId: b.id, level: floor }
    : { buildingId: null, level: null };
}

const toInput = (m: MapMarker): MapMarkerInput => ({
  kind: m.kind,
  label: m.label,
  lng: m.lng,
  lat: m.lat,
  buildingId: m.buildingId,
  level: m.level,
  color: m.color,
  postId: m.postId,
});

function markerElement(m: MapMarker, onClick: () => void, highlight = false) {
  const meta = MARKER_KINDS[m.kind];
  const el = document.createElement('button');
  el.type = 'button';
  el.textContent = meta.glyph;
  el.title = m.label;
  el.setAttribute('aria-label', `${meta.label}: ${m.label}`);
  el.className =
    'size-10 rounded-full border-2 border-white text-base font-bold text-white shadow-lg';
  el.style.background = m.color ?? meta.color;
  // 「持ち場 → マップ」で開いたときの、探している印
  if (highlight) el.className += ' ring-4 ring-amber-300 scale-125';
  el.addEventListener('click', (e) => {
    e.stopPropagation();
    onClick();
  });
  return el;
}

const TOILET = {
  male: { glyph: T.toiletMaleGlyph, cls: 'bg-sky-500' },
  female: { glyph: T.toiletFemaleGlyph, cls: 'bg-pink-500' },
  staff: { glyph: 'WC', cls: 'bg-violet-500' },
  stairs: { glyph: T.toiletStairsGlyph, cls: 'bg-amber-600' },
} as const;

/** トイレ・階段の位置を示す、丸い印 */
function toiletElement(icon: keyof typeof TOILET, name: string) {
  const el = document.createElement('div');
  el.className = `pointer-events-none flex size-6 items-center justify-center rounded-full text-[11px] font-bold text-white shadow ring-2 ring-white ${TOILET[icon].cls}`;
  el.textContent = TOILET[icon].glyph;
  el.setAttribute('role', 'img');
  el.setAttribute('aria-label', name);
  return el;
}

function labelElement(text: string, sub?: string) {
  const el = document.createElement('div');
  el.className =
    'pointer-events-none max-w-36 rounded-md bg-white/90 px-1.5 py-0.5 text-center text-[10px] leading-tight font-medium text-slate-800 shadow-sm ring-1 ring-black/5';
  el.textContent = text;
  if (sub) {
    const s = document.createElement('div');
    s.className = 'text-[9px] font-normal text-blue-600';
    s.textContent = sub;
    el.append(s);
  }
  return el;
}

const LAYERS_KEY = 'map-ops-layers';
const LABELS_KEY = 'map-labels';

/** 前回選んだレイヤー。保存できない環境でも動くよう、読み書きは失敗を無視する */
function loadLayers(allLayerIds: string[]): Set<string> {
  try {
    const raw = localStorage.getItem(LAYERS_KEY);
    const ids = raw ? (JSON.parse(raw) as unknown) : null;
    if (Array.isArray(ids))
      return new Set(allLayerIds.filter((id) => (ids as unknown[]).includes(id)));
  } catch {
    // 保存された値が読めなくても、全部出す
  }
  return new Set(allLayerIds);
}

/** 前回の「ラベル」の表示。保存がなければ出す */
function loadLabels(): boolean {
  try {
    return localStorage.getItem(LABELS_KEY) !== 'off';
  } catch {
    return true;
  }
}

const OPS_GLYPH: Record<string, string> = {
  gate: T.opsGlyphGate,
  toilet: 'WC',
  accessible: '♿',
  aid: '＋',
};

/** 運営データの印。バリケードは赤い禁止の印、点は丸い印、面は名前と数の札 */
function opsElement(pin: OpsPin, onClick: () => void) {
  const { props } = pin;
  if (props.icon === 'barricade') {
    const el = document.createElement('div');
    el.className =
      'pointer-events-none flex size-5 items-center justify-center rounded-full bg-red-600 ring-2 ring-white';
    el.innerHTML = '<span class="h-0.5 w-3 rounded bg-white"></span>';
    el.setAttribute('role', 'img');
    el.setAttribute('aria-label', props.name);
    return el;
  }
  const el = document.createElement('button');
  el.type = 'button';
  el.addEventListener('click', (e) => {
    e.stopPropagation();
    onClick();
  });
  if (props.icon) {
    el.textContent = OPS_GLYPH[props.icon] ?? 'i';
    el.className =
      'flex size-8 items-center justify-center rounded-full border-2 border-white text-sm font-bold text-white shadow-lg';
    el.style.background = pin.color;
    el.setAttribute('aria-label', props.name);
    return el;
  }
  el.className =
    'max-w-32 rounded-md bg-white/90 px-1 py-0.5 text-center text-[10px] leading-tight font-medium text-slate-800 shadow-sm';
  el.style.border = `1.5px solid ${pin.color}`;
  el.textContent = props.name;
  if (props.count) {
    const c = document.createElement('div');
    c.className = 'text-[10px] font-bold';
    c.style.color = pin.color;
    c.textContent = props.count;
    el.append(c);
  }
  return el;
}

function MarkerSheet({
  marker,
  posts,
  editable,
  onClose,
  onSaved,
  onDeleted,
}: {
  marker: MapMarker | null;
  posts: Post[];
  editable: boolean;
  onClose: () => void;
  onSaved: (m: MapMarker) => void;
  onDeleted: (id: number) => void;
}) {
  const [label, setLabel] = useState(marker?.label ?? '');
  const [kind, setKind] = useState<MarkerKind>(marker?.kind ?? 'other');
  const [color, setColor] = useState(marker?.color ?? '');
  const [postId, setPostId] = useState<number | null>(marker?.postId ?? null);
  const [pending, setPending] = useState(false);
  const confirm = useConfirm();
  const building = marker?.buildingId
    ? campus.buildings.features.find((f) => f.properties.id === marker.buildingId)?.properties.name
    : null;

  async function save() {
    if (!marker || label.trim() === '') return;
    setPending(true);
    try {
      onSaved(
        await mapApi.update(marker.id, {
          ...toInput(marker),
          label: label.trim(),
          kind,
          color: color || null,
          postId: kind === 'post' ? postId : null,
        }),
      );
      toast.success(T.savedToast);
      onClose();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : TEXTS.common.saveFailed);
    } finally {
      setPending(false);
    }
  }
  async function del() {
    if (!marker) return;
    const ok = await confirm({
      title: T.deleteMarkerTitle(marker.label),
      description: T.deleteMarkerDesc,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (!ok) return;
    try {
      await mapApi.remove(marker.id);
      onDeleted(marker.id);
      onClose();
    } catch (e) {
      toast.error(e instanceof Error ? e.message : T.deleteFailed);
    }
  }

  return (
    <Sheet open={!!marker} onOpenChange={(o) => !o && onClose()}>
      <SheetContent side="bottom" className="max-h-[85vh] gap-4 p-4">
        {marker && (
          <>
            <SheetHeader className="p-0">
              <SheetTitle>{editable ? T.editMarkerTitle : marker.label}</SheetTitle>
              <SheetDescription>
                {MARKER_KINDS[marker.kind].label}
                {building && T.buildingSuffix(building)}
                {marker.level && T.levelSuffix(marker.level)}
              </SheetDescription>
            </SheetHeader>
            {editable && (
              <form
                className="space-y-3 pb-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  void save();
                }}
              >
                <div className="grid gap-1.5">
                  <Label htmlFor="mk-label">{TEXTS.common.name}</Label>
                  <Input
                    id="mk-label"
                    className="h-11"
                    maxLength={50}
                    required
                    value={label}
                    onChange={(e) => setLabel(e.target.value)}
                  />
                </div>
                <div className="grid grid-cols-[1fr_auto] gap-3">
                  <div className="grid gap-1.5">
                    <Label htmlFor="mk-kind">{T.markerKindLabel}</Label>
                    <Select value={kind} onValueChange={(v) => setKind(v as MarkerKind)}>
                      <SelectTrigger id="mk-kind" className="h-11 w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(Object.keys(MARKER_KINDS) as MarkerKind[]).map((k) => (
                          <SelectItem key={k} value={k}>
                            {MARKER_KINDS[k].label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor="mk-color">{T.markerColorLabel}</Label>
                    <Input
                      id="mk-color"
                      type="color"
                      className="h-11 w-14 rounded-md border"
                      value={color || MARKER_KINDS[kind].color}
                      onChange={(e) => setColor(e.target.value)}
                    />
                  </div>
                </div>
                {kind === 'post' && posts.length > 0 && (
                  <div className="grid gap-1.5">
                    <Label htmlFor="mk-post">{T.markerPostLabel}</Label>
                    <Select
                      value={postId === null ? 'none' : String(postId)}
                      onValueChange={(v) => setPostId(v === 'none' ? null : Number(v))}
                    >
                      <SelectTrigger id="mk-post" className="h-11 w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="none">{T.noConnectionOption}</SelectItem>
                        {posts.map((p) => (
                          <SelectItem key={p.id} value={String(p.id)}>
                            {p.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}
                <div className="flex flex-col gap-2 sm:flex-row-reverse">
                  <Button type="submit" className="h-11 sm:h-9" disabled={pending}>
                    {TEXTS.common.save}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    className="text-destructive h-11 sm:h-9"
                    onClick={() => void del()}
                  >
                    <Trash2 aria-hidden />
                    {TEXTS.common.delete}
                  </Button>
                </div>
              </form>
            )}
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}

/** 運営用マップ。建物を3Dで立体表示し、階ごとに部屋の図形を切り替えて見る */
export function MapView() {
  const { me, markers: initial, ops, posts = [] } = useLoaderData<MapData>();
  // /staff/map?post=ID: その持ち場の印へ寄る。/staff/map?edit=1: 管理者が編集モードで開く。/staff/map?place=ID: 持ち場の印を置く
  const [params, setParams] = useSearchParams();
  const focusPost = Number(params.get('post')) || null;
  const placePost = me.isAdmin ? Number(params.get('place')) || null : null;
  const placeTarget = posts.find((p) => p.id === placePost) ?? null;
  const box = useRef<HTMLDivElement>(null);
  const mapRef = useRef<maplibregl.Map | null>(null);
  const [ready, setReady] = useState(false);
  const [floor, setFloor] = useState<Floor>('all');
  const [markers, setMarkers] = useState(initial);
  const [kinds, setKinds] = useState<Set<MarkerKind>>(new Set());
  const [editing, setEditing] = useState(me.isAdmin && (params.has('edit') || params.has('place')));
  const [selectedId, setSelectedId] = useState<number | null>(null);
  // 標準は完全な2D（真上から平らに）。3D は立体で、傾けたり回したりできる
  const [mode, setMode] = useState<Mode>('2d');
  // 運営データのレイヤー。標準は全部出す
  const [opsVisible, setOpsVisible] = useState<Set<string>>(() =>
    loadLayers(ops.layers.map((l) => l.id)),
  );
  const [showLabels, setShowLabels] = useState(loadLabels);
  const [layerPanel, setLayerPanel] = useState(false);
  const [opsSel, setOpsSel] = useState<OpsPin | null>(null);

  const floorRef = useRef(floor);
  floorRef.current = floor;
  const selected = markers.find((m) => m.id === selectedId) ?? null;
  const levels = useMemo(() => Math.min(maxLevels(campus), MAX_SELECTABLE_FLOOR), []);

  const upsert = useCallback(
    (m: MapMarker) =>
      setMarkers((cur) =>
        cur.some((x) => x.id === m.id) ? cur.map((x) => (x.id === m.id ? m : x)) : [...cur, m],
      ),
    [],
  );

  // 地図を作る（最初の1回だけ）
  useEffect(() => {
    const map = new maplibregl.Map({
      container: box.current!,
      style: STYLE,
      center: campus.center,
      zoom: 16.3,
      minZoom: 15.9,
      maxZoom: 20,
      pitch: 0,
      maxPitch: 75,
      maxBounds: [
        [bounds[0][0] - PAD, bounds[0][1] - PAD],
        [bounds[1][0] + PAD, bounds[1][1] + PAD],
      ],
      attributionControl: false,
    });
    map.addControl(new maplibregl.NavigationControl({ visualizePitch: true }), 'top-right');
    map.on('load', () => setReady(true));
    mapRef.current = map;
    return () => {
      map.remove();
      mapRef.current = null;
    };
  }, []);

  // 持ち場から開いたら、その印の階に切り替えて中心に寄せる（最初の1回だけ）
  const focused = useRef(false);
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready || focused.current || focusPost === null) return;
    focused.current = true;
    const target = markers.find((m) => m.postId === focusPost);
    if (!target) return;
    setFloor(target.level && target.level <= MAX_SELECTABLE_FLOOR ? target.level : 'all');
    setSelectedId(target.id);
    map.easeTo({
      center: [target.lng, target.lat],
      zoom: target.level ? 18.5 : 17.5,
      duration: 700,
    });
  }, [ready, focusPost, markers]);

  // 2D / 3D の切り替え。2D は平らな図形だけを出し、傾き・回転を使えなくする
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    const three = mode === '3d';
    for (const id of SOLID_LAYERS)
      map.setLayoutProperty(id, 'visibility', three ? 'visible' : 'none');
    for (const id of FLAT_LAYERS)
      map.setLayoutProperty(id, 'visibility', three ? 'none' : 'visible');
    if (three) {
      map.dragRotate.enable();
      map.touchPitch.enable();
      map.touchZoomRotate.enableRotation();
      map.easeTo({ pitch: floorRef.current === 'all' ? 55 : 35, duration: 500 });
    } else {
      map.dragRotate.disable();
      map.touchPitch.disable();
      map.touchZoomRotate.disableRotation();
      map.easeTo({ pitch: 0, bearing: 0, duration: 400 });
    }
  }, [mode, ready]);

  // 階を切り替えたら、建物・部屋の図形を入れ替える
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    // 6 系の setData は Promise を返す（描画の反映は maplibre に任せ、待たない）
    void (map.getSource('buildings') as maplibregl.GeoJSONSource).setData(
      buildingShapes(campus, floor),
    );
    void (map.getSource('rooms') as maplibregl.GeoJSONSource).setData(roomShapes(campus, floor));
  }, [floor, ready]);

  // 雲海をゆっくり呼吸させる（濃い雲と薄い雲が入れ替わる）。動きを減らす設定のときは止める
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready || window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const t = setInterval(() => {
      const k = Date.now() / 4000;
      map.setPaintProperty('sea2', 'fill-opacity', 0.35 + 0.12 * Math.sin(k));
      map.setPaintProperty('shallows', 'fill-opacity', 0.6 + 0.12 * Math.sin(k + 1.5));
      map.setPaintProperty('clouds', 'fill-opacity', 0.93 + 0.05 * Math.sin(k + 3));
    }, 200);
    return () => clearInterval(t);
  }, [ready]);

  // 階を切り替えたら、文字・トイレの印を入れ替える
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    const items = labels(campus, floor)
      .filter((l) => showLabels || l.icon)
      .map((l) => ({
        l,
        marker: new maplibregl.Marker({
          element: l.icon ? toiletElement(l.icon, l.name) : labelElement(l.name, l.exhibitor),
          anchor: 'center',
        })
          .setLngLat([l.lng, l.lat])
          .addTo(map),
      }));
    // ズームに合わせて出し入れし、3D で傾けたときは、立ち上がった上面の高さに合わせて浮かせる
    const place = () => {
      const show = map.getZoom() >= (floor === 'all' ? 16.2 : 17.4);
      for (const { l, marker } of items) {
        marker.getElement().style.display = show ? '' : 'none';
        marker.setOffset(lift(map, mode, l.elevation));
      }
    };
    place();
    map.on('zoom', place);
    map.on('pitch', place);
    return () => {
      map.off('zoom', place);
      map.off('pitch', place);
      for (const { marker } of items) marker.remove();
    };
  }, [floor, ready, mode, showLabels]);

  useEffect(() => {
    try {
      localStorage.setItem(LABELS_KEY, showLabels ? 'on' : 'off');
    } catch {
      // 保存できなくても、表示には影響しない
    }
  }, [showLabels]);

  // 運営データのレイヤーを切り替えたら、面・線と印を入れ替える
  useEffect(() => {
    try {
      localStorage.setItem(LAYERS_KEY, JSON.stringify([...opsVisible]));
    } catch {
      // 保存できなくても、表示には影響しない
    }
    const map = mapRef.current;
    if (!map || !ready) return;
    void (map.getSource('ops') as maplibregl.GeoJSONSource).setData(opsShapes(ops, opsVisible));
    const drawn = opsPins(ops, opsVisible).map((pin) => ({
      pin,
      marker: new maplibregl.Marker({
        element: opsElement(pin, () => setOpsSel(pin)),
        anchor: 'center',
      })
        .setLngLat([pin.lng, pin.lat])
        .addTo(map),
    }));
    // 細かい印（模擬店・駐車の札）は寄ったときだけ。バリケードと点の印は全体でも見える
    // 3D で傾けたときは、立ち上がった模擬店の上面に合わせて札を浮かせる
    const place = () => {
      const z = map.getZoom();
      for (const { pin, marker } of drawn) {
        const min = pin.props.icon ? 16.2 : pin.props.layer === 'stall' ? 18 : 17;
        marker.getElement().style.display = z >= min ? '' : 'none';
        marker.setOffset(lift(map, mode, pin.elevation));
      }
    };
    place();
    map.on('zoom', place);
    map.on('pitch', place);
    return () => {
      map.off('zoom', place);
      map.off('pitch', place);
      for (const { marker } of drawn) marker.remove();
    };
  }, [opsVisible, ops, ready, mode]);

  // 印を並べる。管理者の編集中はドラッグで動かせる
  useEffect(() => {
    const map = mapRef.current;
    if (!map || !ready) return;
    const drawn = markers
      .filter((m) => markerVisible(m, floor) && (kinds.size === 0 || kinds.has(m.kind)))
      .map((m) => {
        let dragged = false;
        const marker = new maplibregl.Marker({
          element: markerElement(
            m,
            () => !dragged && setSelectedId(m.id),
            focusPost !== null && m.postId === focusPost,
          ),
          draggable: editing && me.isAdmin,
        })
          .setLngLat([m.lng, m.lat])
          .addTo(map);
        marker.on('dragstart', () => (dragged = true));
        marker.on('dragend', () => {
          const { lng, lat } = marker.getLngLat();
          setTimeout(() => (dragged = false), 0);
          void mapApi
            .update(m.id, { ...toInput(m), lng, lat, ...placement(lng, lat, floorRef.current) })
            .then(upsert)
            .catch((e: unknown) => {
              toast.error(e instanceof Error ? e.message : T.moveFailed);
              marker.setLngLat([m.lng, m.lat]);
            });
        });
        return { m, marker };
      });
    // 3D で傾けたとき、上の階の印は階の高さに合わせて浮かせる
    const place = () => {
      for (const { m, marker } of drawn)
        marker.setOffset(lift(map, mode, m.level ? (m.level - 1) * 3.6 + 1 : 0));
    };
    place();
    map.on('zoom', place);
    map.on('pitch', place);
    return () => {
      map.off('zoom', place);
      map.off('pitch', place);
      for (const { marker } of drawn) marker.remove();
    };
  }, [markers, floor, kinds, editing, ready, me.isAdmin, upsert, mode, focusPost]);

  // 他の人の変更をすぐ反映する（サーバーからの通知）
  useEffect(() => {
    const refresh = () =>
      void mapApi
        .markers()
        .then(setMarkers)
        .catch(() => undefined);
    const es = new EventSource('/api/app/map/events');
    es.addEventListener('markers', refresh);
    const onVisible = () => document.visibilityState === 'visible' && refresh();
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      es.close();
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, []);

  async function addMarker() {
    const map = mapRef.current;
    if (!map) return;
    const { lng, lat } = map.getCenter();
    try {
      const created = await mapApi.create({
        kind: placeTarget ? 'post' : 'other',
        label: placeTarget ? placeTarget.name : T.newMarkerDefault,
        lng,
        lat,
        color: null,
        postId: placeTarget?.id ?? null,
        ...placement(lng, lat, floor),
      });
      upsert(created);
      setSelectedId(created.id);
      if (placeTarget)
        setParams(
          (p) => {
            const next = new URLSearchParams(p);
            next.delete('place');
            next.set('post', String(placeTarget.id));
            return next;
          },
          { replace: true },
        );
    } catch (e) {
      toast.error(e instanceof Error ? e.message : T.addFailed);
    }
  }

  const toggleKind = (k: MarkerKind) =>
    setKinds((cur) => {
      const next = new Set(cur);
      if (!next.delete(k)) next.add(k);
      return next;
    });

  // スマホは上のヘッダー（3.5rem）と下のタブ（4rem）、新しいデザインの PC は上の2段（3.5rem + 2.75rem）を除いた高さ
  return (
    <main
      id="main"
      className="relative h-[calc(100dvh-7.5rem-env(safe-area-inset-bottom))] lg:h-dvh new-design:lg:h-[calc(100dvh-6.25rem)]"
    >
      <div ref={box} className="size-full" />

      <div
        className="absolute top-3 right-14 left-3 flex gap-1.5 overflow-x-auto pb-1"
        role="group"
        aria-label={T.markerKindAria}
      >
        {(Object.keys(MARKER_KINDS) as MarkerKind[]).map((k) => (
          <Button
            key={k}
            type="button"
            variant="outline"
            aria-pressed={kinds.has(k)}
            onClick={() => toggleKind(k)}
            className={cn(
              'h-9 shrink-0 rounded-full px-3 text-sm shadow sm:h-9',
              kinds.has(k) ? 'bg-primary text-primary-foreground' : 'bg-background/90',
            )}
          >
            {MARKER_KINDS[k].label}
          </Button>
        ))}
      </div>

      <div
        className="absolute top-1/2 left-3 flex -translate-y-1/2 flex-col gap-1"
        role="group"
        aria-label={T.toiletStairsGlyph}
      >
        {[...Array.from({ length: levels }, (_, i) => levels - i), 'all' as const].map((f) => (
          <Button
            key={f}
            type="button"
            variant="outline"
            aria-pressed={floor === f}
            aria-label={f === 'all' ? T.allLevels : T.floorOption(f)}
            onClick={() => {
              setFloor(f);
              // 階を選ぶと、本館の部屋が見える大きさまで寄る。全階に戻すと全体を見渡す
              mapRef.current?.easeTo(
                f === 'all'
                  ? {
                      center: campus.center,
                      zoom: 16.3,
                      pitch: mode === '3d' ? 55 : 0,
                      duration: 700,
                    }
                  : {
                      center: campus.center,
                      zoom: 18.5,
                      pitch: mode === '3d' ? 35 : 0,
                      duration: 700,
                    },
              );
            }}
            className={cn(
              'size-11 rounded-md text-sm font-medium shadow sm:size-11',
              floor === f ? 'bg-primary text-primary-foreground' : 'bg-background/90',
            )}
          >
            {f === 'all' ? T.allLevels : `${f}F`}
          </Button>
        ))}
      </div>

      <div className="absolute right-3 bottom-8 flex flex-col gap-2">
        {me.isAdmin && editing && (
          <Button
            className="size-11 rounded-full shadow"
            aria-label={T.addMarker}
            onClick={() => void addMarker()}
          >
            <Plus aria-hidden />
          </Button>
        )}
        {me.isAdmin && (
          <Button
            variant={editing ? 'default' : 'secondary'}
            className="size-11 rounded-full shadow"
            aria-label={editing ? T.endEdit : T.editMarkerTitle}
            aria-pressed={editing}
            onClick={() => setEditing(!editing)}
          >
            {editing ? <Check aria-hidden /> : <Pencil aria-hidden />}
          </Button>
        )}
        <Button
          variant={layerPanel ? 'default' : 'secondary'}
          className="size-11 rounded-full shadow"
          aria-label={T.layers}
          aria-pressed={layerPanel}
          aria-expanded={layerPanel}
          onClick={() => setLayerPanel(!layerPanel)}
        >
          <Layers aria-hidden />
        </Button>
        <Button
          variant="secondary"
          className="size-11 rounded-full text-sm font-bold shadow"
          aria-label={mode === '2d' ? T.view3d : T.view2d}
          aria-pressed={mode === '3d'}
          onClick={() => setMode(mode === '2d' ? '3d' : '2d')}
        >
          {mode === '2d' ? '3D' : '2D'}
        </Button>
      </div>

      {layerPanel && (
        <section
          aria-label={T.layers}
          className="bg-background/95 absolute right-3 bottom-8 mr-14 flex max-h-[70%] w-[min(17rem,calc(100%-5.5rem))] flex-col overflow-y-auto rounded-xl border p-1.5 shadow-lg"
        >
          {ops.layers.map((l) => {
            const on = opsVisible.has(l.id);
            const n = ops.features.features.filter((f) => f.properties.layer === l.id).length;
            return (
              <Button
                key={l.id}
                type="button"
                variant="ghost"
                aria-pressed={on}
                onClick={() =>
                  setOpsVisible((cur) => {
                    const next = new Set(cur);
                    if (!next.delete(l.id)) next.add(l.id);
                    return next;
                  })
                }
                className="flex h-11 items-center gap-2.5 rounded-lg px-2 text-left text-sm font-normal sm:h-11"
              >
                <span
                  aria-hidden
                  className={cn('size-4 shrink-0 rounded border-2', !on && 'opacity-30')}
                  style={{ borderColor: l.color, background: on ? l.color : 'transparent' }}
                />
                <span className={cn('flex-1', !on && 'text-muted-foreground')}>{l.name}</span>
                <span className="text-muted-foreground text-xs tabular-nums">{n}</span>
              </Button>
            );
          })}
          <Button
            type="button"
            variant="ghost"
            aria-pressed={showLabels}
            onClick={() => setShowLabels(!showLabels)}
            className="flex h-11 items-center gap-2.5 rounded-lg border-t px-2 text-left text-sm font-normal sm:h-11"
          >
            <span
              aria-hidden
              className={cn(
                'size-4 shrink-0 rounded border-2 border-slate-500',
                showLabels ? 'bg-slate-500' : 'opacity-30',
              )}
            />
            <span className={cn('flex-1', !showLabels && 'text-muted-foreground')}>
              {T.labelToggle}
            </span>
          </Button>
        </section>
      )}

      {opsSel && (
        <section
          aria-label={opsSel.props.name}
          className="bg-background absolute right-3 bottom-8 left-16 rounded-xl border p-3 shadow-lg"
        >
          <div className="flex items-start gap-2">
            <span
              aria-hidden
              className="mt-1.5 size-3 shrink-0 rounded-full"
              style={{ background: opsSel.color }}
            />
            <div className="min-w-0 flex-1">
              <h2 className="text-sm font-semibold">
                {opsSel.props.name}
                {opsSel.props.count && <span className="ml-2">{opsSel.props.count}</span>}
              </h2>
              {opsSel.props.note && (
                <p className="text-muted-foreground mt-1 text-sm whitespace-pre-line">
                  {opsSel.props.note}
                </p>
              )}
            </div>
            <Button
              variant="ghost"
              size="icon"
              className="-m-1 size-9"
              aria-label={T.closeAria}
              onClick={() => setOpsSel(null)}
            >
              <X aria-hidden />
            </Button>
          </div>
        </section>
      )}

      {placeTarget && !markers.some((m) => m.postId === placeTarget.id) && (
        <p className="bg-background/90 absolute bottom-8 left-3 max-w-[calc(100%-6rem)] truncate rounded-full border px-3 py-1.5 text-sm shadow">
          {T.placeMarkerHint(placeTarget.name)}
        </p>
      )}

      <MarkerSheet
        posts={posts}
        key={selected ? `${selected.id}-${selected.updatedAt}` : 'none'}
        marker={selected}
        editable={me.isAdmin && editing}
        onClose={() => setSelectedId(null)}
        onSaved={upsert}
        onDeleted={(id) => setMarkers((cur) => cur.filter((m) => m.id !== id))}
      />
    </main>
  );
}
