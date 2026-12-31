/** 営業日（日本時間の日付 YYYY-MM-DD）。SPEC-21 §5 の business_day と同じ */
export function businessDay(at: Date = new Date()): string {
  const jst = new Date(at.getTime() + 9 * 60 * 60 * 1000);
  return jst.toISOString().slice(0, 10);
}

const timeFmt = new Intl.DateTimeFormat('ja-JP', {
  timeZone: 'Asia/Tokyo',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
});

/** 時刻（HH:mm、日本時間） */
export function formatTime(iso: string | undefined | null): string {
  if (!iso) return '';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? '' : timeFmt.format(d);
}

/** 経過した分（0 以上の整数） */
export function minutesSince(iso: string, now: number = Date.now()): number {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return 0;
  return Math.max(0, Math.floor((now - t) / 60000));
}

/** 円の表示（1,200円） */
export function formatYen(amount: number): string {
  return `${amount.toLocaleString('ja-JP')}円`;
}
