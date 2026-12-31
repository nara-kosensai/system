// 連携アプリ（OpenID Connect のクライアント）。登録・無効化・削除は別の管理者の承認が要る（二者承認）。
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  Spinner,
  Textarea,
  toast,
} from '@kosensai/ui';
import { Copy, KeyRound } from 'lucide-react';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { StatusAlert, type StatusMessage } from '../AuthLayout';
import { api, errorText } from '../../lib';
import {
  type OidcClient,
  type OidcClientInput,
  type OidcClientSecret,
  type DualRequest,
} from './types';

const CLIENT_ID_RE = /^[a-z0-9_-]{1,64}$/;

/** 行に分けた入力を、空の行を除いて一覧にする */
function lines(text: string): string[] {
  return text
    .split('\n')
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

/** 今のクライアントの内容から、1つだけ変えた入力を作る（PUT は全体を送る） */
function inputFrom(c: OidcClient, patch: Partial<OidcClientInput>): OidcClientInput {
  const out: OidcClientInput = {
    name: c.name,
    logoUrl: c.logoUrl,
    kind: c.kind,
    firstParty: c.firstParty,
    redirectUris: c.redirectUris,
    postLogoutRedirectUris: c.postLogoutRedirectUris,
    backchannelLogoutUri: c.backchannelLogoutUri,
    allowedScopes: c.allowedScopes,
    allowedResources: c.allowedResources,
    fedcmOrigins: c.fedcmOrigins,
    accessTokenTtlSeconds: c.accessTokenTtlSeconds,
    disabled: c.disabled,
    ...patch,
  };
  if (c.kind === 'confidential' && c.authMethod !== 'none') {
    out.authMethod = c.authMethod;
  }
  if (c.authMethod === 'private_key_jwt' && c.jwks) out.jwks = c.jwks;
  return out;
}

const KIND_LABEL = {
  confidential: 'Confidential（Client Secret や鍵を持つ）',
  public: 'Public（ブラウザ・アプリ）',
};

const EMPTY_FORM = {
  id: '',
  name: '',
  kind: 'confidential' as 'confidential' | 'public',
  authMethod: 'client_secret_basic' as 'client_secret_basic' | 'private_key_jwt',
  jwks: '',
  redirectUris: '',
  postLogoutRedirectUris: '',
  allowedScopes: 'openid profile email',
  firstParty: true,
  ttl: '300',
  note: '',
};

export function AppsSection() {
  const [clients, setClients] = useState<OidcClient[] | null>(null);
  const [form, setForm] = useState(EMPTY_FORM);
  const [busy, setBusy] = useState<string | null>(null);
  const [status, setStatus] = useState<StatusMessage | null>(null);
  const [confirmDelete, setConfirmDelete] = useState<OidcClient | null>(null);
  // 承認されたら秘密を一度だけ取り出せる登録（申請した人だけ。24時間）
  const [secretDue, setSecretDue] = useState<{ dualId: string; name: string }[]>([]);
  const [secret, setSecret] = useState<OidcClientSecret | null>(null);

  const load = useCallback(async () => {
    const { data } = await api<OidcClient[]>('/admin/oidc/clients');
    setClients(data);
  }, []);

  useEffect(() => {
    load().catch((e: unknown) => setStatus({ kind: 'error', text: errorText(e) }));
  }, [load]);

  function set<K extends keyof typeof EMPTY_FORM>(key: K, value: (typeof EMPTY_FORM)[K]) {
    setForm((f) => ({ ...f, [key]: value }));
  }

  async function handleCreate(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    const id = form.id.trim();
    if (!CLIENT_ID_RE.test(id)) {
      setStatus({ kind: 'error', text: 'Client ID は小文字・数字・-・_ の 64 字までです。' });
      return;
    }
    const ttl = Number(form.ttl);
    if (!Number.isInteger(ttl) || ttl < 60 || ttl > 600) {
      setStatus({
        kind: 'error',
        text: 'Access Token の有効時間は 60〜600 秒で入力してください。',
      });
      return;
    }
    let jwks: Record<string, unknown> | undefined;
    if (form.kind === 'confidential' && form.authMethod === 'private_key_jwt') {
      try {
        jwks = JSON.parse(form.jwks) as Record<string, unknown>;
      } catch {
        setStatus({ kind: 'error', text: 'JWK Set の形が正しくありません。' });
        return;
      }
    }
    const body: OidcClientInput = {
      id,
      name: form.name.trim(),
      kind: form.kind,
      firstParty: form.firstParty,
      redirectUris: lines(form.redirectUris),
      postLogoutRedirectUris: lines(form.postLogoutRedirectUris),
      allowedScopes: form.allowedScopes.split(/\s+/).filter(Boolean),
      accessTokenTtlSeconds: ttl,
    };
    if (form.kind === 'confidential') body.authMethod = form.authMethod;
    if (jwks) body.jwks = jwks;
    if (form.note.trim()) body.note = form.note.trim();

    setBusy('create');
    setStatus(null);
    try {
      const { data } = await api<DualRequest>('/admin/oidc/clients', { method: 'POST', body });
      if (form.kind === 'confidential' && form.authMethod === 'client_secret_basic') {
        setSecretDue((list) => [...list, { dualId: data.id, name: body.name }]);
      }
      setForm(EMPTY_FORM);
      setStatus({
        kind: 'success',
        text: '申請しました。別の管理者が承認すると登録されます。',
      });
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, { conflict: 'その Client ID は使われています。' }),
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleDisable(c: OidcClient) {
    if (busy) return;
    setBusy(`off-${c.id}`);
    setStatus(null);
    try {
      await api(`/admin/oidc/clients/${encodeURIComponent(c.id)}`, {
        method: 'PUT',
        body: inputFrom(c, { disabled: true }),
      });
      toast.success(`${c.name} の無効化を申請しました`);
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handleDelete(c: OidcClient) {
    setConfirmDelete(null);
    if (busy) return;
    setBusy(`del-${c.id}`);
    setStatus(null);
    try {
      await api(`/admin/oidc/clients/${encodeURIComponent(c.id)}`, { method: 'DELETE' });
      toast.success(`${c.name} の削除を申請しました`);
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handleTakeSecret(dualId: string, name: string) {
    if (busy) return;
    setBusy(`secret-${dualId}`);
    setStatus(null);
    try {
      const { data } = await api<OidcClientSecret>(`/admin/oidc/client-secrets/${dualId}`);
      setSecret(data);
      setSecretDue((list) => list.filter((s) => s.dualId !== dualId));
      toast.success(`${name} の Client Secret を表示しました`);
    } catch {
      setStatus({
        kind: 'error',
        text: 'まだ承認されていないか、取り出せる期間（24 時間）を過ぎています。',
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleCopy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success('コピーしました');
    } catch {
      toast.error('コピーに失敗しました');
    }
  }

  return (
    <div className="space-y-8">
      <StatusAlert status={status} />

      {secret && (
        <div className="bg-muted/40 space-y-3 rounded-lg border p-4">
          <p className="text-sm font-medium">Client Secret（この画面にしか表示されません）</p>
          <p className="text-sm">Client ID: {secret.clientId}</p>
          <code className="bg-background block rounded border px-2 py-1 font-mono text-xs break-all">
            {secret.clientSecret}
          </code>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              onClick={() => void handleCopy(secret.clientSecret)}
            >
              <Copy aria-hidden />
              コピー
            </Button>
            <Button type="button" onClick={() => setSecret(null)}>
              保管した
            </Button>
          </div>
        </div>
      )}

      {secretDue.length > 0 && (
        <section aria-labelledby="secret-heading" className="space-y-3">
          <h2 id="secret-heading" className="text-base font-semibold">
            Client Secret の取り出し
          </h2>
          <p className="text-muted-foreground text-sm">
            承認されたら、申請した本人が一度だけ取り出せます。
          </p>
          <ul className="divide-y rounded-lg border">
            {secretDue.map((s) => (
              <li
                key={s.dualId}
                className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-3"
              >
                <span className="text-sm font-medium">{s.name}</span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={busy !== null}
                  onClick={() => void handleTakeSecret(s.dualId, s.name)}
                >
                  {busy === `secret-${s.dualId}` ? <Spinner /> : <KeyRound aria-hidden />}
                  Client Secret を取り出す
                </Button>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section aria-labelledby="clients-heading" className="space-y-3">
        <h2 id="clients-heading" className="text-base font-semibold">
          連携アプリ
        </h2>
        {clients === null ? (
          <Spinner />
        ) : clients.length === 0 ? (
          <p className="text-muted-foreground text-sm">登録されたアプリはありません。</p>
        ) : (
          <ul className="space-y-3">
            {clients.map((c) => (
              <li key={c.id} className="space-y-2 rounded-lg border p-3.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{c.name}</span>
                  {c.disabled ? (
                    <Badge variant="destructive">無効</Badge>
                  ) : (
                    <Badge variant="secondary">有効</Badge>
                  )}
                  {c.firstParty && <Badge variant="outline">公式アプリ</Badge>}
                </div>
                <p className="text-muted-foreground font-mono text-xs break-all">{c.id}</p>
                <p className="text-muted-foreground text-xs">
                  {KIND_LABEL[c.kind]}
                  {c.redirectUris[0] ? `・${c.redirectUris[0]}` : ''}
                </p>
                <div className="flex flex-wrap gap-2 pt-1">
                  {!c.disabled && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={busy !== null}
                      onClick={() => void handleDisable(c)}
                    >
                      {busy === `off-${c.id}` && <Spinner />}
                      無効にする申請
                    </Button>
                  )}
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="text-destructive"
                    disabled={busy !== null}
                    onClick={() => setConfirmDelete(c)}
                  >
                    削除の申請
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="new-client-heading" className="space-y-4">
        <div className="space-y-1">
          <h2 id="new-client-heading" className="text-base font-semibold">
            新しいアプリを申請
          </h2>
          <p className="text-muted-foreground text-sm">
            申請したあと、別の管理者が承認すると登録されます。
          </p>
        </div>
        <form onSubmit={(e) => void handleCreate(e)} noValidate className="space-y-4">
          <Field>
            <FieldLabel htmlFor="c-id">Client ID</FieldLabel>
            <Input
              id="c-id"
              value={form.id}
              disabled={busy !== null}
              onChange={(e) => set('id', e.target.value)}
              autoCapitalize="none"
              spellCheck={false}
            />
            <FieldDescription>
              小文字・数字・-・_ の 64 字まで。登録後は変えられません。
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="c-name">名前</FieldLabel>
            <Input
              id="c-name"
              value={form.name}
              disabled={busy !== null}
              onChange={(e) => set('name', e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="c-kind">種類</FieldLabel>
            <select
              id="c-kind"
              className="border-input bg-background h-9 w-full rounded-md border px-3 text-sm"
              value={form.kind}
              disabled={busy !== null}
              onChange={(e) => set('kind', e.target.value as 'confidential' | 'public')}
            >
              <option value="confidential">Confidential（サーバー）</option>
              <option value="public">Public（ブラウザ・アプリ）</option>
            </select>
          </Field>
          {form.kind === 'confidential' && (
            <Field>
              <FieldLabel htmlFor="c-auth">認証の方法</FieldLabel>
              <select
                id="c-auth"
                className="border-input bg-background h-9 w-full rounded-md border px-3 text-sm"
                value={form.authMethod}
                disabled={busy !== null}
                onChange={(e) =>
                  set('authMethod', e.target.value as 'client_secret_basic' | 'private_key_jwt')
                }
              >
                <option value="client_secret_basic">Client Secret</option>
                <option value="private_key_jwt">Private Key JWT</option>
              </select>
            </Field>
          )}
          {form.kind === 'confidential' && form.authMethod === 'private_key_jwt' && (
            <Field>
              <FieldLabel htmlFor="c-jwks">JWK Set（公開鍵・JSON）</FieldLabel>
              <Textarea
                id="c-jwks"
                rows={4}
                className="font-mono text-xs"
                value={form.jwks}
                disabled={busy !== null}
                onChange={(e) => set('jwks', e.target.value)}
              />
            </Field>
          )}
          <Field>
            <FieldLabel htmlFor="c-redirect">Callback URL</FieldLabel>
            <Textarea
              id="c-redirect"
              rows={3}
              value={form.redirectUris}
              disabled={busy !== null}
              onChange={(e) => set('redirectUris', e.target.value)}
            />
            <FieldDescription>1行に1つ。https の URL。</FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="c-logout">Post-logout Redirect URL（任意）</FieldLabel>
            <Textarea
              id="c-logout"
              rows={2}
              value={form.postLogoutRedirectUris}
              disabled={busy !== null}
              onChange={(e) => set('postLogoutRedirectUris', e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="c-scopes">Scopes</FieldLabel>
            <Input
              id="c-scopes"
              value={form.allowedScopes}
              disabled={busy !== null}
              onChange={(e) => set('allowedScopes', e.target.value)}
            />
            <FieldDescription>空白で区切ります。</FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="c-ttl">Access Token の有効時間（秒）</FieldLabel>
            <Input
              id="c-ttl"
              type="number"
              inputMode="numeric"
              min={60}
              max={600}
              value={form.ttl}
              disabled={busy !== null}
              onChange={(e) => set('ttl', e.target.value)}
            />
          </Field>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4"
              checked={form.firstParty}
              disabled={busy !== null}
              onChange={(e) => set('firstParty', e.target.checked)}
            />
            公式アプリ（同意の画面に印を出す）
          </label>
          <Field>
            <FieldLabel htmlFor="c-note">申請の理由（任意）</FieldLabel>
            <Input
              id="c-note"
              value={form.note}
              maxLength={500}
              disabled={busy !== null}
              onChange={(e) => set('note', e.target.value)}
            />
          </Field>
          <Button type="submit" disabled={busy !== null}>
            {busy === 'create' && <Spinner />}
            申請する
          </Button>
        </form>
      </section>

      <AlertDialog
        open={confirmDelete !== null}
        onOpenChange={(open) => {
          if (!open) setConfirmDelete(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>削除を申請しますか？</AlertDialogTitle>
            <AlertDialogDescription>
              「{confirmDelete?.name}
              」は、承認されると削除され、発行済みのトークンも使えなくなります。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button
              variant="destructive"
              onClick={() => confirmDelete && void handleDelete(confirmDelete)}
            >
              申請する
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
