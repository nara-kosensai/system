/**
 * 模擬店のレジ（POS。SPEC-21 段6b）への入口。POS は pos.nara-kosensai.com で配り、KOS の画面にはリンクだけを出す（21-FR-90）。
 * POS の origin は /api/v1/meta の posOrigin（POS が動いているときだけ入る）。
 */

let posOriginPromise: Promise<string | null> | null = null;

/** POS の origin（1回だけ取得する）。POS が動いていなければ null */
export function fetchPosOrigin(): Promise<string | null> {
  posOriginPromise ??= fetch('/api/v1/meta')
    .then(async (res) =>
      res.ok ? (((await res.json()) as { posOrigin?: string }).posOrigin ?? null) : null,
    )
    .catch(() => null);
  return posOriginPromise;
}

/** 店舗のレジの URL（{POS の origin}/shops/{shopId}）。POS の origin がなければ null */
export function posShopUrl(posOrigin: string | null | undefined, shopId: string): string | null {
  if (!posOrigin) return null;
  return `${posOrigin.replace(/\/+$/, '')}/shops/${encodeURIComponent(shopId)}`;
}
