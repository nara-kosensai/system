import type { components } from '@/lib/api/schema';
import { onAccountPhotoChange } from './accountPhoto';
import { v1 } from './auth';

type PersonPhoto = components['schemas']['PersonPhoto'];

/** 一度に引ける人の数（API の maxItems） */
const MAX = 200;

const cache = new Map<string, Promise<string | null>>();
let waiting = new Map<string, (url: string | null) => void>();

function flush() {
  const batch = [...waiting];
  waiting = new Map();
  for (let i = 0; i < batch.length; i += MAX) {
    const part = batch.slice(i, i + MAX);
    v1<PersonPhoto[]>('/people/photos/lookup', 'POST', { personIds: part.map(([id]) => id) }).then(
      (list) => {
        const urls = new Map(list.map((p) => [p.personId, p.url]));
        part.forEach(([id, done]) => done(urls.get(id) ?? null));
      },
      () => {
        // 取れなくても画面は止めない（頭文字のまま）。覚えず、次に取り直す
        part.forEach(([id, done]) => {
          cache.delete(id);
          done(null);
        });
      },
    );
  }
}

/**
 * 人のアイコンの写真の URL（写真がない人・見られない人は null）。
 * 一覧の全員の分を1回の通信にまとめ、同じ人は二度引かない。
 */
export function fetchPersonPhotoUrl(personId: string): Promise<string | null> {
  let p = cache.get(personId);
  if (!p) {
    p = new Promise((done) => {
      if (waiting.size === 0) setTimeout(flush, 0);
      waiting.set(personId, done);
    });
    cache.set(personId, p);
  }
  return p;
}

/** 覚えた URL を捨てる */
export const forgetPersonPhotoUrls = () => cache.clear();

// 自分の写真を消したら、一覧でも取り直す
onAccountPhotoChange(forgetPersonPhotoUrls);
