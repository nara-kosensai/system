// 設定の画面に足す3つの部分：ログイン中の端末・連携しているアプリ・リカバリーコードの作り直し。
import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertTitle,
  Badge,
  Button,
  Spinner,
  toast,
} from '@kosensai/ui';
import { AppWindow, Monitor, RefreshCw } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { api, dateJa, errorText, withStepUp } from '../lib';

interface SessionInfo {
  id: string;
  deviceLabel: string;
  aal: string;
  current: boolean;
  createdAt: string;
  lastSeenAt: string;
}

interface OidcConsent {
  clientId: string;
  name: string;
  scopes: string[];
  grantedAt: string;
}

interface RecoveryCodes {
  recoveryCodes: string[];
}

/** ログイン中の端末。この端末は「ログアウト」で閉じるので、ここでは外さない */
export function SessionsSection() {
  const [items, setItems] = useState<SessionInfo[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const { data } = await api<SessionInfo[]>('/me/sessions');
    setItems(data);
  }, []);

  useEffect(() => {
    load().catch((e: unknown) => setError(errorText(e)));
  }, [load]);

  async function handleRevoke(s: SessionInfo) {
    if (busy) return;
    setBusy(s.id);
    setError(null);
    try {
      await api(`/me/sessions/${s.id}`, { method: 'DELETE' });
      await load();
      toast.success('その端末をログアウトしました');
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <section aria-labelledby="sessions-heading" className="space-y-4">
      <div className="space-y-1">
        <h2 id="sessions-heading" className="flex items-center gap-2 text-base font-semibold">
          <Monitor className="size-4" aria-hidden />
          ログイン中の端末
        </h2>
        <p className="text-muted-foreground text-sm">ほかの端末からログアウトできます。</p>
      </div>

      {error && <p className="text-destructive text-sm">{error}</p>}

      {items === null && !error ? (
        <Spinner />
      ) : items && items.length > 0 ? (
        <ul className="divide-y rounded-lg border">
          {items.map((s) => (
            <li
              key={s.id}
              className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-3"
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{s.deviceLabel || '端末'}</span>
                  {s.current && <Badge variant="secondary">この端末</Badge>}
                </div>
                <p className="text-muted-foreground text-xs">
                  最後に使用 {dateJa(s.lastSeenAt)}・ログイン {dateJa(s.createdAt)}
                </p>
              </div>
              {!s.current && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={busy !== null}
                  onClick={() => void handleRevoke(s)}
                >
                  {busy === s.id && <Spinner />}
                  ログアウト
                </Button>
              )}
            </li>
          ))}
        </ul>
      ) : (
        items && <p className="text-muted-foreground text-sm">ほかの端末はありません。</p>
      )}
    </section>
  );
}

/** 連携しているアプリ（実行委員会のアプリへのログインの許可）。解除すると、次のログインでもう一度許可を聞く */
export function ConsentsSection() {
  const [items, setItems] = useState<OidcConsent[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const { data } = await api<OidcConsent[]>('/me/oidc/consents');
    setItems(data);
  }, []);

  useEffect(() => {
    load().catch((e: unknown) => setError(errorText(e)));
  }, [load]);

  async function handleRevoke(c: OidcConsent) {
    if (busy) return;
    setBusy(c.clientId);
    setError(null);
    try {
      await api(`/me/oidc/consents/${encodeURIComponent(c.clientId)}`, { method: 'DELETE' });
      await load();
      toast.success(`${c.name} の連携を解除しました`);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <section aria-labelledby="consents-heading" className="space-y-4">
      <div className="space-y-1">
        <h2 id="consents-heading" className="flex items-center gap-2 text-base font-semibold">
          <AppWindow className="size-4" aria-hidden />
          連携しているアプリ
        </h2>
        <p className="text-muted-foreground text-sm">
          アカウントで使えるアプリです。解除すると、次のログインでもう一度許可が必要です。
        </p>
      </div>

      {error && <p className="text-destructive text-sm">{error}</p>}

      {items === null && !error ? (
        <Spinner />
      ) : items && items.length > 0 ? (
        <ul className="divide-y rounded-lg border">
          {items.map((c) => (
            <li
              key={c.clientId}
              className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-3"
            >
              <div className="min-w-0 flex-1 space-y-1">
                <p className="text-sm font-semibold">{c.name}</p>
                <p className="text-muted-foreground text-xs">許可 {dateJa(c.grantedAt)}</p>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive"
                disabled={busy !== null}
                onClick={() => void handleRevoke(c)}
              >
                {busy === c.clientId && <Spinner />}
                解除
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        items && <p className="text-muted-foreground text-sm">連携しているアプリはありません。</p>
      )}
    </section>
  );
}

/** リカバリーコードの作り直し。古いコードはすべて使えなくなる。本人確認（パスキー・認証アプリ）が要る */
export function RecoveryCodesSection() {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [codes, setCodes] = useState<string[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  async function handleRegenerate() {
    setConfirming(false);
    if (busy) return;
    setBusy(true);
    setError(null);
    try {
      const { data } = await withStepUp(() =>
        api<RecoveryCodes>('/me/recovery-codes', { method: 'POST' }),
      );
      setCodes(data.recoveryCodes);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section aria-labelledby="recovery-heading" className="space-y-4">
      <div className="space-y-1">
        <h2 id="recovery-heading" className="text-base font-semibold">
          リカバリーコード
        </h2>
        <p className="text-muted-foreground text-sm">
          認証アプリが使えないときに、1つずつ使えるコードです。作り直すと、今のコードはすべて使えなくなります。
        </p>
      </div>

      {error && <p className="text-destructive text-sm">{error}</p>}

      <Button type="button" variant="outline" disabled={busy} onClick={() => setConfirming(true)}>
        {busy ? <Spinner /> : <RefreshCw aria-hidden />}
        作り直す
      </Button>

      {codes && (
        <Alert variant="warning">
          <AlertTitle>新しいリカバリーコード</AlertTitle>
          <AlertDescription className="space-y-3">
            <p>この画面にしか表示されません。紙などに控えて安全に保管してください。</p>
            <ol className="bg-background text-foreground grid grid-cols-2 gap-1.5 rounded-md border p-3 font-mono text-sm">
              {codes.map((c) => (
                <li key={c}>{c}</li>
              ))}
            </ol>
            <Button type="button" onClick={() => setCodes(null)}>
              保管した
            </Button>
          </AlertDescription>
        </Alert>
      )}

      <AlertDialog open={confirming} onOpenChange={setConfirming}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>リカバリーコードを作り直しますか？</AlertDialogTitle>
            <AlertDialogDescription>今のコードは、すべて使えなくなります。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button onClick={() => void handleRegenerate()}>作り直す</Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
