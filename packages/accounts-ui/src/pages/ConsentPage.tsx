import { Badge, Button, Spinner } from '@kosensai/ui';
import { BadgeCheck } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { AuthLayout, StatusAlert, type StatusMessage } from '../components/AuthLayout';
import { ApiError, api, errorText, finishConsent } from '../lib';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const LABELS: Record<string, string> = {
  openid: 'ID',
  profile: '名前',
  email: 'メールアドレス',
  offline_access: 'ログインの維持',
  'kosensai:roles': 'ロール',
};

const OVER: Record<string, string> = {
  401: 'ログインが必要です。ログイン後に再度開いてください。',
  409: '同意の期限が切れました。アプリからやり直してください。',
};

interface ConsentInfo {
  /** official は、管理者が登録した公式アプリか（サーバーが決める） */
  client: { name: string; official: boolean };
  scopes: string[];
}

export function ConsentPage() {
  const requestId = new URLSearchParams(location.search).get('id') || '';
  const validId = UUID.test(requestId);

  const [loading, setLoading] = useState(validId);
  const [info, setInfo] = useState<ConsentInfo | null>(null);
  const [needsLogin, setNeedsLogin] = useState(false);
  const [busy, setBusy] = useState<'allow' | 'deny' | null>(null);
  const [status, setStatus] = useState<StatusMessage | null>(() =>
    validId
      ? null
      : {
          kind: 'error',
          text: 'この画面はアプリから開いてください。',
        },
  );

  const allowRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!validId) return;
    let cancelled = false;
    api<ConsentInfo>(`/oauth2/consent?id=${encodeURIComponent(requestId)}`)
      .then(({ data }) => {
        if (cancelled) return;
        setInfo(data);
        setLoading(false);
        requestAnimationFrame(() => allowRef.current?.focus());
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setLoading(false);
        if (e instanceof ApiError && e.status === 401) {
          setNeedsLogin(true);
        }
        const statusKey = e instanceof ApiError ? String(e.status) : '';
        setStatus({
          kind: 'error',
          text: (statusKey && OVER[statusKey]) || '読み込みに失敗しました。',
        });
      });
    return () => {
      cancelled = true;
    };
  }, [requestId, validId]);

  async function decide(allow: boolean) {
    if (busy) return;
    setBusy(allow ? 'allow' : 'deny');
    setStatus(null);
    try {
      const { data } = await api<{ redirectUrl: string }>('/oauth2/consent', {
        method: 'POST',
        body: { requestId, allow },
      });
      await finishConsent(data.redirectUrl);
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e, OVER) });
      setBusy(null);
    }
  }

  const loginHref = `/login?next=${encodeURIComponent(location.pathname + location.search)}`;

  return (
    <AuthLayout title="アプリへの許可">
      <StatusAlert status={status} />

      {loading && (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-4 text-sm">
          <Spinner />
          <span>読み込み中…</span>
        </div>
      )}

      {info && (
        <section aria-labelledby="ask-heading" className="space-y-4">
          <h2 id="ask-heading" className="text-base font-medium leading-relaxed">
            <strong className="font-semibold">{info.client.name}</strong>{' '}
            が、次の情報を使うことを求めています
          </h2>
          <ul className="bg-muted/50 divide-y rounded-lg border">
            {info.scopes.map((s) => (
              <li
                key={s}
                className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-sm"
              >
                <span>{LABELS[s] ?? '説明のない情報'}</span>
                <Badge variant="outline" className="font-mono text-xs">
                  {s}
                </Badge>
              </li>
            ))}
          </ul>
          <p className="text-muted-foreground text-xs">
            許可すると、このアプリに上記情報が送信されます。
          </p>
          <div className="flex flex-col-reverse gap-2 sm:flex-row">
            <Button
              type="button"
              variant="outline"
              className="sm:flex-1"
              disabled={busy !== null}
              onClick={() => void decide(false)}
            >
              {busy === 'deny' && <Spinner />}
              拒否
            </Button>
            <Button
              ref={allowRef}
              type="button"
              className="sm:flex-1"
              disabled={busy !== null}
              onClick={() => void decide(true)}
            >
              {busy === 'allow' && <Spinner />}
              許可
            </Button>
          </div>
          {info.client.official && (
            <p className="flex items-center justify-center gap-1.5 border-t pt-4 text-sm">
              <BadgeCheck className="fill-info text-info-foreground size-5 shrink-0" aria-hidden />
              <span>
                <strong className="font-semibold">認証済みアプリ</strong>
                <span className="text-muted-foreground">高実システムからのリクエストです</span>
              </span>
            </p>
          )}
        </section>
      )}

      {needsLogin && (
        <Button asChild className="w-full">
          <a href={loginHref}>ログイン</a>
        </Button>
      )}
    </AuthLayout>
  );
}
