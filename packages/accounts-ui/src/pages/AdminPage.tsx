// 管理の画面（Kosensai ID の管理者だけ）。URL で3つの画面を分ける。
// 権限は API（サーバー）が決める。ここでの確認は、管理者でない人に画面を見せないためだけ。
import { Alert, AlertDescription, Button, Spinner } from '@kosensai/ui';
import { useEffect, useState } from 'react';
import { AuthLayout } from '../components/AuthLayout';
import { ApprovalsSection } from '../components/admin/ApprovalsSection';
import { AppsSection } from '../components/admin/AppsSection';
import { SamlSection } from '../components/admin/SamlSection';
import { ApiError, api, errorText } from '../lib';

const ADMIN_SECTIONS = [
  { path: '/admin/apps', label: '連携アプリ' },
  { path: '/admin/saml', label: 'SAML と署名鍵' },
  { path: '/admin/approvals', label: '承認待ち' },
] as const;

type Boot = 'loading' | 'ok' | 'denied' | 'error';

export function AdminPage() {
  const current = ADMIN_SECTIONS.find((s) => s.path === location.pathname) ?? ADMIN_SECTIONS[0];
  const [boot, setBoot] = useState<Boot>('loading');
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const { data } = await api<{ isAdmin: boolean }>('/me');
        if (!cancelled) setBoot(data.isAdmin ? 'ok' : 'denied');
      } catch (e) {
        if (cancelled) return;
        if (e instanceof ApiError && e.status === 401) {
          location.replace(`/login?next=${encodeURIComponent(location.pathname)}`);
          return;
        }
        setError(errorText(e));
        setBoot('error');
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <AuthLayout title={current.label} wide toaster>
      {boot === 'loading' && (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm">
          <Spinner />
          <span>読み込み中…</span>
        </div>
      )}

      {boot === 'denied' && (
        <div className="space-y-4">
          <Alert variant="warning">
            <AlertDescription>この画面は管理者だけが使えます。</AlertDescription>
          </Alert>
          <Button asChild variant="outline">
            <a href="/settings">設定に戻る</a>
          </Button>
        </div>
      )}

      {boot === 'error' && (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}

      {boot === 'ok' && (
        <div className="space-y-6">
          <nav aria-label="管理の画面" className="flex flex-wrap gap-2">
            {ADMIN_SECTIONS.map((s) => (
              <Button
                key={s.path}
                asChild
                size="sm"
                variant={s.path === current.path ? 'default' : 'outline'}
              >
                <a href={s.path} aria-current={s.path === current.path ? 'page' : undefined}>
                  {s.label}
                </a>
              </Button>
            ))}
          </nav>
          {current.path === '/admin/apps' && <AppsSection />}
          {current.path === '/admin/saml' && <SamlSection />}
          {current.path === '/admin/approvals' && <ApprovalsSection />}
          <div>
            <Button asChild variant="ghost" size="sm">
              <a href="/settings">← 設定に戻る</a>
            </Button>
          </div>
        </div>
      )}
    </AuthLayout>
  );
}
