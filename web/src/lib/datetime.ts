import { TEXTS } from './texts';

const T = TEXTS.datetime;
// 日付・時刻の表示を一か所にまとめる。日付は「10/9(木)」の形に統一する。
const WEEKDAYS = [T.sunday, T.monday, T.tuesday, T.wednesday, T.thursday, T.friday, T.saturday];
export const pad = (n: number) => String(n).padStart(2, '0');

type DateLike = Date | string | number;
const toDate = (d: DateLike) => (d instanceof Date ? d : new Date(d));

/** ローカル日付のキー（YYYY-MM-DD）。入力欄や URL に使う */
export const dateKey = (d: DateLike) => {
  const x = toDate(d);
  return `${x.getFullYear()}-${pad(x.getMonth() + 1)}-${pad(x.getDate())}`;
};
/** dateKey → その日の 0:00（ローカル） */
export const dayStart = (key: string) => new Date(`${key}T00:00`);
/** 09:05 */
export const hm = (d: DateLike) => {
  const x = toDate(d);
  return `${pad(x.getHours())}:${pad(x.getMinutes())}`;
};
/** 10/9(木)。YYYY-MM-DD の文字列も受け取れる */
export const md = (d: DateLike) => {
  const x = typeof d === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(d) ? dayStart(d) : toDate(d);
  return `${x.getMonth() + 1}/${x.getDate()}(${WEEKDAYS[x.getDay()]})`;
};
/** 10/9(木) 09:05 */
export const mdhm = (d: DateLike) => `${md(d)} ${hm(d)}`;
/** 10/9(木) 09:05–10:30 */
export const mdRange = (a: DateLike, b: DateLike) => `${md(a)} ${hm(a)}–${hm(b)}`;
/** 未設定は fallback。履歴や受付期間など「いつ」を示す表示用 */
export const fmtDateTime = (
  iso: string | null | undefined,
  fallback: string = TEXTS.common.unset,
) => (iso ? mdhm(iso) : fallback);
/** 分 → 「1.5h」 */
export const hoursLabel = (min: number) => `${Math.round((min / 60) * 10) / 10}h`;
export const minutesBetween = (a: DateLike, b: DateLike) =>
  (toDate(b).getTime() - toDate(a).getTime()) / 60_000;

// 日本時間（JST, +09:00）の入力欄（datetime-local）と ISO の変換。ブラウザの時間帯によらず日本時間として扱う
const JST_OFFSET_MS = 9 * 60 * 60_000;

/** datetime-local の値（日本時間）を ISO の時刻にする。空・不正は undefined */
export function jstInputToIso(v: string): string | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(v);
  if (!m) return undefined;
  const [y, mo, d, h, mi] = m.slice(1).map(Number) as [number, number, number, number, number];
  const ms = Date.UTC(y, mo - 1, d, h, mi) - JST_OFFSET_MS;
  return new Date(ms).toISOString();
}

/** ISO の時刻を datetime-local の値（日本時間）にする。未設定・不正は空 */
export function isoToJstInput(iso: string | null | undefined): string {
  if (!iso) return '';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '';
  const d = new Date(t + JST_OFFSET_MS);
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}T${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())}`;
}
