import { useCallback, useEffect, useRef } from 'react';
import { writeDraft, type FormDraft } from '@/lib/formEditorDraft';

/** 書くまでの待ち（ミリ秒）。打っている間は書かない */
const DEBOUNCE_MS = 500;

/**
 * 保存していない編集をブラウザの控えに書く。
 * 編集が止まって 500ms 後に書き、ページを閉じる・画面を離れるときにも書く（dirty と enabled のときだけ）。
 * stop() は、保存・公開・更新に成功して控えを消した後に呼ぶ。そのときの内容は書かないが、直せばまた書く。
 */
export function useFormDraft({
  storageKey,
  stamp,
  enabled,
  dirty,
  build,
}: {
  storageKey: string;
  /** 編集の内容の目印（変わるたびに書き直す） */
  stamp: string;
  /** 控えを書いてよいか（控えの選択の前や、JSON が壊れている間は false） */
  enabled: boolean;
  dirty: boolean;
  build: () => FormDraft;
}): { stop: () => void } {
  const latest = useRef({ storageKey, stamp, enabled, dirty, build });
  latest.current = { storageKey, stamp, enabled, dirty, build };
  /** stop を呼んだときの内容の目印（同じ内容のあいだは書かない。直すと、また書く） */
  const stoppedAt = useRef<string | null>(null);

  const flush = useCallback(() => {
    const cur = latest.current;
    if (!cur.enabled || !cur.dirty || stoppedAt.current === cur.stamp) return;
    writeDraft(cur.storageKey, cur.build());
  }, []);

  useEffect(() => {
    if (!enabled || !dirty) return;
    const t = window.setTimeout(flush, DEBOUNCE_MS);
    return () => window.clearTimeout(t);
  }, [enabled, dirty, stamp, flush]);

  useEffect(() => {
    window.addEventListener('pagehide', flush);
    return () => {
      window.removeEventListener('pagehide', flush);
      flush();
    };
  }, [flush]);

  return {
    stop: () => {
      stoppedAt.current = latest.current.stamp;
    },
  };
}
