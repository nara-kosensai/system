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
  Field,
  FieldLabel,
  Input,
  Separator,
  Spinner,
  toast,
} from '@kosensai/ui';
import { Copy, KeyRound, LogOut, ShieldAlert, Smartphone, Trash2 } from 'lucide-react';
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { AuthLayout, StatusAlert, type StatusMessage } from '../components/AuthLayout';
import {
  ConsentsSection,
  RecoveryCodesSection,
  SessionsSection,
} from '../components/SettingsExtras';
import {
  ApiError,
  api,
  dateJa,
  errorText,
  linkErrorText,
  queryParam,
  registerPasskey,
  withStepUp,
} from '../lib';

const PROVIDER_LABEL: Record<string, string> = {
  microsoft: 'Microsoft（学校のアカウント）',
  google: 'Google',
  github: 'GitHub',
};

const PROVIDERS = ['microsoft', 'google', 'github'] as const;
type Provider = (typeof PROVIDERS)[number];

interface FederationItem {
  provider: Provider;
  linkedAt: string;
}
interface MeInfo {
  name: string;
  email: string;
  isAdmin?: boolean;
}

interface PasskeyItem {
  id: string;
  nickname?: string;
  createdAt: string;
  lastUsedAt?: string;
  backupEligible?: boolean;
  flagged?: boolean;
}

interface TotpBeginResponse {
  qrSvg: string;
  base32: string;
}

interface TotpConfirmResponse {
  recoveryCodes: string[];
}

/** QR（SVG）を画像として出す。文字列を HTML として入れないので、img-src の data: だけで足りる */
function svgDataUrl(svg: string): string {
  const bytes = new TextEncoder().encode(svg);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return `data:image/svg+xml;base64,${btoa(bin)}`;
}

const TOTP_OVER: Record<string, string> = {
  'totp-already-registered': '認証アプリは登録済みです。登録し直すには、先に解除してください。',
  'invalid-code': 'コードが違います。認証アプリの表示を確認してください。',
};

export function SettingsPage() {
  const [loading, setLoading] = useState(true);
  const [me, setMe] = useState<MeInfo | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [status, setStatus] = useState<StatusMessage | null>(null);

  const [passkeys, setPasskeys] = useState<PasskeyItem[]>([]);
  const [pkNickname, setPkNickname] = useState('');
  const [federations, setFederations] = useState<FederationItem[]>([]);

  const [totpSetup, setTotpSetup] = useState<{ qrUrl: string; base32: string } | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);

  const [busy, setBusy] = useState<string | null>(null);
  const [confirmDeletePasskey, setConfirmDeletePasskey] = useState<PasskeyItem | null>(null);
  const [confirmDisableTotp, setConfirmDisableTotp] = useState(false);

  const totpCodeRef = useRef<HTMLInputElement>(null);

  const loadPasskeys = useCallback(async () => {
    const { data } = await api<PasskeyItem[]>('/me/passkeys');
    setPasskeys(data);
  }, []);

  const loadFederations = useCallback(async () => {
    const { data } = await api<FederationItem[]>('/me/federations');
    setFederations(data);
  }, []);

  useEffect(() => {
    let cancelled = false;
    async function boot() {
      let info: MeInfo;
      try {
        ({ data: info } = await api<MeInfo>('/me'));
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) {
          location.replace(`/login?next=${encodeURIComponent(location.pathname)}`);
          return;
        }
        throw e;
      }
      if (cancelled) return;
      setMe(info);
      const linked = queryParam('linked');
      const linkError = queryParam('error');
      if (linked && PROVIDER_LABEL[linked]) {
        setNotice(`${PROVIDER_LABEL[linked]} を接続しました。`);
      } else if (linkError) {
        setStatus({ kind: 'error', text: linkErrorText(linkError) });
      }
      await Promise.all([loadPasskeys(), loadFederations()]);
      if (!cancelled) setLoading(false);
    }
    boot().catch((e: unknown) => {
      if (cancelled) return;
      setLoading(false);
      setStatus({ kind: 'error', text: errorText(e) });
    });
    return () => {
      cancelled = true;
    };
  }, [loadPasskeys, loadFederations]);

  async function handleUnlink(provider: Provider) {
    if (busy) return;
    setBusy(`fed-del-${provider}`);
    setStatus(null);
    try {
      await api(`/me/federations/${provider}`, { method: 'DELETE' });
      await loadFederations();
      setStatus({ kind: 'success', text: `${PROVIDER_LABEL[provider]} の接続を解除しました。` });
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          409: 'Microsoft の接続は解除不可です（最初のログイン手段のため）。',
        }),
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleAddPasskey(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    setBusy('pk-add');
    setStatus(null);
    try {
      await registerPasskey(pkNickname.trim());
      setPkNickname('');
      await loadPasskeys();
      setStatus({ kind: 'success', text: 'パスキーを追加しました。' });
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handleDeletePasskey(target: PasskeyItem) {
    setConfirmDeletePasskey(null);
    if (busy) return;
    setBusy(`pk-del-${target.id}`);
    setStatus(null);
    try {
      await withStepUp(() => api(`/me/passkeys/${target.id}`, { method: 'DELETE' }));
      await loadPasskeys();
      setStatus({ kind: 'success', text: 'パスキーを削除しました。' });
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          'last-credential': 'ほかのログイン手段がないため、このパスキーは削除不可です。',
        }),
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleTotpBegin() {
    if (busy) return;
    setBusy('totp-begin');
    setStatus(null);
    try {
      const { data } = await api<TotpBeginResponse>('/me/totp:begin', { method: 'POST' });
      setRecoveryCodes(null);
      setTotpCode('');
      setTotpSetup({ qrUrl: svgDataUrl(data.qrSvg), base32: data.base32 });
      setStatus({
        kind: 'info',
        text: '認証アプリで QR コードを読み取り、表示されたコードを入力してください。',
      });
      requestAnimationFrame(() => totpCodeRef.current?.focus());
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e, TOTP_OVER) });
    } finally {
      setBusy(null);
    }
  }

  async function handleTotpConfirm(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    const code = totpCode.replace(/\s/g, '');
    if (!/^[0-9]{6}$/.test(code)) {
      setStatus({ kind: 'error', text: '6 桁のコードを入力してください。' });
      totpCodeRef.current?.focus();
      return;
    }
    setBusy('totp-confirm');
    setStatus(null);
    try {
      const { data } = await api<TotpConfirmResponse>('/me/totp:confirm', {
        method: 'POST',
        body: { code },
      });
      setTotpSetup(null);
      setRecoveryCodes(data.recoveryCodes);
      setStatus({
        kind: 'success',
        text: '登録が完了しました。リカバリーコードを保管してください。',
      });
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e, TOTP_OVER) });
    } finally {
      setBusy(null);
    }
  }

  async function handleDisableTotp() {
    setConfirmDisableTotp(false);
    if (busy) return;
    setBusy('totp-off');
    setStatus(null);
    try {
      await withStepUp(() => api('/me/totp', { method: 'DELETE' }));
      setTotpSetup(null);
      setRecoveryCodes(null);
      setStatus({ kind: 'success', text: '認証アプリを解除しました。' });
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, { 'totp-not-registered': '認証アプリは登録されていません。' }),
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleCopyKey(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success('キーをコピーしました');
    } catch {
      toast.error('コピーに失敗しました');
    }
  }

  async function handleLogout() {
    if (busy) return;
    setBusy('logout');
    setStatus(null);
    try {
      await api('/auth/logout', { method: 'POST' });
      location.assign('/logged-out');
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
      setBusy(null);
    }
  }

  return (
    <AuthLayout title="ログインとセキュリティ" wide toaster>
      <StatusAlert status={status} />

      {notice && (
        <Alert variant="info">
          <ShieldAlert aria-hidden />
          <AlertDescription>{notice}</AlertDescription>
        </Alert>
      )}

      {loading ? (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm">
          <Spinner />
          <span>読み込み中…</span>
        </div>
      ) : (
        <div className="space-y-6">
          <p className="text-muted-foreground text-sm">
            2段階認証（任意）: 登録すると、Microsoft・Google・GitHub
            でのログイン後に認証アプリのコードを求めます。パスキーでログインする場合は不要です。
          </p>

          {me && (
            <section aria-labelledby="who-heading" className="space-y-1.5">
              <h2 id="who-heading" className="text-sm font-semibold">
                アカウント
              </h2>
              <p className="text-sm">
                {me.name}（{me.email}）
              </p>
            </section>
          )}

          <Separator />

          <section aria-labelledby="fed-heading" className="space-y-4">
            <div className="space-y-1">
              <h2 id="fed-heading" className="text-base font-semibold">
                接続するアカウント
              </h2>
              <p className="text-muted-foreground text-sm">
                ログインに使うアカウントです。Google・GitHub は
                Microsoft（学校のアカウント）の接続後に使えます。メールアドレスが確認済みのものだけ接続できます。
              </p>
            </div>
            <ul className="divide-y rounded-lg border">
              {PROVIDERS.map((p) => {
                const item = federations.find((f) => f.provider === p);
                const isMicrosoft = p === 'microsoft';
                return (
                  <li key={p} className="flex flex-wrap items-center justify-between gap-3 p-3">
                    <div className="min-w-0">
                      <p className="text-sm font-medium">{PROVIDER_LABEL[p]}</p>
                      <p className="text-muted-foreground text-xs">
                        {item
                          ? `接続済み（${dateJa(item.linkedAt)}）`
                          : isMicrosoft
                            ? '未接続（最初のログインに使用）'
                            : '未接続'}
                      </p>
                    </div>
                    {item ? (
                      isMicrosoft ? (
                        <Button type="button" variant="outline" size="sm" disabled>
                          解除不可
                        </Button>
                      ) : (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={busy !== null}
                          onClick={() => void handleUnlink(p)}
                        >
                          接続解除
                        </Button>
                      )
                    ) : (
                      <Button asChild variant="outline" size="sm">
                        <a href={`/api/v1/auth/${p}/start?purpose=link`}>接続</a>
                      </Button>
                    )}
                  </li>
                );
              })}
            </ul>
            {!federations.some((f) => f.provider === 'microsoft') && (
              <p className="text-muted-foreground text-xs">
                Microsoft（学校のアカウント）の接続後、Google・GitHub も使えます。
              </p>
            )}
          </section>

          <Separator />

          <section aria-labelledby="pk-heading" className="space-y-4">
            <div className="space-y-1">
              <h2 id="pk-heading" className="flex items-center gap-2 text-base font-semibold">
                <KeyRound className="size-4" aria-hidden />
                パスキー
              </h2>
              <p className="text-muted-foreground text-sm">
                この端末の情報で安全にログインします。
              </p>
            </div>

            {passkeys.length === 0 ? (
              <p className="text-muted-foreground text-sm">登録がありません。</p>
            ) : (
              <ul className="divide-y rounded-lg border">
                {passkeys.map((p) => {
                  const detail = [`作成 ${dateJa(p.createdAt)}`];
                  if (p.lastUsedAt) detail.push(`最後に使用 ${dateJa(p.lastUsedAt)}`);
                  const label = p.nickname || '名前のないパスキー';
                  return (
                    <li
                      key={p.id}
                      className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-3"
                    >
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-semibold">{label}</span>
                          {p.backupEligible && <Badge variant="secondary">同期</Badge>}
                          {p.flagged && <Badge variant="destructive">要確認</Badge>}
                        </div>
                        <p className="text-muted-foreground text-xs">{detail.join('　')}</p>
                        {p.flagged && (
                          <p className="text-text-assertive text-xs font-medium">
                            要確認のためログイン不可です。
                          </p>
                        )}
                      </div>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="text-destructive"
                        disabled={busy !== null}
                        onClick={() => setConfirmDeletePasskey(p)}
                      >
                        {busy === `pk-del-${p.id}` ? <Spinner /> : <Trash2 aria-hidden />}
                        削除
                      </Button>
                    </li>
                  );
                })}
              </ul>
            )}

            <form onSubmit={(e) => void handleAddPasskey(e)} noValidate className="space-y-3">
              <Field>
                <FieldLabel htmlFor="pk-name">名前（任意）</FieldLabel>
                <Input
                  id="pk-name"
                  name="nickname"
                  type="text"
                  maxLength={64}
                  disabled={busy !== null}
                  value={pkNickname}
                  onChange={(e) => setPkNickname(e.target.value)}
                />
              </Field>
              <Button type="submit" disabled={busy !== null}>
                {busy === 'pk-add' ? <Spinner /> : <KeyRound aria-hidden />}
                パスキーを追加する
              </Button>
            </form>
          </section>

          <Separator />

          <section aria-labelledby="totp-heading" className="space-y-4">
            <div className="space-y-1">
              <h2 id="totp-heading" className="flex items-center gap-2 text-base font-semibold">
                <Smartphone className="size-4" aria-hidden />
                TOTPアプリ
              </h2>
              <p className="text-muted-foreground text-sm">
                Google Authenticator などのアプリで生成したコードで認証します。
              </p>
            </div>

            <div className="flex flex-wrap gap-2">
              <Button type="button" disabled={busy !== null} onClick={() => void handleTotpBegin()}>
                {busy === 'totp-begin' && <Spinner />}
                TOTPアプリを登録
              </Button>
              <Button
                type="button"
                variant="outline"
                className="text-destructive"
                disabled={busy !== null}
                onClick={() => setConfirmDisableTotp(true)}
              >
                {busy === 'totp-off' && <Spinner />}
                TOTPアプリを解除
              </Button>
            </div>

            {totpSetup && (
              <div className="bg-muted/40 space-y-4 rounded-lg border p-4">
                <p className="text-sm">
                  認証アプリで QR コードを読み取るか、次のキーを入力してください。
                </p>
                <img
                  src={totpSetup.qrUrl}
                  alt="認証アプリに読み取らせる QR コード"
                  className="size-44 rounded-md bg-white p-2"
                />
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-medium">キー:</span>
                  <code className="bg-background rounded border px-2 py-1 font-mono text-xs break-all">
                    {totpSetup.base32}
                  </code>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => void handleCopyKey(totpSetup.base32)}
                  >
                    <Copy aria-hidden />
                    コピー
                  </Button>
                </div>
                <form onSubmit={(e) => void handleTotpConfirm(e)} noValidate className="space-y-3">
                  <Field>
                    <FieldLabel htmlFor="totp-code">6 桁のコード</FieldLabel>
                    <Input
                      ref={totpCodeRef}
                      id="totp-code"
                      name="code"
                      type="text"
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      autoCapitalize="none"
                      autoCorrect="off"
                      spellCheck={false}
                      maxLength={6}
                      disabled={busy !== null}
                      value={totpCode}
                      onChange={(e) => setTotpCode(e.target.value)}
                    />
                  </Field>
                  <Button type="submit" disabled={busy !== null}>
                    {busy === 'totp-confirm' && <Spinner />}
                    登録を完了
                  </Button>
                </form>
              </div>
            )}

            {recoveryCodes && (
              <Alert variant="warning">
                <AlertTitle>リカバリーコード</AlertTitle>
                <AlertDescription className="space-y-3">
                  <p>
                    この画面にしか表示されません。紙などに控えて安全に保管してください。認証アプリが使えないとき、1つずつ使えます。
                  </p>
                  <ol className="bg-background text-foreground grid grid-cols-2 gap-1.5 rounded-md border p-3 font-mono text-sm">
                    {recoveryCodes.map((c) => (
                      <li key={c}>{c}</li>
                    ))}
                  </ol>
                  <Button
                    type="button"
                    onClick={() => {
                      setRecoveryCodes(null);
                      setStatus(null);
                    }}
                  >
                    保管した
                  </Button>
                </AlertDescription>
              </Alert>
            )}
          </section>

          <Separator />

          <SessionsSection />

          <Separator />

          <ConsentsSection />

          <Separator />

          <RecoveryCodesSection />

          {me?.isAdmin && (
            <>
              <Separator />
              <section aria-labelledby="admin-heading" className="space-y-3">
                <h2 id="admin-heading" className="text-base font-semibold">
                  管理
                </h2>
                <div className="flex flex-wrap gap-2">
                  <Button asChild variant="outline">
                    <a href="/admin/apps">連携アプリ</a>
                  </Button>
                  <Button asChild variant="outline">
                    <a href="/admin/saml">SAML と署名鍵</a>
                  </Button>
                  <Button asChild variant="outline">
                    <a href="/admin/approvals">承認待ち</a>
                  </Button>
                </div>
              </section>
            </>
          )}

          <Separator />

          <section aria-labelledby="out-heading" className="space-y-3">
            <h2 id="out-heading" className="text-base font-semibold">
              ログアウト
            </h2>
            <Button
              type="button"
              variant="outline"
              disabled={busy !== null}
              onClick={() => void handleLogout()}
            >
              {busy === 'logout' ? <Spinner /> : <LogOut aria-hidden />}
              このブラウザからログアウト
            </Button>
          </section>
        </div>
      )}

      <AlertDialog
        open={confirmDeletePasskey !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmDeletePasskey(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>パスキーを削除しますか？</AlertDialogTitle>
            <AlertDialogDescription>
              「{confirmDeletePasskey?.nickname || '名前のないパスキー'}
              」を削除すると、このパスキーではログインできなくなります。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button
              variant="destructive"
              onClick={() => confirmDeletePasskey && void handleDeletePasskey(confirmDeletePasskey)}
            >
              削除
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={confirmDisableTotp} onOpenChange={setConfirmDisableTotp}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>認証アプリを解除しますか？</AlertDialogTitle>
            <AlertDialogDescription>
              解除すると、2つ目の確認にこの認証アプリは使えなくなります。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button variant="destructive" onClick={() => void handleDisableTotp()}>
              解除
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </AuthLayout>
  );
}
