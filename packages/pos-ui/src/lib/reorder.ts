/** 配列の from 番目を to 番目へ移す（元の配列は変えない。範囲の外は端に寄せる） */
export function moveItem<T>(items: readonly T[], from: number, to: number): T[] {
  const out = [...items];
  if (from < 0 || from >= out.length) return out;
  const [item] = out.splice(from, 1);
  out.splice(Math.max(0, Math.min(out.length, to)), 0, item as T);
  return out;
}

/** 指の高さ y が、どの行の位置か（上から見て、下の端が y より下にある最初の行） */
export function indexAt(y: number, rows: readonly { top: number; bottom: number }[]): number {
  const i = rows.findIndex((r) => y < r.bottom);
  return i === -1 ? rows.length - 1 : i;
}
