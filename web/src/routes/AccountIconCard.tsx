import { AccountAvatar } from '@/components/AccountAvatar';
import { fetchAccountPhotoUrl, forgetAccountPhotoUrl } from '@/lib/accountPhoto';
import { Button } from '@kosensai/ui';
import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router';
import { TEXTS } from '@/lib/texts';

const RESULT: Record<string, string> = TEXTS.accountIcon.result;

/**
 * 設定の「アカウントのアイコン」。Microsoft アカウントの写真を使う（同意つきのログインを始める）・消す。
 * Entra でログインしているときだけ出す（呼び出し側が判断する）。
 */
export function AccountIconCard() {
  const [params] = useSearchParams();
  const result = params.get('photo');
  const [hasPhoto, setHasPhoto] = useState<boolean | null>(null);
  const [removed, setRemoved] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let alive = true;
    void fetchAccountPhotoUrl().then((u) => {
      if (alive) setHasPhoto(u !== null);
    });
    return () => {
      alive = false;
    };
  }, []);

  const remove = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await fetch('/api/v1/me/photo', { method: 'DELETE' });
      if (!res.ok) throw new Error(`photo ${res.status}`);
      forgetAccountPhotoUrl();
      setHasPhoto(false);
      setRemoved(true);
    } catch {
      setError(TEXTS.accountIcon.removeFailed);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section
      aria-labelledby="account-icon-title"
      className="bg-card flex flex-col gap-3 rounded-lg border px-4 py-3"
    >
      <h2 id="account-icon-title" className="text-sm font-medium">
        {TEXTS.accountIcon.title}
      </h2>
      <div className="flex items-center gap-4">
        <AccountAvatar className="size-16" />
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" asChild>
            <a href="/api/v1/auth/photo?next=%2Fsettings">
              {hasPhoto ? TEXTS.accountIcon.updatePhoto : TEXTS.accountIcon.useMicrosoft}
            </a>
          </Button>
          {hasPhoto && (
            <Button variant="ghost" disabled={busy} onClick={() => void remove()}>
              {TEXTS.accountIcon.remove}
            </Button>
          )}
        </div>
      </div>
      {!removed && result && RESULT[result] && (
        <p role="status" className="text-muted-foreground text-sm">
          {RESULT[result]}
        </p>
      )}
      {error && (
        <p role="alert" className="text-destructive text-sm">
          {error}
        </p>
      )}
    </section>
  );
}
