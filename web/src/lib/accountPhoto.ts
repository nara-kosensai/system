/**
 * 自分のアイコンの写真の URL（/api/v1/me の photoUrl）。写真がなければ null。
 * 画面ごとに取り直さないよう、通信は一度だけ共有する。失敗したら覚えず、次に取り直す。
 */
let cache: Promise<string | null> | null = null;
const listeners = new Set<() => void>();

export function fetchAccountPhotoUrl(): Promise<string | null> {
  if (!cache) {
    cache = (async () => {
      const res = await fetch('/api/v1/me');
      if (!res.ok) throw new Error(`me ${res.status}`);
      const me = (await res.json()) as { photoUrl?: string };
      return me.photoUrl ?? null;
    })().catch(() => {
      cache = null;
      return null;
    });
  }
  return cache;
}

/** 写真を消したあとに呼ぶ。覚えた URL を捨て、出ているアイコン（ヘッダーなど）に取り直させる */
export function forgetAccountPhotoUrl(): void {
  cache = null;
  listeners.forEach((f) => f());
}

/** 写真が変わったときに呼ぶ関数を登録する。戻り値で解除する */
export function onAccountPhotoChange(f: () => void): () => void {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}
