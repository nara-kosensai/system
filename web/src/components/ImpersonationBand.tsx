import { useEffect, useRef, useState } from 'react';
import { Button } from '@kosensai/ui';
import { forgetMe } from '@/api';
import { v1 } from '@/lib/auth';
import { clearSnapshots } from '@/lib/offline';
import { tellOtherTabs, useImpersonation, watchOtherTabs } from '@/lib/impersonation';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.impersonation;

/**
 * 代理操作の間、どの画面の上にも出る帯（閉じられない）。自分に戻る操作もここにある。
 * 別のタブで代理操作が始まった・終わったら、このタブも読み込み直して、いまの状態を出す。
 */
export function ImpersonationBand() {
  const who = useImpersonation();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => watchOtherTabs(() => window.location.reload()), []);

  // 帯の高さを CSS に渡し、上に固定するメニューを帯の下にずらす（AppShell・TopNav）
  const band = useRef<HTMLDivElement>(null);
  const shown = who !== null;
  useEffect(() => {
    const el = band.current;
    if (!shown || !el || typeof ResizeObserver === 'undefined') return;
    const root = document.documentElement.style;
    const ro = new ResizeObserver(() => root.setProperty('--band-h', `${el.offsetHeight}px`));
    ro.observe(el);
    return () => {
      ro.disconnect();
      root.removeProperty('--band-h');
    };
  }, [shown]);

  if (!who) return null;

  const back = async () => {
    setPending(true);
    setError('');
    try {
      await v1<void>('/me/impersonation', 'DELETE');
      forgetMe();
      clearSnapshots();
      tellOtherTabs();
      window.location.assign('/admin/people');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setPending(false);
    }
  };

  return (
    <div
      ref={band}
      role="status"
      className="bg-foreground text-background sticky top-0 z-50 flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2 text-sm"
    >
      <span className="min-w-0 flex-1 break-words font-bold">{T.band(who.name, who.by.name)}</span>
      <Button
        type="button"
        variant="secondary"
        size="sm"
        className="h-9"
        disabled={pending}
        onClick={() => void back()}
      >
        {T.returnButton}
      </Button>
      {error && <span className="w-full break-words text-xs">{error}</span>}
    </div>
  );
}
