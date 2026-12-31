import { rowOf, type AvailabilityType, type PaintEntry } from './paint';

/** [start,end) ミリ秒 */
export type Span = { start: number; end: number };

const HOUR = 3_600_000;

/** 枠に重なる1時間ごとの行（9:00–10:00 など）。枠のない時間は出さない（22-FR-60） */
export function hourCells(spans: Span[]): Span[] {
  const hours = new Set<number>();
  for (const s of spans) {
    const first = new Date(s.start);
    first.setMinutes(0, 0, 0);
    for (let t = first.getTime(); t < s.end; t += HOUR) hours.add(t);
  }
  return [...hours].sort((a, b) => a - b).map((start) => ({ start, end: start + HOUR }));
}

/** マスの塗られ方。on: マス全体 / partial: 一部だけ（以前の自由な塗り方の名残など） / off: なし */
export type CellState = 'on' | 'partial' | 'off';

export function cellState(
  entries: PaintEntry[],
  row: number | null,
  type: AvailabilityType,
  cell: Span,
): CellState {
  // 同じ行の入力は重ならないので、重なっている長さの合計でマス全体かどうかが分かる
  const covered = entries
    .filter((e) => rowOf(e) === row && e.type === type)
    .reduce(
      (n, e) => n + Math.max(0, Math.min(e.end, cell.end) - Math.max(e.start, cell.start)),
      0,
    );
  if (covered === 0) return 'off';
  return covered >= cell.end - cell.start ? 'on' : 'partial';
}
